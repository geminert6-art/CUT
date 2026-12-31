package streammedia

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"github.com/geminert6-art/cut/captions/raster"
	"github.com/geminert6-art/cut/captions/stylev2"
	"github.com/geminert6-art/cut/colorlut"
	"github.com/geminert6-art/cut/timeline"
	"github.com/geminert6-art/cut/timeline2"
	"image"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"time"
)

const (
	MaxProgramPreviewSourceBytes  int64 = 1 << 30
	MaxProgramPreviewDecodeFrames int64 = 24000
	MaxProgramPreviewDecodePixels int64 = 12_000_000_000
	MaxProgramPreviewPNGBytes     int64 = 40 << 20
	MaxProgramPreviewLayers             = 4
	ProgramPreviewTimeout               = 45 * time.Second
)

// ProgramPreviewOptions set explicit per-request admission. MaxAssetBytes is a
// cap per source; the hard source sum is also capped. MaxDecodedFrames is a
// conservative full-original decode bound, not simply the visible ordinal.
// Without width/height limits, render at the saved output canvas. A smaller
// preview is sampled only AFTER composing/captioning the exact full canvas.
type ProgramPreviewOptions struct {
	MaxAssetBytes, MaxDecodedFrames int64
	MaxWidth, MaxHeight             int
	StyledCaptions                  *DirectCaptionSpec
	LUTs                            map[string]*colorlut.LUT
}

// ProgramPreviewLayer binds each bottom-to-top contributing interval to the
// verified original bytes and an exact source frame index. No path is exposed.
// Transparent and offscreen intervals still retain their source proof.
type ProgramPreviewLayer struct {
	ClipID             string `json:"clipId"`
	AssetID            string `json:"assetId"`
	SourceFrame        int64  `json:"sourceFrame"`
	SourceSHA256       string `json:"sourceSha256"`
	SourceBytes        int64  `json:"sourceBytes"`
	Still              bool   `json:"still,omitempty"`
	LogicalHoldOrdinal int64  `json:"logicalHoldOrdinal,omitempty"`
}

type ProgramPreviewResult struct {
	PNG            []byte                `json:"-"`
	SHA256         string                `json:"sha256"`
	DocumentSHA256 string                `json:"documentSha256"`
	CaptionSHA256  string                `json:"captionSha256,omitempty"`
	FontSHA256     string                `json:"fontSha256,omitempty"`
	CaptionActive  bool                  `json:"captionActive"`
	Frame          int64                 `json:"frame"`
	Width          int                   `json:"width"`
	Height         int                   `json:"height"`
	CanvasWidth    int                   `json:"canvasWidth"`
	CanvasHeight   int                   `json:"canvasHeight"`
	Layers         []ProgramPreviewLayer `json:"layers"`
	DecodeFrames   int64                 `json:"decodeFrames"` // reserved full-source decoder work
}

type previewLayer struct {
	ordinal  int64
	index    int
	video    *timeline2.Video
	record   DirectAsset
	geometry timeline2.LayerGeometry
	pipeline timeline2.PixelPipeline
	grade    *colorlut.Grade
	still    *timeline2.Still
}

func previewHash(p []byte) string { s := sha256.Sum256(p); return hex.EncodeToString(s[:]) }

func previewCanvasSize(w, h, maxW, maxH int) (int, int, error) {
	if maxW == 0 && maxH == 0 {
		return w, h, nil
	}
	if maxW < 1 || maxH < 1 || maxW > 3840 || maxH > 3840 {
		return 0, 0, directFail("explicit preview dimensions must be 1..3840 or both zero")
	}
	// Integer aspect-fit without ever enlarging the full composed raster.
	nw, nh := w, h
	if nw > maxW {
		nw = maxW
		nh = max(1, (h*nw+w/2)/w)
	}
	if nh > maxH {
		nh = maxH
		nw = max(1, (w*nh+h/2)/h)
	}
	return nw, nh, nil
}

// PreviewProgramFrame is a synchronous, cancellable still-frame adapter. It
// never writes export files, uses a proxy, changes a project, or infers
// export/real-time playback qualification. Caller supplies app-private,
// authorized immutable source records and trusted absolute media tools, not
// paths or processing commands obtained from a web request.
func PreviewProgramFrame(ctx context.Context, t DirectTools, d timeline2.Document, records map[string]DirectAsset, ordinal int64, o ProgramPreviewOptions) (*ProgramPreviewResult, error) {
	if ctx == nil || !filepath.IsAbs(t.FFmpeg) || !filepath.IsAbs(t.FFprobe) || o.MaxAssetBytes < 1 || o.MaxDecodedFrames < 1 || o.MaxDecodedFrames > 12*timeline2.MaxFrames {
		return nil, directFail("explicit bounded preview tools and source budgets required")
	}
	ctx, cancel := context.WithTimeout(ctx, ProgramPreviewTimeout)
	defer cancel()
	if e := ctx.Err(); e != nil {
		return nil, e
	}
	if len(records) > timeline2.MaxSources || len(o.LUTs) > 64 {
		return nil, directFail("preview receipt count exceeds bounds")
	}
	// Canonical roundtrip owns the immutable document backing this preview and
	// its digest, independent of a later edit by the host.
	document, e := d.Bytes()
	if e != nil {
		return nil, e
	}
	d, e = timeline2.Parse(document)
	if e != nil {
		return nil, e
	}
	plan, e := d.PrepareStillComposition()
	if e != nil {
		return nil, e
	}
	p := plan.Timeline
	if p.FrameRate.Denominator != 1 || !QualifiedDirectRate(p.FrameRate.Numerator) || ordinal < 0 || ordinal >= p.Frames || p.Width < 1 || p.Height < 1 || int64(p.Width)*int64(p.Height) > 3840*2160 {
		return nil, directFail("preview needs one actual frame on the qualified integer SDR output grid")
	}
	exactDuration, e := timeline.Frames(p.Frames, p.FrameRate)
	if e != nil || exactDuration != d.Duration {
		return nil, directFail("preview duration must be on exact output frame grid")
	}
	w, h, e := previewCanvasSize(p.Width, p.Height, o.MaxWidth, o.MaxHeight)
	if e != nil {
		return nil, e
	}
	r := &ProgramPreviewResult{Frame: ordinal, DocumentSHA256: previewHash(document), Width: w, Height: h, CanvasWidth: p.Width, CanvasHeight: p.Height, Layers: []ProgramPreviewLayer{}}
	// Validate the entire overlap/event schedule before any active frame is
	// returned; unsupported transitions must never appear as hard cuts.
	var stack []int
	var transitions []timeline2.CompositionCrossfade
	e = p.VisitTransitionCompositionRuns(ctx, MaxProgramPreviewLayers, func(run timeline2.CompositionRun) error {
		if run.FirstFrame <= ordinal && ordinal < run.EndFrame {
			stack = append([]int(nil), run.Visuals...)
			transitions = append([]timeline2.CompositionCrossfade(nil), run.Crossfades...)
		}
		return nil
	})
	if e != nil {
		return nil, e
	}
	sources := make(map[string]timeline2.Source, len(d.Sources))
	for _, s := range d.Sources {
		sources[s.AssetID] = s
	}
	layers := make([]previewLayer, 0, len(stack))
	seen := map[string]bool{}
	var sourceBytes, decodePixels int64
	for _, i := range stack {
		x, s := p.Visuals[i], sources[p.Visuals[i].AssetID]
		v := s.Video
		if s.Still != nil {
			desc, e := s.VisualDescriptor()
			if e != nil {
				return nil, e
			}
			v = &desc
		}
		if s.Still == nil && (v == nil || s.Audio != nil || v.Stream != 0 || x.VideoStream != 0 || v.Rotation != 0 || v.FirstPTSTicks != 0 || v.FrameRate == nil || v.FrameRate.Denominator != 1 || !QualifiedDirectRate(v.FrameRate.Numerator) || v.Codec != "h264" || v.Color != "bt709" || v.BitDepth != 8 || v.Timing != "cfr" || v.PTSIndex != nil) {
			return nil, directFail("active preview source is not qualified zero-origin unrotated video-only SDR H264")
		}
		rec, ok := records[x.AssetID]
		if !ok || rec.Bytes < 1 || rec.Bytes > o.MaxAssetBytes || rec.Bytes > MaxProgramPreviewSourceBytes || !validDigest(rec.SHA256) || !filepath.IsAbs(rec.Path) || filepath.Clean(rec.Path) != rec.Path {
			return nil, directFail("verified preview original receipt unavailable")
		}
		// Two full verification decodes per distinct asset plus at most one
		// full decode for each active interval. A trim may still scan to EOF.
		frames := v.FrameCount
		if s.Still != nil {
			frames = 1
		}
		if !seen[x.AssetID] {
			seen[x.AssetID] = true
			sourceBytes += rec.Bytes
			frames += 2 * frames
		}
		r.DecodeFrames += frames
		decodePixels += frames * int64(v.Width) * int64(v.Height)
		if sourceBytes > MaxProgramPreviewSourceBytes || r.DecodeFrames > min(o.MaxDecodedFrames, MaxProgramPreviewDecodeFrames) || decodePixels > MaxProgramPreviewDecodePixels {
			return nil, directFail("preview exceeds bounded original decode/byte work")
		}
		f, e := plan.Layers[i].FrameMap.SourceAt(ordinal)
		if e != nil || f < x.SourceFirstFrame || f >= x.SourceEndFrame {
			return nil, directFail("preview frame mapping escaped selected source interval")
		}
		g, pix, e := plan.Layers[i].AtFrame(ordinal)
		if e != nil {
			return nil, e
		}
		var grade *colorlut.Grade
		if ref := x.VideoEdit().LUT; ref != nil {
			l := o.LUTs[ref.TransformSHA256]
			if l == nil || l.Verify(ref.SourceSHA256, ref.TransformSHA256) != nil || l.Info().Format != ref.Format || l.Info().OutputBits != ref.OutputBits {
				return nil, directFail("verified preview clip LUT unavailable or changed")
			}
			if ref.IntensityPermille > 0 {
				grade, e = l.Grade(ref.IntensityPermille)
				if e != nil {
					return nil, e
				}
			}
		}
		layers = append(layers, previewLayer{ordinal: f, index: i, video: v, record: rec, geometry: g, pipeline: pix, grade: grade, still: s.Still})
		proof := ProgramPreviewLayer{ClipID: x.ClipID, AssetID: x.AssetID, SourceFrame: f, SourceSHA256: rec.SHA256, SourceBytes: rec.Bytes}
		if s.Still != nil {
			proof.Still = true
			proof.LogicalHoldOrdinal = f
			proof.SourceFrame = 0
		}
		r.Layers = append(r.Layers, proof)
	}
	captions, e := admitPreviewCaptions(d, p, o.StyledCaptions)
	if e != nil {
		return nil, e
	}
	if captions != nil {
		r.CaptionSHA256 = captions.hash
		r.FontSHA256 = captions.face.Receipt.SHA256
	}
	// Verify source identity and actual presentation AND raw clock before
	// consuming any decoder output, then repeat the exact SHA and identity
	// postcondition before returning a PNG.
	prior := map[string]os.FileInfo{}
	for _, l := range layers {
		id := p.Visuals[l.index].AssetID
		if prior[id] != nil {
			continue
		}
		hash, info, e := digestOrdinary(ctx, l.record.Path, o.MaxAssetBytes)
		if e != nil || hash != l.record.SHA256 || info.Size() != l.record.Bytes {
			return nil, directFail("preview original digest or identity changed")
		}
		if l.still != nil {
			if _, e = DecodeSelectedStill(ctx, l.record, *l.still); e != nil {
				return nil, e
			}
		} else {
			for _, raw := range []bool{false, true} {
				if e = t.verify(ctx, l.record.Path, *l.video, raw); e != nil {
					if ctx.Err() != nil {
						return nil, ctx.Err()
					}
					return nil, fmt.Errorf("preview actual source clock proof: %w", e)
				}
			}
		}
		prior[id] = info
	}
	canvas := make([]byte, p.Width*p.Height*3)
	// Normal layers reuse one raster and mapping; a crossfade group requires
	// two live source rasters. Both remain bounded by the active layer cap.
	q := &compositeCursor{ow: p.Width, oh: p.Height}
	second := &compositeCursor{ow: p.Width, oh: p.Height}
	load := func(q *compositeCursor, l previewLayer) error {
		if e := ctx.Err(); e != nil {
			return e
		}
		q.still = nil
		if l.still != nil {
			im, e := DecodeSelectedStill(ctx, l.record, *l.still)
			if e != nil {
				return e
			}
			q.still = im
			q.sw, q.sh = l.video.Width, l.video.Height
			q.grade = l.grade
			q.geometryReady = false
			return q.pose(ctx, l.geometry, l.pipeline)
		}
		n := l.video.Width * l.video.Height * 3
		if cap(q.pix) < n {
			q.pix = make([]byte, n)
		} else {
			q.pix = q.pix[:n]
		}
		q.sw, q.sh = l.video.Width, l.video.Height
		q.grade = l.grade
		q.geometryReady = false
		if e := q.pose(ctx, l.geometry, l.pipeline); e != nil {
			return e
		}
		return decodePreviewPixelFrame(ctx, t, l.record.Path, l.video.Stream, l.ordinal, q.pix)
	}
	groups := map[int]timeline2.CompositionCrossfade{}
	for _, g := range transitions {
		groups[g.FromVisual] = g
	}
	for i := 0; i < len(layers); i++ {
		l := layers[i]
		if e = load(q, l); e != nil {
			return nil, e
		}
		if g, ok := groups[l.index]; ok {
			if i+1 >= len(layers) || layers[i+1].index != g.ToVisual {
				return nil, directFail("preview crossfade group differs")
			}
			i++
			if e = load(second, layers[i]); e != nil {
				return nil, e
			}
			weights, x := g.WeightsAt(ordinal)
			if x != nil {
				return nil, x
			}
			if e = paintCrossfade(ctx, q, second, canvas, p.Width, p.Height, weights); e != nil {
				return nil, e
			}
		} else if e = q.paint(ctx, canvas, p.Width); e != nil {
			return nil, e
		}
	}
	if captions != nil {
		rgba := make([]byte, p.Width*p.Height*4)
		rgbToRGBA(canvas, rgba)
		r.CaptionActive, e = newPainter(ctx, t, p, captions).paint(ordinal, rgba)
		if e != nil {
			return nil, e
		}
		if r.CaptionActive {
			rgbaToRGB(rgba, canvas)
		}
	}
	checked := map[string]bool{}
	for _, l := range layers {
		id := p.Visuals[l.index].AssetID
		if checked[id] {
			continue
		}
		checked[id] = true
		hash, info, e := digestOrdinary(ctx, l.record.Path, o.MaxAssetBytes)
		if e != nil || hash != l.record.SHA256 || !sameFile(prior[id], info) {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			return nil, directFail("preview original changed during decode")
		}
	}
	r.PNG, e = encodePreviewPNG(ctx, canvas, p.Width, p.Height, w, h)
	if e != nil {
		return nil, e
	}
	r.SHA256 = previewHash(r.PNG)
	if e = ctx.Err(); e != nil {
		return nil, e
	}
	return r, nil
}

func decodePreviewPixelFrame(ctx context.Context, t DirectTools, path string, stream int, ordinal int64, rgb []byte) error {
	filter := fmt.Sprintf("trim=start_frame=%d:end_frame=%d,scale=in_color_matrix=bt709:in_range=tv:out_range=pc,format=rgb24", ordinal, ordinal+1)
	f, e := openFrames(ctx, t, path, stream, filter, false)
	if e != nil {
		return e
	}
	defer f.abort()
	if _, e = io.ReadFull(f.rd, rgb); e != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return directFail("exact preview source frame missing")
	}
	if e = f.finish(); e != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return e
	}
	return ctx.Err()
}

// Unlike export admission, one still does not reserve caption work for every
// frame of the timeline. It still requires a fully validated canonical track,
// actual supported cue ranges/text and exact bundled licensed face. Only one
// active cue is rasterized after all video layers.
func admitPreviewCaptions(d timeline2.Document, p timeline2.Plan, s *DirectCaptionSpec) (*styledAdmission, error) {
	if s == nil {
		return nil, nil
	}
	pixels := int64(p.Width) * int64(p.Height)
	if s.MaxCues < 1 || s.MaxCues > 1024 || len(s.Track.Cues) < 1 || len(s.Track.Cues) > s.MaxCues || s.MaxPixelWork < 3*pixels || s.MaxPixelWork > 30_000_000_000 {
		return nil, directFail("bounded preview caption frame work required")
	}
	b, e := s.Track.CanonicalBytes(d.Duration)
	if e != nil {
		return nil, e
	}
	track, e := stylev2.Decode(b, d.Duration)
	if e != nil {
		return nil, e
	}
	for _, c := range track.Cues {
		if e = raster.CheckCueInput(c, p.Width, p.Height); e != nil {
			return nil, e
		}
		a, z, e := c.FrameRange(p.FrameRate, p.Frames)
		if e != nil || a >= z {
			return nil, directFail("preview caption cue has no displayed frame")
		}
	}
	if e = track.RequireQualifiedFonts(map[string]stylev2.FontReceipt{s.Face.ID: s.Face.Receipt}); e != nil {
		return nil, e
	}
	if s.Face.ID != raster.DejaVuID || len(s.Face.Bytes) != 759720 || s.Face.Receipt.SHA256 != raster.DejaVuSHA || s.Face.Receipt.License != raster.DejaVuLicense || previewHash(s.Face.Bytes) != raster.DejaVuSHA {
		return nil, directFail("preview requires the verified licensed bundled font")
	}
	face := s.Face
	face.Bytes = append([]byte(nil), face.Bytes...)
	return &styledAdmission{track: track, face: face, hash: previewHash(b), bytes: int(pixels * 4)}, nil
}

type previewPNGWriter struct {
	ctx context.Context
	w   *cappedWriter
}

func (w previewPNGWriter) Write(b []byte) (int, error) {
	if e := w.ctx.Err(); e != nil {
		return 0, e
	}
	return w.w.Write(b)
}
func encodePreviewPNG(ctx context.Context, rgb []byte, sw, sh, w, h int) ([]byte, error) {
	if sw < 1 || sh < 1 || sw > 3840 || sh > 3840 || sw*sh > 3840*2160 || len(rgb) != sw*sh*3 || w < 1 || h < 1 || w > sw || h > sh {
		return nil, directFail("invalid preview PNG geometry")
	}
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	if w == sw && h == sh {
		rgbToRGBA(rgb, img.Pix)
	} else {
		for y := 0; y < h; y++ {
			if e := ctx.Err(); e != nil {
				return nil, e
			}
			sy := min(sh-1, ((2*y+1)*sh)/(2*h))
			for x := 0; x < w; x++ {
				sx := min(sw-1, ((2*x+1)*sw)/(2*w))
				i, j := (sy*sw+sx)*3, y*img.Stride+x*4
				img.Pix[j], img.Pix[j+1], img.Pix[j+2], img.Pix[j+3] = rgb[i], rgb[i+1], rgb[i+2], 255
			}
		}
	}
	var out bytes.Buffer
	cap := &cappedWriter{w: &out, left: MaxProgramPreviewPNGBytes}
	enc := png.Encoder{CompressionLevel: png.BestSpeed}
	if e := enc.Encode(previewPNGWriter{ctx: ctx, w: cap}, img); e != nil {
		return nil, e
	}
	if e := ctx.Err(); e != nil {
		return nil, e
	}
	return out.Bytes(), nil
}
