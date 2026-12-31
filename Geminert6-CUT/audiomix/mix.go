// Package audiomix implements exact reference stereo PCM placement and mix
// for CUT's portable timeline plan. It does not decode unselected sources.
package audiomix

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"

	"github.com/geminert6-art/cut/timeline"
)

const maxSamples = 5 * 60 * 48000 // current desktop engineering profile: five minutes.
// ReadSlice supplies independently decoded interleaved stereo little-endian
// signed PCM16 for exactly the selected source sample interval, at 48kHz.
type ReadSlice func(context.Context, timeline.AudioSlice) ([]byte, error)
type Stats struct {
	Samples               int64
	ClippedChannelSamples int64
}

func validSlice(a *timeline.AudioSlice, minimum, maximum int64) bool {
	return a == nil || (a.AssetID != "" && a.Stream >= 0 && a.SourceStartSample >= 0 && a.SourceEndSample > a.SourceStartSample && a.OutputStartSample >= minimum && a.OutputEndSample <= maximum && a.OutputEndSample > a.OutputStartSample && a.SourceEndSample-a.SourceStartSample == a.OutputEndSample-a.OutputStartSample && a.GainMilliDB >= -60000 && a.GainMilliDB <= 12000)
}
func validate(p timeline.Plan) error {
	if p.SampleRate != 48000 || p.Samples < 1 || p.Samples > maxSamples || len(p.Segments) == 0 || len(p.Segments) > 64 || !validSlice(p.Voiceover, 0, p.Samples) {
		return errors.New("audio plan outside qualified profile")
	}
	var at int64
	for _, s := range p.Segments {
		if s.OutputFirstSample != at || s.OutputEndSample <= at || s.OutputEndSample > p.Samples || !validSlice(s.OriginalAudio, at, s.OutputEndSample) {
			return errors.New("inconsistent consecutive audio intervals")
		}
		at = s.OutputEndSample
	}
	if at != p.Samples {
		return errors.New("audio intervals do not cover output")
	}
	return nil
}
func decoded(ctx context.Context, read ReadSlice, a *timeline.AudioSlice) ([]byte, error) {
	if a == nil {
		return nil, nil
	}
	b, e := read(ctx, *a)
	if e != nil {
		return nil, e
	}
	if int64(len(b)) != 4*(a.SourceEndSample-a.SourceStartSample) {
		return nil, errors.New("decoded sample slice length does not match plan")
	}
	return b, nil
}
func gain(a *timeline.AudioSlice) float64 {
	if a == nil {
		return 0
	}
	return math.Pow(10, float64(a.GainMilliDB)/20000)
}
func at(a *timeline.AudioSlice, b []byte, index int64, ch int) float64 {
	if a == nil || index < a.OutputStartSample || index >= a.OutputEndSample {
		return 0
	}
	off := (index-a.OutputStartSample)*4 + int64(2*ch)
	return float64(int16(binary.LittleEndian.Uint16(b[off : off+2])))
}
func quantize(x float64) (int16, bool) {
	x = math.Round(x)
	if x > 32767 {
		return 32767, true
	}
	if x < -32768 {
		return -32768, true
	}
	return int16(x), false
}

// Render emits exact output PCM. Original audio and optional voiceover are
// independently positioned/gained, summed without normalization, then clipped
// once at the final PCM16 boundary. Silence outside selected intervals is zero.
// The output is bounded and chunked; no network, codec or unselected media access.
func Render(ctx context.Context, p timeline.Plan, read ReadSlice, out io.Writer) (Stats, error) {
	var st Stats
	if read == nil || out == nil {
		return st, errors.New("audio reader and writer required")
	}
	if e := validate(p); e != nil {
		return st, e
	}
	if e := ctx.Err(); e != nil {
		return st, e
	}
	voice, e := decoded(ctx, read, p.Voiceover)
	if e != nil {
		return st, fmt.Errorf("voiceover source: %w", e)
	}
	vg := gain(p.Voiceover)
	const chunk = 4096
	buf := make([]byte, chunk*4)
	for _, s := range p.Segments {
		if e = ctx.Err(); e != nil {
			return st, e
		}
		original, e := decoded(ctx, read, s.OriginalAudio)
		if e != nil {
			return st, fmt.Errorf("selected original: %w", e)
		}
		og := gain(s.OriginalAudio)
		for start := s.OutputFirstSample; start < s.OutputEndSample; start += chunk {
			if e = ctx.Err(); e != nil {
				return st, e
			}
			end := min(start+chunk, s.OutputEndSample)
			size := int((end - start) * 4)
			for i := start; i < end; i++ {
				for ch := 0; ch < 2; ch++ {
					x := at(s.OriginalAudio, original, i, ch)*og + at(p.Voiceover, voice, i, ch)*vg
					val, clipped := quantize(x)
					if clipped {
						st.ClippedChannelSamples++
					}
					off := int((i-start)*4) + 2*ch
					binary.LittleEndian.PutUint16(buf[off:off+2], uint16(val))
				}
			}
			n, e := out.Write(buf[:size])
			if e != nil {
				return st, e
			}
			if n != size {
				return st, io.ErrShortWrite
			}
			st.Samples += end - start
		}
	}
	if st.Samples != p.Samples {
		return st, errors.New("incorrect output audio duration")
	}
	return st, nil
}
