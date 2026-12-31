package timeline2

import (
	"math/big"

	"github.com/geminert6-art/cut/timeline"
)

// SpeedRamp is a piecewise-linear source-position graph. Its derivative is
// piecewise constant: no optical-flow, reverse, freeze or audio stretcher
// is implied by this contract. Knots are clip-relative exact seconds.
const MaxSpeedRampKeys = 128
const MaxDocumentSpeedRampKeys = 16384

type SpeedRampKey struct {
	At           Time `json:"at"`
	SourceOffset Time `json:"sourceOffset"`
}
type SpeedRamp struct {
	Keys []SpeedRampKey `json:"keys"`
}

func cloneRamp(r *SpeedRamp) *SpeedRamp {
	if r == nil {
		return nil
	}
	return &SpeedRamp{Keys: append([]SpeedRampKey(nil), r.Keys...)}
}
func minPlaybackSpeed() *big.Rat { return new(big.Rat).SetFrac64(1, 8) }
func maxPlaybackSpeed() *big.Rat { return new(big.Rat).SetInt64(8) }

func withinSpeed(r *big.Rat) bool {
	return r.Cmp(minPlaybackSpeed()) >= 0 && r.Cmp(maxPlaybackSpeed()) <= 0
}
func keyDiff(a, b Time) *big.Rat { return new(big.Rat).Sub(a.Rat(), b.Rat()) }
func validateRampKeys(r *SpeedRamp) (Time, error) {
	if r == nil || len(r.Keys) < 3 || len(r.Keys) > MaxSpeedRampKeys {
		return Time{}, bad("speed ramp requires 3..128 keys")
	}
	if r.Keys[0] != (SpeedRampKey{At: zero, SourceOffset: zero}) {
		return Time{}, bad("speed-ramp keys must start at zero output and zero selected source offset")
	}
	for i, k := range r.Keys {
		if !bounded(k.At) || !bounded(k.SourceOffset) {
			return Time{}, bad("invalid speed-ramp time")
		}
		if i == 0 {
			continue
		}
		prev := r.Keys[i-1]
		if k.At.Cmp(prev.At) <= 0 || k.SourceOffset.Cmp(prev.SourceOffset) <= 0 {
			return Time{}, bad("speed-ramp knots must increase strictly (no reverse or freeze)")
		}
		s := new(big.Rat).Quo(keyDiff(k.SourceOffset, prev.SourceOffset), keyDiff(k.At, prev.At))
		if !withinSpeed(s) {
			return Time{}, bad("each speed-ramp segment must stay between 1/8x and 8x")
		}
	}
	last := r.Keys[len(r.Keys)-1]
	avg, err := rational(new(big.Rat).Quo(last.SourceOffset.Rat(), last.At.Rat()))
	if err != nil || !speed(avg) {
		return Time{}, bad("average speed outside portable rational bounds")
	}
	return avg, nil
}
func validateRampInterval(r *SpeedRamp, start, end, average, rate Time, frames int64) error {
	avg, err := validateRampKeys(r)
	if err != nil {
		return err
	}
	if avg != average || !pos(rate) || frames < 1 || frames > MaxFrames {
		return bad("speed ramp average or output interval differs from published clip")
	}
	last := r.Keys[len(r.Keys)-1]
	if keyDiff(end, start).Cmp(last.SourceOffset.Rat()) != 0 {
		return bad("speed ramp must consume exactly the selected source interval")
	}
	for _, k := range r.Keys {
		if !mul(k.At, rate).IsInt() {
			return bad("speed-ramp knot is off the output frame grid")
		}
	}
	if mul(last.At, rate).Cmp(sec(frames).Rat()) != 0 {
		return bad("speed ramp must end at the exclusive output frame boundary")
	}
	return nil
}

type rampSegment struct {
	first, end int64
	base, step *big.Rat
	fast       affineFrameClock
}

func compileSpeedRamp(r *SpeedRamp, start, sourceRate, outputRate Time) ([]rampSegment, error) {
	segments := make([]rampSegment, len(r.Keys)-1)
	for i := range segments {
		a, b := r.Keys[i], r.Keys[i+1]
		x, y := mul(a.At, outputRate), mul(b.At, outputRate)
		if !x.IsInt() || !y.IsInt() || !x.Num().IsInt64() || !y.Num().IsInt64() {
			return nil, bad("invalid speed-ramp segment clock")
		}
		lo, hi := x.Num().Int64(), y.Num().Int64()
		if lo < 0 || hi <= lo || hi > MaxFrames {
			return nil, bad("invalid speed-ramp segment span")
		}
		base := new(big.Rat).Mul(new(big.Rat).Add(start.Rat(), a.SourceOffset.Rat()), sourceRate.Rat())
		step := new(big.Rat).Quo(new(big.Rat).Mul(keyDiff(b.SourceOffset, a.SourceOffset), sourceRate.Rat()), sec(hi-lo).Rat())
		segments[i] = rampSegment{lo, hi, base, step, makeAffineClock(base, step, hi-lo)}
	}
	return segments, nil
}

func SetSpeedRamp(id string, r SpeedRamp) Edit {
	saved := cloneRamp(&r)
	return replaceSpeedRamp(id, func(*Clip, Time) (*SpeedRamp, error) { return cloneRamp(saved), nil })
}
func ClearSpeedRamp(id string) Edit {
	return replaceSpeedRamp(id, func(*Clip, Time) (*SpeedRamp, error) { return nil, nil })
}
func SetSpeedRampPreset(id, name string, strengthPermille int) Edit {
	return replaceSpeedRamp(id, func(c *Clip, fps Time) (*SpeedRamp, error) {
		length, err := timeline.Minus(c.End, c.Start)
		if err != nil {
			return nil, err
		}
		span := new(big.Rat).Quo(mul(length, fps), c.Speed.Rat())
		if !span.IsInt() || !span.Num().IsInt64() {
			return nil, bad("a duration-preserving speed preset requires exact current output frame span")
		}
		return BuildSpeedRampPreset(name, length, span.Num().Int64(), fps, strengthPermille)
	})
}
func replaceSpeedRamp(id string, get func(*Clip, Time) (*SpeedRamp, error)) Edit {
	return func(d *Document) error {
		i, j, err := editableClip(d, id)
		if err != nil {
			return err
		}
		clip := d.Tracks[i].Clips[j]
		if d.Tracks[i].Kind != "video" || clip.Video == nil {
			return bad("speed ramps qualify video only")
		}
		fps := d.Output.FrameRate
		r, err := get(&clip, fps)
		if err != nil {
			return err
		}
		if r != nil {
			avg, err := validateRampKeys(r)
			if err != nil {
				return err
			}
			clip.Speed = avg
			last := r.Keys[len(r.Keys)-1]
			if !mul(clip.At, fps).IsInt() {
				return bad("speed-ramped clip start must be on the output grid")
			}
			ticks := mul(last.At, fps)
			if !ticks.IsInt() || !ticks.Num().IsInt64() {
				return bad("speed-ramp end must be on the output grid")
			}
			if err := validateRampInterval(r, clip.Start, clip.End, clip.Speed, fps, ticks.Num().Int64()); err != nil {
				return err
			}
		}
		clip.Ramp = r
		d.Tracks[i].Clips[j] = clip
		return nil
	}
}

func validSpeedPreset(name string) bool {
	switch name {
	case "accelerate", "decelerate", "slow-middle", "fast-middle":
		return true
	}
	return false
}

// BuildSpeedRampPreset authors at most 16 linear segments of an analytic,
// monotone source curve. It preserves the current source selection and exact
// output span. Interior offsets are rounded once to a portable nanosecond
// clock; source position is interpolated exactly between the saved knots.
// Segment speeds are checked again after quantization, never clamped silently.
func BuildSpeedRampPreset(name string, length Time, frames int64, fps Time, strengthPermille int) (*SpeedRamp, error) {
	if !validSpeedPreset(name) || !bounded(length) || !pos(length) || frames < 3 || frames > MaxFrames || !outputRate(fps) || !inRange(strengthPermille, 1, 1000) {
		return nil, bad("invalid duration, rate, strength or name for speed preset")
	}
	duration, err := timeline.Frames(frames, fps)
	if err != nil || !bounded(duration) {
		return nil, bad("invalid speed-preset duration")
	}
	average := new(big.Rat).Quo(length.Rat(), duration.Rat())
	if !withinSpeed(average) {
		return nil, bad("average speed outside 1/8x..8x")
	}
	// The curve derivative differs from unity by at most alpha. Leave
	// 5% headroom relative to the tightest speed bound for time quantization.
	lower := new(big.Rat).Quo(minPlaybackSpeed(), average)
	lower.Sub(one.Rat(), lower)
	upper := new(big.Rat).Quo(maxPlaybackSpeed(), average)
	upper.Sub(upper, one.Rat())
	alpha := new(big.Rat).SetFrac64(3, 4)
	if alpha.Cmp(lower) > 0 {
		alpha.Set(lower)
	}
	if alpha.Cmp(upper) > 0 {
		alpha.Set(upper)
	}
	alpha.Mul(alpha, new(big.Rat).SetFrac64(int64(strengthPermille)*95, 100000))
	if alpha.Sign() <= 0 {
		return nil, bad("constant speed is already at a ramp limit")
	}
	segments := min(int64(16), frames)
	r := &SpeedRamp{Keys: make([]SpeedRampKey, segments+1)}
	changed := false
	for i := int64(0); i <= segments; i++ {
		ordinal := i * frames / segments
		at, err := timeline.Frames(ordinal, fps)
		if err != nil {
			return nil, err
		}
		off := zero
		if i == segments {
			off = length
		} else if i > 0 {
			u := new(big.Rat).SetFrac64(ordinal, frames)
			dev := new(big.Rat).Mul(u, new(big.Rat).Sub(one.Rat(), u))
			switch name {
			case "accelerate":
				dev.Neg(dev)
			case "decelerate":
			case "slow-middle", "fast-middle":
				dev.Mul(dev, new(big.Rat).Sub(one.Rat(), new(big.Rat).Mul(sec(2).Rat(), u)))
				if name == "fast-middle" {
					dev.Neg(dev)
				}
			}
			target := new(big.Rat).Add(u, new(big.Rat).Mul(dev, alpha))
			target.Mul(target, length.Rat())
			ns, err := round(new(big.Rat).Mul(target, sec(1_000_000_000).Rat()))
			if err != nil {
				return nil, err
			}
			off, err = timeline.NewTime(ns, 1_000_000_000)
			if err != nil {
				return nil, err
			}
			if off.Rat().Cmp(new(big.Rat).Mul(u, length.Rat())) != 0 {
				changed = true
			}
		}
		r.Keys[i] = SpeedRampKey{at, off}
	}
	if !changed {
		return nil, bad("ramp too small for portable position precision")
	}
	avg, err := validateRampKeys(r)
	if err != nil {
		return nil, err
	}
	// Do not advertise a ramp that quantizes to an actually constant velocity.
	actual := false
	for _, k := range r.Keys[1 : len(r.Keys)-1] {
		if k.SourceOffset.Rat().Cmp(new(big.Rat).Mul(k.At.Rat(), average)) != 0 {
			actual = true
			break
		}
	}
	if !actual {
		return nil, bad("speed preset produced no nonconstant segment")
	}
	if err := validateRampInterval(r, zero, length, avg, fps, frames); err != nil {
		return nil, err
	}
	return r, nil
}
