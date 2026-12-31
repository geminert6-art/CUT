package timeline2

import (
	"github.com/geminert6-art/cut/timeline"
	"math/big"
	"sort"
)

// A key's time is an exact count of project frame periods after the first
// displayed frame of its clip, NOT an offset into the retimed source.
const MaxMotionKeys = 128
const MaxDocumentMotionKeys = 16384

// MotionPose acts relative to the clip's authored static settings. Translation
// and brightness add, scale and opacity multiply. Quarter turns, crop, fit,
// saturation and contrast are not animated by this contract.
type MotionPose struct {
	OffsetXPPM               int `json:"offsetXPPM"`
	OffsetYPPM               int `json:"offsetYPPM"`
	ScalePermille            int `json:"scalePermille"`
	OpacityPermille          int `json:"opacityPermille"`
	BrightnessOffsetPermille int `json:"brightnessOffsetPermille"`
}
type MotionKey struct {
	At    Time   `json:"at"`
	Curve string `json:"curve"` // segment leaving this key: "linear", "smooth" or "hold"
	MotionPose
}
type MotionTrack struct {
	Keys []MotionKey `json:"keys"`
}

func NeutralMotionPose() MotionPose { return MotionPose{ScalePermille: 1000, OpacityPermille: 1000} }

func (p MotionPose) valid() bool {
	return inRange(p.OffsetXPPM, -pixelsPPM, pixelsPPM) && inRange(p.OffsetYPPM, -pixelsPPM, pixelsPPM) &&
		inRange(p.ScalePermille, 250, 2000) && inRange(p.OpacityPermille, 0, 1000) && inRange(p.BrightnessOffsetPermille, -1000, 1000)
}
func (e VideoEdit) validateMotionValues() error {
	if e.Motion == nil {
		return nil
	}
	keys := e.Motion.Keys
	if len(keys) < 2 || len(keys) > MaxMotionKeys {
		return bad("motion needs 2..128 keys")
	}
	if keys[0].At != zero || keys[len(keys)-1].Curve != "hold" {
		return bad("motion starts at clip time zero and final key holds")
	}
	t := TransformEdit{ScalePermille: 1000}
	if e.Transform != nil {
		t = *e.Transform
	}
	b := 0
	if e.Color != nil {
		b = e.Color.BrightnessPermille
	}
	for i, k := range keys {
		if !bounded(k.At) || (i > 0 && k.At.Cmp(keys[i-1].At) <= 0) || (k.Curve != "linear" && k.Curve != "smooth" && k.Curve != "hold") || !k.MotionPose.valid() {
			return bad("invalid/inconsistent motion key")
		}
		if !inRange(t.TranslateXPPM+k.OffsetXPPM, -pixelsPPM, pixelsPPM) || !inRange(t.TranslateYPPM+k.OffsetYPPM, -pixelsPPM, pixelsPPM) ||
			!inRange(int(roundedRatio(int64(t.ScalePermille)*int64(k.ScalePermille), 1000)), 250, 2000) || !inRange(b+k.BrightnessOffsetPermille, -1000, 1000) {
			return bad("combined static and animated transform/color exceeds supported range")
		}
	}
	return nil
}

type compiledMotionKey struct {
	frame int64
	pose  MotionPose
	curve string
}

// MotionEvaluator is a detached, validated and random-access snapshot.
// It has no per-timeline-frame table. Edits returned by EditAt are detached.
type MotionEvaluator struct {
	first, end int64
	base       VideoEdit
	keys       []compiledMotionKey
}

func compileMotion(edit VideoEdit, rate Time, first, end int64) (MotionEvaluator, error) {
	if !outputRate(rate) || first < 0 || end <= first || end > MaxFrames {
		return MotionEvaluator{}, bad("invalid motion frame interval/rate")
	}
	if err := edit.validateStatic(); err != nil {
		return MotionEvaluator{}, err
	}
	m := MotionEvaluator{first: first, end: end}
	keys := edit.Motion
	edit.Motion = nil
	m.base = edit.normalized()
	if keys == nil {
		return m, nil
	}
	m.keys = make([]compiledMotionKey, len(keys.Keys))
	for i, k := range keys.Keys {
		tick := mul(k.At, rate)
		if !tick.IsInt() || !tick.Num().IsInt64() {
			return MotionEvaluator{}, bad("motion key is not on project output frame grid")
		}
		f := tick.Num().Int64()
		if f < 0 || f >= end-first {
			return MotionEvaluator{}, bad("motion key lies outside displayed clip frames")
		}
		m.keys[i] = compiledMotionKey{f, k.MotionPose, k.Curve}
	}
	return m, nil
}
func (s VisualInterval) PrepareMotion(fps Time) (MotionEvaluator, error) {
	if s.Edit == nil {
		return compileMotion(NeutralVideoEdit(), fps, s.OutputFirstFrame, s.OutputEndFrame)
	}
	return compileMotion(*s.Edit, fps, s.OutputFirstFrame, s.OutputEndFrame)
}
func mixMotion(a, b MotionPose, into, span int64) MotionPose {
	// max |property| <= 1e6. Linear spans <= 3,456,000 frames; the
	// fast cubic case bounds the weight denominator to 10^12.
	f := func(p, q int) int { return int(roundedRatio(int64(p)*(span-into)+int64(q)*into, span)) }
	return MotionPose{OffsetXPPM: f(a.OffsetXPPM, b.OffsetXPPM), OffsetYPPM: f(a.OffsetYPPM, b.OffsetYPPM), ScalePermille: f(a.ScalePermille, b.ScalePermille), OpacityPermille: f(a.OpacityPermille, b.OpacityPermille), BrightnessOffsetPermille: f(a.BrightnessOffsetPermille, b.BrightnessOffsetPermille)}
}

// Smoothstep u*u*(3-2*u) has zero endpoint velocities and is monotone, so the
// endpoint bounds established during admission cover every intermediate pose.
// Even a four-hour, 240fps segment is exact; the rational denominator can
// exceed 64 bits for such deliberately enormous, but valid, eases.
func smoothMotion(a, b MotionPose, x, d int64) MotionPose {
	if d <= 10000 {
		return mixMotion(a, b, x*x*(3*d-2*x), d*d*d)
	}
	var wn, wd, rest, half, bb, term, num big.Int
	wn.SetInt64(x)
	wn.Mul(&wn, &wn)
	wn.Mul(&wn, bb.SetInt64(3*d-2*x))
	wd.SetInt64(d)
	wd.Mul(&wd, &wd)
	wd.Mul(&wd, bb.SetInt64(d))
	rest.Sub(&wd, &wn)
	half.Rsh(&wd, 1)
	f := func(p, q int) int {
		num.Mul(bb.SetInt64(int64(p)), &rest)
		term.Mul(bb.SetInt64(int64(q)), &wn)
		num.Add(&num, &term)
		sign := num.Sign()
		num.Abs(&num)
		num.Add(&num, &half)
		num.Quo(&num, &wd)
		return sign * int(num.Int64())
	}
	return MotionPose{OffsetXPPM: f(a.OffsetXPPM, b.OffsetXPPM), OffsetYPPM: f(a.OffsetYPPM, b.OffsetYPPM), ScalePermille: f(a.ScalePermille, b.ScalePermille), OpacityPermille: f(a.OpacityPermille, b.OpacityPermille), BrightnessOffsetPermille: f(a.BrightnessOffsetPermille, b.BrightnessOffsetPermille)}
}

// PoseAt accepts absolute output frame ordinals within the half-open interval.
// Interpolation rounds the resulting signed property once, nearest half-away
// from zero. A step changes exactly on its next key, never one frame early.
func (m MotionEvaluator) PoseAt(frame int64) (MotionPose, error) {
	if frame < m.first || frame >= m.end {
		return MotionPose{}, bad("motion ordinal outside clip")
	}
	if len(m.keys) == 0 {
		return NeutralMotionPose(), nil
	}
	f := frame - m.first
	i := sort.Search(len(m.keys), func(i int) bool { return m.keys[i].frame > f }) - 1
	k := m.keys[i]
	if k.curve == "hold" || i == len(m.keys)-1 || k.frame == f {
		return k.pose, nil
	}
	next := m.keys[i+1]
	if k.curve == "smooth" {
		return smoothMotion(k.pose, next.pose, f-k.frame, next.frame-k.frame), nil
	}
	return mixMotion(k.pose, next.pose, f-k.frame, next.frame-k.frame), nil
}
func (m MotionEvaluator) EditAt(frame int64) (VideoEdit, error) {
	pose, err := m.PoseAt(frame)
	if err != nil {
		return VideoEdit{}, err
	}
	e := m.base.normalized()
	if pose == (NeutralMotionPose()) {
		return e, nil
	}
	tr := TransformEdit{ScalePermille: 1000}
	if e.Transform != nil {
		tr = *e.Transform
	}
	tr.ScalePermille = int(roundedRatio(int64(tr.ScalePermille)*int64(pose.ScalePermille), 1000))
	tr.TranslateXPPM += pose.OffsetXPPM
	tr.TranslateYPPM += pose.OffsetYPPM
	if tr != (TransformEdit{ScalePermille: 1000}) {
		e.Transform = &tr
	} else {
		e.Transform = nil
	}
	e.OpacityPermille = int(roundedRatio(int64(e.OpacityPermille)*int64(pose.OpacityPermille), 1000))
	if pose.BrightnessOffsetPermille != 0 {
		c := ColorEdit{ContrastPermille: 1000, SaturationPermille: 1000}
		if e.Color != nil {
			c = *e.Color
		}
		c.BrightnessPermille += pose.BrightnessOffsetPermille
		if c != (ColorEdit{ContrastPermille: 1000, SaturationPermille: 1000}) {
			e.Color = &c
		} else {
			e.Color = nil
		}
	}
	return e, nil
}

type motionLayout struct {
	e                      MotionEvaluator
	w, h, rotation, ow, oh int
}

func (layer PreparedLayer) HasMotion() bool { return layer.motion != nil }

// AtFrame returns geometry and grade/alpha for this exact output frame.
func (layer PreparedLayer) AtFrame(frame int64) (LayerGeometry, PixelPipeline, error) {
	if frame < layer.FrameMap.lo || frame >= layer.FrameMap.hi {
		return LayerGeometry{}, PixelPipeline{}, bad("layer ordinal outside clip")
	}
	if layer.motion == nil {
		return layer.Geometry, layer.Pixels, nil
	}
	m := layer.motion
	e, err := m.e.EditAt(frame)
	if err != nil {
		return LayerGeometry{}, PixelPipeline{}, err
	}
	g, err := e.Geometry(m.w, m.h, m.rotation, m.ow, m.oh)
	if err != nil {
		return LayerGeometry{}, PixelPipeline{}, err
	}
	p, err := e.PixelPipeline()
	return g, p, err
}
func (p PixelPipeline) Transparent() bool { return p.alpha == 0 }
func (p PixelPipeline) OpaqueUngraded() bool {
	return p.alpha == 1000 && p.brightness == 0 && p.contrast == 1000 && p.saturation == 1000
}

// BuildMotionPreset creates ordinary editable keys, never a hidden renderer
// special case. spanFrames counts displayed frames including the last pose;
// longer clips hold that pose. Shake is a deterministic, decaying six-impact
// movement, and flash is a single luminance pulse, not a repeating strobe.
func BuildMotionPreset(name string, spanFrames int64, fps Time, strengthPermille int) (*MotionTrack, error) {
	if spanFrames < 2 || spanFrames > MaxFrames || !outputRate(fps) || !inRange(strengthPermille, 1, 1000) {
		return nil, bad("invalid motion preset frame span, rate or strength")
	}
	type step struct {
		frame int64
		p     MotionPose
	}
	neutral := NeutralMotionPose()
	steps := []step{{0, neutral}}
	s := func(v int) int {
		n := int(roundedRatio(int64(v)*int64(strengthPermille), 1000))
		if n == 0 && v != 0 {
			if v > 0 {
				return 1
			}
			return -1
		}
		return n
	}
	last := spanFrames - 1
	switch name {
	case "zoom":
		if last < 2 {
			return nil, bad("zoom needs at least three displayed frames")
		}
		peak := neutral
		peak.ScalePermille += s(350)
		steps = append(steps, step{max(1, last/3), peak}, step{last, neutral})
	case "shake":
		if last < 7 {
			return nil, bad("shake needs at least eight displayed frames")
		}
		// All offsets are canvas-relative ppm, deliberately small and decaying.
		for i, k := range [][2]int{{36000, -16000}, {-29000, 13000}, {21000, 9000}, {-13000, -5500}, {7000, 2300}, {-3000, -900}} {
			p := neutral
			p.OffsetXPPM = s(k[0])
			p.OffsetYPPM = s(k[1])
			// A small enough overscan to keep a matching full-frame source on canvas
			// even at each lateral impact. Do not change the user's fit or crop.
			px, py := p.OffsetXPPM, p.OffsetYPPM
			if px < 0 {
				px = -px
			}
			if py < 0 {
				py = -py
			}
			p.ScalePermille += (2*max(px, py) + 999) / 1000
			steps = append(steps, step{int64(i+1) * last / 7, p})
		}
		steps = append(steps, step{last, neutral})
	case "flash":
		if last < 2 {
			return nil, bad("single flash needs at least three displayed frames")
		}
		peak := neutral
		peak.BrightnessOffsetPermille = s(350)
		steps = append(steps, step{max(1, last/4), peak}, step{last, neutral})
	case "fade-in":
		steps[0].p.OpacityPermille = 1000 - s(1000)
		steps = append(steps, step{last, neutral})
	case "fade-out":
		p := neutral
		p.OpacityPermille = 1000 - s(1000)
		steps = append(steps, step{last, p})
	default:
		return nil, bad("unknown motion preset")
	}
	track := &MotionTrack{Keys: make([]MotionKey, len(steps))}
	for i, k := range steps {
		at, err := timeline.Frames(k.frame, fps)
		if err != nil {
			return nil, err
		}
		curve := "linear"
		if name == "zoom" {
			curve = "smooth"
		}
		if i == len(steps)-1 {
			curve = "hold"
		}
		track.Keys[i] = MotionKey{At: at, Curve: curve, MotionPose: k.p}
	}
	if err := (VideoEdit{Fit: "contain", OpacityPermille: 1000, Motion: track}).validateMotionValues(); err != nil {
		return nil, err
	}
	return track, nil
}

func validMotionPreset(s string) bool {
	switch s {
	case "zoom", "shake", "flash", "fade-in", "fade-out":
		return true
	}
	return false
}

// Motion commands replace only the motion track, not a color grade, crop or
// other edit. A preset is expanded to ordinary saved keys at edit time.
func SetMotion(clipID string, track MotionTrack) Edit {
	keys := append([]MotionKey(nil), track.Keys...)
	return updateClipMotion(clipID, func(Time) (*MotionTrack, error) { return &MotionTrack{Keys: append([]MotionKey(nil), keys...)}, nil })
}
func ClearMotion(clipID string) Edit {
	return updateClipMotion(clipID, func(Time) (*MotionTrack, error) { return nil, nil })
}
func SetMotionPreset(clipID, name string, spanFrames int64, strengthPermille int) Edit {
	return updateClipMotion(clipID, func(fps Time) (*MotionTrack, error) {
		return BuildMotionPreset(name, spanFrames, fps, strengthPermille)
	})
}
func updateClipMotion(id string, get func(Time) (*MotionTrack, error)) Edit {
	return func(d *Document) error {
		i, j, err := editableClip(d, id)
		if err != nil {
			return err
		}
		c := &d.Tracks[i].Clips[j]
		if c.Video == nil || d.Tracks[i].Kind != "video" {
			return bad("motion requires an editable video clip")
		}
		motion, err := get(d.Output.FrameRate)
		if err != nil {
			return err
		}
		n := c.Video.normalized()
		n.Motion = motion
		end, err := c.destEnd()
		if err != nil {
			return err
		}
		lo, err := frame(c.At, d.Output.FrameRate)
		if err != nil {
			return err
		}
		hi, err := frame(end, d.Output.FrameRate)
		if err != nil {
			return err
		}
		if _, err = compileMotion(n, d.Output.FrameRate, lo, hi); err != nil {
			return err
		}
		c.Video = &n
		return nil
	}
}
