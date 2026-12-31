package streammedia

import (
	"context"
	"fmt"
	"github.com/geminert6-art/cut/colorlut"
	"github.com/geminert6-art/cut/stillmedia"
	"github.com/geminert6-art/cut/timeline"
	"github.com/geminert6-art/cut/timeline2"
	"io"
	"math"
	"os"
	"path/filepath"
	"runtime"
)

const (
	MaxCompositeFrames       int64 = 30 * 30 // initial 720p30 software qualification, not direct-render ceiling
	MaxCompositeLayers             = 4
	MaxCompositeLayerPixels  int64 = 1_200_000_000
	minCompositeEncodedSpool int64 = 1 << 20
)

type CompositeAdmission struct {
	grades                                                   map[int]*colorlut.Grade
	Composition                                              timeline2.CompositionPlan
	ReferenceBytes, ReservedBytes, DecodeFrames, LayerPixels int64
	SourceIDs                                                []string
	// Only active caption frames require the underlying, unpainted reference.
	CaptionReferenceBytes, CaptionActiveFrames int64
	captions                                   *compositeCaptionAdmission
}

// AdmitCompositeVideo describes a separate, bounded, silent composition
// profile. A broader editable timeline is never evidence of export support.
func AdmitCompositeVideo(d timeline2.Document, o DirectOptions) (CompositeAdmission, error) {
	var a CompositeAdmission
	if o.MaxAssetBytes < 1 || o.MaxSpoolBytes < 1 || o.MaxOutputBytes < 1 || o.MaxSpoolBytes > math.MaxInt64-o.MaxOutputBytes ||
		o.MaxFrames < 1 || o.MaxFrames > timeline2.MaxFrames || o.MaxClips < 1 || o.MaxClips > 64 ||
		o.MaxDecodedFrames < 1 || o.MaxDecodedFrames > 12*timeline2.MaxFrames {
		return a, directFail("explicit bounded silent composition budget required")
	}
	for _, t := range d.Tracks {
		if t.Kind == "audio" && len(t.Clips) > 0 {
			return a, directFail("composition cannot discard audio edits, including muted clips")
		}
	}
	p, err := d.PrepareAnimatedComposition()
	if err != nil {
		return a, err
	}
	s := p.Timeline
	if s.FrameRate != (timeline2.Time{Numerator: 30, Denominator: 1}) || !((s.Width == 1280 && s.Height == 720) || (s.Width == 720 && s.Height == 1280)) ||
		s.Frames < 1 || s.Frames > min(o.MaxFrames, MaxCompositeFrames) || len(s.Placements) > o.MaxClips || len(s.Visuals) == 0 || len(s.Audio) != 0 {
		return a, directFail("composition supports up to 30 seconds of 720p30 silent video")
	}
	dur, err := timeline.Frames(s.Frames, s.FrameRate)
	if err != nil || dur != d.Duration {
		return a, directFail("composition duration must lie on exact output frame grid")
	}
	byID := map[string]*timeline2.Video{}
	for _, source := range d.Sources {
		if source.Audio != nil || source.Video == nil {
			return a, directFail("composite source catalog must contain only silent originals")
		}
		v := source.Video
		if v.Stream != 0 || v.Rotation != 0 || v.FirstPTSTicks != 0 || v.Width > 1920 || v.Height > 1920 ||
			v.Width*v.Height > 1920*1080 || v.FrameRate.Denominator != 1 || !QualifiedDirectRate(v.FrameRate.Numerator) {
			return a, directFail("composition source outside qualified zero-origin, unrotated, up-to-1080p integer CFR original")
		}
		byID[source.AssetID] = v
	}
	a.ReferenceBytes = s.Frames * int64(s.Width*s.Height*3)
	a.ReservedBytes = o.MaxSpoolBytes + o.MaxOutputBytes
	a.DecodeFrames = s.Frames * 4 // storage/presentation metadata/pixel decode proof
	if o.StyledCaptions != nil {
		a.captions, err = admitCompositeCaptions(d, s, o.StyledCaptions)
		if err != nil {
			return CompositeAdmission{}, err
		}
		a.CaptionActiveFrames = a.captions.active
		a.CaptionReferenceBytes = a.CaptionActiveFrames * int64(s.Width*s.Height*3)
		if a.ReservedBytes > math.MaxInt64-StyledCaptionScratch {
			return CompositeAdmission{}, directFail("styled composition storage reservation overflow")
		}
		a.ReservedBytes += StyledCaptionScratch
		a.DecodeFrames += 2 * s.Frames // independent raw/presented caption RGB readback
	}
	if a.ReferenceBytes+a.CaptionReferenceBytes > o.MaxSpoolBytes-minCompositeEncodedSpool {
		return CompositeAdmission{}, directFail("RGB verification reference exceeds spool budget")
	}
	seen := map[string]bool{}
	a.grades = map[int]*colorlut.Grade{}
	for i, x := range s.Visuals {
		if ref := x.VideoEdit().LUT; ref != nil {
			l := o.LUTs[ref.TransformSHA256]
			if l == nil || l.Verify(ref.SourceSHA256, ref.TransformSHA256) != nil || l.Info().Format != ref.Format || l.Info().OutputBits != ref.OutputBits {
				return CompositeAdmission{}, directFail("verified clip LUT unavailable or changed")
			}
			g, e := l.Grade(ref.IntensityPermille)
			if e != nil {
				return CompositeAdmission{}, e
			}
			if ref.IntensityPermille > 0 {
				a.grades[i] = g
			}
		}
		v := byID[x.AssetID]
		// The decoder may scan full original even when a filter trims it.
		a.DecodeFrames += v.FrameCount
		if !seen[x.AssetID] {
			seen[x.AssetID] = true
			a.SourceIDs = append(a.SourceIDs, x.AssetID)
			a.DecodeFrames += 2 * v.FrameCount
		}
		if a.DecodeFrames > o.MaxDecodedFrames {
			return CompositeAdmission{}, directFail("composition source decode-work budget exceeded")
		}
		vis := p.Layers[i].Geometry.Visible
		pixels := int64(vis.Width) * int64(vis.Height)
		if p.Layers[i].HasMotion() {
			// The first pose does not bound later scale/position. Conservatively
			// reserve the whole canvas for each animated displayed frame.
			pixels = int64(s.Width) * int64(s.Height)
		}
		a.LayerPixels += pixels * (x.OutputEndFrame - x.OutputFirstFrame)
		if a.LayerPixels > MaxCompositeLayerPixels {
			return CompositeAdmission{}, directFail("software composition exceeds bounded visible pixel-work limit")
		}
	}
	err = s.VisitCompositionRuns(context.Background(), MaxCompositeLayers, func(timeline2.CompositionRun) error { return nil })
	if err != nil {
		return CompositeAdmission{}, err
	}
	a.Composition = p
	return a, nil
}

type compositeCursor struct {
	pipe                     *framePipe
	index, last              int64
	pix                      []byte
	mapping                  []int32
	geometry                 timeline2.LayerGeometry
	pixels                   timeline2.PixelPipeline
	opaqueUngraded, identity bool
	geometryReady            bool
	grade                    *colorlut.Grade
	still                    *stillmedia.Image
	sw, sh, ow, oh           int
}

func (q *compositeCursor) pose(ctx context.Context, g timeline2.LayerGeometry, p timeline2.PixelPipeline) error {
	opaque := p.OpaqueUngraded()
	identity := q.still == nil && q.grade == nil && opaque && g.QuarterTurns == 0 && g.Source == (timeline2.PixelRect{X: 0, Y: 0, Width: q.ow, Height: q.oh}) && g.Destination == g.Source && g.Visible == g.Destination && q.sw == q.ow && q.sh == q.oh
	need := 0
	if !identity && !p.Transparent() {
		need = g.Visible.Width * g.Visible.Height
	}
	if !q.geometryReady || q.geometry != g || len(q.mapping) != need {
		if cap(q.mapping) >= need {
			q.mapping = q.mapping[:need]
		} else {
			q.mapping = make([]int32, need)
		}
		if need > 0 {
			for y := 0; y < g.Visible.Height; y++ {
				if err := ctx.Err(); err != nil {
					return err
				}
				for x := 0; x < g.Visible.Width; x++ {
					sx, sy, ok := g.SourcePixel(g.Visible.X+x, g.Visible.Y+y)
					if !ok || sx < 0 || sx >= q.sw || sy < 0 || sy >= q.sh {
						return directFail("composition geometry escaped coded raster")
					}
					q.mapping[y*g.Visible.Width+x] = int32((sy*q.sw + sx) * 3)
				}
			}
		}
	}
	q.geometry, q.pixels, q.opaqueUngraded, q.identity, q.geometryReady = g, p, opaque, identity, true
	return nil
}

func openCompositeCursor(ctx context.Context, t DirectTools, s timeline2.VisualInterval, layer timeline2.PreparedLayer, v *timeline2.Video, asset DirectAsset, w, h int, grade *colorlut.Grade) (*compositeCursor, error) {
	q := &compositeCursor{index: s.SourceFirstFrame - 1, last: s.SourceEndFrame - 1, sw: v.Width, sh: v.Height, ow: w, oh: h, grade: grade}
	if s.Still != nil {
		im, e := DecodeSelectedStill(ctx, asset, *s.Still)
		if e != nil {
			return nil, e
		}
		q.still = im
	} else {
		q.pix = make([]byte, v.Width*v.Height*3)
	}
	if err := q.pose(ctx, layer.Geometry, layer.Pixels); err != nil {
		return nil, err
	}
	if q.still != nil {
		return q, nil
	}
	filter := fmt.Sprintf("trim=start_frame=%d:end_frame=%d,scale=in_color_matrix=bt709:in_range=tv:out_range=pc,format=rgb24", s.SourceFirstFrame, s.SourceEndFrame)
	var err error
	q.pipe, err = openFrames(ctx, t, asset.Path, s.VideoStream, filter, false)
	if err != nil {
		return nil, err
	}
	return q, nil
}
func (q *compositeCursor) advance(ctx context.Context, n int64) error {
	if n < q.index || n > q.last || n < 0 {
		return directFail("nonmonotonic composition source cursor")
	}
	if q.still != nil {
		q.index = n
		return ctx.Err()
	}
	for q.index < n {
		if err := ctx.Err(); err != nil {
			return err
		}
		if _, err := io.ReadFull(q.pipe.rd, q.pix); err != nil {
			return directFail("composition source decoder frame missing")
		}
		q.index++
	}
	return nil
}
func (q *compositeCursor) closeExact(ctx context.Context) error {
	if err := q.advance(ctx, q.last); err != nil {
		return err
	}
	if q.still != nil {
		return ctx.Err()
	}
	err := q.pipe.finish()
	if err == nil {
		q.pipe = nil
	}
	return err
}
func (q *compositeCursor) paint(ctx context.Context, dst []byte, w int) error {
	if q.identity {
		copy(dst, q.pix)
		return ctx.Err()
	}
	r := q.geometry.Visible
	if len(q.mapping) == 0 {
		return ctx.Err()
	} // fully offscreen or intentionally transparent
	for y := 0; y < r.Height; y++ {
		if err := ctx.Err(); err != nil {
			return err
		}
		base := ((y+r.Y)*w + r.X) * 3
		for x := 0; x < r.Width; x++ {
			from := int(q.mapping[y*r.Width+x])
			to := base + x*3
			if q.still != nil {
				p := q.sample(r.X+x, r.Y+y)
				out := (timeline2.CrossfadeWeights{From: 1, To: 0, Denominator: 1}).OverRGBA(p, timeline2.CoveredPixel{}, timeline2.RGB8{R: dst[to], G: dst[to+1], B: dst[to+2]})
				dst[to], dst[to+1], dst[to+2] = out.R, out.G, out.B
			} else if q.opaqueUngraded && q.grade == nil {
				copy(dst[to:to+3], q.pix[from:from+3])
			} else {
				r, g, b := q.pix[from], q.pix[from+1], q.pix[from+2]
				if q.grade != nil {
					r, g, b = q.grade.RGB8(r, g, b)
				}
				out := q.pixels.Over(timeline2.RGB8{R: r, G: g, B: b}, timeline2.RGB8{R: dst[to], G: dst[to+1], B: dst[to+2]})
				dst[to], dst[to+1], dst[to+2] = out.R, out.G, out.B
			}
		}
	}
	return nil
}

// A transition is one premultiplied crossfade group, not two independent
// alpha-over operations. Each clip is graded separately; uncovered pixels
// are transparent so lower tracks survive throughout the dissolve.
func (q *compositeCursor) sample(x, y int) timeline2.CoveredPixel {
	if q.pixels.Transparent() {
		return timeline2.CoveredPixel{}
	}
	g := q.geometry.Visible
	if x < g.X || y < g.Y || x >= g.X+g.Width || y >= g.Y+g.Height {
		return timeline2.CoveredPixel{}
	}
	var at int
	if q.identity {
		at = (y*q.ow + x) * 3
	} else {
		if len(q.mapping) == 0 {
			return timeline2.CoveredPixel{}
		}
		at = int(q.mapping[(y-g.Y)*g.Width+x-g.X])
	}
	var r, bg, b uint8
	coverage := uint8(255)
	if q.still != nil {
		var a uint8
		var ok bool
		n := at / 3
		r, bg, b, a, ok = q.still.RGBA8(n%q.sw, n/q.sw)
		if !ok {
			return timeline2.CoveredPixel{}
		}
		coverage = a
	} else {
		r, bg, b = q.pix[at], q.pix[at+1], q.pix[at+2]
	}
	if q.grade != nil {
		r, bg, b = q.grade.RGB8(r, bg, b)
	}
	return timeline2.CoveredPixel{RGB: q.pixels.Grade(timeline2.RGB8{R: r, G: bg, B: b}), OpacityPermille: q.pixels.AlphaPermille(), Coverage: coverage}
}
func paintCrossfade(ctx context.Context, a, b *compositeCursor, dst []byte, w, h int, weights timeline2.CrossfadeWeights) error {
	if a == nil || b == nil || len(dst) != w*h*3 {
		return directFail("crossfade layer unavailable")
	}
	for y := 0; y < h; y++ {
		if e := ctx.Err(); e != nil {
			return e
		}
		for x := 0; x < w; x++ {
			i := (y*w + x) * 3
			v := weights.OverRGBA(a.sample(x, y), b.sample(x, y), timeline2.RGB8{R: dst[i], G: dst[i+1], B: dst[i+2]})
			dst[i], dst[i+1], dst[i+2] = v.R, v.G, v.B
		}
	}
	return nil
}
func writeComplete(w io.Writer, b []byte) error {
	n, err := w.Write(b)
	if err == nil && n != len(b) {
		err = io.ErrShortWrite
	}
	return err
}

// The caller owns a bounded reference file. Only the active layer decoders,
// their one decoded frame each, their spatial lookup tables, and one output
// raster are kept live. No project-sized memory allocation is made.
func writeCompositeReference(ctx context.Context, t DirectTools, a CompositeAdmission, sources map[string]*timeline2.Video, records map[string]DirectAsset, out, captionBase io.Writer, progress func(string, int64, int64)) error {
	p := a.Composition
	s := p.Timeline
	canvas := make([]byte, s.Width*s.Height*3)
	var styled *compositeCaptionPainter
	if a.captions != nil {
		if captionBase == nil {
			return directFail("missing underlying caption reference")
		}
		styled = makeCompositeCaptionPainter(ctx, t, s, a.captions, captionBase)
	} else if captionBase != nil {
		return directFail("unexpected underlying caption reference")
	}
	active := map[int]*compositeCursor{}
	defer func() {
		for _, q := range active {
			if q.pipe != nil {
				q.pipe.abort()
			}
		}
	}()
	done := int64(0)
	err := s.VisitTransitionCompositionRuns(ctx, MaxCompositeLayers, func(run timeline2.CompositionRun) error {
		next := map[int]bool{}
		for _, i := range run.Visuals {
			next[i] = true
		}
		for i, q := range active {
			if !next[i] {
				if err := q.closeExact(ctx); err != nil {
					return err
				}
				delete(active, i)
			}
		}
		for _, i := range run.Visuals {
			if active[i] != nil {
				continue
			}
			v := s.Visuals[i]
			q, err := openCompositeCursor(ctx, t, v, p.Layers[i], sources[v.AssetID], records[v.AssetID], s.Width, s.Height, a.grades[i])
			if err != nil {
				return err
			}
			active[i] = q
		}
		groups := map[int]timeline2.CompositionCrossfade{}
		skip := map[int]bool{}
		for _, g := range run.Crossfades {
			groups[g.FromVisual] = g
			skip[g.ToVisual] = true
		}
		for f := run.FirstFrame; f < run.EndFrame; f++ {
			if err := ctx.Err(); err != nil {
				return err
			}
			clear(canvas)
			for _, i := range run.Visuals {
				src, err := p.Layers[i].FrameMap.SourceAt(f)
				if err != nil {
					return err
				}
				q := active[i]
				if err = q.advance(ctx, src); err != nil {
					return err
				}
				if p.Layers[i].HasMotion() {
					g, pix, e := p.Layers[i].AtFrame(f)
					if e != nil {
						return e
					}
					if e = q.pose(ctx, g, pix); e != nil {
						return e
					}
				}
			}
			for _, i := range run.Visuals {
				if skip[i] {
					continue
				}
				if g, ok := groups[i]; ok {
					w, e := g.WeightsAt(f)
					if e != nil {
						return e
					}
					if e = paintCrossfade(ctx, active[g.FromVisual], active[g.ToVisual], canvas, s.Width, s.Height, w); e != nil {
						return e
					}
				} else if err := active[i].paint(ctx, canvas, s.Width); err != nil {
					return err
				}
			}
			if styled != nil {
				if err := styled.paint(f, canvas); err != nil {
					return err
				}
			}
			if err := writeComplete(out, canvas); err != nil {
				return err
			}
			done++
			if progress != nil && (done%30 == 0 || done == s.Frames) {
				progress("composite-reference", done, s.Frames)
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	for i, q := range active {
		if err = q.closeExact(ctx); err != nil {
			return err
		}
		delete(active, i)
	}
	if done != s.Frames {
		return directFail("composition ended before full project")
	}
	if styled != nil && styled.active != a.CaptionActiveFrames {
		return directFail("captioned reference active-frame count differs")
	}
	return ctx.Err()
}

func RenderCompositeVideo(ctx context.Context, t DirectTools, d timeline2.Document, records map[string]DirectAsset, o DirectOptions) (*DirectResult, error) {
	if ctx == nil || !filepath.IsAbs(t.FFmpeg) || !filepath.IsAbs(t.FFprobe) || !filepath.IsAbs(o.JobRoot) || filepath.Clean(o.JobRoot) != o.JobRoot || o.Reserve == nil {
		return nil, directFail("explicit private composition job ownership required")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	a, err := AdmitCompositeVideo(d, o)
	if err != nil {
		return nil, err
	}
	p := a.Composition.Timeline
	root, err := os.Lstat(o.JobRoot)
	if err != nil || !root.IsDir() || root.Mode()&os.ModeSymlink != 0 || (runtime.GOOS != "windows" && root.Mode().Perm()&0077 != 0) {
		return nil, directFail("ordinary app-private composition root required")
	}
	release, err := o.Reserve(ctx, o.JobRoot, a.ReservedBytes)
	if err != nil || release == nil {
		return nil, directFail("composition storage reservation unavailable")
	}
	r := &DirectResult{release: release}
	ok := false
	defer func() {
		if !ok {
			if err := r.Cleanup(); err != nil && o.OnOrphan != nil {
				o.OnOrphan(r)
			}
		}
	}()
	sources := map[string]*timeline2.Video{}
	for _, s := range d.Sources {
		sources[s.AssetID] = s.Video
	}
	prior := map[string]os.FileInfo{}
	selected := map[string]DirectAsset{}
	for _, id := range a.SourceIDs {
		rec, exists := records[id]
		if !exists || rec.Bytes < 1 || rec.Bytes > o.MaxAssetBytes {
			return nil, directFail("composite original receipt unavailable")
		}
		hash, info, err := digestOrdinary(ctx, rec.Path, o.MaxAssetBytes)
		if err != nil || hash != rec.SHA256 || info.Size() != rec.Bytes {
			return nil, directFail("composite original changed")
		}
		for _, raw := range []bool{false, true} {
			if err = t.verify(ctx, rec.Path, *sources[id], raw); err != nil {
				return nil, fmt.Errorf("composite original evidence: %w", err)
			}
		}
		prior[id], selected[id] = info, rec
	}
	now, err := os.Lstat(o.JobRoot)
	if err != nil || !now.IsDir() || now.Mode()&os.ModeSymlink != 0 || !os.SameFile(root, now) {
		return nil, directFail("composition job root changed")
	}
	r.dir, err = os.MkdirTemp(o.JobRoot, "composite-video-")
	if err != nil {
		return nil, directFail("private composition job unavailable")
	}
	r.dirInfo, err = os.Lstat(r.dir)
	if err != nil {
		_ = os.Remove(r.dir)
		r.dir = ""
		return nil, directFail("composition job identity unavailable")
	}
	reference := filepath.Join(r.dir, "intended.rgb")
	ref, err := os.OpenFile(reference, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return nil, directFail("composition reference creation failed")
	}
	defer ref.Close()
	capRef := &cappedWriter{w: ref, left: a.ReferenceBytes}
	var captionBase *os.File
	var captionWriter *cappedWriter
	var captionPath, captionHash string
	var captionInfo os.FileInfo
	var baseWriter io.Writer
	if a.captions != nil {
		captionPath = filepath.Join(r.dir, "before-caption-active.rgb")
		captionBase, err = os.OpenFile(captionPath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
		if err != nil {
			return nil, err
		}
		defer captionBase.Close()
		captionWriter = &cappedWriter{w: captionBase, left: a.CaptionReferenceBytes}
		baseWriter = captionWriter
	}
	if err = writeCompositeReference(ctx, t, a, sources, selected, capRef, baseWriter, o.Progress); err != nil {
		return nil, err
	}
	if captionBase != nil {
		if captionWriter.n != a.CaptionReferenceBytes {
			return nil, directFail("caption base reference byte count differs")
		}
		if err = captionBase.Sync(); err != nil {
			return nil, err
		}
		if err = captionBase.Close(); err != nil {
			return nil, err
		}
		captionHash, captionInfo, err = digestOrdinary(ctx, captionPath, a.CaptionReferenceBytes)
		if err != nil || captionInfo.Size() != a.CaptionReferenceBytes {
			return nil, directFail("caption base reference changed")
		}
	}
	if capRef.n != a.ReferenceBytes {
		return nil, directFail("composition reference byte count differs")
	}
	if err = ref.Sync(); err != nil {
		return nil, err
	}
	if err = ref.Close(); err != nil {
		return nil, err
	}
	refHash, refInfo, err := digestOrdinary(ctx, reference, a.ReferenceBytes)
	if err != nil || refInfo.Size() != a.ReferenceBytes {
		return nil, directFail("composition reference identity changed")
	}
	spool := filepath.Join(r.dir, "composite.h264")
	f, err := os.OpenFile(spool, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	capEnc := &cappedWriter{w: f, left: o.MaxSpoolBytes - a.ReferenceBytes - a.CaptionReferenceBytes}
	profile := annexProfile{}
	guard := &annexGuard{w: capEnc, p: &profile, expected: p.Frames}
	if err = encodeCompositeReference(ctx, t, reference, p, guard); err != nil {
		return nil, err
	}
	if err = guard.finish(); err != nil {
		return nil, err
	}
	if err = f.Sync(); err != nil {
		return nil, err
	}
	if err = f.Close(); err != nil {
		return nil, err
	}
	r.Path = filepath.Join(r.dir, "verified.mp4")
	out, err := os.OpenFile(r.Path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return nil, err
	}
	defer out.Close()
	capOut := &cappedWriter{w: out, left: o.MaxOutputBytes}
	if err = muxDirect(ctx, t, spool, capOut, 30); err != nil {
		return nil, err
	}
	if capOut.n < 1 {
		return nil, directFail("empty composite mux")
	}
	if err = out.Sync(); err != nil {
		return nil, err
	}
	if err = out.Close(); err != nil {
		return nil, err
	}
	if err = os.Remove(spool); err != nil {
		return nil, err
	}
	h, info, err := digestOrdinary(ctx, r.Path, o.MaxOutputBytes)
	if err != nil || info.Size() != capOut.n {
		return nil, directFail("composite output identity changed")
	}
	rate := p.FrameRate
	want := timeline2.Video{Stream: 0, Codec: "h264", Width: p.Width, Height: p.Height, Color: "bt709", BitDepth: 8, PixelAspect: timeline2.Time{Numerator: 1, Denominator: 1}, TimeBase: timeline2.Time{Numerator: 1, Denominator: 30000}, DurationTicks: p.Frames * 1000, FrameCount: p.Frames, Timing: "cfr", FrameRate: &rate}
	for _, raw := range []bool{false, true} {
		if err = t.verify(ctx, r.Path, want, raw); err != nil {
			return nil, fmt.Errorf("composite output clock evidence: %w", err)
		}
		if err = verifyCompositePixels(ctx, t, reference, r.Path, p, raw, o.Progress); err != nil {
			return nil, err
		}
		if a.captions != nil {
			proof, e := verifyCompositeStyled(ctx, t, reference, captionPath, r.Path, p, a.captions, raw, o.Progress)
			if e != nil {
				return nil, e
			}
			if r.Styled == nil {
				r.Styled = &proof
			} else if *r.Styled != proof {
				return nil, directFail("raw/presented composite styled proof differs")
			}
		}
	}
	for id, old := range prior {
		rec := selected[id]
		hash, info, err := digestOrdinary(ctx, rec.Path, o.MaxAssetBytes)
		if err != nil || hash != rec.SHA256 || !sameFile(old, info) {
			return nil, directFail("composite original changed during render")
		}
	}
	hash, identity, err := digestOrdinary(ctx, reference, a.ReferenceBytes)
	if err != nil || hash != refHash || !sameFile(identity, refInfo) {
		return nil, directFail("composite reference changed during proof")
	}
	if err = os.Remove(reference); err != nil {
		return nil, err
	}
	if a.captions != nil {
		cHash, cIdentity, e := digestOrdinary(ctx, captionPath, a.CaptionReferenceBytes)
		if e != nil || cHash != captionHash || !sameFile(cIdentity, captionInfo) {
			return nil, directFail("underlying caption reference changed during proof")
		}
		if err = os.Remove(captionPath); err != nil {
			return nil, err
		}
	}
	hash, identity, err = digestOrdinary(ctx, r.Path, o.MaxOutputBytes)
	if err != nil || hash != h || !sameFile(info, identity) {
		return nil, directFail("verified composite output changed")
	}
	if err = ctx.Err(); err != nil {
		return nil, err
	}
	r.SHA256, r.Bytes, r.Frames, r.Width, r.Height, r.Rate = h, info.Size(), p.Frames, p.Width, p.Height, rate
	ok = true
	return r, nil
}
