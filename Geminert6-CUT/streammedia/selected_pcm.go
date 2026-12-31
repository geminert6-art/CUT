package streammedia

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"github.com/geminert6-art/cut/timeline2"
	"io"
	"os"
	"path/filepath"
)

type PCMSpool struct {
	Path     string
	Evidence PCMEvidence
	identity os.FileInfo
}
type pcmSection struct {
	*io.SectionReader
	f *os.File
}

func (s pcmSection) Close() error { return s.f.Close() }
func (p PCMSpool) Slice(c context.Context, a timeline2.AudioInterval) (io.ReadCloser, error) {
	if c == nil {
		return nil, audioFail("missing context")
	}
	if e := c.Err(); e != nil {
		return nil, e
	}
	if a.SourceStartSample < 0 || a.SourceEndSample <= a.SourceStartSample || a.SourceEndSample > p.Evidence.Samples {
		return nil, audioFail("selected PCM interval outside verified spool")
	}
	i, e := os.Lstat(p.Path)
	if e != nil || !sameFile(i, p.identity) {
		return nil, audioFail("PCM spool changed")
	}
	f, e := os.Open(p.Path)
	if e != nil {
		return nil, e
	}
	st, e := f.Stat()
	if e != nil || !sameFile(st, p.identity) {
		f.Close()
		return nil, audioFail("PCM spool changed")
	}
	return pcmSection{io.NewSectionReader(f, a.SourceStartSample*4, (a.SourceEndSample-a.SourceStartSample)*4), f}, nil
}
func probeSelectedPCM(ctx context.Context, t DirectTools, path string, a timeline2.Audio, raw bool) error {
	args := []string{"-v", "error", "-show_entries", "stream=index,codec_type,codec_name,sample_rate,channels,time_base,start_pts,duration_ts", "-of", "json"}
	input, wav, e := pcmInput(path, raw)
	if e != nil {
		return e
	}
	args = append(args, input...)
	out := limitedCapture{limit: 64 << 10}
	if e := directRun(ctx, t.FFprobe, &out, args); e != nil {
		return e
	}
	var v struct {
		Streams []struct {
			Index    *int   `json:"index"`
			Type     string `json:"codec_type"`
			Codec    string `json:"codec_name"`
			Rate     string `json:"sample_rate"`
			Channels int    `json:"channels"`
			Clock    string `json:"time_base"`
			Start    *int64 `json:"start_pts"`
			Duration *int64 `json:"duration_ts"`
		} `json:"streams"`
	}
	if e := json.Unmarshal(out.Bytes(), &v); e != nil || len(v.Streams) != 1 {
		return audioFail("selected PCM inventory mismatch")
	}
	s := v.Streams[0]
	if s.Index == nil || *s.Index != 0 || s.Type != "audio" || s.Codec != "pcm_s16le" || s.Rate != "48000" || s.Channels != 2 || s.Clock != "1/48000" || (!wav && s.Start == nil) || (s.Start != nil && *s.Start != 0) || s.Duration == nil || *s.Duration != a.DurationSamples {
		return audioFail("selected PCM stream/sample clock differs")
	}
	return nil
}
func decodeSelectedPCM(ctx context.Context, t DirectTools, path string, raw bool, w io.Writer) error {
	input, _, e := pcmInput(path, raw)
	if e != nil {
		return e
	}
	args := append(directBase(), input...)
	args = append(args, "-map", "0:a:0", "-vn", "-sn", "-dn", "-c:a", "pcm_s16le", "-f", "s16le", "pipe:1")
	return directRun(ctx, t.FFmpeg, w, args)
}
func SpoolSelectedPCM(ctx context.Context, t DirectTools, asset DirectAsset, a timeline2.Audio, privateStage string, maxAsset, maxSpool int64) (PCMSpool, error) {
	var z PCMSpool
	if ctx == nil || !filepath.IsAbs(privateStage) || !filepath.IsAbs(t.FFmpeg) || !filepath.IsAbs(t.FFprobe) || a.Stream != 0 || a.Codec != "pcm_s16le" || a.Channels != 2 || a.SampleRate != 48000 || a.StartOffset != (timeline2.Time{Numerator: 0, Denominator: 1}) || a.DurationSamples < 1 || a.DurationSamples > timeline2.MaxSamples || a.DurationSamples*4 > maxSpool {
		return z, audioFail("selected PCM profile unqualified")
	}
	h, prior, e := digestOrdinary(ctx, asset.Path, maxAsset)
	if e != nil || h != asset.SHA256 || prior.Size() != asset.Bytes {
		return z, audioFail("selected original receipt differs")
	}
	for _, raw := range []bool{false, true} {
		if e = probeSelectedPCM(ctx, t, asset.Path, a, raw); e != nil {
			return z, e
		}
		if e = verifyPCMFrames(ctx, t, asset.Path, a.DurationSamples, raw); e != nil {
			return z, e
		}
	}
	f, e := os.OpenFile(privateStage, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if e != nil {
		return z, e
	}
	defer f.Close()
	ref := sha256.New()
	normal := &cappedWriter{w: io.MultiWriter(f, ref), left: a.DurationSamples * 4}
	if e = decodeSelectedPCM(ctx, t, asset.Path, false, normal); e != nil || normal.n != a.DurationSamples*4 {
		return z, audioFail("selected decoded PCM count differs")
	}
	if e = f.Sync(); e != nil {
		return z, e
	}
	if e = f.Close(); e != nil {
		return z, e
	}
	rawHash := sha256.New()
	raw := &cappedWriter{w: rawHash, left: a.DurationSamples * 4}
	if e = decodeSelectedPCM(ctx, t, asset.Path, true, raw); e != nil || raw.n != normal.n || hex.EncodeToString(rawHash.Sum(nil)) != hex.EncodeToString(ref.Sum(nil)) {
		return z, audioFail("raw/edited selected PCM differ")
	}
	h, after, e := digestOrdinary(ctx, asset.Path, maxAsset)
	if e != nil || h != asset.SHA256 || !sameFile(prior, after) {
		return z, audioFail("selected original changed during decode")
	}
	h, i, e := digestOrdinary(ctx, privateStage, maxSpool)
	if e != nil || h != hex.EncodeToString(ref.Sum(nil)) || i.Size() != normal.n {
		return z, audioFail("decoded PCM spool identity differs")
	}
	return PCMSpool{privateStage, PCMEvidence{a.DurationSamples, normal.n, h}, i}, nil
}
