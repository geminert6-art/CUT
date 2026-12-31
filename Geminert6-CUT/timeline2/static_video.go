package timeline2

// CropEdit specifies margins as millionths of the orientation-corrected source.
// For example, LeftPPM=250000 removes the left quarter the viewer sees, even if
// the file stores landscape pixels with a 90-degree display flag.
type CropEdit struct {
	LeftPPM   int `json:"leftPPM"`
	TopPPM    int `json:"topPPM"`
	RightPPM  int `json:"rightPPM"`
	BottomPPM int `json:"bottomPPM"`
}

// TransformEdit maps the cropped image into the output. Rotations are clockwise
// quarter turns. Translation is relative to the canvas, not the fitted image.
type TransformEdit struct {
	ScalePermille int `json:"scalePermille"`
	TranslateXPPM int `json:"translateXPPM"`
	TranslateYPPM int `json:"translateYPPM"`
	QuarterTurns  int `json:"quarterTurns"`
}

// ColorEdit works in display-encoded 8-bit BT.709 RGB. Zero brightness, unity
// contrast, and unity saturation leave every RGB value unchanged.
type ColorEdit struct {
	BrightnessPermille int `json:"brightnessPermille"`
	ContrastPermille   int `json:"contrastPermille"`
	SaturationPermille int `json:"saturationPermille"`
}

const pixelsPPM = 1_000_000
const maxRasterSide = 3840

func NeutralVideoEdit() VideoEdit { return VideoEdit{Fit: "contain", OpacityPermille: 1000} }

func inRange(x, lo, hi int) bool { return x >= lo && x <= hi }

func (e VideoEdit) validateStatic() error {
	if (e.Fit != "contain" && e.Fit != "cover") || !inRange(e.OpacityPermille, 0, 1000) {
		return bad("video fit must be contain/cover and opacity 0..1000")
	}
	if c := e.Crop; c != nil {
		if !inRange(c.LeftPPM, 0, pixelsPPM-1) || !inRange(c.TopPPM, 0, pixelsPPM-1) ||
			!inRange(c.RightPPM, 0, pixelsPPM-1) || !inRange(c.BottomPPM, 0, pixelsPPM-1) ||
			c.LeftPPM+c.RightPPM >= pixelsPPM || c.TopPPM+c.BottomPPM >= pixelsPPM {
			return bad("invalid oriented crop margins")
		}
	}
	if t := e.Transform; t != nil {
		if !inRange(t.ScalePermille, 250, 2000) || !inRange(t.TranslateXPPM, -pixelsPPM, pixelsPPM) ||
			!inRange(t.TranslateYPPM, -pixelsPPM, pixelsPPM) || !inRange(t.QuarterTurns, 0, 3) {
			return bad("invalid static video transform")
		}
	}
	if c := e.Color; c != nil {
		if !inRange(c.BrightnessPermille, -1000, 1000) || !inRange(c.ContrastPermille, 0, 2000) ||
			!inRange(c.SaturationPermille, 0, 2000) {
			return bad("invalid static video color")
		}
	}
	if e.LUT != nil && !e.LUT.Valid() {
		return bad("invalid pinned color LUT")
	}
	return e.validateMotionValues()
}

func (e VideoEdit) canonicalBlocks() bool {
	return (e.Crop == nil || *e.Crop != (CropEdit{})) &&
		(e.Transform == nil || *e.Transform != (TransformEdit{ScalePermille: 1000})) &&
		(e.Color == nil || *e.Color != (ColorEdit{ContrastPermille: 1000, SaturationPermille: 1000}))
}

// normalized detaches all three optional blocks. An omitted identity has the
// same document bytes as the pre-effects format. Zero opacity is not identity.
func (e VideoEdit) normalized() VideoEdit {
	if e.LUT != nil {
		l := *e.LUT
		e.LUT = &l
	}
	if e.Motion != nil {
		e.Motion = &MotionTrack{Keys: append([]MotionKey(nil), e.Motion.Keys...)}
	}
	if e.Crop != nil {
		c := *e.Crop
		e.Crop = nil
		if c != (CropEdit{}) {
			e.Crop = &c
		}
	}
	if e.Transform != nil {
		t := *e.Transform
		e.Transform = nil
		if t != (TransformEdit{ScalePermille: 1000}) {
			e.Transform = &t
		}
	}
	if e.Color != nil {
		c := *e.Color
		e.Color = nil
		if c != (ColorEdit{ContrastPermille: 1000, SaturationPermille: 1000}) {
			e.Color = &c
		}
	}
	return e
}

func (e VideoEdit) planEdit() *VideoEdit {
	n := e.normalized()
	if n == NeutralVideoEdit() {
		return nil
	}
	return &n
}

// VideoEdit returns an independent value, including for an old unedited plan.
func (s VisualInterval) VideoEdit() VideoEdit {
	if s.Edit == nil {
		return NeutralVideoEdit()
	}
	return s.Edit.normalized()
}

// SetVideo replaces the entire static video edit atomically. It refuses locked
// tracks, linked clips, audio clips and invalid visual values.
func SetVideo(clipID string, edit VideoEdit) Edit {
	e := edit.normalized()
	return func(d *Document) error {
		i, j, err := editableClip(d, clipID)
		if err != nil {
			return err
		}
		clip := &d.Tracks[i].Clips[j]
		if d.Tracks[i].Kind != "video" || clip.Video == nil {
			return bad("set-video requires a video clip")
		}
		if err := e.validateStatic(); err != nil {
			return err
		}
		n := e.normalized()
		clip.Video = &n
		return nil
	}
}

// PixelRect identifies half-open integer pixel edges. Destination may lie
// outside the canvas. Its size is virtual: a renderer should allocate and
// process only Visible, never the full scaled Destination.
type PixelRect struct {
	X      int `json:"x"`
	Y      int `json:"y"`
	Width  int `json:"width"`
	Height int `json:"height"`
}

type LayerGeometry struct {
	// Source is in coded pixels; no decoder auto-rotation is assumed.
	Source PixelRect `json:"source"`
	// QuarterTurns includes both the file display orientation and the user's turn.
	QuarterTurns int       `json:"quarterTurns"`
	Destination  PixelRect `json:"destination"`
	Visible      PixelRect `json:"visible"`
}

func roundedRatio(n, d int64) int64 {
	// All callers use positive d and bounded magnitudes checked before arithmetic.
	if n < 0 {
		return -((-n + d/2) / d)
	}
	return (n + d/2) / d
}

func floorHalf(n int) int {
	if n < 0 {
		return -((-n + 1) / 2)
	}
	return n / 2
}

func (e VideoEdit) Geometry(w, h, rotation, outW, outH int) (LayerGeometry, error) {
	if e.Motion != nil {
		return LayerGeometry{}, bad("evaluate motion before constructing raster geometry")
	}
	if err := e.validateStatic(); err != nil {
		return LayerGeometry{}, err
	}
	if !inRange(w, 1, maxRasterSide) || !inRange(h, 1, maxRasterSide) ||
		!inRange(outW, 1, maxRasterSide) || !inRange(outH, 1, maxRasterSide) ||
		!inRange(rotation, 0, 270) || rotation%90 != 0 {
		return LayerGeometry{}, bad("invalid source/canvas raster or orientation")
	}
	sourceTurns := rotation / 90
	ow, oh := w, h
	if sourceTurns%2 != 0 {
		ow, oh = oh, ow
	}
	orient := PixelRect{Width: ow, Height: oh}
	if c := e.Crop; c != nil {
		margin := func(dimension, ppm int) int {
			return int(roundedRatio(int64(dimension)*int64(ppm), pixelsPPM))
		}
		orient.X, orient.Y = margin(ow, c.LeftPPM), margin(oh, c.TopPPM)
		orient.Width -= orient.X + margin(ow, c.RightPPM)
		orient.Height -= orient.Y + margin(oh, c.BottomPPM)
		if orient.Width < 1 || orient.Height < 1 {
			return LayerGeometry{}, bad("crop removes every pixel")
		}
	}

	// Inverse the source metadata rotation on rect edges, not pixel centres.
	x, y, rw, rh := orient.X, orient.Y, orient.Width, orient.Height
	raw := orient
	switch sourceTurns {
	case 1:
		raw = PixelRect{y, h - x - rw, rh, rw}
	case 2:
		raw = PixelRect{w - x - rw, h - y - rh, rw, rh}
	case 3:
		raw = PixelRect{w - y - rh, x, rh, rw}
	}
	t := TransformEdit{ScalePermille: 1000}
	if e.Transform != nil {
		t = *e.Transform
	}
	if t.QuarterTurns%2 != 0 {
		rw, rh = rh, rw
	}
	n, den := int64(outW), int64(rw)
	// Width is limiting for contain iff outW/rw <= outH/rh; cover takes the max.
	widthSmaller := int64(outW)*int64(rh) < int64(outH)*int64(rw)
	if (e.Fit == "contain" && !widthSmaller) || (e.Fit == "cover" && widthSmaller) {
		n, den = int64(outH), int64(rh)
	}
	n *= int64(t.ScalePermille)
	den *= 1000
	dw := max(1, int(roundedRatio(int64(rw)*n, den)))
	dh := max(1, int(roundedRatio(int64(rh)*n, den)))
	dx := floorHalf(outW-dw) + int(roundedRatio(int64(outW)*int64(t.TranslateXPPM), pixelsPPM))
	dy := floorHalf(outH-dh) + int(roundedRatio(int64(outH)*int64(t.TranslateYPPM), pixelsPPM))
	dst := PixelRect{dx, dy, dw, dh}
	vx, vy := min(outW, max(0, dx)), min(outH, max(0, dy))
	vw, vh := min(outW, max(0, dx+dw))-vx, min(outH, max(0, dy+dh))-vy
	visible := PixelRect{vx, vy, vw, vh}
	if vw == 0 || vh == 0 {
		visible.Width, visible.Height = 0, 0
	}
	return LayerGeometry{Source: raw, QuarterTurns: (sourceTurns + t.QuarterTurns) % 4, Destination: dst, Visible: visible}, nil
}

// SourcePixel returns the coded source pixel covering the centre of a visible
// output pixel under nearest-neighbour sampling. No scaler surface is needed.
func (g LayerGeometry) SourcePixel(x, y int) (int, int, bool) {
	r, d, v := g.Source, g.Destination, g.Visible
	const maxSide = 2 * maxRasterSide * maxRasterSide
	if !inRange(x, 0, maxRasterSide-1) || !inRange(y, 0, maxRasterSide-1) ||
		!inRange(r.X, 0, maxRasterSide-1) || !inRange(r.Y, 0, maxRasterSide-1) ||
		!inRange(r.Width, 1, maxRasterSide-r.X) || !inRange(r.Height, 1, maxRasterSide-r.Y) ||
		!inRange(d.Width, 1, maxSide) || !inRange(d.Height, 1, maxSide) ||
		!inRange(d.X, -maxSide, maxSide) || !inRange(d.Y, -maxSide, maxSide) ||
		!inRange(v.X, 0, maxRasterSide) || !inRange(v.Y, 0, maxRasterSide) ||
		!inRange(v.Width, 1, maxRasterSide-v.X) || !inRange(v.Height, 1, maxRasterSide-v.Y) ||
		!inRange(g.QuarterTurns, 0, 3) ||
		x < v.X || y < v.Y || x >= v.X+v.Width || y >= v.Y+v.Height ||
		x < d.X || y < d.Y || x >= d.X+d.Width || y >= d.Y+d.Height {
		return 0, 0, false
	}
	rw, rh := r.Width, r.Height
	if g.QuarterTurns%2 != 0 {
		rw, rh = rh, rw
	}
	u := int(((2*int64(x-d.X) + 1) * int64(rw)) / (2 * int64(d.Width)))
	vv := int(((2*int64(y-d.Y) + 1) * int64(rh)) / (2 * int64(d.Height)))
	switch g.QuarterTurns {
	case 1:
		u, vv = vv, r.Height-1-u
	case 2:
		u, vv = r.Width-1-u, r.Height-1-vv
	case 3:
		u, vv = r.Width-1-vv, u
	}
	return r.X + u, r.Y + vv, true
}
