package timeline2

// Still is metadata about one imported and independently validated raster.
// It is never a recorded video stream. AssetID and byte/digest evidence are
// bound by the host's immutable original receipt, not inferred from dimensions.
type Still struct {
	Format   string `json:"format"`
	Width    int    `json:"width"`
	Height   int    `json:"height"`
	HasAlpha bool   `json:"hasAlpha"`
}

const StillHoldSeconds int64 = 30
const StillHoldRate int64 = 240
const StillHoldFrames int64 = StillHoldSeconds * StillHoldRate
const stillTimeBase int64 = 720000

func (s Still) Validate() error {
	if (s.Format != "png" && s.Format != "jpeg") || s.Width < 1 || s.Height < 1 || s.Width > 3840 || s.Height > 3840 || int64(s.Width)*int64(s.Height) > 3840*2160 || (s.Format == "jpeg" && s.HasAlpha) {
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
