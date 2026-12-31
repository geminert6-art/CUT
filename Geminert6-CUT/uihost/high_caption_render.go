package main

import (
	"errors"

	"github.com/geminert6-art/cut/captions/raster"
	"github.com/geminert6-art/cut/captions/stylev2"
	"github.com/geminert6-art/cut/streammedia"
	"github.com/geminert6-art/cut/timeline2"
)

const highStyledCues = 1024
const highStyledPixelWork int64 = 30_000_000_000

type highStyledProof struct {
	TrackSHA256         string `json:"trackSha256"`
	FontSHA256          string `json:"fontSha256"`
	Frames              int64  `json:"frames"`
	ActiveFrames        int64  `json:"activeFrames"`
	VisibleFrames       int64  `json:"visibleFrames"`
	StrongChangedPixels int64  `json:"strongChangedPixels"`
	ReferenceRGBA       string `json:"referenceRgbaSha256"`
	DecodedRGBA         string `json:"decodedRgbaSha256"`
}

func highStyledSpec(pin highCaptionPin, plan timeline2.Plan) (*streammedia.DirectCaptionSpec, int64, error) {
	if pin.Cues == 0 {
		return nil, 0, nil
	}
	if pin.Cues > highStyledCues {
		return nil, 0, errors.New("styled export currently supports at most 1024 cues; the saved track is unchanged")
	}
	pixels := int64(plan.Width) * int64(plan.Height)
	if pixels <= 0 || pixels > 4096*2304 || plan.Frames <= 0 || plan.Frames > highStyledPixelWork/(3*pixels) {
		return nil, 0, errors.New("this captioned export exceeds the verified pixel-work budget; no cue was omitted")
	}
	if digestBytes(pin.TrackJSON) != pin.TrackSHA256 {
		return nil, 0, errors.New("saved caption receipt changed")
	}
	tr, e := stylev2.Decode(pin.TrackJSON, pin.Duration)
	if e != nil {
		return nil, 0, e
	}
	face := raster.BundledFace()
	if digestBytes(face.Bytes) != raster.DejaVuSHA {
		return nil, 0, errors.New("bundled licensed face differs")
	}
	if e = tr.RequireQualifiedFonts(map[string]stylev2.FontReceipt{face.ID: face.Receipt}); e != nil {
		return nil, 0, e
	}
	var n int64
	for _, c := range tr.Cues {
		if e = raster.CheckCueInput(c, plan.Width, plan.Height); e != nil {
			return nil, 0, e
		}
		a, b, e := c.FrameRange(plan.FrameRate, plan.Frames)
		if e != nil || a >= b {
			return nil, 0, errors.New("a saved cue occupies no output frames; adjust its exact timing before rendering")
		}
		n += b - a
	}
	return &streammedia.DirectCaptionSpec{Track: tr, Face: face, MaxCues: highStyledCues, MaxPixelWork: highStyledPixelWork}, n, nil
}

// The admission cache contains only a boolean/message for one scoped revision;
// it does not keep the font, bytes or a second copy of each track.
type highCaptionAdmission struct{ revision, caption, reason string }

func (p *highProject) captionRenderReason(s highCaptionSummary, plan timeline2.Plan) string {
	if s.Cues == 0 {
		return ""
	}
	a := p.captionAdmission
	if a.revision == s.RevisionID && a.caption == s.CaptionRevisionID {
		return a.reason
	}
	snap, e := p.Captions.Snapshot(s.RevisionID, s.Duration)
	if e == nil {
		_, _, e = highStyledSpec(snap, plan)
	}
	why := ""
	if e != nil {
		why = e.Error()
	}
	p.captionAdmission = highCaptionAdmission{s.RevisionID, s.CaptionRevisionID, why}
	return why
}
func highVerifyStyled(out *streammedia.DirectResult, j *highRender) (*highStyledProof, error) {
	if out == nil {
		return nil, errors.New("no renderer result")
	}
	z := out.Styled
	if j.CaptionPin.Cues == 0 {
		if z != nil {
			return nil, errors.New("unexpected styled receipt on captionless scope")
		}
		return nil, nil
	}
	if z == nil || z.TrackSHA256 != j.CaptionPin.TrackSHA256 || z.FontSHA256 != raster.DejaVuSHA || z.Frames != out.Frames ||
		z.ActiveFrames != j.CaptionActiveFrames || z.ActiveFrames <= 0 || z.VisibleFrames < 0 || z.VisibleFrames > z.ActiveFrames ||
		z.StrongChangedPixels < 0 || !hexDigest.MatchString(z.ReferenceRGBA) || !hexDigest.MatchString(z.DecodedRGBA) {
		return nil, errors.New("styled caption export lacked matching pinned per-frame verification")
	}
	return &highStyledProof{z.TrackSHA256, z.FontSHA256, z.Frames, z.ActiveFrames, z.VisibleFrames, z.StrongChangedPixels, z.ReferenceRGBA, z.DecodedRGBA}, nil
}
