package timeline2

import (
	"context"
	"sort"
)

// RGB8 is one display-encoded BT.709 pixel. RGB interpolation here is a
// deliberately documented editing reference, not a claim of linear-light HDR.
type RGB8 struct{ R, G, B uint8 }

// PixelPipeline is constructed once per clip, not per pixel. Its fields are
// private so unvalidated per-channel gains cannot overflow integer arithmetic.
type PixelPipeline struct {
	brightness, contrast, saturation, alpha int64
}

func (e VideoEdit) PixelPipeline() (PixelPipeline, error) {
	if e.Motion != nil {
		return PixelPipeline{}, bad("evaluate motion before building a pixel pipeline")
	}
	if err := e.validateStatic(); err != nil {
		return PixelPipeline{}, err
	}
	c := ColorEdit{ContrastPermille: 1000, SaturationPermille: 1000}
	if e.Color != nil {
		c = *e.Color
	}
	return PixelPipeline{int64(c.BrightnessPermille), int64(c.ContrastPermille), int64(c.SaturationPermille), int64(e.OpacityPermille)}, nil
}

// Over grades src, then composites it over dst. Compute encoded luma with the
// BT.709 weights, vary saturation around that luma, apply contrast around
// code value 127.5, then add brightness (= a fraction of 255). Round and clip
// to 8 bits exactly once, then alpha blend, with ties rounded up.
func (p PixelPipeline) Over(src, dst RGB8) RGB8 {
	if p.alpha == 0 {
		return dst
	}
	if p.brightness == 0 && p.contrast == 1000 && p.saturation == 1000 && p.alpha == 1000 {
		return src
	}
	y := 2126*int64(src.R) + 7152*int64(src.G) + 722*int64(src.B)
	const scale = int64(10_000_000)
	const mid = (255 * scale) / 2
	channel := func(s, d uint8) uint8 {
		sat := 1000*y + p.saturation*(int64(s)*10000-y)
		num := mid*1000 + (sat-mid)*p.contrast + 255*p.brightness*scale
		grade := max(int64(0), min(int64(255), roundedRatio(num, 1000*scale)))
		return uint8((grade*p.alpha + int64(d)*(1000-p.alpha) + 500) / 1000)
	}
	return RGB8{channel(src.R, dst.R), channel(src.G, dst.G), channel(src.B, dst.B)}
}

// PreparedLayer carries the exact CFR cursor, integer sampling geometry, and
// color/opacity operator for one visual. The slice is indexed by the values in
// CompositionRun.Visuals. Preparing this plan does not qualify a media adapter.
type PreparedLayer struct {
	FrameMap FrameMap
	Geometry LayerGeometry
	Pixels   PixelPipeline
	motion   *motionLayout
}

// CompositionPlan provides one snapshot. Static geometry and every source clock
// map are evaluated once per clip; opted-in animated geometry is frame-scoped. The document is not retained; subsequent edits cannot change
// this timeline snapshot.
type CompositionPlan struct {
	Timeline Plan
	Layers   []PreparedLayer
}

func (d Document) PrepareComposition() (CompositionPlan, error) { return d.prepareComposition(false) }

// PrepareAnimatedComposition opts in to per-frame layout. Consumers must call
// PreparedLayer.AtFrame for every frame and budget dynamic visible pixels.
func (d Document) PrepareAnimatedComposition() (CompositionPlan, error) {
	return d.prepareComposition(true)
}

func (d Document) prepareComposition(allowMotion bool) (CompositionPlan, error) {
	p, err := d.Plan()
	if err != nil {
		return CompositionPlan{}, err
	}
	byID := make(map[string]Source, len(d.Sources))
	for _, source := range d.Sources {
		byID[source.AssetID] = source
	}
	layers := make([]PreparedLayer, 0, len(p.Visuals))
	for _, s := range p.Visuals {
		v := byID[s.AssetID].Video
		edit := s.VideoEdit()
		var motion *motionLayout
		if edit.Motion != nil {
			if !allowMotion {
				return CompositionPlan{}, bad("this adapter has not enabled frame-evaluated motion")
			}
			e, err := s.PrepareMotion(p.FrameRate)
			if err != nil {
				return CompositionPlan{}, err
			}
			motion = &motionLayout{e: e, w: v.Width, h: v.Height, rotation: v.Rotation, ow: p.Width, oh: p.Height}
			edit, err = e.EditAt(s.OutputFirstFrame)
			if err != nil {
				return CompositionPlan{}, err
			}
		}
		geom, err := edit.Geometry(v.Width, v.Height, v.Rotation, p.Width, p.Height)
		if err != nil {
			return CompositionPlan{}, err
		}
		clocks, err := NewFrameMap(s, *v, p.FrameRate)
		if err != nil {
			return CompositionPlan{}, err
		}
		pixels, err := edit.PixelPipeline()
		if err != nil {
			return CompositionPlan{}, err
		}
		layers = append(layers, PreparedLayer{FrameMap: clocks, Geometry: geom, Pixels: pixels, motion: motion})
	}
	return CompositionPlan{p, layers}, nil
}

type CompositionRun struct {
	FirstFrame int64 `json:"firstFrame"`
	EndFrame   int64 `json:"endFrame"`
	// Indices in Plan.Visuals, from bottom to top. Empty means a black interval.
	Visuals []int `json:"visuals"`
}

type compositionEvent struct {
	at           int64
	order, index int
	enter        bool
}

// VisitCompositionRuns visits nonempty half-open output frame ranges with a
// constant layer stack. It scales with edit boundaries, not duration. Before a
// visitor may observe its first run the entire layer budget and event schedule
// are validated; a bad later overlap cannot leak a partial accepted schedule.
func (p Plan) VisitCompositionRuns(ctx context.Context, maxLayers int, visit func(CompositionRun) error) error {
	if ctx == nil || visit == nil || !inRange(maxLayers, 1, 16) || p.Frames < 0 || p.Frames > MaxFrames ||
		len(p.Visuals) > MaxClips || len(p.Transitions) != 0 {
		return bad("invalid composition bounds/unsupported transition")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	events := make([]compositionEvent, 0, 2*len(p.Visuals))
	trackOrders := make(map[string]int)
	orderIDs := make(map[int]string)
	clips := make(map[string]bool)
	for i, s := range p.Visuals {
		if s.OutputFirstFrame < 0 || s.OutputEndFrame <= s.OutputFirstFrame || s.OutputEndFrame > p.Frames ||
			!inRange(s.TrackOrder, 0, MaxTracks-1) || !uuid.MatchString(s.TrackID) ||
			!uuid.MatchString(s.ClipID) || clips[s.ClipID] {
			return bad("invalid composition interval or identity")
		}
		if ord, ok := trackOrders[s.TrackID]; ok && ord != s.TrackOrder {
			return bad("inconsistent composition track order")
		}
		if id, ok := orderIDs[s.TrackOrder]; ok && id != s.TrackID {
			return bad("conflicting composition track order")
		}
		clips[s.ClipID], trackOrders[s.TrackID], orderIDs[s.TrackOrder] = true, s.TrackOrder, s.TrackID
		events = append(events, compositionEvent{s.OutputFirstFrame, s.TrackOrder, i, true}, compositionEvent{s.OutputEndFrame, s.TrackOrder, i, false})
	}
	if len(trackOrders) > 16 {
		return bad("too many video tracks")
	}
	sort.Slice(events, func(i, j int) bool {
		a, b := events[i], events[j]
		if a.at != b.at {
			return a.at < b.at
		}
		if a.enter != b.enter {
			return !a.enter
		} // a cut removes before it inserts.
		if a.order != b.order {
			return a.order < b.order
		}
		return a.index < b.index
	})
	var active [MaxTracks]int // index+1, zero means no layer.
	count := 0
	for _, ev := range events {
		if err := ctx.Err(); err != nil {
			return err
		}
		if ev.enter {
			if active[ev.order] != 0 {
				return bad("overlapping clips on one composition track")
			}
			count++
			if count > maxLayers {
				return bad("composition exceeds layer budget")
			}
			active[ev.order] = ev.index + 1
		} else {
			if active[ev.order] != ev.index+1 {
				return bad("unbalanced composition events")
			}
			active[ev.order] = 0
			count--
		}
	}
	if count != 0 {
		return bad("unclosed composition interval")
	}

	emit := func(a, b int64) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		stack := make([]int, 0, count)
		for _, slot := range active {
			if slot != 0 {
				stack = append(stack, slot-1)
			}
		}
		if err := visit(CompositionRun{a, b, stack}); err != nil {
			return err
		}
		return ctx.Err()
	}
	var at int64
	for _, ev := range events {
		if at < ev.at {
			if err := emit(at, ev.at); err != nil {
				return err
			}
			at = ev.at
		}
		if ev.enter {
			active[ev.order] = ev.index + 1
			count++
		} else {
			active[ev.order] = 0
			count--
		}
	}
	if at < p.Frames {
		return emit(at, p.Frames)
	}
	return ctx.Err()
}
