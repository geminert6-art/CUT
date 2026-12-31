package streammedia

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"time"

	"github.com/geminert6-art/cut/colorlut"
	"github.com/geminert6-art/cut/timeline"
	"github.com/geminert6-art/cut/timeline2"
)

// CompositeStreamAdmission is a separate, initially silent-only qualification
// profile. RGBReferenceBytes counts the bytes generated per pass, not bytes
// stored on disk: there are three independently generated passes.
type CompositeStreamAdmission struct {
	CompositeAdmission
	ReferencePasses   int64
	ReferenceRGBBytes int64
}

type CompositeStreamEvidence struct {
	ReferenceRGBBytes int64
	ReferenceSHA256   string
	ReferencePasses   int64
	ComparedFrames    int64
}

// AdmitCompositeStreamCandidate deliberately retains the same geometry, layer,
// rate, duration and single-pass pixel-work qualification as the spooled
// compositor. Only its reference-storage architecture changes. It reserves
// only the encoded elementary stream and final output, and separately charges
// the extra two regenerations to the source decoder budget.
func AdmitCompositeStreamCandidate(d timeline2.Document, o DirectOptions) (CompositeStreamAdmission, error) {
	var z CompositeStreamAdmission
	if o.StyledCaptions != nil {
		return z, directFail("streaming compositor candidate cannot discard styled captions")
	}
	if o.MaxSpoolBytes < minCompositeEncodedSpool || o.MaxOutputBytes < 1 ||
		o.MaxSpoolBytes > math.MaxInt64-o.MaxOutputBytes {
		return z, directFail("streaming encoded spool and result budgets required")
	}
	p, err := d.Plan()
	if err != nil {
		return z, err
	}
	// Use the existing exact planner/admission checks with the logical
	// reference byte count as the virtual limit. The virtual value is
	// NEVER passed to a writer, reservation or subprocess.
	if p.Frames < 1 || p.Frames > MaxCompositeFrames ||
		p.Width < 1 || p.Width > 3840 || p.Height < 1 || p.Height > 3840 {
		return z, directFail("streaming candidate outside existing composite profile")
	}
	refBytes := p.Frames * int64(p.Width*p.Height*3)
	virtual := o
	virtual.MaxSpoolBytes = refBytes + minCompositeEncodedSpool
	a, err := AdmitCompositeVideo(d, virtual)
	if err != nil {
		return z, err
	}
	if a.ReferenceBytes != refBytes || a.captions != nil {
		return z, directFail("streaming compositor admission differs")
	}
	byID := map[string]*timeline2.Video{}
	for _, s := range d.Sources {
		byID[s.AssetID] = s.Video
	}
	extra := int64(0)
	for _, v := range a.Composition.Timeline.Visuals {
		// Each replay may scan the entire selected original for each clip.
		extra += 2 * byID[v.AssetID].FrameCount
	}
	if extra > o.MaxDecodedFrames-a.DecodeFrames {
		return z, directFail("streaming regeneration decode-work budget exceeded")
	}
	a.DecodeFrames += extra
	a.ReservedBytes = o.MaxSpoolBytes + o.MaxOutputBytes
	return CompositeStreamAdmission{CompositeAdmission: a, ReferencePasses: 3, ReferenceRGBBytes: refBytes}, nil
}

// WideCandidate is explicitly isolated from the current qualified UI/profile.
// Expensive software raster work is bounded by the same 829,440,000 canvas
// pixels per pass as 30 seconds of 720p30, not an unchecked frame count.
// Three generations and two full readbacks are charged for each export.
const MaxStreamWideCanvasPixels int64 = 900 * 1280 * 720
const MaxStreamWideDurationSeconds int64 = 30

func AdmitCompositeStreamWideCandidate(d timeline2.Document, o DirectOptions) (CompositeStreamAdmission, error) {
	var z CompositeStreamAdmission
	if o.StyledCaptions != nil {
		return z, directFail("wide candidate cannot discard styled captions")
	}
	if o.MaxAssetBytes < 1 || o.MaxSpoolBytes < minCompositeEncodedSpool || o.MaxOutputBytes < 1 || o.MaxSpoolBytes > math.MaxInt64-o.MaxOutputBytes ||
		o.MaxFrames < 1 || o.MaxFrames > timeline2.MaxFrames || o.MaxClips < 1 || o.MaxClips > 64 || o.MaxDecodedFrames < 1 || o.MaxDecodedFrames > 12*timeline2.MaxFrames {
		return z, directFail("explicit wide candidate work/storage budget required")
	}
	for _, t := range d.Tracks {
		if t.Kind == "audio" && len(t.Clips) > 0 {
			return z, directFail("wide candidate cannot discard audio")
		}
	}
	p, e := d.PrepareAnimatedComposition()
	if e != nil {
		return z, e
	}
	s := p.Timeline
	geometry := false
	for _, size := range [][2]int{{1280, 720}, {1920, 1080}, {3840, 2160}} {
		if (s.Width == size[0] && s.Height == size[1]) || (s.Width == size[1] && s.Height == size[0]) {
			geometry = true
			break
		}
	}
	fps := s.FrameRate.Numerator
	canvasPixels := int64(s.Width) * int64(s.Height)
	if !geometry || s.FrameRate.Denominator != 1 || (fps != 30 && fps != 60 && fps != 120 && fps != 240) || s.Frames < 1 || s.Frames > o.MaxFrames ||
		s.Frames > MaxStreamWideDurationSeconds*fps || canvasPixels < 1 || s.Frames > MaxStreamWideCanvasPixels/canvasPixels ||
		len(s.Placements) > o.MaxClips || len(s.Visuals) == 0 || len(s.Audio) != 0 {
		return z, directFail("wide candidate outside bounded 720p/1080p/UHD integer 30/60/120/240 profile")
	}
	duration, e := timeline.Frames(s.Frames, s.FrameRate)
	if e != nil || duration != d.Duration {
		return z, directFail("wide candidate requires exact project frame grid")
	}
	byID := map[string]*timeline2.Video{}
	for _, source := range d.Sources {
		v := source.Video
		if source.Audio != nil || v == nil || v.Stream != 0 || v.Rotation != 0 || v.FirstPTSTicks != 0 || v.Width > 1920 || v.Height > 1920 || v.Width*v.Height > 1920*1080 ||
			v.FrameRate == nil || v.FrameRate.Denominator != 1 || !QualifiedDirectRate(v.FrameRate.Numerator) {
			return z, directFail("wide candidate source must be zero-origin unrotated silent up-to-1080p integer CFR")
		}
		byID[source.AssetID] = v
	}
	a := CompositeAdmission{Composition: p, ReferenceBytes: s.Frames * canvasPixels * 3, ReservedBytes: o.MaxSpoolBytes + o.MaxOutputBytes, DecodeFrames: 4 * s.Frames, grades: map[int]*colorlut.Grade{}}
	seen := map[string]bool{}
	for i, x := range s.Visuals {
		if ref := x.VideoEdit().LUT; ref != nil {
			l := o.LUTs[ref.TransformSHA256]
			if l == nil || l.Verify(ref.SourceSHA256, ref.TransformSHA256) != nil || l.Info().Format != ref.Format || l.Info().OutputBits != ref.OutputBits {
				return z, directFail("wide candidate LUT unavailable or changed")
			}
			g, e := l.Grade(ref.IntensityPermille)
			if e != nil {
				return z, e
			}
			if ref.IntensityPermille > 0 {
				a.grades[i] = g
			}
		}
		v := byID[x.AssetID]
		if v == nil {
			return z, directFail("wide candidate visual original unavailable")
		}
		a.DecodeFrames += 3 * v.FrameCount
		if !seen[x.AssetID] {
			seen[x.AssetID] = true
			a.SourceIDs = append(a.SourceIDs, x.AssetID)
			a.DecodeFrames += 2 * v.FrameCount
		}
		if a.DecodeFrames > o.MaxDecodedFrames {
			return z, directFail("wide candidate decode-work budget exceeded")
		}
		vis := p.Layers[i].Geometry.Visible
		pixels := int64(vis.Width) * int64(vis.Height)
		if p.Layers[i].HasMotion() {
			pixels = canvasPixels
		}
		a.LayerPixels += pixels * (x.OutputEndFrame - x.OutputFirstFrame)
		if a.LayerPixels > MaxCompositeLayerPixels {
			return z, directFail("wide candidate layer pixel-work budget exceeded")
		}
	}
	if e = s.VisitCompositionRuns(context.Background(), MaxCompositeLayers, func(timeline2.CompositionRun) error { return nil }); e != nil {
		return z, e
	}
	return CompositeStreamAdmission{CompositeAdmission: a, ReferencePasses: 3, ReferenceRGBBytes: a.ReferenceBytes}, nil
}

// runCompositePipe connects two cooperating stages through a bounded kernel
// pipe. The reader is passed directly to FFmpeg's stdin (not an os/exec
// goroutine copying a blocking io.Reader). Both ends close on cancellation;
// producer failure cancels the consumer and consumer failure closes/cancels
// the producer. Exit is joined before returning, so callers may safely clean
// the job or release its disk reservation. Only internal context-aware
// produce/consume callbacks are supported.
func runCompositePipe(parent context.Context, produce func(context.Context, io.Writer) error, consume func(context.Context, *os.File) error) error {
	if parent == nil || produce == nil || consume == nil {
		return directFail("explicit streaming cancellation and stages required")
	}
	if e := parent.Err(); e != nil {
		return e
	}
	r, w, e := os.Pipe()
	if e != nil {
		return e
	}
	defer r.Close()
	defer w.Close()
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	unblock := context.AfterFunc(ctx, func() { _ = w.Close(); _ = r.Close() })
	defer unblock()
	done := make(chan error, 1)
	go func() {
		pe := produce(ctx, w)
		if e := w.Close(); pe == nil && e != nil {
			pe = e
		}
		done <- pe
		if pe != nil {
			cancel()
		}
	}()
	ce := consume(ctx, r)
	// A consumer that returns before EOF must never leave a producer
	// waiting on a full pipe. EOF is checked by the consumer itself.
	_ = r.Close()
	if ce != nil {
		cancel()
	}
	pe := <-done
	if e = parent.Err(); e != nil {
		return e
	}
	if ce != nil {
		// Keep substantive producer errors instead of a derived cancel.
		if errors.Is(ce, context.Canceled) && pe != nil &&
			!errors.Is(pe, context.Canceled) && !errors.Is(pe, os.ErrClosed) {
			return pe
		}
		return ce
	}
	return pe
}

type streamCompositeReference struct {
	ctxSources map[string]*timeline2.Video
	records    map[string]DirectAsset
	a          CompositeStreamAdmission
	tools      DirectTools
	expected   string
}

func (r *streamCompositeReference) produce(ctx context.Context, out io.Writer) error {
	h := sha256.New()
	w := &cappedWriter{w: io.MultiWriter(out, h), left: r.a.ReferenceRGBBytes}
	if err := writeCompositeReference(ctx, r.tools, r.a.CompositeAdmission, r.ctxSources, r.records, w, nil, nil); err != nil {
		return err
	}
	if w.n != r.a.ReferenceRGBBytes {
		return directFail("streaming RGB reference byte count differs")
	}
	sum := hex.EncodeToString(h.Sum(nil))
	if r.expected != "" && sum != r.expected {
		return directFail("independently regenerated RGB reference differs")
	}
	// The caller only reads or uses expected after runCompositePipe has
	// joined its producer goroutine. Maps/admission are detached/read-only
	// for the complete render job.
	r.expected = sum
	return ctx.Err()
}

func streamingRawInput(p timeline2.Plan) []string {
	return []string{"-protocol_whitelist", "file,pipe", "-format_whitelist", "rawvideo", "-f", "rawvideo", "-pix_fmt", "rgb24", "-video_size", fmt.Sprintf("%dx%d", p.Width, p.Height), "-framerate", fmt.Sprint(p.FrameRate.Numerator), "-i", "pipe:0"}
}

func streamingEncoder(ctx context.Context, t DirectTools, p timeline2.Plan, source *os.File, sink io.Writer) error {
	a := append(directBase(), streamingRawInput(p)...)
	a = append(a, "-map", "0:v:0", "-an", "-sn", "-dn", "-vf", compositeYUVFilter, "-fps_mode", "passthrough", "-enc_time_base:v", fmt.Sprintf("1/%d", p.FrameRate.Numerator), "-c:v", "libx264", "-preset", "veryfast", "-threads", "2", "-crf", "14", "-bf", "0", "-g", fmt.Sprint(2*p.FrameRate.Numerator), "-pix_fmt", "yuv420p", "-color_range", "tv", "-colorspace", "bt709", "-color_primaries", "bt709", "-color_trc", "bt709", "-x264-params", "repeat-headers=1:aud=1:open-gop=0:scenecut=0:rc-lookahead=10:ref=2:colorprim=bt709:transfer=bt709:colormatrix=bt709:range=tv", "-f", "h264", "pipe:1")
	c := exec.CommandContext(ctx, t.FFmpeg, a...)
	c.WaitDelay = 2 * time.Second
	c.Stdin, c.Stdout = source, sink
	er := &errorCounter{}
	c.Stderr = er
	if e := c.Run(); e != nil || er.observed {
		if e := ctx.Err(); e != nil {
			return e
		}
		return directFail("streaming composite encode failed")
	}
	return ctx.Err()
}

func streamingReferenceYUV(ctx context.Context, t DirectTools, source *os.File, p timeline2.Plan) (*framePipe, error) {
	a := append(directBase(), streamingRawInput(p)...)
	a = append(a, "-map", "0:v:0", "-an", "-sn", "-dn", "-vf", compositeYUVFilter, "-pix_fmt", "yuv420p", "-fps_mode", "passthrough", "-threads", "1", "-f", "rawvideo", "pipe:1")
	c := exec.CommandContext(ctx, t.FFmpeg, a...)
	c.WaitDelay = 2 * time.Second
	c.Stdin = source
	er := &errorCounter{}
	c.Stderr = er
	rd, err := c.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err = c.Start(); err != nil {
		rd.Close()
		return nil, err
	}
	return &framePipe{c, rd, er}, nil
}

// Compare EVERY luma/chroma sample in both edit-list and raw stored
// presentations using the unchanged per-tile/per-plane fidelity gate.
func verifyStreamingComposite(ctx context.Context, t DirectTools, p timeline2.Plan, source *os.File, out string, raw bool, progress func(string, int64, int64)) error {
	expect, err := streamingReferenceYUV(ctx, t, source, p)
	if err != nil {
		return err
	}
	defer expect.abort()
	got, err := decodedYUV(ctx, t, out, raw)
	if err != nil {
		return err
	}
	defer got.abort()
	a, b := make([]byte, p.Width*p.Height*3/2), make([]byte, p.Width*p.Height*3/2)
	for f := int64(0); f < p.Frames; f++ {
		if err := ctx.Err(); err != nil {
			return err
		}
		if _, err := io.ReadFull(expect.rd, a); err != nil {
			return directFail("regenerated composition reference frame missing")
		}
		if _, err := io.ReadFull(got.rd, b); err != nil {
			return directFail("streamed composite output decoded frame missing")
		}
		if err = compareCompositeYUV(a, b, p.Width, p.Height); err != nil {
			return fmt.Errorf("streamed composition frame %d: %w", f, err)
		}
		if progress != nil && ((f+1)%30 == 0 || f+1 == p.Frames) {
			phase := "verify-stream-presented"
			if raw {
				phase = "verify-stream-stored"
			}
			progress(phase, f+1, p.Frames)
		}
	}
	if err = expect.finish(); err != nil {
		return err
	}
	return got.finish()
}

// RenderCompositeStreamCandidate keeps only the capped elementary video spool
// and capped output MP4. It hashes every RGB frame of the encoder feed, then
// regenerates independently twice and requires exact equal RGB byte counts
// and hashes while proving every decoded output YUV sample. All originals
// and final output are identity/hash-verified before and after, as in the
// spooled compositor. No styled captions or audio can be silently discarded.
func RenderCompositeStreamCandidate(ctx context.Context, t DirectTools, d timeline2.Document, records map[string]DirectAsset, o DirectOptions) (*DirectResult, CompositeStreamEvidence, error) {
	return renderCompositeStreamCandidate(ctx, t, d, records, o, AdmitCompositeStreamCandidate)
}

// RenderCompositeStreamWideCandidate is deliberately opt-in and is NOT a
// capability advertisement. The full output profile remains subject to actual
// software/native acceptance and higher-duration qualification.
func RenderCompositeStreamWideCandidate(ctx context.Context, t DirectTools, d timeline2.Document, records map[string]DirectAsset, o DirectOptions) (*DirectResult, CompositeStreamEvidence, error) {
	return renderCompositeStreamCandidate(ctx, t, d, records, o, AdmitCompositeStreamWideCandidate)
}
func renderCompositeStreamCandidate(ctx context.Context, t DirectTools, d timeline2.Document, records map[string]DirectAsset, o DirectOptions, admit func(timeline2.Document, DirectOptions) (CompositeStreamAdmission, error)) (*DirectResult, CompositeStreamEvidence, error) {
	var z CompositeStreamEvidence
	if ctx == nil || !filepath.IsAbs(t.FFmpeg) || !filepath.IsAbs(t.FFprobe) ||
		!filepath.IsAbs(o.JobRoot) || filepath.Clean(o.JobRoot) != o.JobRoot || o.Reserve == nil {
		return nil, z, directFail("explicit private streaming composition job ownership required")
	}
	if err := ctx.Err(); err != nil {
		return nil, z, err
	}
	a, err := admit(d, o)
	if err != nil {
		return nil, z, err
	}
	p := a.Composition.Timeline
	root, err := os.Lstat(o.JobRoot)
	if err != nil || !root.IsDir() || root.Mode()&os.ModeSymlink != 0 ||
		(runtime.GOOS != "windows" && root.Mode().Perm()&0077 != 0) {
		return nil, z, directFail("ordinary app-private streaming composition root required")
	}
	release, err := o.Reserve(ctx, o.JobRoot, a.ReservedBytes)
	if err != nil || release == nil {
		return nil, z, directFail("streaming composition storage reservation unavailable")
	}
	r := &DirectResult{release: release}
	ok := false
	defer func() {
		if !ok {
			if e := r.Cleanup(); e != nil && o.OnOrphan != nil {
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
			return nil, z, directFail("streaming composite original receipt unavailable")
		}
		hash, info, err := digestOrdinary(ctx, rec.Path, o.MaxAssetBytes)
		if err != nil || hash != rec.SHA256 || info.Size() != rec.Bytes {
			return nil, z, directFail("streaming composite original changed")
		}
		for _, raw := range []bool{false, true} {
			if err = t.verify(ctx, rec.Path, *sources[id], raw); err != nil {
				return nil, z, fmt.Errorf("streaming composite original evidence: %w", err)
			}
		}
		prior[id], selected[id] = info, rec
	}
	sameDir := func(path string, old os.FileInfo) bool {
		now, e := os.Lstat(path)
		return e == nil && old != nil && now.IsDir() && now.Mode()&os.ModeSymlink == 0 && os.SameFile(old, now)
	}
	if !sameDir(o.JobRoot, root) {
		return nil, z, directFail("streaming composition root changed")
	}
	if err := ctx.Err(); err != nil {
		return nil, z, err
	}
	r.dir, err = os.MkdirTemp(o.JobRoot, "composite-stream-")
	if err != nil {
		return nil, z, directFail("private streaming composition job unavailable")
	}
	r.dirInfo, err = os.Lstat(r.dir)
	if err != nil {
		_ = os.Remove(r.dir)
		r.dir = ""
		return nil, z, directFail("streaming composition job identity unavailable")
	}
	stable := func() error {
		if !sameDir(o.JobRoot, root) || !sameDir(r.dir, r.dirInfo) {
			return directFail("private streaming composition job changed")
		}
		return ctx.Err()
	}
	ref := &streamCompositeReference{ctxSources: sources, records: selected, a: a, tools: t}
	spool := filepath.Join(r.dir, "composite.h264")
	f, err := os.OpenFile(spool, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return nil, z, directFail("streaming composite spool creation failed")
	}
	defer f.Close()
	capEnc := &cappedWriter{w: f, left: o.MaxSpoolBytes}
	profile := annexProfile{}
	guard := &annexGuard{w: capEnc, p: &profile, expected: p.Frames}
	if err = runCompositePipe(ctx, ref.produce, func(c context.Context, in *os.File) error {
		return streamingEncoder(c, t, p, in, guard)
	}); err != nil {
		return nil, z, err
	}
	if err = guard.finish(); err != nil {
		return nil, z, err
	}
	if err = f.Sync(); err != nil {
		return nil, z, err
	}
	if err = f.Close(); err != nil {
		return nil, z, err
	}
	spoolHash, spoolInfo, err := digestOrdinary(ctx, spool, o.MaxSpoolBytes)
	if err != nil || spoolInfo.Size() != capEnc.n {
		return nil, z, directFail("streaming spool identity changed")
	}
	if o.Progress != nil {
		o.Progress("composite-stream-encode", p.Frames, p.Frames)
	}
	if err = stable(); err != nil {
		return nil, z, err
	}
	r.Path = filepath.Join(r.dir, "verified.mp4")
	out, err := os.OpenFile(r.Path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return nil, z, err
	}
	defer out.Close()
	capOut := &cappedWriter{w: out, left: o.MaxOutputBytes}
	if err = muxDirect(ctx, t, spool, capOut, p.FrameRate.Numerator); err != nil {
		return nil, z, err
	}
	if err = out.Sync(); err != nil {
		return nil, z, err
	}
	if err = out.Close(); err != nil {
		return nil, z, err
	}
	hash, info, err := digestOrdinary(ctx, spool, o.MaxSpoolBytes)
	if err != nil || hash != spoolHash || !sameFile(info, spoolInfo) {
		return nil, z, directFail("streaming spool changed during mux")
	}
	if err = os.Remove(spool); err != nil {
		return nil, z, err
	}
	h, saved, err := digestOrdinary(ctx, r.Path, o.MaxOutputBytes)
	if err != nil || saved.Size() != capOut.n {
		return nil, z, directFail("streaming output identity changed")
	}
	rate := p.FrameRate
	want := timeline2.Video{Stream: 0, Codec: "h264", Width: p.Width, Height: p.Height, Color: "bt709", BitDepth: 8, PixelAspect: timeline2.Time{Numerator: 1, Denominator: 1}, TimeBase: timeline2.Time{Numerator: 1, Denominator: p.FrameRate.Numerator * 1000}, DurationTicks: p.Frames * 1000, FrameCount: p.Frames, Timing: "cfr", FrameRate: &rate}
	for _, raw := range []bool{false, true} {
		if err = stable(); err != nil {
			return nil, z, err
		}
		if err = t.verify(ctx, r.Path, want, raw); err != nil {
			return nil, z, fmt.Errorf("streaming output clock evidence: %w", err)
		}
		if err = runCompositePipe(ctx, ref.produce, func(c context.Context, in *os.File) error {
			return verifyStreamingComposite(c, t, p, in, r.Path, raw, o.Progress)
		}); err != nil {
			return nil, z, err
		}
	}
	for id, old := range prior {
		rec := selected[id]
		hash, info, err := digestOrdinary(ctx, rec.Path, o.MaxAssetBytes)
		if err != nil || hash != rec.SHA256 || !sameFile(old, info) {
			return nil, z, directFail("streaming composite original changed during render")
		}
	}
	hash, info, err = digestOrdinary(ctx, r.Path, o.MaxOutputBytes)
	if err != nil || hash != h || !sameFile(info, saved) {
		return nil, z, directFail("verified streaming composite output changed")
	}
	if err = stable(); err != nil {
		return nil, z, err
	}
	if !validDigest(ref.expected) {
		return nil, z, directFail("missing streaming reference SHA")
	}
	r.SHA256, r.Bytes, r.Frames, r.Width, r.Height, r.Rate = h, saved.Size(), p.Frames, p.Width, p.Height, rate
	ok = true
	return r, CompositeStreamEvidence{ReferenceRGBBytes: a.ReferenceRGBBytes, ReferenceSHA256: ref.expected, ReferencePasses: a.ReferencePasses, ComparedFrames: 2 * p.Frames}, nil
}
