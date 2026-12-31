package timeline2

import (
	"context"
	"math/big"
	"sort"
)

type Placement struct {
	TrackID           string `json:"trackId"`
	ClipID            string `json:"clipId"`
	AssetID           string `json:"assetId"`
	Kind              string `json:"kind"`
	Enabled           bool   `json:"enabled"`
	At                Time   `json:"at"`
	End               Time   `json:"end"`
	OutputFirstFrame  int64  `json:"outputFirstFrame"`
	OutputEndFrame    int64  `json:"outputEndFrame"`
	OutputFirstSample int64  `json:"outputFirstSample"`
	OutputEndSample   int64  `json:"outputEndSample"`
}
type VisualInterval struct {
	TrackID          string `json:"trackId"`
	TrackOrder       int    `json:"trackOrder"`
	ClipID           string `json:"clipId"`
	AssetID          string `json:"assetId"`
	VideoStream      int    `json:"videoStream"`
	SourceStart      Time   `json:"sourceStart"`
	SourceEnd        Time   `json:"sourceEnd"`
	SourceFirstFrame int64  `json:"sourceFirstFrame"`
	SourceEndFrame   int64  `json:"sourceEndFrame"`
	OutputFirstFrame int64  `json:"outputFirstFrame"`
	OutputEndFrame   int64  `json:"outputEndFrame"`
	Speed            Time   `json:"speed"`
	Rotation         int    `json:"rotation"`
	// Nil means the original opaque contain edit; older plan bytes stay stable.
	Edit  *VideoEdit `json:"edit,omitempty"`
	Ramp  *SpeedRamp `json:"ramp,omitempty"`
	Still *Still     `json:"still,omitempty"`
}
type AudioInterval struct {
	TrackID           string       `json:"trackId"`
	TrackOrder        int          `json:"trackOrder"`
	ClipID            string       `json:"clipId"`
	AssetID           string       `json:"assetId"`
	Stream            int          `json:"stream"`
	SourceStartSample int64        `json:"sourceStartSample"`
	SourceEndSample   int64        `json:"sourceEndSample"`
	OutputStartSample int64        `json:"outputStartSample"`
	OutputEndSample   int64        `json:"outputEndSample"`
	Muted             bool         `json:"muted"`
	GainMilliDB       int          `json:"gainMilliDb"`
	PanPermille       int          `json:"panPermille,omitempty"`
	FadeInSamples     int64        `json:"fadeInSamples,omitempty"`
	FadeOutSamples    int64        `json:"fadeOutSamples,omitempty"`
	Spatial           *SpatialEdit `json:"spatial,omitempty"`
}
type Plan struct {
	FrameRate   Time             `json:"frameRate"`
	Width       int              `json:"width"`
	Height      int              `json:"height"`
	SampleRate  int              `json:"sampleRate"`
	Duration    Time             `json:"duration"`
	Frames      int64            `json:"frames"`
	Samples     int64            `json:"samples"`
	Placements  []Placement      `json:"placements"`
	Visuals     []VisualInterval `json:"visuals"`
	Audio       []AudioInterval  `json:"audio"`
	Transitions []Transition     `json:"transitions"`
}

func (d Document) Validate() error { _, e := d.Plan(); return e }
func (d Document) Plan() (Plan, error) {
	f := d.Output
	if d.SchemaMajor != 2 || d.Profile != Profile || !outputGeometry(f.Width, f.Height) || !outputRate(f.FrameRate) || f.SampleRate != SampleRate || f.Color != "bt709" || f.BitDepth != 8 || !bounded(d.Duration) {
		return Plan{}, bad("unsupported output profile or project duration")
	}
	if d.Sources == nil || d.Tracks == nil || d.Transitions == nil || len(d.Sources) > MaxSources || len(d.Tracks) > MaxTracks || len(d.Transitions) > MaxTransitions {
		return Plan{}, bad("source, track or transition limit")
	}
	n, e := frame(d.Duration, f.FrameRate)
	if e != nil || n > MaxFrames || (d.Duration.Numerator > 0 && n == 0) {
		return Plan{}, bad("project frame bound")
	}
	a, e := sampleAtFrame(n, f.FrameRate)
	if e != nil || a > MaxSamples+1002 {
		return Plan{}, bad("project sample bound")
	}
	p := Plan{FrameRate: f.FrameRate, Width: f.Width, Height: f.Height, SampleRate: f.SampleRate, Duration: d.Duration, Frames: n, Samples: a, Placements: []Placement{}, Visuals: []VisualInterval{}, Audio: []AudioInterval{}, Transitions: []Transition{}}
	sources := map[string]Source{}
	visuals := map[string]Video{}
	for _, s := range d.Sources {
		if !uuid.MatchString(s.AssetID) || (s.Video == nil && s.Audio == nil && s.Still == nil) {
			return Plan{}, bad("invalid source identity")
		}
		if _, ok := sources[s.AssetID]; ok {
			return Plan{}, bad("duplicate source")
		}
		if s.Video != nil || s.Still != nil {
			v, e := s.VisualDescriptor()
			if e != nil {
				return Plan{}, e
			}
			visuals[s.AssetID] = v
		}
		if s.Audio != nil {
			if e := s.Audio.validate(); e != nil {
				return Plan{}, e
			}
			if s.Video == nil && s.Audio.StartOffset != zero {
				return Plan{}, bad("audio-only origin not normalized")
			}
			if s.Video != nil && s.Video.Stream == s.Audio.Stream {
				return Plan{}, bad("selected streams collide")
			}
		}
		sources[s.AssetID] = s
	}
	declared, err := indexTransitions(d.Transitions)
	if err != nil {
		return Plan{}, err
	}
	observed := map[transitionPair]bool{}
	usedTrack := map[string]bool{}
	usedClip := map[string]bool{}
	videoTracks, audioTracks, count, motionKeys, rampKeys := 0, 0, 0, 0, 0
	for order, t := range d.Tracks {
		if !uuid.MatchString(t.ID) || usedTrack[t.ID] || !validLabel(t.Name) || t.Clips == nil {
			return Plan{}, bad("track identity/name/clips")
		}
		usedTrack[t.ID] = true
		switch t.Kind {
		case "video":
			videoTracks++
		case "audio":
			audioTracks++
		default:
			return Plan{}, bad("unknown track kind")
		}
		if videoTracks > 16 || audioTracks > 16 {
			return Plan{}, bad("track count")
		}
		prior, beforePrior := zero, zero
		for ci, c := range t.Clips {
			count++
			if count > MaxClips || !uuid.MatchString(c.ID) || usedClip[c.ID] || (c.LinkGroup != "" && !uuid.MatchString(c.LinkGroup)) {
				return Plan{}, bad("clip count or identity")
			}
			usedClip[c.ID] = true
			src, ok := sources[c.AssetID]
			if !ok {
				return Plan{}, bad("unknown selected asset")
			}
			end, e := c.destEnd()
			if e != nil || !bounded(end) || end.Cmp(d.Duration) > 0 {
				return Plan{}, bad("clip outside project or invalid clock")
			}
			if c.At.Cmp(prior) < 0 {
				if ci == 0 || t.Kind != "video" || c.At.Cmp(beforePrior) < 0 {
					return Plan{}, bad("unspecified, unsorted or triple overlap")
				}
				prev := t.Clips[ci-1]
				pair := transitionPair{t.ID, prev.ID, c.ID}
				tr, ok := declared[pair]
				if !ok {
					return Plan{}, bad("same-track overlap requires an explicit adjacent crossfade")
				}
				if err := validateClipCrossfade(tr, t, prev, c, prior, end, f.FrameRate); err != nil {
					return Plan{}, err
				}
				observed[pair] = true
			}
			beforePrior, prior = prior, end
			lo, e := frame(c.At, f.FrameRate)
			if e != nil {
				return Plan{}, e
			}
			hi, e := frame(end, f.FrameRate)
			if e != nil {
				return Plan{}, e
			}
			if lo < 0 || hi < lo || hi > n {
				return Plan{}, bad("clip output frame interval")
			}
			on := t.Enabled && c.Enabled
			q := Placement{TrackID: t.ID, ClipID: c.ID, AssetID: c.AssetID, Kind: t.Kind, Enabled: on, At: c.At, End: end, OutputFirstFrame: lo, OutputEndFrame: hi}
			if t.Kind == "video" {
				v, hasVisual := visuals[c.AssetID]
				if !hasVisual || c.Video == nil || c.Audio != nil || hi <= lo {
					return Plan{}, bad("unsupported video edit or zero output frames")
				}
				if c.Ramp != nil {
					rampKeys += len(c.Ramp.Keys)
					if rampKeys > MaxDocumentSpeedRampKeys {
						return Plan{}, bad("document speed-ramp key budget exceeded")
					}
					if !mul(c.At, f.FrameRate).IsInt() || !mul(end, f.FrameRate).IsInt() {
						return Plan{}, bad("speed-ramped video requires exact output-frame placement")
					}
					if err := validateRampInterval(c.Ramp, c.Start, c.End, c.Speed, f.FrameRate, hi-lo); err != nil {
						return Plan{}, err
					}
				}
				if m := c.Video.Motion; m != nil {
					motionKeys += len(m.Keys)
					if motionKeys > MaxDocumentMotionKeys {
						return Plan{}, bad("document motion key budget exceeded")
					}
					if _, err := compileMotion(*c.Video, f.FrameRate, lo, hi); err != nil {
						return Plan{}, err
					}
				}
				if !c.Video.canonicalBlocks() {
					return Plan{}, bad("omit identity video edit blocks")
				}
				staticBase := *c.Video
				staticBase.Motion = nil // the whole keyed track was separately validated above
				if _, e := staticBase.Geometry(v.Width, v.Height, v.Rotation, f.Width, f.Height); e != nil {
					return Plan{}, e
				}
				start, endf, e := sourceRange(v, c)
				if e != nil {
					return Plan{}, e
				}
				q.OutputFirstSample, e = sampleAtFrame(lo, f.FrameRate)
				if e != nil {
					return Plan{}, e
				}
				q.OutputEndSample, e = sampleAtFrame(hi, f.FrameRate)
				if e != nil {
					return Plan{}, e
				}
				if on {
					p.Visuals = append(p.Visuals, VisualInterval{TrackID: t.ID, TrackOrder: order, ClipID: c.ID, AssetID: c.AssetID, VideoStream: v.Stream, SourceStart: c.Start, SourceEnd: c.End, SourceFirstFrame: start, SourceEndFrame: endf, OutputFirstFrame: lo, OutputEndFrame: hi, Speed: c.Speed, Rotation: v.Rotation, Edit: c.Video.planEdit(), Ramp: cloneRamp(c.Ramp), Still: cloneStill(src.Still)})
				}
			} else {
				if src.Audio == nil || c.Video != nil || c.Audio == nil || c.Speed != one || c.Ramp != nil || !sampleGrid(c.At) || !sampleGrid(c.Start) || !sampleGrid(c.End) {
					return Plan{}, bad("unsupported audio effect/speed or off-grid placement")
				}
				x, e := sample(c.Start)
				if e != nil {
					return Plan{}, e
				}
				y, e := sample(c.End)
				if e != nil {
					return Plan{}, e
				}
				fadeIn, fadeOut, e := c.Audio.sampleFades(y - x)
				if e != nil {
					return Plan{}, e
				}
				if x < 0 || y <= x || y > src.Audio.DurationSamples {
					return Plan{}, bad("audio source interval")
				}
				q.OutputFirstSample, e = sample(c.At)
				if e != nil {
					return Plan{}, e
				}
				q.OutputEndSample, e = sample(end)
				if e != nil {
					return Plan{}, e
				}
				if q.OutputEndSample-q.OutputFirstSample != y-x || q.OutputEndSample > a {
					return Plan{}, bad("audio extends beyond snapped project duration")
				}
				if on {
					p.Audio = append(p.Audio, AudioInterval{TrackID: t.ID, TrackOrder: order, ClipID: c.ID, AssetID: c.AssetID, Stream: src.Audio.Stream, SourceStartSample: x, SourceEndSample: y, OutputStartSample: q.OutputFirstSample, OutputEndSample: q.OutputEndSample, Muted: c.Audio.Muted, GainMilliDB: c.Audio.GainMilliDB, PanPermille: c.Audio.PanPermille, FadeInSamples: fadeIn, FadeOutSamples: fadeOut, Spatial: cloneSpatial(c.Audio.Spatial)})
				}
			}
			p.Placements = append(p.Placements, q)
		}
	}
	if len(observed) != len(declared) {
		return Plan{}, bad("crossfade declaration does not match an active adjacent overlap")
	}
	p.Transitions = append(p.Transitions, d.Transitions...)
	return p, nil
}

type FrameMap struct {
	base, step          *big.Rat
	fast                affineFrameClock
	first, last, lo, hi int64
	direct              bool
	ramp                []rampSegment
}

func NewFrameMap(s VisualInterval, v Video, outputRate Time) (FrameMap, error) {
	if e := validateMappedVisual(s, v); e != nil {
		return FrameMap{}, e
	}
	if !rate(outputRate) || !speed(s.Speed) || !bounded(s.SourceStart) || !bounded(s.SourceEnd) || s.SourceStart.Cmp(s.SourceEnd) >= 0 || s.VideoStream != v.Stream || s.OutputFirstFrame < 0 || s.OutputEndFrame <= s.OutputFirstFrame || s.OutputEndFrame > MaxFrames {
		return FrameMap{}, bad("invalid source map interval")
	}
	a, b, e := sourceRange(v, Clip{Start: s.SourceStart, End: s.SourceEnd})
	if e != nil || a != s.SourceFirstFrame || b != s.SourceEndFrame {
		return FrameMap{}, bad("inconsistent source range")
	}
	exact := new(big.Rat).Sub(s.SourceEnd.Rat(), s.SourceStart.Rat())
	exact.Quo(exact, s.Speed.Rat())
	exact.Mul(exact, outputRate.Rat())
	diff := new(big.Rat).Sub(sec(s.OutputEndFrame-s.OutputFirstFrame).Rat(), exact)
	if diff.Abs(diff).Cmp(one.Rat()) >= 0 {
		return FrameMap{}, bad("inconsistent output source-map span")
	}
	base := mul(s.SourceStart, *v.FrameRate)
	step := new(big.Rat).Quo(mul(s.Speed, *v.FrameRate), outputRate.Rat())
	direct := base.IsInt() && step.Cmp(one.Rat()) == 0
	m := FrameMap{base: base, step: step, first: a, last: b - 1, lo: s.OutputFirstFrame, hi: s.OutputEndFrame, direct: direct}
	if s.Ramp != nil {
		if e := validateRampInterval(s.Ramp, s.SourceStart, s.SourceEnd, s.Speed, outputRate, m.hi-m.lo); e != nil {
			return FrameMap{}, e
		}
		segs, e := compileSpeedRamp(s.Ramp, s.SourceStart, *v.FrameRate, outputRate)
		if e != nil {
			return FrameMap{}, e
		}
		m.ramp = segs
		m.direct = false
	} else if !direct {
		m.fast = makeAffineClock(base, step, m.hi-m.lo)
	}
	return m, nil
}
func (m FrameMap) SourceAt(outputFrame int64) (int64, error) {
	if m.base == nil || m.step == nil || outputFrame < m.lo || outputFrame >= m.hi {
		return 0, bad("output frame outside interval")
	}
	diff := outputFrame - m.lo
	var i int64
	if len(m.ramp) > 0 {
		j := sort.Search(len(m.ramp), func(j int) bool { return m.ramp[j].end > diff })
		if j == len(m.ramp) {
			return 0, bad("missing speed-ramp segment")
		}
		seg := m.ramp[j]
		at := diff - seg.first
		if seg.fast.den != 0 {
			i = (seg.fast.base + at*seg.fast.step) / seg.fast.den
		} else {
			r := new(big.Rat).Mul(seg.step, sec(at).Rat())
			r.Add(r, seg.base)
			var e error
			i, e = floor(r)
			if e != nil {
				return 0, e
			}
		}
	} else if m.direct {
		i = m.first + diff
	} else if m.fast.den != 0 {
		i = (m.fast.base + diff*m.fast.step) / m.fast.den
	} else {
		r := new(big.Rat).Mul(m.step, sec(diff).Rat())
		r.Add(r, m.base)
		var e error
		i, e = floor(r)
		if e != nil {
			return 0, e
		}
	}
	return max(m.first, min(i, m.last)), nil
}
func (p Plan) VisitVisualChunks(ctx context.Context, chunk int64, visit func(VisualInterval, int64, int64) error) error {
	if ctx == nil || visit == nil || chunk < 1 || chunk > 8192 || p.Frames < 0 || p.Frames > MaxFrames {
		return bad("chunk iterator bound")
	}
	for _, s := range p.Visuals {
		if s.OutputFirstFrame < 0 || s.OutputEndFrame <= s.OutputFirstFrame || s.OutputEndFrame > p.Frames {
			return bad("invalid sparse plan")
		}
		for at := s.OutputFirstFrame; at < s.OutputEndFrame; {
			if e := ctx.Err(); e != nil {
				return e
			}
			end := min(at+chunk, s.OutputEndFrame)
			if e := visit(s, at, end); e != nil {
				return e
			}
			at = end
		}
	}
	return nil
}

// DirectVisualCutPlan validates the unchanged single-layer direct video
// constraints; it does not pretend to support audio effects. Use AudioMixPlan
// as well when rendering an A/V project through the dedicated mixer.
func (d Document) DirectVisualCutPlan() (Plan, error) {
	p, e := d.Plan()
	if e != nil {
		return p, e
	}
	if p.Frames < 1 || len(p.Visuals) == 0 || len(p.Transitions) != 0 {
		return Plan{}, bad("empty direct timeline")
	}
	src := map[string]Source{}
	for _, s := range d.Sources {
		src[s.AssetID] = s
	}
	var cursor int64
	track := p.Visuals[0].TrackID
	for _, s := range p.Visuals {
		v := src[s.AssetID].Video
		if s.Still != nil || v == nil || s.Ramp != nil || s.Edit != nil || s.TrackID != track || s.OutputFirstFrame != cursor || s.Speed != one || v.Rotation != 0 || v.FirstPTSTicks != 0 || v.Width != p.Width || v.Height != p.Height || *v.FrameRate != p.FrameRate || !mul(s.SourceStart, *v.FrameRate).IsInt() || !mul(s.SourceEnd, *v.FrameRate).IsInt() || s.SourceEndFrame-s.SourceFirstFrame != s.OutputEndFrame-s.OutputFirstFrame {
			return Plan{}, bad("direct adapter requires contiguous one-layer exact-rate/geometry frame cuts")
		}
		cursor = s.OutputEndFrame
	}
	if cursor != p.Frames {
		return Plan{}, bad("direct adapter cannot synthesize blank output")
	}
	return p, nil
}
func (d Document) DirectCutPlan() (Plan, error) {
	p, e := d.DirectVisualCutPlan()
	if e != nil {
		return p, e
	}
	src := map[string]Source{}
	for _, s := range d.Sources {
		src[s.AssetID] = s
	}
	audio := append([]AudioInterval{}, p.Audio...)
	sort.Slice(audio, func(i, j int) bool { return audio[i].OutputStartSample < audio[j].OutputStartSample })
	var until int64
	for _, a := range audio {
		if a.Muted {
			continue
		}
		if a.OutputStartSample < until || src[a.AssetID].Audio.StartOffset != zero || a.GainMilliDB != 0 || a.PanPermille != 0 || a.FadeInSamples != 0 || a.FadeOutSamples != 0 || a.Spatial != nil {
			return Plan{}, bad("legacy direct adapter cannot mix overlapping, effected or nonzero-origin audio")
		}
		until = a.OutputEndSample
	}
	return p, nil
}
