package timeline2

import "encoding/hex"

// LUTEdit pins original bytes and interpreted transform, and controls blending
// in display-encoded RGB. The exact LUT file is stored separately.
type LUTEdit struct {
	SourceSHA256      string `json:"sourceSha256"`
	TransformSHA256   string `json:"transformSha256"`
	Format            string `json:"format"`
	OutputBits        int    `json:"outputBits,omitempty"`
	IntensityPermille int    `json:"intensityPermille"`
}

func lutHash(s string) bool {
	if len(s) != 64 {
		return false
	}
	b, e := hex.DecodeString(s)
	return e == nil && hex.EncodeToString(b) == s
}
func (l LUTEdit) Valid() bool {
	return lutHash(l.SourceSHA256) && lutHash(l.TransformSHA256) && inRange(l.IntensityPermille, 0, 1000) && ((l.Format == "cube" && l.OutputBits == 0) || (l.Format == "3dl" && inRange(l.OutputBits, 8, 16)))
}
