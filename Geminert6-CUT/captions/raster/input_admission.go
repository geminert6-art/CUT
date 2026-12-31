package raster

import (
	"errors"
	"github.com/geminert6-art/cut/captions/stylev2"
)

// CheckCueInput rejects known unsupported inputs without running FFmpeg.
// Actual glyph layout/pixel fidelity still have to pass at render time.
func CheckCueInput(c stylev2.Cue, width, height int) error {
	if width < 1 || height < 1 || width > 4096 || height > 4096 || int64(width)*int64(height) > 4096*2304 {
		return errors.New("raster: canvas exceeds UHD budget")
	}
	s := c.Style
	if s.FontID != DejaVuID || s.Position.Direction == "rtl" {
		return errors.New("raster: exact bundled LTR face required")
	}
	if _, e := cleanLines(c.Text); e != nil {
		return e
	}
	sz := max(1, coord(height, s.FontSizeBps))
	if sz > 384 {
		return errors.New("raster: font size exceeds qualification")
	}
	if s.Outline.Enabled && em(sz, s.Outline.WidthMilliEm) > 8 || s.Shadow.Enabled && em(sz, s.Shadow.BlurMilliEm) > 24 {
		return errors.New("raster: outline or blur exceeds qualification")
	}
	return nil
}
