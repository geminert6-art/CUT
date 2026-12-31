// Package spatialaudio renders sample-clocked point emitters to a two-channel
// headphone mix. Its model is original analytical cue synthesis, not measured
// HRTF convolution, a licensed codec, or an object-audio delivery format.
package spatialaudio

import (
	"encoding/binary"
	"errors"
)

const (
	// ModelID identifies the exact cue model and integer rendering convention.
	ModelID               = "cut-headphone-analytic-v1"
	SampleRate            = 48000
	MaxSamples      int64 = SampleRate * 4 * 60 * 60
	MaxKeys               = 256
	MaxDelaySamples       = 32
	q               int64 = 1 << 16
)

// Position uses millidegrees and millimetres. Azimuth +90 degrees is right,
// 0 is in front, +/-180 is behind. Elevation +90 is above the listener.
type Position struct {
	AzimuthMilliDeg   int `json:"azimuthMilliDeg"`
	ElevationMilliDeg int `json:"elevationMilliDeg"`
	DistanceMM        int `json:"distanceMm"`
}

func Front() Position { return Position{DistanceMM: 1000} }

func (v Position) Validate() error {
	if v.AzimuthMilliDeg < -180000 || v.AzimuthMilliDeg > 180000 ||
		v.ElevationMilliDeg < -90000 || v.ElevationMilliDeg > 90000 ||
		v.DistanceMM < 1000 || v.DistanceMM > 100000 {
		return errors.New("spatialaudio: position outside azimuth ±180°, elevation ±90°, or 1..100 m")
	}
	return nil
}

type Keyframe struct {
	Sample   int64    `json:"sample"`
	Position Position `json:"position"`
}

// Validate checks a bounded automation path before allocating any renderer.
// Keys use sample positions in the selected clip, not original-media time.
func Validate(samples int64, keys []Keyframe) error {
	if samples < 1 || samples > MaxSamples || len(keys) < 1 || len(keys) > MaxKeys {
		return errors.New("spatialaudio: invalid clip length or key count")
	}
	if keys[0].Sample != 0 {
		return errors.New("spatialaudio: first key must be at sample zero")
	}
	prev := int64(-1)
	for _, k := range keys {
		if k.Sample <= prev || k.Sample >= samples {
			return errors.New("spatialaudio: keys must increase within the clip")
		}
		if e := k.Position.Validate(); e != nil {
			return e
		}
		prev = k.Sample
	}
	return nil
}

// Signed round-to-nearest, ties away from zero. All arguments are bounded.
func near(n, d int64) int64 {
	if n < 0 {
		return -((-n + d/2) / d)
	}
	return (n + d/2) / d
}
func blend(a, b, n, d int64) int64 { return a + near((b-a)*n, d) }
func mul(a, b int64) int64         { return near(a*b, q) }

// Fixed point 1-degree sin table; avoid an architecture-dependent runtime
// trigonometric library. Interpolation is linear in milli-degrees.
func sinMD(deg int) int64 {
	v := deg % 360000
	if v < 0 {
		v += 360000
	}
	sign := int64(1)
	if v > 180000 {
		v = 360000 - v
		sign = -1
	}
	if v > 90000 {
		v = 180000 - v
	}
	i := v / 1000
	if i == 90 {
		return sign * q
	}
	return sign * blend(quarterSine[i], quarterSine[i+1], int64(v%1000), 1000)
}

type ear struct{ delay, gain, shade int64 }
type pair struct{ left, right ear }
type knot struct {
	sample int64
	ears   pair
}

func pose(p Position) pair {
	cosEl := sinMD(90000 + p.ElevationMilliDeg)
	side := mul(sinMD(p.AzimuthMilliDeg), cosEl)
	front := mul(sinMD(90000+p.AzimuthMilliDeg), cosEl)
	up := sinMD(p.ElevationMilliDeg)
	// Mild moving-average tone cues distinguish rear/up/down, without any
	// assertion that such a simple filter locates height for every listener.
	base := mul(max(-front, 0), 8192) + mul(max(-up, 0), 6554) + mul(max(up, 0), 2294)
	model := func(toward int64) ear {
		magNear := max(toward, 0)
		magFar := max(-toward, 0)
		// Front approximately -3 dB per ear; at 90deg the near/far gains
		// are ~0.947 / ~0.357. Distance is an inverse-distance gain.
		g := int64(46341) + mul(magNear, 15729) - mul(magFar, 22938)
		return ear{
			delay: MaxDelaySamples * magFar,
			gain:  near(g*1000, int64(p.DistanceMM)),
			shade: base + mul(magFar, 16384),
		}
	}
	return pair{model(-side), model(side)}
}

// Renderer is sequential state for a single point-source clip. Do not share
// it across goroutines or copy it after processing begins. No full-clip PCM
// is buffered and input block boundaries have no acoustic significance.
type Renderer struct {
	samples, done int64
	knots         []knot
	segment, head int
	history       [64]int16
}

func New(samples int64, keys []Keyframe) (*Renderer, error) {
	if e := Validate(samples, keys); e != nil {
		return nil, e
	}
	r := &Renderer{samples: samples, knots: make([]knot, len(keys))}
	for i, k := range keys {
		r.knots[i] = knot{k.Sample, pose(k.Position)}
	}
	return r, nil
}

func (r *Renderer) Consumed() int64 {
	if r == nil {
		return 0
	}
	return r.done
}
func (r *Renderer) Finish() error {
	if r == nil || len(r.knots) == 0 || r.done != r.samples {
		return errors.New("spatialaudio: incomplete selected clip")
	}
	return nil
}
func (r *Renderer) accepts(n int) bool {
	return r != nil && len(r.knots) > 0 && int64(n) <= r.samples-r.done
}
func lerpEar(a, b ear, n, d int64) ear {
	return ear{blend(a.delay, b.delay, n, d), blend(a.gain, b.gain, n, d), blend(a.shade, b.shade, n, d)}
}

func (r *Renderer) frame(m int16) (int16, int16) {
	if r.segment+1 < len(r.knots) && r.done == r.knots[r.segment+1].sample {
		r.segment++
	}
	a := r.knots[r.segment]
	fields := a.ears
	if r.segment+1 < len(r.knots) && r.done > a.sample {
		b := r.knots[r.segment+1]
		at := r.done - a.sample
		span := b.sample - a.sample
		fields = pair{lerpEar(fields.left, b.ears.left, at, span), lerpEar(fields.right, b.ears.right, at, span)}
	}
	r.history[r.head] = m
	l, rr := r.ear(fields.left), r.ear(fields.right)
	r.head = (r.head + 1) & 63
	r.done++
	return l, rr
}
func (r *Renderer) ear(e ear) int16 {
	d := int(e.delay / q)
	frac := e.delay % q
	x0 := int64(r.history[(r.head-d)&63])
	x1 := int64(r.history[(r.head-d-1)&63])
	x2 := int64(r.history[(r.head-d-2)&63])
	// Two convex interpolations (fractional read and subtle tone filter);
	// maximal magnitude then decreases under the ear gain. No clipping or
	// limiter is needed for a single emitter. Mix headroom remains caller's.
	now := blend(x0, x1, frac, q)
	if e.shade != 0 {
		before := blend(x1, x2, frac, q)
		now = blend(now, before, e.shade, q)
	}
	return int16(mul(now, e.gain))
}

// ProcessMono renders len(srcMono) samples to exactly 2*len(srcMono) signed
// stereo samples. Source and destination must not overlap. Invalid lengths
// fail without advancing the clock or writing any output.
func (r *Renderer) ProcessMono(dstStereo, srcMono []int16) error {
	if len(dstStereo)%2 != 0 || len(dstStereo)/2 != len(srcMono) || !r.accepts(len(srcMono)) {
		return errors.New("spatialaudio: invalid mono/stereo block length or selected duration exceeded")
	}
	for i, v := range srcMono {
		dstStereo[2*i], dstStereo[2*i+1] = r.frame(v)
	}
	return nil
}

// ProcessStereoLE folds each interleaved little-endian PCM16 stereo pair
// down to an equal-weight mono point emitter (toward-zero mean), then writes
// a headphone stereo pair in place. Do not use for a neutral stereo bypass.
// Input is never modified on validation failure.
func (r *Renderer) ProcessStereoLE(pcm []byte) error {
	if len(pcm)%4 != 0 || !r.accepts(len(pcm)/4) {
		return errors.New("spatialaudio: invalid PCM16LE block length or selected duration exceeded")
	}
	for i := 0; i < len(pcm); i += 4 {
		l := int32(int16(binary.LittleEndian.Uint16(pcm[i:])))
		rr := int32(int16(binary.LittleEndian.Uint16(pcm[i+2:])))
		ol, or := r.frame(int16((l + rr) / 2))
		binary.LittleEndian.PutUint16(pcm[i:], uint16(ol))
		binary.LittleEndian.PutUint16(pcm[i+2:], uint16(or))
	}
	return nil
}

// HistorySamples is the maximum number of preceding mono samples needed
// to begin at an arbitrary preview position with exactly the export sound.
const HistorySamples = MaxDelaySamples + 2

// NewAt creates the state at an exact selected-clip sample for seeking.
// preceding must contain exactly min(at, HistorySamples) immediately preceding
// source samples in chronological order, after any explicit stereo fold-down.
// They are history only, never counted as fresh output. No whole-clip warm-up.
func NewAt(samples int64, keys []Keyframe, at int64, preceding []int16) (*Renderer, error) {
	if at < 0 || at > samples || int64(len(preceding)) != min(at, int64(HistorySamples)) {
		return nil, errors.New("spatialaudio: exact clip-relative preroll required")
	}
	r, e := New(samples, keys)
	if e != nil {
		return nil, e
	}
	for _, s := range preceding {
		r.history[r.head] = s
		r.head = (r.head + 1) & 63
	}
	r.done = at
	for r.segment+1 < len(r.knots) && r.knots[r.segment+1].sample <= at {
		r.segment++
	}
	return r, nil
}
