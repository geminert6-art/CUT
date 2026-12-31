package streammedia

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"github.com/geminert6-art/cut/timeline2"
	"io"
	"sort"
)

const pcmPairBytes int64 = 4

type PCMSlice func(context.Context, timeline2.AudioInterval) (io.ReadCloser, error)
type PCMEvidence struct {
	Samples, Bytes int64
	SHA256         string
}

func audioFail(s string) error { return errors.New("stream audio: " + s) }
func SplicePCM(ctx context.Context, p timeline2.Plan, open PCMSlice, dst io.Writer) (PCMEvidence, error) {
	if ctx == nil || dst == nil || p.SampleRate != 48000 || p.Samples < 1 || p.Samples > timeline2.MaxSamples+1002 || len(p.Audio) > timeline2.MaxClips {
		return PCMEvidence{}, audioFail("invalid sample plan")
	}
	if err := ctx.Err(); err != nil {
		return PCMEvidence{}, err
	}
	intervals := make([]timeline2.AudioInterval, 0, len(p.Audio))
	for _, a := range p.Audio {
		if a.SourceStartSample < 0 || a.SourceEndSample <= a.SourceStartSample || a.SourceEndSample > timeline2.MaxSamples || a.OutputStartSample < 0 || a.OutputEndSample <= a.OutputStartSample || a.OutputEndSample > p.Samples || a.SourceEndSample-a.SourceStartSample != a.OutputEndSample-a.OutputStartSample {
			return PCMEvidence{}, audioFail("invalid source/output interval")
		}
		if a.Muted {
			continue
		}
		if a.GainMilliDB != 0 || a.PanPermille != 0 || a.FadeInSamples != 0 || a.FadeOutSamples != 0 || a.Spatial != nil || open == nil {
			return PCMEvidence{}, audioFail("initial exact splice is unit gain only")
		}
		intervals = append(intervals, a)
	}
	sort.Slice(intervals, func(i, j int) bool { return intervals[i].OutputStartSample < intervals[j].OutputStartSample })
	end := int64(0)
	for _, a := range intervals {
		if a.OutputStartSample < end {
			return PCMEvidence{}, audioFail("overlapping audio not yet qualified")
		}
		end = a.OutputEndSample
	}
	h := sha256.New()
	out := io.MultiWriter(dst, h)
	zeros := make([]byte, 64<<10)
	buf := make([]byte, 64<<10)
	cursor := int64(0)
	write := func(b []byte) error {
		if e := ctx.Err(); e != nil {
			return e
		}
		n, e := out.Write(b)
		if e == nil && n != len(b) {
			return io.ErrShortWrite
		}
		return e
	}
	silence := func(pairs int64) error {
		for left := pairs * pcmPairBytes; left > 0; {
			n := min(left, int64(len(zeros)))
			if e := write(zeros[:n]); e != nil {
				return e
			}
			left -= n
		}
		return nil
	}
	for _, a := range intervals {
		if e := silence(a.OutputStartSample - cursor); e != nil {
			return PCMEvidence{}, e
		}
		if e := ctx.Err(); e != nil {
			return PCMEvidence{}, e
		}
		r, e := open(ctx, a)
		if e != nil {
			return PCMEvidence{}, e
		}
		if r == nil {
			return PCMEvidence{}, audioFail("selected PCM slice unavailable")
		}
		e = func() error {
			defer r.Close()
			left := (a.SourceEndSample - a.SourceStartSample) * pcmPairBytes
			for left > 0 {
				if err := ctx.Err(); err != nil {
					return err
				}
				n, err := r.Read(buf[:min(left, int64(len(buf)))])
				if n < 0 || int64(n) > left {
					return audioFail("slice reader length")
				}
				if n > 0 {
					if e := write(buf[:n]); e != nil {
						return e
					}
					left -= int64(n)
				}
				if err == io.EOF {
					if left == 0 {
						return nil
					}
					return audioFail("short selected PCM slice")
				}
				if err != nil {
					return err
				}
				if n == 0 {
					return io.ErrNoProgress
				}
			}
			var extra [1]byte
			n, err := r.Read(extra[:])
			if n != 0 || err != io.EOF {
				return audioFail("selected PCM slice has extra data")
			}
			return nil
		}()
		if e != nil {
			return PCMEvidence{}, e
		}
		cursor = a.OutputEndSample
	}
	if e := silence(p.Samples - cursor); e != nil {
		return PCMEvidence{}, e
	}
	if e := ctx.Err(); e != nil {
		return PCMEvidence{}, e
	}
	return PCMEvidence{p.Samples, p.Samples * pcmPairBytes, hex.EncodeToString(h.Sum(nil))}, nil
}
