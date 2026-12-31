package ingest

import (
	"context"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// AudioReport describes a new PCM editing copy of an explicitly selected
// local audio asset. Original bytes remain independent of this file.
type AudioReport struct {
	OriginalSHA256   string `json:"originalSha256"`
	NormalizedSHA256 string `json:"normalizedSha256"`
	SampleRate       int    `json:"sampleRate"`
	Channels         int    `json:"channels"`
	Samples          int64  `json:"samples"`
}

func audioSource(z inspection) (stream, error) {
	var a *stream
	for _, s := range z.Streams {
		s := s
		if s.Type == "video" && s.Disposition.AttachedPic == 0 {
			return stream{}, errors.New("choose an audio-only source")
		}
		if s.Type == "audio" {
			if a != nil {
				return stream{}, errors.New("choose a source with one audio track")
			}
			a = &s
		}
	}
	if a == nil || a.Channels < 1 || a.Channels > 2 {
		return stream{}, errors.New("one mono or stereo audio track is required")
	}
	return *a, nil
}
func validAudioContainer(s string) bool {
	if knownContainer(s) {
		return true
	}
	switch s {
	case "wav", "flac", "mp3", "ogg", "aac", "aiff":
		return true
	}
	return false
}

// NormalizeAudio resamples selected local audio to a new 48 kHz mono/stereo
// PCM WAV. Only the app's private staging destination should be supplied.
// It does not extract audio from video or silently downmix surround tracks.
func NormalizeAudio(ctx context.Context, t Tools, input, output string) (AudioReport, error) {
	return NormalizeAudioBounded(ctx, t, input, output, 7200, 2<<30)
}

// NormalizeAudioBounded uses an explicit caller-selected duration and disk
// budget. Reaching the encoder size guard is a rejection, never a published
// silently truncated edit asset.
func NormalizeAudioBounded(ctx context.Context, t Tools, input, output string, maxSeconds, maxOutputBytes int64) (AudioReport, error) {
	var r AudioReport
	if maxSeconds < 1 || maxSeconds > 7200 || maxOutputBytes < 65536 || maxOutputBytes > 2<<30 {
		return r, errors.New("invalid audio duration or output size policy")
	}
	if !filepath.IsAbs(input) || !filepath.IsAbs(output) || input == output || !strings.EqualFold(filepath.Ext(output), ".wav") {
		return r, errors.New("select a local source and a new .wav destination")
	}
	st, e := os.Stat(input)
	if e != nil || !st.Mode().IsRegular() || st.Size() == 0 {
		return r, errors.New("choose a nonempty local audio file")
	}
	if _, e = os.Lstat(output); !os.IsNotExist(e) {
		return r, errors.New("audio destination exists or is unavailable")
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Minute)
	defer cancel()
	if e = ctx.Err(); e != nil {
		return r, e
	}
	original, e := digest(input)
	if e != nil {
		return r, e
	}
	z, e := inspect(ctx, t, input)
	if e != nil {
		return r, e
	}
	if !validAudioContainer(z.Format.Name) {
		return r, errors.New("unsupported audio container")
	}
	a, e := audioSource(z)
	if e != nil {
		return r, e
	}
	sec, e := strconv.ParseFloat(z.Format.Duration, 64)
	if e != nil || math.IsNaN(sec) || math.IsInf(sec, 0) || sec <= 0 || sec > float64(maxSeconds) {
		return r, errors.New("unknown or unsupported audio duration")
	}
	rate, e := strconv.Atoi(a.SampleRate)
	if e != nil || rate < 8000 || rate > 192000 {
		return r, errors.New("source sample rate outside supported range")
	}
	projectedPCM := int64(math.Ceil(sec*48000)) * int64(a.Channels) * 2
	if projectedPCM > maxOutputBytes-65536 {
		return r, errors.New("prepared audio would exceed the configured output size")
	}
	stage, e := os.MkdirTemp(filepath.Dir(output), "cut-audio-")
	if e != nil {
		return r, e
	}
	defer os.RemoveAll(stage)
	p := filepath.Join(stage, "prepared.wav")
	args := append(append([]string{"-hide_banner", "-v", "error", "-nostdin", "-n"}, inputPolicy(z.Format.Name)...), "-i", input, "-map", "0:a:0", "-vn", "-sn", "-dn", "-af", "asetpts=PTS-STARTPTS,aresample=48000:async=0", "-ar", "48000", "-ac", strconv.Itoa(a.Channels), "-c:a", "pcm_s16le", "-map_metadata", "-1", "-map_chapters", "-1", "-fs", strconv.FormatInt(maxOutputBytes, 10), p)
	_, e = invoke(ctx, t.FFmpeg, 1<<20, args...)
	if e != nil {
		return r, e
	}
	info, e := os.Stat(p)
	if e != nil || info.Size() <= 0 || info.Size() > maxOutputBytes-4096 {
		return r, errors.New("prepared output reached configured size guard; no copy published")
	}
	result, e := inspect(ctx, t, p)
	if e != nil {
		return r, e
	}
	audio, e := audioSource(result)
	if e != nil {
		return r, e
	}
	if result.Format.Name != "wav" || audio.Codec != "pcm_s16le" || audio.SampleRate != "48000" || audio.Channels != a.Channels || audio.TimeBase != "1/48000" || audio.StartPTS != 0 || audio.DurationTS <= 0 || audio.DurationTS > maxSeconds*48000 {
		return r, errors.New("prepared audio does not match portable PCM profile")
	}
	decoded, e := invoke(ctx, t.FFprobe, 8<<20, "-v", "error", "-protocol_whitelist", "file,pipe", "-format_whitelist", allowedDemuxers, "-enable_drefs", "0", "-use_absolute_path", "0", "-select_streams", "a:0", "-show_frames", "-show_entries", "frame=nb_samples", "-of", "csv=p=0", p)
	if e != nil {
		return r, e
	}
	samples := int64(0)
	for _, line := range strings.Split(string(decoded), "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		n, e := strconv.ParseInt(strings.TrimSpace(line), 10, 64)
		if e != nil || n <= 0 || n > audio.DurationTS-samples {
			return r, errors.New("decoded audio sample evidence invalid")
		}
		samples += n
	}
	if samples != audio.DurationTS {
		return r, errors.New("decoded audio duration mismatch")
	}
	// Container-reported compressed audio may include a small encoder delay.
	// A larger discrepancy is rejected rather than reporting a truncated copy.
	if math.Abs(float64(samples)-sec*48000) > 4800 {
		return r, errors.New("prepared audio duration differs from selected original; no shortened copy published")
	}
	latest, e := digest(input)
	if e != nil || latest != original {
		return r, errors.New("source changed during preparation")
	}
	prepared, e := digest(p)
	if e != nil {
		return r, e
	}
	if e = ctx.Err(); e != nil {
		return r, e
	}
	if e = os.Link(p, output); e != nil {
		return r, fmt.Errorf("could not publish new PCM copy: %w", e)
	}
	return AudioReport{OriginalSHA256: original, NormalizedSHA256: prepared, SampleRate: 48000, Channels: a.Channels, Samples: samples}, nil
}
