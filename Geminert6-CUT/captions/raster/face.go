package raster

import (
	_ "embed"
	"github.com/geminert6-art/cut/captions/stylev2"
)

// The original unmodified, redistributable DejaVu Sans face and its full
// license are bundled so the local renderer doesn't depend on an installed
// system font or accept arbitrary browser-supplied font paths.
//
//go:embed assets/DejaVuSans.ttf
var bundledFont []byte

func BundledFace() Face {
	return Face{ID: DejaVuID, Bytes: append([]byte(nil), bundledFont...), Receipt: stylev2.FontReceipt{SHA256: DejaVuSHA, License: DejaVuLicense, Qualified: true}}
}
