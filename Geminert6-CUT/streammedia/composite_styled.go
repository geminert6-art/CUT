package streammedia

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"github.com/geminert6-art/cut/captions/raster"
	"github.com/geminert6-art/cut/timeline2"
	"io"
	"os"
)

type captionSpan struct{ first, end int64 }
type compositeCaptionAdmission struct {
	style  *styledAdmission
	spans  []captionSpan
	active int64
}

func admitCompositeCaptions(d timeline2.Document, p timeline2.Plan, s *DirectCaptionSpec) (*compositeCaptionAdmission, error) {
	style, err := admitStyled(d, p, s)
	if err != nil {
		return nil, err
	}
	if style == nil {
		return nil, directFail("missing caption style admission")
	}
	a := &compositeCaptionAdmission{style: style}
	var prior int64
	for _, cue := range style.track.Cues {
		if err := raster.CheckCueInput(cue, p.Width, p.Height); err != nil {
			return nil, err
		}
		first, end, err := cue.FrameRange(p.FrameRate, p.Frames)
		if err != nil || first < prior || end <= first || end > p.Frames {
			return nil, directFail("invalid composite caption frame spans")
		}
		a.spans = append(a.spans, captionSpan{first, end})
		a.active += end - first
		prior = end
	}
	if a.active < 1 || a.active > p.Frames {
		return nil, directFail("composite caption active frame count differs")
	}
	return a, nil
}
func captionActive(spans []captionSpan, index *int, frame int64) bool {
	for *index < len(spans) {
		s := spans[*index]
		if frame < s.first {
			return false
		}
		if frame < s.end {
			return true
		}
		(*index)++
	}
	return false
}
func rgbToRGBA(src, dst []byte) {
	for i, j := 0, 0; i < len(src); i, j = i+3, j+4 {
		dst[j], dst[j+1], dst[j+2], dst[j+3] = src[i], src[i+1], src[i+2], 255
	}
}
func rgbaToRGB(src, dst []byte) {
	for i, j := 0, 0; i < len(dst); i, j = i+3, j+4 {
		dst[i], dst[i+1], dst[i+2] = src[j], src[j+1], src[j+2]
	}
}

// Paint after all source layers, including black intervals. Only the
// unpainted active frames require a separate base reference, so sparse
// subtitles do not double the entire RGB verification spool.
type compositeCaptionPainter struct {
	exact  *captionPainter
	spans  []captionSpan
	index  int
	active int64
	rgba   []byte
	base   io.Writer
}

func makeCompositeCaptionPainter(ctx context.Context, t DirectTools, p timeline2.Plan, a *compositeCaptionAdmission, base io.Writer) *compositeCaptionPainter {
	return &compositeCaptionPainter{exact: newPainter(ctx, t, p, a.style), spans: a.spans, rgba: make([]byte, a.style.bytes), base: base}
}
func (c *compositeCaptionPainter) paint(frame int64, canvas []byte) error {
	if !captionActive(c.spans, &c.index, frame) {
		return nil
	}
	if len(canvas)*4 != len(c.rgba)*3 {
		return directFail("composition/caption raster mismatch")
	}
	if err := writeComplete(c.base, canvas); err != nil {
		return err
	}
	rgbToRGBA(canvas, c.rgba)
	on, err := c.exact.paint(frame, c.rgba)
	if err != nil {
		return err
	}
	if !on {
		return directFail("active composite caption was not painted")
	}
	rgbaToRGB(c.rgba, canvas)
	c.active++
	return nil
}

func exactReferenceEOF(r io.Reader) error {
	var z [1]byte
	n, err := r.Read(z[:])
	if n != 0 || err != io.EOF {
		return directFail("extra or unread verification reference bytes")
	}
	return nil
}
func verifyCompositeStyled(ctx context.Context, t DirectTools, reference, basePath, out string, p timeline2.Plan, a *compositeCaptionAdmission, raw bool, progress func(string, int64, int64)) (DirectCaptionEvidence, error) {
	var z DirectCaptionEvidence
	ref, err := os.Open(reference)
	if err != nil {
		return z, err
	}
	defer ref.Close()
	base, err := os.Open(basePath)
	if err != nil {
		return z, err
	}
	defer base.Close()
	got, err := openRGBAFrames(ctx, t, out, 0, "", raw)
	if err != nil {
		return z, err
	}
	defer got.abort()
	n := p.Width * p.Height
	rgb, expected, original, decoded := make([]byte, n*3), make([]byte, n*4), make([]byte, n*4), make([]byte, n*4)
	h1, h2 := sha256.New(), sha256.New()
	var index int
	var active, visible, changed int64
	for f := int64(0); f < p.Frames; f++ {
		if err := ctx.Err(); err != nil {
			return z, err
		}
		if _, err := io.ReadFull(ref, rgb); err != nil {
			return z, directFail("styled composite reference frame missing")
		}
		rgbToRGBA(rgb, expected)
		on := captionActive(a.spans, &index, f)
		var pre []byte
		if on {
			if _, err := io.ReadFull(base, rgb); err != nil {
				return z, directFail("unstyled composition reference frame missing")
			}
			rgbToRGBA(rgb, original)
			pre = original
			active++
		} else {
			pre = expected
		}
		if _, err := io.ReadFull(got.rd, decoded); err != nil {
			return z, directFail("styled composition decoded frame missing")
		}
		strong, wasVisible, err := compareStyledFrame(pre, expected, decoded, on)
		if err != nil {
			return z, err
		}
		changed += strong
		if wasVisible {
			visible++
		}
		h1.Write(expected)
		h2.Write(decoded)
		if progress != nil && ((f+1)%30 == 0 || f+1 == p.Frames) {
			phase := "verify-composite-caption-presented"
			if raw {
				phase = "verify-composite-caption-stored"
			}
			progress(phase, f+1, p.Frames)
		}
	}
	if active != a.active {
		return z, directFail("verified composite caption active frame count differs")
	}
	if err = exactReferenceEOF(ref); err != nil {
		return z, err
	}
	if err = exactReferenceEOF(base); err != nil {
		return z, err
	}
	if err = got.finish(); err != nil {
		return z, err
	}
	return DirectCaptionEvidence{TrackSHA256: a.style.hash, FontSHA256: a.style.face.Receipt.SHA256, Frames: p.Frames, ActiveFrames: active, VisibleFrames: visible, StrongChangedPixels: changed, ReferenceRGBA: hex.EncodeToString(h1.Sum(nil)), DecodedRGBA: hex.EncodeToString(h2.Sum(nil))}, ctx.Err()
}
