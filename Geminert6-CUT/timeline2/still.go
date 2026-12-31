package timeline2

// Still is metadata about one imported and independently validated raster.
// It is never a recorded video stream. AssetID and byte/digest evidence are
// bound by the host's immutable original receipt, not inferred from dimensions.
type Still struct {
	Format   string `json:"format"`
	Width    int    `json:"width"`
	Height   int    `json:"height"`
	HasAlpha bool   `json:"hasAlpha"` // any actual pixel alpha < 255
}

const StillHoldSeconds int64 = 30
const StillHoldRate int64 = 240
const StillHoldFrames int64 = StillHoldSeconds * StillHoldRate
const stillTimeBase int64 = 720000

func (s Still) Validate() error {
	if (s.Format != "png" && s.Format != "jpeg") || s.Width < 1 || s.Height < 1 || s.Width > 3840 || s.Height > 3840 || min(s.Width, s.Height) > 2160 || int64(s.Width)*int64(s.Height) > 3840*2160 || (s.Format == "jpeg" && s.HasAlpha) {
		return bad("unsupported still format, alpha, or raster; expected bounded PNG/JPEG")
	}
	return nil
}

// VirtualVideo provides an editing clock and raster descriptor only. Stream -1
// and the explicit sentinel codec/timing must never be passed to a recorded
// media decoder. A Source.Video containing this synthetic descriptor is invalid.
// The logical hold allows a 30-second source selection and exact 240Hz virtual
// ordinals, independent of a project's output rate or chosen clip duration.
func (s Still) VirtualVideo() (Video, error) {
	if err := s.Validate(); err != nil {
		return Video{}, err
	}
	fps := sec(StillHoldRate)
	return Video{Stream: -1, Codec: "still", Width: s.Width, Height: s.Height, Rotation: 0, Color: "bt709", BitDepth: 8, PixelAspect: one, TimeBase: Time{Numerator: 1, Denominator: stillTimeBase}, FirstPTSTicks: 0, DurationTicks: StillHoldSeconds * stillTimeBase, FrameCount: StillHoldFrames, Timing: "virtual-hold", FrameRate: &fps}, nil
}
func cloneStill(s *Still) *Still {
	if s == nil {
		return nil
	}
	v := *s
	return &v
}

// VisualDescriptor returns detached actual recorded video metadata or the
// explicitly classified virtual hold. Audio-only sources have no visual.
func (s Source) VisualDescriptor() (Video, error) {
	if s.Still != nil {
		if s.Video != nil || s.Audio != nil {
			return Video{}, bad("a still source cannot also declare a recorded video or audio stream")
		}
		return s.Still.VirtualVideo()
	}
	if s.Video == nil {
		return Video{}, bad("source has no visual")
	}
	v := *s.Video
	if err := v.validate(); err != nil {
		return Video{}, err
	}
	fps := *v.FrameRate
	v.FrameRate = &fps
	return v, nil
}
func NewStillSource(id string, s Still) (Source, error) {
	if !uuid.MatchString(id) {
		return Source{}, bad("invalid still asset identity")
	}
	if err := s.Validate(); err != nil {
		return Source{}, err
	}
	return Source{AssetID: id, Still: &s}, nil
}
func validateMappedVisual(interval VisualInterval, v Video) error {
	if interval.Still == nil {
		return v.validate()
	}
	expected, err := interval.Still.VirtualVideo()
	if err != nil {
		return err
	}
	if v.FrameRate == nil || *v.FrameRate != *expected.FrameRate {
		return bad("still virtual frame clock differs")
	}
	v.FrameRate = expected.FrameRate
	if v != expected {
		return bad("still editing descriptor differs from the explicit immutable raster hold")
	}
	return nil
}

// CoveredPixel carries independently graded unassociated RGB, native 8-bit
// image coverage, and authored/animated opacity. A recorded video sample is
// fully covered (255), and a position outside any source geometry is zero
// covered. Keeping these integer domains separate prevents double rounding.
type CoveredPixel struct {
	RGB             RGB8
	OpacityPermille int
	Coverage        uint8
}

// OverRGBA applies the existing grading operator, then blends actual image
// coverage times authored opacity. The product is not quantized to permille.
func (p PixelPipeline) OverRGBA(src RGB8, coverage uint8, below RGB8) RGB8 {
	if coverage == 0 || p.alpha == 0 {
		return below
	}
	if coverage == 255 {
		return p.Over(src, below)
	}
	grade := p.Grade(src)
	a := int64(coverage) * p.alpha
	const total int64 = 255 * 1000
	mix := func(s, d uint8) uint8 { return uint8((a*int64(s) + (total-a)*int64(d) + total/2) / total) }
	return RGB8{mix(grade.R, below.R), mix(grade.G, below.G), mix(grade.B, below.B)}
}

// OverRGBA composes both independently graded source samples as one paired
// group. Each weight multiplies clip opacity AND actual per-pixel image alpha;
// the final denominator is 255*1000*(overlapFrames-1). Only the final channel
// is rounded. Recorded-only transitions can still use the older Over method.
func (w CrossfadeWeights) OverRGBA(from, to CoveredPixel, below RGB8) RGB8 {
	if w.Denominator < 1 || w.Denominator >= MaxFrames || w.From < 0 || w.To < 0 || w.From > w.Denominator || w.To != w.Denominator-w.From || !inRange(from.OpacityPermille, 0, 1000) || !inRange(to.OpacityPermille, 0, 1000) {
		return below
	}
	a := w.From * int64(from.OpacityPermille) * int64(from.Coverage)
	b := w.To * int64(to.OpacityPermille) * int64(to.Coverage)
	total := 255 * 1000 * w.Denominator
	remaining := total - a - b
	mix := func(x, y, z uint8) uint8 {
		return uint8((a*int64(x) + b*int64(y) + remaining*int64(z) + total/2) / total)
	}
	return RGB8{mix(from.RGB.R, to.RGB.R, below.R), mix(from.RGB.G, to.RGB.G, below.G), mix(from.RGB.B, to.RGB.B, below.B)}
}
