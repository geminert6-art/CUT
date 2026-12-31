// Package ingest converts explicitly selected local SDR footage to CUT's
// portable editing profile using separately installed FFmpeg and FFprobe.
package ingest

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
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
	"time"
)

type Tools struct{ FFmpeg, FFprobe string }
type Options struct {
	Width, Height           int
	AssumeUnspecifiedRec709 bool
}
type Report struct {
	OriginalSHA256     string `json:"originalSha256"`
	NormalizedSHA256   string `json:"normalizedSha256"`
	Frames             int    `json:"frames"`
	AudioSamples       int    `json:"audioSamples"`
	Width              int    `json:"width"`
	Height             int    `json:"height"`
	SourceColorAssumed bool   `json:"sourceColorAssumed"`
}
type stream struct {
	Codec       string `json:"codec_name"`
	Type        string `json:"codec_type"`
	Width       int    `json:"width"`
	Height      int    `json:"height"`
	Pixel       string `json:"pix_fmt"`
	ColorSpace  string `json:"color_space"`
	Primaries   string `json:"color_primaries"`
	Transfer    string `json:"color_transfer"`
	Start       string `json:"start_time"`
	StartPTS    int64  `json:"start_pts"`
	DurationTS  int64  `json:"duration_ts"`
	Duration    string `json:"duration"`
	TimeBase    string `json:"time_base"`
	Frames      string `json:"nb_frames"`
	Rate        string `json:"avg_frame_rate"`
	NominalRate string `json:"r_frame_rate"`
	Aspect      string `json:"sample_aspect_ratio"`
	FieldOrder  string `json:"field_order"`
	SampleRate  string `json:"sample_rate"`
	Channels    int    `json:"channels"`
	Disposition struct {
		AttachedPic int `json:"attached_pic"`
	} `json:"disposition"`
	SideData []struct {
		Rotation int `json:"rotation"`
	} `json:"side_data_list"`
}
type inspection struct {
	Streams []stream `json:"streams"`
	Format  struct {
		Name     string `json:"format_name"`
		Duration string `json:"duration"`
	} `json:"format"`
}
type boundedBuffer struct {
	b     bytes.Buffer
	limit int
}

func (w *boundedBuffer) Write(p []byte) (int, error) {
	if len(p) > w.limit-w.b.Len() {
		return 0, errors.New("media inspection output limit")
	}
	return w.b.Write(p)
}
func invoke(ctx context.Context, executable string, limit int, args ...string) ([]byte, error) {
	if !filepath.IsAbs(executable) {
		return nil, errors.New("configured media tool must be an absolute executable path")
	}
	out := &boundedBuffer{limit: limit}
	stderr := &boundedBuffer{limit: 128 * 1024}
	c := exec.CommandContext(ctx, executable, args...)
	c.Stdout = out
	c.Stderr = stderr
	c.WaitDelay = 2 * time.Second
	if e := c.Run(); e != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, fmt.Errorf("media processing failed: %w", e)
	}
	return out.b.Bytes(), nil
}

const allowedDemuxers = "mov,mp4,m4a,3gp,3g2,mj2,matroska,webm,avi,wav,flac,mp3,ogg,aac,aiff"

// Input policy is restricted to ordinary admitted local containers. MOV's
// own optional external-data-reference features remain explicitly disabled.
func inputPolicy(format string) []string {
	args := []string{"-protocol_whitelist", "file,pipe", "-format_whitelist", allowedDemuxers}
	if strings.HasPrefix(format, "mov") || format == "mp4" {
		args = append(args, "-enable_drefs", "0", "-use_absolute_path", "0")
	}
	return args
}
func inspect(ctx context.Context, t Tools, p string) (inspection, error) {
	var z inspection
	b, e := invoke(ctx, t.FFprobe, 1<<20, "-v", "error", "-protocol_whitelist", "file,pipe", "-format_whitelist", allowedDemuxers, "-enable_drefs", "0", "-use_absolute_path", "0", "-show_streams", "-show_format", "-of", "json", p)
	if e != nil {
		return z, e
	}
	e = json.Unmarshal(b, &z)
	return z, e
}
func digest(p string) (string, error) {
	f, e := os.Open(p)
	if e != nil {
		return "", e
	}
	defer f.Close()
	h := sha256.New()
	if _, e = io.Copy(h, f); e != nil {
		return "", e
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
func choose(z inspection) (stream, *stream, error) {
	var v *stream
	var a *stream
	for _, s := range z.Streams {
		s := s
		switch {
		case s.Type == "video" && s.Disposition.AttachedPic == 0:
			if v != nil {
				return stream{}, nil, errors.New("choose a source with one video track")
			}
			v = &s
		case s.Type == "audio":
			if a != nil {
				return stream{}, nil, errors.New("choose a source with at most one audio track")
			}
			a = &s
		}
	}
	if v == nil {
		return stream{}, nil, errors.New("no video track")
	}
	return *v, a, nil
}
func knownContainer(s string) bool {
	for _, x := range strings.Split(s, ",") {
		switch x {
		case "mov", "mp4", "m4a", "3gp", "3g2", "mj2", "matroska", "webm", "avi":
			return true
		}
	}
	return false
}
func is709(x string) bool { return x == "bt709" }
func unspecified(x string) bool {
	return x == "" || x == "unknown" || x == "unspecified" || x == "reserved"
}
func acceptableColor(v stream, assume bool) (bool, error) {
	values := []string{v.ColorSpace, v.Primaries, v.Transfer}
	missing := false
	for _, x := range values {
		if is709(x) {
			continue
		}
		if unspecified(x) {
			missing = true
			continue
		}
		return false, errors.New("only Rec.709 SDR is supported; HDR and other specified color spaces need a color-managed workflow")
	}
	if missing && !assume {
		return false, errors.New("source color metadata is unspecified; confirm Rec.709 SDR before conversion")
	}
	return missing, nil
}
func verify(ctx context.Context, t Tools, p string, w, h int, needAudio bool) (int, int, error) {
	z, e := inspect(ctx, t, p)
	if e != nil {
		return 0, 0, e
	}
	v, a, e := choose(z)
	if e != nil {
		return 0, 0, e
	}
	n, e := strconv.Atoi(v.Frames)
	if e != nil || n < 1 || n > 216000 || v.Codec != "h264" || v.Width != w || v.Height != h || v.Pixel != "yuv420p" || !is709(v.ColorSpace) || !is709(v.Primaries) || !is709(v.Transfer) || v.Rate != "30/1" || v.NominalRate != "30/1" || v.TimeBase != "1/30000" || v.StartPTS != 0 || v.DurationTS != int64(n)*1000 || v.Aspect != "1:1" {
		return 0, 0, errors.New("normalized video does not match exact editing profile")
	}
	for _, s := range v.SideData {
		if s.Rotation != 0 {
			return 0, 0, errors.New("normalized output retained rotation")
		}
	}
	b, e := invoke(ctx, t.FFprobe, 12<<20, "-v", "error", "-protocol_whitelist", "file,pipe", "-format_whitelist", allowedDemuxers, "-enable_drefs", "0", "-use_absolute_path", "0", "-select_streams", "v:0", "-show_frames", "-show_entries", "frame=best_effort_timestamp,interlaced_frame", "-of", "csv=p=0", p)
	if e != nil {
		return 0, 0, e
	}
	count := 0
	for _, line := range strings.Split(string(b), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		bits := strings.Split(line, ",")
		if len(bits) < 2 {
			return 0, 0, errors.New("invalid decoded frame evidence")
		}
		pts, err := strconv.ParseInt(bits[0], 10, 64)
		if err != nil || pts != 1000*int64(count) || bits[1] != "0" {
			return 0, 0, errors.New("decoded video timestamp or scan format mismatch")
		}
		count++
	}
	if count != n {
		return 0, 0, errors.New("decoded frame count mismatch")
	}
	samples := 0
	if needAudio {
		samples = n * 1600
		if a == nil || a.Codec != "pcm_s16le" || a.Channels != 2 || a.SampleRate != "48000" || a.TimeBase != "1/48000" || a.StartPTS != 0 || a.DurationTS != int64(samples) {
			return 0, 0, errors.New("normalized audio sample grid mismatch")
		}
		decoded, e := invoke(ctx, t.FFprobe, 8<<20, "-v", "error", "-protocol_whitelist", "file,pipe", "-format_whitelist", allowedDemuxers, "-enable_drefs", "0", "-use_absolute_path", "0", "-select_streams", "a:0", "-show_frames", "-show_entries", "frame=nb_samples", "-of", "csv=p=0", p)
		if e != nil {
			return 0, 0, e
		}
		sum := 0
		for _, line := range strings.Split(string(decoded), "\n") {
			line = strings.TrimSpace(line)
			if line == "" {
				continue
			}
			n, e := strconv.Atoi(line)
			if e != nil || n <= 0 || n > samples-sum {
				return 0, 0, errors.New("invalid decoded audio sample evidence")
			}
			sum += n
		}
		if sum != samples {
			return 0, 0, errors.New("decoded audio sample count mismatch")
		}
	} else if a != nil {
		return 0, 0, errors.New("unexpected audio track")
	}
	return n, samples, nil
}

// Normalize leaves original bytes untouched. The caller must supply an explicit
// local file selection and a new .mov output path in its own staging directory.
// Converting frame rate and resolution is a deliberate, visible operation;
// the user's original media is retained. The caller handles project receipts.
func Normalize(ctx context.Context, t Tools, input, output string, o Options) (Report, error) {
	return NormalizeBounded(ctx, t, input, output, o, 7200, 2<<30)
}

// NormalizeBounded caps selected source duration and each temporary/final
// output size. Encoding that reaches the file-size guard is rejected, never
// treated as a successful shortened clip.
func NormalizeBounded(ctx context.Context, t Tools, input, output string, o Options, maxSeconds, maxOutputBytes int64) (Report, error) {
	var report Report
	if maxSeconds < 1 || maxSeconds > 7200 || maxOutputBytes < 65536 || maxOutputBytes > 2<<30 {
		return report, errors.New("invalid conversion duration or size policy")
	}

	if (o.Width != 1280 || o.Height != 720) && (o.Width != 1920 || o.Height != 1080) {
		return report, errors.New("select 720p or 1080p")
	}
	if !filepath.IsAbs(input) || !filepath.IsAbs(output) || !strings.EqualFold(filepath.Ext(output), ".mov") || input == output {
		return report, errors.New("choose an absolute local source and a new .mov destination")
	}
	st, e := os.Stat(input)
	if e != nil || !st.Mode().IsRegular() || st.Size() == 0 {
		return report, errors.New("source must be a nonempty local regular file")
	}
	if _, e = os.Lstat(output); !os.IsNotExist(e) {
		return report, errors.New("destination already exists or is unavailable")
	}
	ctx, cancel := context.WithTimeout(ctx, 45*time.Minute)
	defer cancel()
	original, e := digest(input)
	if e != nil {
		return report, e
	}
	z, e := inspect(ctx, t, input)
	if e != nil {
		return report, e
	}
	if !knownContainer(z.Format.Name) {
		return report, errors.New("unsupported container; choose MP4, MOV, WebM, MKV or AVI")
	}
	v, a, e := choose(z)
	if e != nil {
		return report, e
	}
	sec, e := strconv.ParseFloat(z.Format.Duration, 64)
	if e != nil || math.IsNaN(sec) || math.IsInf(sec, 0) || sec <= 0 || sec > float64(maxSeconds) || v.Width <= 0 || v.Height <= 0 || v.Width > 8192 || v.Height > 8192 {
		return report, errors.New("unsupported or unknown media dimensions/duration")
	}
	// Establish selected video duration independently of output file size so
	// hitting a size cap cannot masquerade as a successfully shortened clip.
	videoSeconds, ve := strconv.ParseFloat(v.Duration, 64)
	if ve != nil || math.IsNaN(videoSeconds) || math.IsInf(videoSeconds, 0) || videoSeconds <= 0 {
		if a != nil {
			return report, errors.New("selected video duration is unknown; prepare separately with explicit alignment")
		}
		videoSeconds = sec
	}
	if videoSeconds <= 0 || videoSeconds > float64(maxSeconds) {
		return report, errors.New("selected video duration exceeds configured limit")
	}
	// No audio start offset interpretation without a verified common origin.
	if a != nil {
		if a.Channels < 1 || a.Channels > 2 {
			return report, errors.New("only mono/stereo source audio is supported")
		}
		vs, ve := strconv.ParseFloat(v.Start, 64)
		as, ae := strconv.ParseFloat(a.Start, 64)
		if ve != nil || ae != nil || math.IsNaN(vs) || math.IsNaN(as) || math.Abs(vs) > 0.001 || math.Abs(as) > 0.001 {
			return report, errors.New("audio/video track origins must both be zero; use an explicit alignment workflow")
		}
	}
	if v.Aspect != "1:1" && v.Aspect != "N/A" && v.Aspect != "" {
		return report, errors.New("non-square pixel footage requires explicit aspect-ratio conversion")
	}
	if v.FieldOrder != "" && v.FieldOrder != "unknown" && v.FieldOrder != "progressive" {
		return report, errors.New("interlaced footage needs separate deinterlacing")
	}
	assumed, e := acceptableColor(v, o.AssumeUnspecifiedRec709)
	if e != nil {
		return report, e
	}
	// Rotation is applied by FFmpeg's normal decoded-frame autorotate; verify no
	// residual rotation afterwards. Fit rather than stretch into chosen canvas.
	stage, e := os.MkdirTemp(filepath.Dir(output), "cut-convert-")
	if e != nil {
		return report, e
	}
	defer os.RemoveAll(stage)
	vo := filepath.Join(stage, "video.mov")
	final := filepath.Join(stage, "normalized.mov")
	scale := fmt.Sprintf("fps=30:start_time=0:round=near,scale=w=%d:h=%d:force_original_aspect_ratio=decrease:force_divisible_by=2:out_color_matrix=bt709,pad=%d:%d:(ow-iw)/2:(oh-ih)/2:color=black,setsar=1,format=yuv420p", o.Width, o.Height, o.Width, o.Height)
	common := []string{"-hide_banner", "-v", "error", "-nostdin", "-n"}
	args := append(append(append([]string{}, common...), inputPolicy(z.Format.Name)...), "-i", input, "-map", "0:V:0", "-an", "-vf", scale, "-c:v", "libx264", "-preset", "fast", "-crf", "18", "-pix_fmt", "yuv420p", "-color_primaries", "bt709", "-color_trc", "bt709", "-colorspace", "bt709", "-x264-params", "colorprim=bt709:transfer=bt709:colormatrix=bt709", "-video_track_timescale", "30000", "-map_metadata", "-1", "-map_chapters", "-1", "-movflags", "+faststart+write_colr", "-fs", strconv.FormatInt(maxOutputBytes, 10), vo)
	if _, e = invoke(ctx, t.FFmpeg, 1<<20, args...); e != nil {
		return report, e
	}
	if e = boundedVideoSize(vo, maxOutputBytes); e != nil {
		return report, e
	}
	n, _, e := verify(ctx, t, vo, o.Width, o.Height, false)
	if e != nil {
		return report, e
	}
	if int64(n) > maxSeconds*30 {
		return report, errors.New("prepared video exceeds configured frame duration limit")
	}
	if math.Abs(float64(n)-videoSeconds*30) > 1.5 {
		return report, errors.New("prepared video duration differs from selected original; no shortened copy published")
	}
	candidate := vo
	if a != nil {
		args = append(append(append(append(append([]string{}, common...), inputPolicy("mov")...), "-i", vo), inputPolicy(z.Format.Name)...), "-i", input, "-map", "0:v:0", "-map", "1:a:0", "-c:v", "copy", "-af", fmt.Sprintf("aresample=48000:async=1:first_pts=0,apad,atrim=end_sample=%d", n*1600), "-ac", "2", "-ar", "48000", "-c:a", "pcm_s16le", "-map_metadata", "-1", "-map_chapters", "-1", "-movflags", "+faststart+write_colr", "-video_track_timescale", "30000", "-fs", strconv.FormatInt(maxOutputBytes, 10), final)
		if _, e = invoke(ctx, t.FFmpeg, 1<<20, args...); e != nil {
			return report, e
		}
		if e = boundedVideoSize(final, maxOutputBytes); e != nil {
			return report, e
		}
		candidate = final
	}
	expectedFrames := n
	n, samples, e := verify(ctx, t, candidate, o.Width, o.Height, a != nil)
	if e != nil {
		return report, e
	}
	if n != expectedFrames || int64(n) > maxSeconds*30 {
		return report, errors.New("prepared video duration changed or exceeds limit")
	}
	latest, e := digest(input)
	if e != nil || latest != original {
		return report, errors.New("source changed during conversion; no output published")
	}
	hash, e := digest(candidate)
	if e != nil {
		return report, e
	}
	if e = ctx.Err(); e != nil {
		return report, e
	}
	if e = os.Link(candidate, output); e != nil {
		return report, fmt.Errorf("could not publish new normalized copy: %w", e)
	}
	return Report{OriginalSHA256: original, NormalizedSHA256: hash, Frames: n, AudioSamples: samples, Width: o.Width, Height: o.Height, SourceColorAssumed: assumed}, nil
}

func boundedVideoSize(p string, limit int64) error {
	info, e := os.Stat(p)
	if e != nil || info.Size() <= 0 || info.Size() > limit-4096 {
		return errors.New("prepared video reached configured size guard; no copy published")
	}
	return nil
}
