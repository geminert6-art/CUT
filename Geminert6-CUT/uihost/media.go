package main

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/geminert6-art/cut/timeline"
)

const maxInputFrames = 18000 // ten minutes at the direct 30 fps profile
const maxExportFrames = 9000 // five minutes, explicit development verification cap
const maxExportClips = 64
const maxExportBytes int64 = 512 << 20
const frameSignatureBytes = 32 * 18 * 3
const samplesPerFrame = 1600

type mediaTools struct {
	FFmpeg, FFprobe string
	MovText         bool
}

func mediaError(s string) error { return errors.New("media: " + s) }
func commandPath(name string) (string, error) {
	p, e := exec.LookPath(name)
	if e != nil {
		return "", e
	}
	return filepath.Abs(p)
}
func newMediaTools(ctx context.Context, ffmpeg, ffprobe string) (mediaTools, error) {
	var e error
	if ffmpeg == "" {
		ffmpeg, e = commandPath("ffmpeg")
		if e != nil {
			return mediaTools{}, mediaError("installed FFmpeg unavailable")
		}
	} else {
		ffmpeg, e = filepath.Abs(ffmpeg)
		if e != nil {
			return mediaTools{}, e
		}
	}
	if ffprobe == "" {
		ffprobe, e = commandPath("ffprobe")
		if e != nil {
			return mediaTools{}, mediaError("installed ffprobe unavailable")
		}
	} else {
		ffprobe, e = filepath.Abs(ffprobe)
		if e != nil {
			return mediaTools{}, e
		}
	}
	t := mediaTools{FFmpeg: ffmpeg, FFprobe: ffprobe}
	enc, e := output(ctx, t.FFmpeg, 512<<10, "-hide_banner", "-encoders")
	if e != nil || !bytes.Contains(enc, []byte("libx264 ")) || !bytes.Contains(enc, []byte(" aac ")) {
		return t, mediaError("local libx264 and AAC development encoders required")
	}
	t.MovText = bytes.Contains(enc, []byte("mov_text "))
	if _, e = output(ctx, t.FFprobe, 4096, "-version"); e != nil {
		return t, mediaError("local ffprobe unavailable")
	}
	return t, nil
}
func output(ctx context.Context, path string, limit int64, args ...string) ([]byte, error) {
	c := exec.CommandContext(ctx, path, args...)
	p, e := c.StdoutPipe()
	if e != nil {
		return nil, e
	}
	c.Stderr = io.Discard
	if e = c.Start(); e != nil {
		return nil, e
	}
	defer func() {
		if c.ProcessState == nil {
			_ = c.Process.Kill()
			_ = c.Wait()
		}
	}()
	b, e := io.ReadAll(io.LimitReader(p, limit+1))
	if e != nil || int64(len(b)) > limit {
		return nil, mediaError("decoder output exceeded bound")
	}
	if e = c.Wait(); e != nil {
		return nil, mediaError("local decoder failed or cancelled")
	}
	return b, nil
}
func countOutput(ctx context.Context, path string, limit int64, args ...string) (int64, error) {
	c := exec.CommandContext(ctx, path, args...)
	pipe, e := c.StdoutPipe()
	if e != nil {
		return 0, e
	}
	c.Stderr = io.Discard
	if e = c.Start(); e != nil {
		return 0, e
	}
	defer func() {
		if c.ProcessState == nil {
			_ = c.Process.Kill()
			_ = c.Wait()
		}
	}()
	n, e := io.Copy(io.Discard, io.LimitReader(pipe, limit+1))
	if e != nil || n > limit {
		return 0, mediaError("decoded media exceeds bound")
	}
	if e = c.Wait(); e != nil {
		return 0, mediaError("media decoder failed or cancelled")
	}
	return n, nil
}
func run(ctx context.Context, path string, args ...string) error {
	c := exec.CommandContext(ctx, path, args...)
	c.Stdout = io.Discard
	c.Stderr = io.Discard
	if e := c.Run(); e != nil {
		return mediaError("local encoder failed or cancelled")
	}
	return nil
}
func ffbase() []string {
	return []string{"-hide_banner", "-loglevel", "error", "-nostdin", "-n", "-threads", "2", "-filter_threads", "2"}
}
func inputArgs(path string) []string {
	return []string{"-protocol_whitelist", "file,pipe", "-format_whitelist", "mov", "-enable_drefs", "0", "-use_absolute_path", "0", "-i", path}
}

type streamInfo struct {
	Index          int               `json:"index"`
	Codec          string            `json:"codec_name"`
	Type           string            `json:"codec_type"`
	Width          int               `json:"width"`
	Height         int               `json:"height"`
	Channels       int               `json:"channels"`
	SampleRate     string            `json:"sample_rate"`
	Rate           string            `json:"avg_frame_rate"`
	NominalRate    string            `json:"r_frame_rate"`
	TimeBase       string            `json:"time_base"`
	StartPTS       *int64            `json:"start_pts"`
	DurationTS     *int64            `json:"duration_ts"`
	Packets        string            `json:"nb_read_packets"`
	ColorSpace     string            `json:"color_space"`
	ColorTransfer  string            `json:"color_transfer"`
	ColorPrimaries string            `json:"color_primaries"`
	SAR            string            `json:"sample_aspect_ratio"`
	PixelFormat    string            `json:"pix_fmt"`
	FieldOrder     string            `json:"field_order"`
	SideData       []json.RawMessage `json:"side_data_list"`
}
type probeInfo struct {
	Streams []streamInfo `json:"streams"`
	Format  struct {
		Name string `json:"format_name"`
	} `json:"format"`
}

func (t mediaTools) probe(ctx context.Context, path string, rawStored bool) (probeInfo, error) {
	var p probeInfo
	args := []string{"-v", "error", "-protocol_whitelist", "file,pipe", "-format_whitelist", "mov", "-enable_drefs", "0", "-use_absolute_path", "0"}
	if rawStored {
		args = append(args, "-ignore_editlist", "1")
	}
	args = append(args, "-count_packets", "-show_streams", "-show_format", "-of", "json", path)
	b, e := output(ctx, t.FFprobe, 128<<10, args...)
	if e != nil {
		return p, e
	}
	if e = json.Unmarshal(b, &p); e != nil {
		return p, mediaError("unreadable decoder metadata")
	}
	if !strings.Contains(p.Format.Name, "mov") || !strings.Contains(p.Format.Name, "mp4") {
		return p, mediaError("MP4 or MOV container required")
	}
	return p, nil
}
func videoFormat(v streamInfo) bool {
	return v.Index == 0 && v.Type == "video" && v.Codec == "h264" && v.Width >= 2 && v.Height >= 2 && v.Width%2 == 0 && v.Height%2 == 0 && v.Width <= 1920 && v.Height <= 1920 && v.Width*v.Height <= 1920*1080 && v.Rate == "30/1" && v.NominalRate == "30/1" && v.SAR == "1:1" && v.PixelFormat == "yuv420p" && v.ColorSpace == "bt709" && v.ColorTransfer == "bt709" && v.ColorPrimaries == "bt709" && (v.FieldOrder == "progressive" || v.FieldOrder == "unknown") && len(v.SideData) == 0
}
func zeroStart(v *int64) bool { return v != nil && *v == 0 }
func (t mediaTools) framePTS(ctx context.Context, path string, rawStored bool) ([]int64, error) {
	args := []string{"-v", "error", "-threads", "2", "-protocol_whitelist", "file,pipe", "-format_whitelist", "mov", "-enable_drefs", "0", "-use_absolute_path", "0"}
	if rawStored {
		args = append(args, "-ignore_editlist", "1")
	}
	args = append(args, "-select_streams", "v:0", "-show_frames", "-show_entries", "frame=best_effort_timestamp,interlaced_frame", "-of", "json", path)
	b, e := output(ctx, t.FFprobe, 8<<20, args...)
	if e != nil {
		return nil, e
	}
	var p struct {
		Frames []struct {
			PTS        *int64 `json:"best_effort_timestamp"`
			Interlaced *int   `json:"interlaced_frame"`
		} `json:"frames"`
	}
	if e = json.Unmarshal(b, &p); e != nil || len(p.Frames) < 1 || len(p.Frames) > maxInputFrames {
		return nil, mediaError("decoded frame metadata or duration exceeds direct profile")
	}
	out := make([]int64, len(p.Frames))
	for n, f := range p.Frames {
		if f.PTS == nil || f.Interlaced == nil || *f.Interlaced != 0 {
			return nil, mediaError("progressive timestamped frames required")
		}
		out[n] = *f.PTS
	}
	return out, nil
}
func audioSamples(a streamInfo) (int64, error) {
	if a.Index != 1 || a.Type != "audio" || (a.Codec != "aac" && a.Codec != "pcm_s16le") || a.SampleRate != "48000" || (a.Channels != 1 && a.Channels != 2) || !zeroStart(a.StartPTS) || a.DurationTS == nil || *a.DurationTS < 1 {
		return 0, mediaError("selected audio must be zero-start mono/stereo AAC or PCM at 48 kHz")
	}
	tb, e := timeline.ParseTime(a.TimeBase)
	if e != nil || tb.Numerator < 1 || tb.Numerator > 1000000 || tb.Denominator < 1 || *a.DurationTS > 1000000000 {
		return 0, mediaError("unsupported audio clock")
	}
	// Bounds keep this checked multiplication within int64 (≤4.8e18).
	if *a.DurationTS > math.MaxInt64/(tb.Numerator*48000) {
		return 0, mediaError("audio clock overflow")
	}
	n := *a.DurationTS * tb.Numerator * 48000
	if n < 1 || n%tb.Denominator != 0 {
		return 0, mediaError("audio duration must be sample-aligned")
	}
	count := n / tb.Denominator
	if count < 1 || count > timeline.SampleRate*timeline.MaxDurationSeconds {
		return 0, mediaError("audio duration exceeds profile")
	}
	return count, nil
}
func (t mediaTools) decodeAudioCount(ctx context.Context, path string, channels int, limit int64, rawStored bool) (int64, error) {
	args := []string{"-hide_banner", "-loglevel", "error", "-nostdin", "-threads", "2"}
	if rawStored {
		args = append(args, "-ignore_editlist", "1")
	}
	args = append(args, inputArgs(path)...)
	args = append(args, "-map", "0:a:0", "-f", "s16le", "-ac", strconv.Itoa(channels), "-ar", "48000", "pipe:1")
	n, e := countOutput(ctx, t.FFmpeg, limit*int64(channels)*2, args...)
	if e != nil || n%(int64(channels)*2) != 0 {
		return 0, mediaError("audio decode length failed")
	}
	return n / (int64(channels) * 2), nil
}
func (t mediaTools) sourceProbe(ctx context.Context, path, id string) (timeline.Source, error) {
	p, e := t.probe(ctx, path, false)
	if e != nil {
		return timeline.Source{}, e
	}
	if len(p.Streams) < 1 || len(p.Streams) > 2 || !videoFormat(p.Streams[0]) {
		return timeline.Source{}, mediaError("direct import supports one progressive 8-bit H.264 Rec.709 square-pixel 30 fps video (up to 1920×1920 and 1080p area), no rotation, optional selected 48 kHz audio")
	}
	v := p.Streams[0]
	if !zeroStart(v.StartPTS) || v.DurationTS == nil {
		return timeline.Source{}, mediaError("zero-start exact video presentation clock required")
	}
	base, e := timeline.ParseTime(v.TimeBase)
	if e != nil || base.Numerator < 1 || base.Numerator > 1000000 || base.Denominator%(base.Numerator*30) != 0 {
		return timeline.Source{}, mediaError("video clock not exactly 30 fps")
	}
	step := base.Denominator / (base.Numerator * 30)
	pts, e := t.framePTS(ctx, path, false)
	if e != nil {
		return timeline.Source{}, e
	}
	for i, x := range pts {
		if x != int64(i)*step {
			return timeline.Source{}, mediaError("variable frame rate, dropped presentation tick or nonzero start; select conversion first")
		}
	}
	if *v.DurationTS != int64(len(pts))*step || v.Packets != strconv.Itoa(len(pts)) {
		return timeline.Source{}, mediaError("video duration or packet count disagrees with decoded frames")
	}
	fps := timeline.Time{Numerator: 30, Denominator: 1}
	dur, e := timeline.Frames(int64(len(pts)), fps)
	if e != nil {
		return timeline.Source{}, e
	}
	s := timeline.Source{AssetID: id, Video: &timeline.Video{Stream: 0, Codec: "h264", Width: v.Width, Height: v.Height, Rotation: 0, Color: "bt709", BitDepth: 8, PixelAspect: timeline.Time{Numerator: 1, Denominator: 1}, TimeBase: base, FirstPTS: timeline.Time{Numerator: 0, Denominator: 1}, Duration: dur, Timing: "cfr", FrameRate: &fps}}
	if len(p.Streams) == 2 {
		a := p.Streams[1]
		n, e := audioSamples(a)
		if e != nil {
			return s, e
		}
		if n > int64(maxInputFrames*samplesPerFrame+48000) {
			return s, mediaError("selected audio length exceeds import cap")
		}
		allow := int64(0)
		if a.Codec == "aac" {
			allow = 1024
		}
		actual, e := t.decodeAudioCount(ctx, path, a.Channels, n+allow, false)
		if e != nil || actual < n-allow || actual > n+allow {
			return s, mediaError("selected audio decoder duration disagrees with presentation samples")
		}
		ad, e := timeline.NewTime(n, 48000)
		if e != nil {
			return s, e
		}
		s.Audio = &timeline.Audio{Stream: 1, Codec: a.Codec, Channels: a.Channels, SampleRate: 48000, StartOffset: timeline.Time{Numerator: 0, Denominator: 1}, Duration: ad}
	}
	d := emptyDocument()
	d.Sources = []timeline.Source{s}
	if e = d.Validate(); e != nil {
		return s, e
	}
	return s, nil
}
func (t mediaTools) prepare(ctx context.Context, stage, id, name string) (receipt, error) {
	original := filepath.Join(stage, "original.media")
	sha, info, e := hashFile(original, maxUpload)
	if e != nil {
		return receipt{}, e
	}
	s, e := t.sourceProbe(ctx, original, id)
	if e != nil {
		return receipt{}, e
	}
	preview := filepath.Join(stage, "preview.mp4")
	args := ffbase()
	args = append(args, inputArgs(original)...)
	args = append(args, "-map", "0:v:0")
	if s.Audio != nil {
		args = append(args, "-map", "0:a:0", "-c:a", "aac", "-b:a", "160k", "-ar", "48000")
	}
	args = append(args, "-c:v", "copy", "-map_metadata", "-1", "-map_chapters", "-1", "-movflags", "+faststart", "-fs", strconv.FormatInt(maxPreview, 10), preview)
	if e = run(ctx, t.FFmpeg, args...); e != nil {
		return receipt{}, e
	}
	p, e := t.sourceProbe(ctx, preview, id)
	if e != nil || p.Video == nil || p.Video.Width != s.Video.Width || p.Video.Height != s.Video.Height || p.Video.Duration != s.Video.Duration || (p.Audio == nil) != (s.Audio == nil) {
		return receipt{}, mediaError("browser preview did not preserve the selected presentation")
	}
	if p.Audio != nil {
		x, _ := p.Audio.Duration.Add(timeline.Time{Numerator: 0, Denominator: 1})
		q := s.Audio.Duration
		delta, e := timeline.Minus(x, q)
		if e != nil || delta.Cmp(timeline.Time{Numerator: 8, Denominator: 375}) > 0 || delta.Cmp(timeline.Time{Numerator: -8, Denominator: 375}) < 0 {
			return receipt{}, mediaError("browser audio preview duration mismatch")
		}
	}
	h, j, e := hashFile(preview, maxPreview)
	if e != nil {
		return receipt{}, e
	}
	f, e := os.Open(preview)
	if e != nil {
		return receipt{}, e
	}
	e = f.Sync()
	f.Close()
	if e != nil {
		return receipt{}, e
	}
	before, after, e := hashFile(original, maxUpload)
	if e != nil || before != sha || after.Size() != info.Size() {
		return receipt{}, mediaError("selected original changed during import")
	}
	r := receipt{ID: id, Label: label(name), Bytes: info.Size(), SHA256: sha, PreviewBytes: j.Size(), PreviewSHA256: h, Source: s}
	if !validReceipt(r) {
		return receipt{}, mediaError("asset receipt invalid")
	}
	return r, nil
}

type verifiedOutput struct {
	Dir, Path, SHA  string
	Size            int64
	Info            os.FileInfo
	Frames, Samples int64
}

func (v *verifiedOutput) close() {
	if v != nil && v.Dir != "" {
		_ = os.RemoveAll(v.Dir)
	}
}
func exactFrame(t timeline.Time) bool {
	return t.Valid() && t.Numerator >= 0 && (t.Numerator*30)%t.Denominator == 0
}
func (t mediaTools) admit(ctx context.Context, d timeline.Document, records map[string]*assetRecord) (timeline.Plan, error) {
	if d.FrameRate != (timeline.Time{Numerator: 30, Denominator: 1}) || d.Width != 1280 || d.Height != 720 {
		return timeline.Plan{}, mediaError("this renderer supports the 720p/30 fps project, selected original audio and optional PCM voiceover")
	}
	p, e := d.Plan()
	if e != nil {
		return p, e
	}
	if p.Frames > maxExportFrames || len(p.Segments) > maxExportClips {
		return p, mediaError("export limited to five minutes and 64 clips")
	}
	needed := map[string]bool{}
	for _, s := range p.Segments {
		if !exactFrame(s.SourceStart) || !exactFrame(s.SourceEnd) || s.SourceEndFrame-s.SourceFirstFrame != s.OutputEndFrame-s.OutputFirstFrame || s.Rotation != 0 {
			return p, mediaError("renderer requires selected 30 fps frame-aligned cuts and baked rotation")
		}
		needed[s.AssetID] = true
	}
	if p.Voiceover != nil {
		needed[p.Voiceover.AssetID] = true
	}
	expected := map[string]string{}
	probes := []timeline.AssetProbe{}
	for _, s := range d.Sources {
		if !needed[s.AssetID] {
			continue
		}
		a := records[s.AssetID]
		if !a.matches(s) {
			return p, mediaError("selected original missing or receipt mismatch")
		}
		h, i, e := hashFile(a.originalPath(), maxUpload)
		if e != nil || h != a.Receipt.SHA256 || i.Size() != a.Receipt.Bytes {
			return p, mediaError("selected original has changed; export refused")
		}
		probe := t.sourceProbe
		if s.Video == nil {
			probe = t.audioProbe
		}
		actual, e := probe(ctx, a.originalPath(), s.AssetID)
		if e != nil || !sameQualifiedSource(actual, s) {
			return p, mediaError("source decoder probe no longer matches the saved selection")
		}
		expected[s.AssetID] = h
		probes = append(probes, timeline.AssetProbe{AssetID: s.AssetID, Sha256: h, DecoderVerified: true, Video: s.Video, Audio: s.Audio})
	}
	return d.RequireExport(expected, probes, timeline.HostProfile{H264AACMP4: true, SDR720or1080: true, ExactFrameAndSample: true, PhysicallyCuts: true, Orientation: false, PCMOverlay: true, GainMute: true})
}

const normalize720 = "scale=1280:720:force_original_aspect_ratio=decrease:force_divisible_by=2,pad=1280:720:(ow-iw)/2:(oh-ih)/2:color=black,setsar=1,format=yuv420p"

func (t mediaTools) render(ctx context.Context, d timeline.Document, records map[string]*assetRecord) (*verifiedOutput, error) {
	p, e := t.admit(ctx, d, records)
	if e != nil {
		return nil, e
	}
	job, e := os.MkdirTemp("", "cut-render-")
	if e != nil {
		return nil, e
	}
	ok := false
	defer func() {
		if !ok {
			_ = os.RemoveAll(job)
		}
	}()
	dest := filepath.Join(job, "verified.mp4")
	args := ffbase()
	args = append(args, "-filter_complex_threads", "2")
	filters := []string{}
	labels := []string{}
	mixed := p.Voiceover != nil
	mixPath := ""
	if mixed {
		mixPath = filepath.Join(job, "reference-mix.pcm")
		if e = t.mixedPCM(ctx, p, records, mixPath); e != nil {
			return nil, e
		}
	}
	for i, s := range p.Segments {
		a := records[s.AssetID]
		args = append(args, inputArgs(a.originalPath())...)
		filters = append(filters, fmt.Sprintf("[%d:v:0]trim=start_frame=%d:end_frame=%d,setpts=PTS-STARTPTS,%s[v%d]", i, s.SourceFirstFrame, s.SourceEndFrame, normalize720, i))
		if mixed {
			labels = append(labels, fmt.Sprintf("[v%d]", i))
			continue
		}
		count := s.OutputEndSample - s.OutputFirstSample
		if au := s.OriginalAudio; au != nil {
			filters = append(filters, fmt.Sprintf("[%d:a:0]atrim=start_sample=%d:end_sample=%d,asetpts=PTS-STARTPTS,aformat=sample_fmts=fltp:sample_rates=48000:channel_layouts=stereo,volume=%.3fdB,adelay=%dS:all=1,apad=whole_len=%d,atrim=end_sample=%d[a%d]", i, au.SourceStartSample, au.SourceEndSample, float64(au.GainMilliDB)/1000, au.OutputStartSample-s.OutputFirstSample, count, count, i))
		} else {
			filters = append(filters, fmt.Sprintf("anullsrc=r=48000:cl=stereo,atrim=end_sample=%d,asetpts=PTS-STARTPTS[a%d]", count, i))
		}
		labels = append(labels, fmt.Sprintf("[v%d][a%d]", i, i))
	}
	audioMap := "[a]"
	if mixed {
		args = append(args, "-protocol_whitelist", "file,pipe", "-format_whitelist", "s16le", "-f", "s16le", "-ar", "48000", "-ac", "2", "-i", mixPath)
		filters = append(filters, fmt.Sprintf("%sconcat=n=%d:v=1:a=0[v]", strings.Join(labels, ""), len(labels)))
		audioMap = fmt.Sprintf("%d:a:0", len(labels))
	} else {
		filters = append(filters, fmt.Sprintf("%sconcat=n=%d:v=1:a=1[v][a]", strings.Join(labels, ""), len(labels)))
	}
	args = append(args, "-filter_complex", strings.Join(filters, ";"), "-map", "[v]", "-map", audioMap, "-c:v", "libx264", "-preset", "fast", "-threads", "2", "-crf", "16", "-pix_fmt", "yuv420p", "-colorspace", "bt709", "-color_primaries", "bt709", "-color_trc", "bt709", "-x264-params", "colorprim=bt709:transfer=bt709:colormatrix=bt709", "-r", "30", "-video_track_timescale", "30000", "-c:a", "aac", "-b:a", "160k", "-ar", "48000", "-map_metadata", "-1", "-map_chapters", "-1", "-movflags", "+faststart", "-fs", strconv.FormatInt(maxExportBytes, 10), dest)
	if e = run(ctx, t.FFmpeg, args...); e != nil {
		return nil, e
	}
	n, e := t.verifyRender(ctx, d, p, records, dest, mixPath)
	if e != nil {
		return nil, e
	}
	for _, s := range p.Segments {
		a := records[s.AssetID]
		h, i, e := hashFile(a.originalPath(), maxUpload)
		if e != nil || h != a.Receipt.SHA256 || i.Size() != a.Receipt.Bytes {
			return nil, mediaError("selected original changed during render")
		}
	}
	if p.Voiceover != nil {
		a := records[p.Voiceover.AssetID]
		h, i, e := hashFile(a.originalPath(), maxUpload)
		if e != nil || h != a.Receipt.SHA256 || i.Size() != a.Receipt.Bytes {
			return nil, mediaError("selected voiceover changed during render")
		}
	}
	if mixPath != "" {
		if e = os.Remove(mixPath); e != nil {
			return nil, e
		}
	}
	sha, info, e := hashFile(dest, maxExportBytes)
	if e != nil || info.Size() < 1 {
		return nil, mediaError("verified output missing")
	}
	if e = ctx.Err(); e != nil {
		return nil, e
	}
	ok = true
	return &verifiedOutput{job, dest, sha, info.Size(), info, p.Frames, n}, nil
}
func (t mediaTools) frameData(ctx context.Context, path, filter string, raw bool, width, height int, frames int64) ([]byte, error) {
	if frames < 1 || frames > maxExportFrames || width < 1 || height < 1 || width > 320 || height > 180 {
		return nil, mediaError("frame verification bound")
	}
	args := []string{"-hide_banner", "-loglevel", "error", "-nostdin", "-threads", "2", "-filter_threads", "2"}
	if raw {
		args = append(args, "-ignore_editlist", "1")
	}
	args = append(args, inputArgs(path)...)
	args = append(args, "-map", "0:v:0", "-vf", filter, "-pix_fmt", "rgb24", "-fps_mode", "passthrough", "-f", "rawvideo", "pipe:1")
	limit := int64(width*height*3) * frames
	b, e := output(ctx, t.FFmpeg, limit, args...)
	if e != nil || int64(len(b)) != limit {
		return nil, mediaError("decoded frame range length mismatch")
	}
	return b, nil
}
func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}
func (t mediaTools) verifyFidelity(ctx context.Context, p timeline.Plan, records map[string]*assetRecord, dest string, raw bool) error {
	b, e := t.frameData(ctx, dest, "scale=32:18:flags=area", raw, 32, 18, p.Frames)
	if e != nil {
		return e
	}
	for _, s := range p.Segments {
		a := records[s.AssetID]
		n := s.SourceEndFrame - s.SourceFirstFrame
		filter := fmt.Sprintf("trim=start_frame=%d:end_frame=%d,%s,scale=32:18:flags=area", s.SourceFirstFrame, s.SourceEndFrame, normalize720)
		expect, e := t.frameData(ctx, a.originalPath(), filter, false, 32, 18, n)
		if e != nil {
			return e
		}
		for j := int64(0); j < n; j++ {
			old := expect[j*frameSignatureBytes : (j+1)*frameSignatureBytes]
			off := (s.OutputFirstFrame + j) * frameSignatureBytes
			got := b[off : off+frameSignatureBytes]
			sum := 0
			for k := range old {
				sum += abs(int(old[k]) - int(got[k]))
			}
			if sum > 14*frameSignatureBytes {
				return mediaError("rendered frame fidelity differs from independently decoded selected source")
			}
		}
	}
	return nil
}
func (t mediaTools) pcm(ctx context.Context, path string, raw bool, sampleLimit int64, filter string) ([]byte, error) {
	if sampleLimit < 1 || sampleLimit > maxExportFrames*samplesPerFrame+2048 {
		return nil, mediaError("audio verification bound")
	}
	args := []string{"-hide_banner", "-loglevel", "error", "-nostdin", "-threads", "2"}
	if raw {
		args = append(args, "-ignore_editlist", "1")
	}
	args = append(args, inputArgs(path)...)
	args = append(args, "-map", "0:a:0")
	if filter != "" {
		args = append(args, "-af", filter)
	}
	args = append(args, "-f", "s16le", "-ac", "2", "-ar", "48000", "pipe:1")
	b, e := output(ctx, t.FFmpeg, sampleLimit*4, args...)
	if e != nil || len(b)%4 != 0 {
		return nil, mediaError("decoded audio sample length mismatch")
	}
	return b, nil
}
func sample(b []byte, frame int64, channel int) float64 {
	if frame < 0 || frame >= int64(len(b)/4) {
		return 0
	}
	return float64(int16(binary.LittleEndian.Uint16(b[frame*4+int64(channel*2):])))
}
func clipped(v float64) float64 {
	if v > 32767 {
		return 32767
	}
	if v < -32768 {
		return -32768
	}
	return v
}
func (t mediaTools) verifyAudio(ctx context.Context, p timeline.Plan, records map[string]*assetRecord, dest string) (int64, error) {
	got, e := t.pcm(ctx, dest, false, p.Samples+1024, "")
	if e != nil {
		return 0, e
	}
	n := int64(len(got) / 4)
	if n < p.Samples-1024 || n > p.Samples+1024 {
		return 0, mediaError("presented audio duration differs from exact sample plan")
	}
	stored, e := t.pcm(ctx, dest, true, p.Samples+2048, "")
	if e != nil {
		return 0, e
	}
	rawCount := int64(len(stored) / 4)
	if rawCount < p.Samples-1024 || rawCount > p.Samples+2048 {
		return 0, mediaError("stored audio length contains unexpected samples")
	}
	// Independent clip-wise energy and explicit silence check after decode.
	// This is a bounded lossy-encoding sanity check, not bit-identical PCM proof.
	for _, s := range p.Segments {
		lo, hi := s.OutputFirstSample+1024, s.OutputEndSample-1024
		if hi <= lo {
			continue
		}
		if hi > n {
			hi = n
		}
		if hi <= lo {
			continue
		}
		var expected []byte
		var first int64
		gain := float64(0)
		if a := s.OriginalAudio; a != nil {
			first = a.OutputStartSample
			gain = math.Pow(10, float64(a.GainMilliDB)/20000)
			count := a.SourceEndSample - a.SourceStartSample
			if count < 1 {
				return 0, mediaError("invalid selected audio slice")
			}
			filter := fmt.Sprintf("atrim=start_sample=%d:end_sample=%d", a.SourceStartSample, a.SourceEndSample)
			expected, e = t.pcm(ctx, records[s.AssetID].originalPath(), false, count+1024, filter)
			if e != nil {
				return 0, e
			}
		}
		for off := lo; off < hi; off += 4800 {
			end := min(hi, off+4800)
			var actualEnergy, sourceEnergy float64
			for i := off; i < end; i++ {
				for ch := 0; ch < 2; ch++ {
					x := sample(got, i, ch)
					y := clipped(sample(expected, i-first, ch) * gain)
					actualEnergy += x * x
					sourceEnergy += y * y
				}
			}
			a := math.Sqrt(actualEnergy / float64((end-off)*2))
			b := math.Sqrt(sourceEnergy / float64((end-off)*2))
			if s.OriginalAudio == nil {
				if a > 128 {
					return 0, mediaError("muted or absent audio contains unexpected energy")
				}
			} else if math.Abs(a-b) > math.Max(650, b*0.4+250) {
				return 0, mediaError("independent decoded audio energy differs from selected source/gain")
			}
		}
	}
	if e = t.verifyKnownPulses(p, records, got, stored); e != nil {
		return 0, e
	}
	return n, nil
}

var knownFixtureHashes = []string{
	"bc75fcd1617938e3090002c4035ae4a9268b29a2bb21bc61894e9c6de4c4d431",
	"f4be5fd2beda92ca863502ff286a8247beadad43034ef97dc5d7f6da609dd012",
	"4822ff2557cccd4d31a98ccf7110493f4a2f0917b810730022c7a9da0e158be2",
}
var fixtureColors = [][3]byte{{30, 60, 200}, {60, 180, 70}, {210, 150, 50}}
var fixtureBounds = [][2]int{{15, 105}, {0, 150}, {30, 150}}
var fixturePulses = [][]int{{1, 45, 110}, {60}, {5, 60, 120, 155}}

func fixtureIndex(a *assetRecord) int {
	if a == nil {
		return -1
	}
	for i, h := range knownFixtureHashes {
		if a.Receipt.SHA256 == h {
			return i
		}
	}
	return -1
}

type expectedPulse struct {
	position  int64
	amplitude float64
}

func (t mediaTools) verifyKnownPulses(p timeline.Plan, records map[string]*assetRecord, files ...[]byte) error {
	want := []expectedPulse{}
	for _, s := range p.Segments {
		i := fixtureIndex(records[s.AssetID])
		if i < 0 {
			return nil
		}
		if a := s.OriginalAudio; a != nil {
			if a.GainMilliDB < -12000 || a.GainMilliDB > 6000 {
				return nil
			} // very low/clipped signals use the general independent energy check instead
			for _, f := range fixturePulses[i] {
				src := int64(f*samplesPerFrame + 200)
				if src >= a.SourceStartSample && src < a.SourceEndSample {
					want = append(want, expectedPulse{a.OutputStartSample + src - a.SourceStartSample, 12000 * math.Pow(10, float64(a.GainMilliDB)/20000)})
				}
			}
		}
	}
	for _, pcm := range files {
		type group struct {
			end, at int64
			peak    float64
		}
		groups := []group{}
		for n := int64(0); n < int64(len(pcm)/4); n++ {
			x := math.Abs(sample(pcm, n, 0))
			if x < 1500 {
				continue
			}
			if len(groups) == 0 || n-groups[len(groups)-1].end > 1000 {
				groups = append(groups, group{n, n, x})
				if len(groups) > len(want) {
					return mediaError("unexpected stored fixture alignment click")
				}
			} else {
				g := &groups[len(groups)-1]
				g.end = n
				if x > g.peak {
					g.peak = x
					g.at = n
				}
			}
		}
		if len(groups) != len(want) {
			return mediaError("expected fixture alignment click missing")
		}
		for i, g := range groups {
			x := want[i]
			if abs(int(g.at-x.position)) > samplesPerFrame || g.peak < x.amplitude*0.55 || g.peak > x.amplitude*1.7 {
				return mediaError("fixture alignment or gain verification failed")
			}
		}
	}
	return nil
}
func expectedColor(i, n int) [3]byte {
	r := fixtureBounds[i]
	if n < r[0] {
		return [3]byte{255, 0, 230}
	}
	if n >= r[1] {
		return [3]byte{255, 10, 0}
	}
	return fixtureColors[i]
}
func (t mediaTools) verifyKnownFrames(ctx context.Context, p timeline.Plan, records map[string]*assetRecord, dest string, raw bool) error {
	for _, s := range p.Segments {
		if fixtureIndex(records[s.AssetID]) < 0 {
			return nil
		}
	}
	// Stream every original frame marker; no large full-frame verification
	// allocation, and never mistake decode-order padding for a kept frame.
	args := []string{"-hide_banner", "-loglevel", "error", "-nostdin", "-threads", "2", "-filter_threads", "2"}
	if raw {
		args = append(args, "-ignore_editlist", "1")
	}
	args = append(args, inputArgs(dest)...)
	args = append(args, "-map", "0:v:0", "-vf", "scale=320:180:flags=neighbor", "-pix_fmt", "rgb24", "-fps_mode", "passthrough", "-f", "rawvideo", "pipe:1")
	c := exec.CommandContext(ctx, t.FFmpeg, args...)
	pipe, e := c.StdoutPipe()
	if e != nil {
		return e
	}
	c.Stderr = io.Discard
	if e = c.Start(); e != nil {
		return e
	}
	defer func() {
		if c.ProcessState == nil {
			_ = c.Process.Kill()
			_ = c.Wait()
		}
	}()
	b := make([]byte, 320*180*3)
	for _, s := range p.Segments {
		i := fixtureIndex(records[s.AssetID])
		for n := s.SourceFirstFrame; n < s.SourceEndFrame; n++ {
			if _, e = io.ReadFull(pipe, b); e != nil {
				return mediaError("fixture frame missing")
			}
			pos := (90*320 + 160) * 3
			col := expectedColor(i, int(n))
			if abs(int(b[pos])-int(col[0])) > 18 || abs(int(b[pos+1])-int(col[1])) > 18 || abs(int(b[pos+2])-int(col[2])) > 18 {
				return mediaError("fixture slate wrong or hidden canary")
			}
			found := 0
			for bit := 0; bit < 8; bit++ {
				off := (16*320 + 16 + 20*bit) * 3
				x, y, z := b[off], b[off+1], b[off+2]
				if x >= 225 && y >= 225 && z >= 225 {
					found |= 1 << bit
				} else if x > 30 || y > 30 || z > 30 {
					return mediaError("fixture source marker unclear")
				}
			}
			if found != int(n) {
				return mediaError("fixture expected exact frame counter did not match")
			}
		}
	}
	var extra [1]byte
	n, e := pipe.Read(extra[:])
	if n != 0 || e != io.EOF {
		return mediaError("hidden fixture frame")
	}
	if e = c.Wait(); e != nil {
		return mediaError("fixture decoder failed")
	}
	return nil
}
func (t mediaTools) verifyRender(ctx context.Context, d timeline.Document, p timeline.Plan, records map[string]*assetRecord, dest, mix string) (int64, error) {
	q, e := t.probe(ctx, dest, false)
	if e != nil || len(q.Streams) != 2 || !videoFormat(q.Streams[0]) || q.Streams[0].Width != 1280 || q.Streams[0].Height != 720 || q.Streams[0].Packets != strconv.FormatInt(p.Frames, 10) || q.Streams[1].Codec != "aac" || q.Streams[1].Channels != 2 {
		return 0, mediaError("output codec, geometry, frame/track count invalid")
	}
	dur, e := timeline.Frames(p.Frames, d.FrameRate)
	if e != nil {
		return 0, e
	}
	s, e := t.sourceProbe(ctx, dest, "00000000-0000-4000-8000-000000000001")
	if e != nil || s.Video == nil || s.Video.Duration != dur || s.Audio == nil {
		return 0, mediaError("output exact presented clock failed")
	}
	for _, raw := range []bool{false, true} {
		if e = t.verifyFidelity(ctx, p, records, dest, raw); e != nil {
			return 0, e
		}
		if e = t.verifyKnownFrames(ctx, p, records, dest, raw); e != nil {
			return 0, e
		}
	}
	var n int64
	if mix != "" {
		n, e = t.verifyMixedAudio(ctx, p, dest, mix)
	} else {
		n, e = t.verifyAudio(ctx, p, records, dest)
	}
	if e != nil {
		return 0, e
	}
	if e = p.CheckOutput(timeline.OutputEvidence{VideoCodec: "h264", AudioCodec: "aac", Container: "mp4", VideoTracks: 1, AudioTracks: 1, Width: 1280, Height: 720, FrameRate: p.FrameRate, SampleRate: 48000, Frames: p.Frames, PresentedAudioSamples: n, CompleteDecode: true, NoHiddenSourceSamples: true, OrientationBaked: true}); e != nil {
		return 0, e
	}
	return n, nil
}
