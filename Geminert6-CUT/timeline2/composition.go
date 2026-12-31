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
	g := p.Grade(src)
	if p.alpha == 1000 {
		return g
	}
	blend := func(s, d uint8) uint8 { return uint8((int64(s)*p.alpha + int64(d)*(1000-p.alpha) + 500) / 1000) }
	return RGB8{blend(g.R, dst.R), blend(g.G, dst.G), blend(g.B, dst.B)}
}

// Grade returns the unassociated RGB after the same color operator used by
// Over. Apply any verified clip LUT before calling this function; Alpha is
// separate so a crossfade can mix premultiplied coverage only once.
func (p PixelPipeline) Grade(src RGB8) RGB8 {
	if p.brightness == 0 && p.contrast == 1000 && p.saturation == 1000 {
		return src
	}
	y := 2126*int64(src.R) + 7152*int64(src.G) + 722*int64(src.B)
	const scale = int64(10_000_000)
	const mid = (255 * scale) / 2
	channel := func(s uint8) uint8 {
		sat := 1000*y + p.saturation*(int64(s)*10000-y)
		num := mid*1000 + (sat-mid)*p.contrast + 255*p.brightness*scale
		return uint8(max(int64(0), min(int64(255), roundedRatio(num, 1000*scale))))
	}
	return RGB8{channel(src.R), channel(src.G), channel(src.B)}
}
func (p PixelPipeline) AlphaPermille() int { return int(p.alpha) }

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

func (d Document) PrepareComposition() (CompositionPlan, error) {
	return d.prepareComposition(false, false, false)
}

// PrepareAnimatedComposition opts in to per-frame layout. Consumers must call
// PreparedLayer.AtFrame for every frame and budget dynamic visible pixels.
func (d Document) PrepareAnimatedComposition() (CompositionPlan, error) {
	return d.prepareComposition(true, false, false)
}

// PrepareTransitionComposition explicitly opts into both per-frame motion
// and crossfade groups. A renderer must use VisitTransitionCompositionRuns
// and compose each paired group once over the lower track stack.
func (d Document) PrepareTransitionComposition() (CompositionPlan, error) {
	return d.prepareComposition(true, true, false)
}

// PrepareStillComposition explicitly admits immutable raster holds, alongside
// earlier motion and crossfade groups. Renderers must not decode them as video.
func (d Document) PrepareStillComposition() (CompositionPlan, error) {
	return d.prepareComposition(true, true, true)
}

func (d Document) prepareComposition(allowMotion, allowTransitions, allowStill bool) (CompositionPlan, error) {
	p, err := d.Plan()
	if err != nil {
		return CompositionPlan{}, err
	}
	if !allowTransitions && len(p.Transitions) > 0 {
		return CompositionPlan{}, bad("this adapter has not enabled same-track crossfade groups")
	}
	byID := make(map[string]Source, len(d.Sources))
	for _, source := range d.Sources {
		byID[source.AssetID] = source
	}
	layers := make([]PreparedLayer, 0, len(p.Visuals))
	for _, s := range p.Visuals {
		if s.Still != nil && !allowStill {
			return CompositionPlan{}, bad("this adapter has not enabled still-image rendering")
		}
		v, err := byID[s.AssetID].VisualDescriptor()
		if err != nil {
			return CompositionPlan{}, err
		}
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
		clocks, err := NewFrameMap(s, v, p.FrameRate)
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
	Visuals    []int                  `json:"visuals"`
	Crossfades []CompositionCrossfade `json:"crossfades,omitempty"`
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
	if len(p.Transitions) != 0 {
		return bad("static composition cannot consume transitions")
	}
	return p.visitCompositionRuns(ctx, maxLayers, visit)
}

// VisitTransitionCompositionRuns is opt-in. Count both live original decoders
// in an overlapping group against maxLayers, even at a zero-weight endpoint.
func (p Plan) VisitTransitionCompositionRuns(ctx context.Context, maxLayers int, visit func(CompositionRun) error) error {
	return p.visitCompositionRuns(ctx, maxLayers, visit)
}

func (p Plan) visitCompositionRuns(ctx context.Context, maxLayers int, visit func(CompositionRun) error) error {
	if ctx == nil || visit == nil || !inRange(maxLayers, 1, 16) || p.Frames < 0 || p.Frames > MaxFrames ||
		len(p.Visuals) > MaxClips || len(p.Transitions) > MaxTransitions {
		return bad("invalid composition bounds")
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
	groups, err := p.compileCrossfadeGroups()
	if err != nil {
		return err
	}
	var active [MaxTracks][2]int // visual index plus one; chronological per track
	count := 0
	observed := make(map[[2]int]bool)
	process := func(ev compositionEvent, preflight bool) error {
		slots := &active[ev.order]
		id := ev.index + 1
		if ev.enter {
			if slots[0] == 0 {
				slots[0] = id
			} else {
				if slots[1] != 0 {
					return bad("triple overlap on composition track")
				}
				key := [2]int{slots[0] - 1, ev.index}
				g, ok := groups[key]
				if !ok || g.FirstFrame != ev.at {
					return bad("undeclared or invalid composition overlap")
				}
				slots[1] = id
				if preflight {
					observed[key] = true
				}
			}
			count++
			if count > maxLayers {
				return bad("composition exceeds layer budget")
			}
		} else {
			if slots[0] != id {
				return bad("unbalanced composition events or nonadjacent overlap")
			}
			slots[0], slots[1] = slots[1], 0
			count--
		}
		return nil
	}
	// Validate the whole schedule before emitting a callback.
	for _, ev := range events {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := process(ev, true); err != nil {
			return err
		}
	}
	if count != 0 || len(observed) != len(groups) {
		return bad("unclosed composition intervals or unused crossfades")
	}
	emit := func(a, b int64) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		stack := make([]int, 0, count)
		var crossfades []CompositionCrossfade
		for _, slots := range active {
			if slots[0] != 0 {
				stack = append(stack, slots[0]-1)
			}
			if slots[1] != 0 {
				stack = append(stack, slots[1]-1)
				crossfades = append(crossfades, groups[[2]int{slots[0] - 1, slots[1] - 1}])
			}
		}
		if err := visit(CompositionRun{FirstFrame: a, EndFrame: b, Visuals: stack, Crossfades: crossfades}); err != nil {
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
		if err := process(ev, false); err != nil {
			return err
		}
	}
	if at < p.Frames {
		return emit(at, p.Frames)
	}
	return ctx.Err()
}
