package streammedia

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"github.com/geminert6-art/cut/timeline2"
	"path/filepath"
)

func DiscoverDirectPCM(ctx context.Context, t DirectTools, asset DirectAsset, maxAsset, maxSamples int64) (timeline2.Audio, PCMEvidence, error) {
	var a timeline2.Audio
	var z PCMEvidence
	if ctx == nil || !filepath.IsAbs(t.FFmpeg) || !filepath.IsAbs(t.FFprobe) || maxSamples < 1 || maxSamples > timeline2.MaxSamples {
		return a, z, audioFail("qualified PCM bounds required")
	}
	hash, prior, e := digestOrdinary(ctx, asset.Path, maxAsset)
	if e != nil || hash != asset.SHA256 || prior.Size() != asset.Bytes {
		return a, z, audioFail("original receipt differs")
	}
	args := []string{"-v", "error", "-show_entries", "stream=index,codec_type,codec_name,sample_rate,channels,time_base,start_pts,duration_ts", "-of", "json"}
	input, wav, e := pcmInput(asset.Path, false)
	if e != nil {
		return a, z, e
	}
	args = append(args, input...)
	out := limitedCapture{limit: 64 << 10}
	if e = directRun(ctx, t.FFprobe, &out, args); e != nil {
		return a, z, e
	}
	var d struct {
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
	if e = json.Unmarshal(out.Bytes(), &d); e != nil || len(d.Streams) != 1 {
		return a, z, audioFail("one PCM-only stream required")
	}
	s := d.Streams[0]
	if s.Index == nil || *s.Index != 0 || s.Type != "audio" || s.Codec != "pcm_s16le" || s.Rate != "48000" || s.Channels != 2 || s.Clock != "1/48000" || (!wav && s.Start == nil) || (s.Start != nil && *s.Start != 0) || s.Duration == nil || *s.Duration < 1 || *s.Duration > maxSamples {
		return a, z, audioFail("PCM source profile differs")
	}
	a = timeline2.Audio{Stream: 0, Codec: "pcm_s16le", Channels: 2, SampleRate: 48000, StartOffset: timeline2.Time{Numerator: 0, Denominator: 1}, DurationSamples: *s.Duration}
	var proof string
	for _, raw := range []bool{false, true} {
		if e = probeSelectedPCM(ctx, t, asset.Path, a, raw); e != nil {
			return timeline2.Audio{}, z, e
		}
		if e = verifyPCMFrames(ctx, t, asset.Path, a.DurationSamples, raw); e != nil {
			return timeline2.Audio{}, z, e
		}
		h := sha256.New()
		w := &cappedWriter{w: h, left: a.DurationSamples * 4}
		if e = decodeSelectedPCM(ctx, t, asset.Path, raw, w); e != nil || w.n != a.DurationSamples*4 {
			return timeline2.Audio{}, z, audioFail("decoded PCM count differs")
		}
		v := hex.EncodeToString(h.Sum(nil))
		if proof != "" && proof != v {
			return timeline2.Audio{}, z, audioFail("raw and presented PCM differ")
		}
		proof = v
	}
	again, after, e := digestOrdinary(ctx, asset.Path, maxAsset)
	if e != nil || again != hash || !sameFile(prior, after) {
		return timeline2.Audio{}, z, audioFail("source changed during discovery")
	}
	return a, PCMEvidence{Samples: a.DurationSamples, Bytes: a.DurationSamples * 4, SHA256: proof}, nil
}
