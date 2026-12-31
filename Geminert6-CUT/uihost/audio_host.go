package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"github.com/geminert6-art/cut/audiomix"
	"io"
	"math"
	"os"
	"path/filepath"
	"strconv"

	"github.com/geminert6-art/cut/ingest"
	"github.com/geminert6-art/cut/timeline"
)

const maxAudioSamples = int64(maxInputFrames * samplesPerFrame)

func audioInput(path string) []string {
	return []string{"-protocol_whitelist", "file,pipe", "-format_whitelist", "wav", "-i", path}
}

// Explicit user-selected audio creates a separate canonical editing copy;
// the original remains privately retained and byte-identical. A strict disk and
// duration budget is enforced during encoding, then full PCM decode verifies it.
func prepareSelectedAudio(ctx context.Context, t mediaTools, input, dest string) (ingest.AudioReport, error) {
	r, e := ingest.NormalizeAudioBounded(ctx, ingest.Tools{FFmpeg: t.FFmpeg, FFprobe: t.FFprobe}, input, dest, 600, maxUpload)
	if e != nil || r.Samples < 1 || r.Samples > maxAudioSamples {
		return r, mediaError("audio preparation exceeded supported PCM duration")
	}
	return r, nil
}

func (t mediaTools) audioProbe(ctx context.Context, path, id string) (timeline.Source, error) {
	var p probeInfo
	b, e := output(ctx, t.FFprobe, 128<<10, "-v", "error", "-protocol_whitelist", "file,pipe", "-format_whitelist", "wav", "-show_streams", "-show_format", "-of", "json", path)
	if e != nil || json.Unmarshal(b, &p) != nil || p.Format.Name != "wav" || len(p.Streams) != 1 {
		return timeline.Source{}, mediaError("one standalone PCM WAV audio track required")
	}
	a := p.Streams[0]
	if a.Index != 0 || a.Type != "audio" || a.Codec != "pcm_s16le" || a.SampleRate != "48000" || (a.Channels != 1 && a.Channels != 2) || a.TimeBase != "1/48000" || (a.StartPTS != nil && *a.StartPTS != 0) || a.DurationTS == nil || *a.DurationTS < 1 || *a.DurationTS > maxAudioSamples {
		return timeline.Source{}, mediaError("one zero-origin 48 kHz mono/stereo PCM16 track within ten minutes required")
	}
	args := []string{"-hide_banner", "-loglevel", "error", "-nostdin", "-threads", "2"}
	args = append(args, audioInput(path)...)
	args = append(args, "-map", "0:a:0", "-f", "s16le", "-c:a", "pcm_s16le", "-ar", "48000", "-ac", strconv.Itoa(a.Channels), "pipe:1")
	n, e := countOutput(ctx, t.FFmpeg, *a.DurationTS*int64(a.Channels)*2, args...)
	if e != nil || n != *a.DurationTS*int64(a.Channels)*2 {
		return timeline.Source{}, mediaError("actual WAV decoded sample count mismatch")
	}
	duration, e := timeline.NewTime(*a.DurationTS, 48000)
	if e != nil {
		return timeline.Source{}, e
	}
	src := timeline.Source{AssetID: id, Audio: &timeline.Audio{Stream: 0, Codec: "pcm_s16le", Channels: a.Channels, SampleRate: 48000, StartOffset: timeline.Time{Numerator: 0, Denominator: 1}, Duration: duration}}
	d := emptyDocument()
	d.Sources = []timeline.Source{src}
	return src, d.Validate()
}
func (t mediaTools) prepareAudio(ctx context.Context, stage, id, name string) (receipt, error) {
	original := filepath.Join(stage, "original.media")
	h, i, e := hashFile(original, maxUpload)
	if e != nil {
		return receipt{}, e
	}
	s, e := t.audioProbe(ctx, original, id)
	if e != nil {
		return receipt{}, e
	}
	preview := filepath.Join(stage, "preview.wav")
	if e = os.Link(original, preview); e != nil {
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
	now, j, e := hashFile(preview, maxPreview)
	if e != nil || now != h || j.Size() != i.Size() || !os.SameFile(i, j) || !j.ModTime().Equal(i.ModTime()) {
		return receipt{}, mediaError("prepared WAV changed during verification")
	}
	if e = ctx.Err(); e != nil {
		return receipt{}, e
	}
	r := receipt{ID: id, Label: label(name), Bytes: i.Size(), SHA256: h, PreviewBytes: j.Size(), PreviewSHA256: now, Source: s}
	if !validReceipt(r) {
		return receipt{}, mediaError("audio receipt invalid")
	}
	return r, nil
}

func parseVoiceover(o map[string]json.RawMessage, p *project, action string) (string, editFn, error) {
	if action == "clear-voiceover" {
		if !fields(o, "revisionId", "action") {
			return "", nil, mediaError("invalid clear voiceover fields")
		}
		return action, func(d *timeline.Document) error { return d.SetVoiceover(nil) }, nil
	}
	if !fields(o, "revisionId", "action", "assetId", "start", "end", "at", "muted", "gainMilliDb") {
		return "", nil, mediaError("invalid voiceover fields")
	}
	id, e := str(o["assetId"])
	if e != nil || !assetID.MatchString(id) {
		return "", nil, mediaError("invalid selected audio asset")
	}
	start, e := moment(o["start"])
	if e != nil {
		return "", nil, e
	}
	end, e := moment(o["end"])
	if e != nil {
		return "", nil, e
	}
	at, e := moment(o["at"])
	if e != nil {
		return "", nil, e
	}
	muted, e := boolean(o["muted"])
	if e != nil {
		return "", nil, e
	}
	gain, e := num(o["gainMilliDb"])
	if e != nil || gain < -60000 || gain > 12000 {
		return "", nil, mediaError("invalid voiceover gain")
	}
	return action, func(d *timeline.Document) error {
		for _, s := range d.Sources {
			if s.AssetID == id && s.Video == nil && s.Audio != nil && s.Audio.Codec == "pcm_s16le" && p.Records[id].matches(s) {
				return d.SetVoiceover(&timeline.Voiceover{AssetID: id, Start: start, End: end, At: at, Muted: muted, GainMilliDB: int(gain)})
			}
		}
		return mediaError("selected standalone audio receipt unavailable")
	}, nil
}

// Independently decode exactly selected source range in stereo PCM16. A
// short admitted AAC terminal tail may be zero-filled; PCM must be exact.
func (t mediaTools) audioSlice(ctx context.Context, records map[string]*assetRecord, a timeline.AudioSlice) ([]byte, error) {
	r := records[a.AssetID]
	n := a.SourceEndSample - a.SourceStartSample
	if r == nil || !r.Available || r.Receipt.Source.Audio == nil || n < 1 || n > maxExportFrames*samplesPerFrame || a.Stream != r.Receipt.Source.Audio.Stream {
		return nil, mediaError("selected audio range or track unavailable")
	}
	filter := fmt.Sprintf("atrim=start_sample=%d:end_sample=%d", a.SourceStartSample, a.SourceEndSample)
	var b []byte
	var e error
	if r.Receipt.Source.Video != nil {
		b, e = t.pcm(ctx, r.originalPath(), false, n+1024, filter)
	} else {
		args := []string{"-hide_banner", "-loglevel", "error", "-nostdin", "-threads", "2"}
		args = append(args, audioInput(r.originalPath())...)
		args = append(args, "-map", "0:a:0", "-af", filter, "-f", "s16le", "-ac", "2", "-ar", "48000", "pipe:1")
		b, e = output(ctx, t.FFmpeg, n*4, args...)
	}
	if e != nil || int64(len(b))%4 != 0 || int64(len(b)) > n*4 {
		return nil, mediaError("actual selected audio slice length invalid")
	}
	if missing := n*4 - int64(len(b)); missing > 0 {
		if r.Receipt.Source.Audio.Codec != "aac" || missing > 4096 {
			return nil, mediaError("selected PCM does not contain exact samples")
		}
		b = append(b, bytes.Repeat([]byte{0}, int(missing))...)
	}
	return b, nil
}

// Avoid replaying a decoder command merely to hash a file; this independent
// verification reads the actual mixed PCM and compares decoded AAC windows.
func readPCMFile(path string, n int64) ([]byte, error) {
	f, i, e := openOrdinary(path, n*4)
	if e != nil {
		return nil, e
	}
	defer f.Close()
	if i.Size() != n*4 {
		return nil, mediaError("mixed PCM length incorrect")
	}
	b, e := io.ReadAll(io.LimitReader(f, n*4+1))
	if e != nil || int64(len(b)) != n*4 {
		return nil, mediaError("mixed PCM incomplete")
	}
	return b, nil
}

// Mixed audio is rendered before encoding, written into an exclusive private
// PCM file and fsynced. The frozen timeline sample plan is authoritative.
func (t mediaTools) mixedPCM(ctx context.Context, p timeline.Plan, records map[string]*assetRecord, path string) error {
	f, e := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if e != nil {
		return e
	}
	defer f.Close()
	stats, e := audiomix.Render(ctx, p, func(c context.Context, a timeline.AudioSlice) ([]byte, error) { return t.audioSlice(c, records, a) }, f)
	if e != nil || stats.Samples != p.Samples {
		return mediaError("exact PCM voiceover mix failed")
	}
	if e = f.Sync(); e != nil {
		return e
	}
	return f.Close()
}
func energyWindow(b []byte, start, end, offset int64) float64 {
	var total float64
	for i := start; i < end; i++ {
		for ch := 0; ch < 2; ch++ {
			v := sample(b, i+offset, ch)
			total += v * v
		}
	}
	return math.Sqrt(total / float64((end-start)*2))
}
func verifyMixWindows(want, got []byte, n, offset int64) error {
	// Check every 100ms window and silence with surrounding guard against
	// normal AAC window ringing. No claims of lossless PCM after AAC.
	const window = 4800
	if n < 1 || offset < 0 || int64(len(got)/4) < n+offset-1024 {
		return mediaError("decoded mixed audio duration mismatch")
	}
	for at := int64(0); at < n; at += window {
		end := min(n, at+window)
		if end <= at {
			break
		}
		a, b := energyWindow(got, at, end, offset), energyWindow(want, at, end, 0)
		nearby := energyWindow(want, max(int64(0), at-1024), min(n, end+1024), 0)
		if nearby < 1 {
			if a > 128 {
				return mediaError("mixed output contains unexpected silence-region energy")
			}
			continue
		}
		if math.Abs(a-b) > math.Max(650, b*0.4+250) {
			return mediaError("decoded mix gain or placement does not match reference PCM")
		}
	}
	return nil
}
func (t mediaTools) verifyMixedAudio(ctx context.Context, p timeline.Plan, dest, mix string) (int64, error) {
	want, e := readPCMFile(mix, p.Samples)
	if e != nil {
		return 0, e
	}
	got, e := t.pcm(ctx, dest, false, p.Samples+1024, "")
	if e != nil {
		return 0, e
	}
	n := int64(len(got) / 4)
	if n < p.Samples-1024 || n > p.Samples+1024 {
		return 0, mediaError("mixed audio presentation duration differs")
	}
	if e = verifyMixWindows(want, got, p.Samples, 0); e != nil {
		return 0, e
	}
	raw, e := t.pcm(ctx, dest, true, p.Samples+2048, "")
	if e != nil {
		return 0, e
	}
	count := int64(len(raw) / 4)
	if count < p.Samples || count > p.Samples+2048 {
		return 0, mediaError("mixed audio stored duration differs")
	}
	// One AAC coded priming frame is legitimate; verify the entire actual
	// stored sequence after that fixed 1024-sample offset, never arbitrary shifts.
	if count < n+1024-1 {
		return 0, mediaError("mixed audio codec priming evidence invalid")
	}
	if e = verifyMixWindows(want, raw, p.Samples, 1024); e != nil {
		return 0, e
	}
	if energyWindow(raw, 0, 1024, 0) > 650 {
		return 0, mediaError("unexpected hidden audio before mixed presentation")
	}
	return n, nil
}
