package streammedia

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"io"
	"sort"

	"github.com/geminert6-art/cut/spatialaudio"
	"github.com/geminert6-art/cut/timeline2"
)

const mixBlockSamples = 4096
const MaxMixActive = 16
const MaxMixContributions int64 = 4 * timeline2.MaxSamples

// Contributions counts decoded sample pairs actually mixed, counting each
// active layer once. Clips muted in the saved plan do not consume samples.
type MixAdmission struct {
	Contributions int64
	PeakActive    int
	Intervals     int
}
type MixEvidence struct {
	PCMEvidence
	Contributions        int64
	PeakActive           int
	PeakLeft, PeakRight  int
	SpatialContributions int64 `json:"spatialContributions,omitempty"`
}

// Clipping is never a successful receipt. The writer is a private staging
// sink and any previously written blocks must be discarded by its owner.
type PCMClippingError struct {
	Sample  int64
	Channel string
	Value   int64
}

func (e *PCMClippingError) Error() string {
	return fmt.Sprintf("audio mix clips at output sample %d (%s, %d); lower gain before rendering", e.Sample, e.Channel, e.Value)
}

type mixEvent struct {
	at    int64
	delta int
}

func mixIntervals(p timeline2.Plan) ([]timeline2.AudioInterval, MixAdmission, error) {
	var a MixAdmission
	if p.SampleRate != 48000 || p.Samples < 1 || p.Samples > timeline2.MaxSamples+1002 || len(p.Audio) > timeline2.MaxClips {
		return nil, a, audioFail("bounded exact 48k stereo mix plan required")
	}
	in := make([]timeline2.AudioInterval, 0, len(p.Audio))
	events := make([]mixEvent, 0, 2*len(p.Audio))
	for _, v := range p.Audio {
		n := v.SourceEndSample - v.SourceStartSample
		if v.SourceStartSample < 0 || v.SourceEndSample <= v.SourceStartSample || v.SourceEndSample > timeline2.MaxSamples ||
			v.OutputStartSample < 0 || v.OutputEndSample <= v.OutputStartSample || v.OutputEndSample > p.Samples || v.OutputEndSample-v.OutputStartSample != n ||
			v.Stream < 0 || v.Stream > 255 || v.GainMilliDB < -60000 || v.GainMilliDB > 12000 || v.PanPermille < -1000 || v.PanPermille > 1000 ||
			v.FadeInSamples < 0 || v.FadeOutSamples < 0 || v.FadeInSamples > n || v.FadeOutSamples > n-v.FadeInSamples {
			return nil, a, audioFail("invalid PCM sample interval or effect")
		}
		if v.Spatial != nil {
			if e := spatialaudio.Validate(n, v.Spatial.Keys); e != nil {
				return nil, a, audioFail("invalid spatial audio path")
			}
		}
		if v.Muted {
			continue
		}
		if v.Stream != 0 {
			return nil, a, audioFail("mixed PCM requires a single separate stereo stream")
		}
		if n > MaxMixContributions-a.Contributions {
			return nil, a, audioFail("PCM mix contribution-work ceiling exceeded")
		}
		a.Contributions += n
		in = append(in, v)
		events = append(events, mixEvent{v.OutputStartSample, 1}, mixEvent{v.OutputEndSample, -1})
	}
	sort.Slice(events, func(i, j int) bool {
		if events[i].at != events[j].at {
			return events[i].at < events[j].at
		}
		return events[i].delta < events[j].delta
	})
	active := 0
	for _, v := range events {
		active += v.delta
		if active < 0 || active > MaxMixActive {
			return nil, a, audioFail("simultaneous audio layer limit exceeded")
		}
		a.PeakActive = max(a.PeakActive, active)
	}
	a.Intervals = len(in)
	sort.SliceStable(in, func(i, j int) bool { return in[i].OutputStartSample < in[j].OutputStartSample })
	return in, a, nil
}
func AdmitMixPCM(p timeline2.Plan) (MixAdmission, error) {
	_, a, e := mixIntervals(p)
	return a, e
}

type mixInput struct {
	interval    timeline2.AudioInterval
	reader      io.ReadCloser
	left, right int64
	spatial     *spatialaudio.Renderer
}

func finishMixInput(m *mixInput) error {
	if m.spatial != nil {
		if e := m.spatial.Finish(); e != nil {
			return e
		}
	}
	var extra [1]byte
	n, e := m.reader.Read(extra[:])
	ce := m.reader.Close()
	m.reader = nil
	if n != 0 || e != io.EOF {
		return audioFail("selected PCM slice has extra or unreadable data")
	}
	return ce
}
func exactPCMRead(ctx context.Context, r io.Reader, b []byte) error {
	for len(b) > 0 {
		if e := ctx.Err(); e != nil {
			return e
		}
		n, e := r.Read(b)
		if n < 0 || n > len(b) {
			return audioFail("selected PCM reader count differs")
		}
		b = b[n:]
		if e != nil {
			if e == io.EOF && len(b) == 0 {
				return nil
			}
			return audioFail("short or unreadable selected PCM slice")
		}
		if n == 0 {
			return io.ErrNoProgress
		}
	}
	return nil
}

// MixPCM renders deterministic little-endian signed 16-bit stereo pairs into
// a private staging writer. One block, one reusable read buffer, two Q24
// accumulators, and at most 16 live readers are retained regardless of duration.
// All non-muted supplied intervals are read exactly once, including overlap.
func MixPCM(ctx context.Context, p timeline2.Plan, open PCMSlice, dst io.Writer) (MixEvidence, error) {
	var z MixEvidence
	if ctx == nil || dst == nil {
		return z, audioFail("explicit PCM mix staging required")
	}
	if e := ctx.Err(); e != nil {
		return z, e
	}
	in, a, e := mixIntervals(p)
	if e != nil {
		return z, e
	}
	if len(in) > 0 && open == nil {
		return z, audioFail("selected PCM slices unavailable")
	}
	live := make([]mixInput, 0, MaxMixActive)
	defer func() {
		for _, m := range live {
			if m.reader != nil {
				_ = m.reader.Close()
			}
		}
	}()
	h := sha256.New()
	buf := make([]byte, mixBlockSamples*4)
	out := make([]byte, mixBlockSamples*4)
	accum := make([]int64, mixBlockSamples*2)
	var cursor int64
	next := 0
	for cursor < p.Samples {
		if e := ctx.Err(); e != nil {
			return z, e
		}
		// Exact half-open end/start transitions. Close old readers before
		// opening new ones at the same sample; no more than admitted active.
		for i := 0; i < len(live); {
			if live[i].interval.OutputEndSample == cursor {
				if e := finishMixInput(&live[i]); e != nil {
					return z, e
				}
				live[i] = live[len(live)-1]
				live = live[:len(live)-1]
			} else {
				i++
			}
		}
		for next < len(in) && in[next].OutputStartSample == cursor {
			v := in[next]
			next++
			r, e := open(ctx, v)
			if e != nil {
				if r != nil {
					_ = r.Close()
				}
				return z, e
			}
			if r == nil {
				return z, audioFail("selected PCM slice unavailable")
			}
			l, rcoef := channelCoefficients(v.GainMilliDB, v.PanPermille)
			var spatial *spatialaudio.Renderer
			if v.Spatial != nil {
				spatial, e = spatialaudio.New(v.OutputEndSample-v.OutputStartSample, v.Spatial.Keys)
				if e != nil {
					_ = r.Close()
					return z, e
				}
			}
			live = append(live, mixInput{interval: v, reader: r, left: l, right: rcoef, spatial: spatial})
		}
		stop := min(cursor+mixBlockSamples, p.Samples)
		if next < len(in) {
			stop = min(stop, in[next].OutputStartSample)
		}
		for _, m := range live {
			stop = min(stop, m.interval.OutputEndSample)
		}
		if stop <= cursor || len(live) > MaxMixActive {
			return z, audioFail("invalid PCM mix event order")
		}
		pairs := int(stop - cursor)
		n := pairs * 4
		clear(accum[:2*pairs])
		for _, m := range live {
			if e := exactPCMRead(ctx, m.reader, buf[:n]); e != nil {
				return z, e
			}
			if m.spatial != nil {
				if e := m.spatial.ProcessStereoLE(buf[:n]); e != nil {
					return z, e
				}
				z.SpatialContributions += int64(pairs)
			}
			v := m.interval
			at := cursor - v.OutputStartSample
			length := v.OutputEndSample - v.OutputStartSample
			for i := 0; i < pairs; i++ {
				q := at + int64(i)
				left := int64(int16(binary.LittleEndian.Uint16(buf[i*4:])))
				right := int64(int16(binary.LittleEndian.Uint16(buf[i*4+2:])))
				accum[i*2] += left * faded(m.left, q, length, v.FadeInSamples, v.FadeOutSamples)
				accum[i*2+1] += right * faded(m.right, q, length, v.FadeInSamples, v.FadeOutSamples)
			}
		}
		for i, v := range accum[:2*pairs] {
			rounded := roundRatio(v, pcmQ)
			if rounded < -32768 || rounded > 32767 {
				channel := "left"
				if i%2 != 0 {
					channel = "right"
				}
				return MixEvidence{}, &PCMClippingError{cursor + int64(i/2), channel, rounded}
			}
			mag := int(rounded)
			if mag < 0 {
				mag = -mag
			}
			if i%2 == 0 {
				z.PeakLeft = max(z.PeakLeft, mag)
			} else {
				z.PeakRight = max(z.PeakRight, mag)
			}
			binary.LittleEndian.PutUint16(out[i*2:], uint16(int16(rounded)))
		}
		w, e := dst.Write(out[:n])
		if e != nil {
			return MixEvidence{}, e
		}
		if w != n {
			return MixEvidence{}, io.ErrShortWrite
		}
		_, _ = h.Write(out[:n])
		cursor = stop
	}
	for i := range live {
		if live[i].interval.OutputEndSample != p.Samples {
			return MixEvidence{}, audioFail("incomplete PCM mix")
		}
		if e := finishMixInput(&live[i]); e != nil {
			return MixEvidence{}, e
		}
	}
	if e := ctx.Err(); e != nil {
		return MixEvidence{}, e
	}
	z.PCMEvidence = PCMEvidence{p.Samples, p.Samples * pcmPairBytes, hex.EncodeToString(h.Sum(nil))}
	z.Contributions, z.PeakActive = a.Contributions, a.PeakActive
	return z, nil
}
