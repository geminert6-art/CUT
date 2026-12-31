package streammedia

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/geminert6-art/cut/captions/raster"
	"github.com/geminert6-art/cut/captions/stylev2"
	"github.com/geminert6-art/cut/colorlut"
	"github.com/geminert6-art/cut/timeline2"
)

func TestCompositeStreamPipeBackpressureAndFailure(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	payload := bytes.Repeat([]byte{25, 200, 75}, 128<<10)
	t.Run("complete", func(t *testing.T) {
		var actual bytes.Buffer
		e := runCompositePipe(ctx, func(_ context.Context, w io.Writer) error { return writeComplete(w, payload) }, func(_ context.Context, r *os.File) error { _, e := io.Copy(&actual, r); return e })
		if e != nil || !bytes.Equal(actual.Bytes(), payload) {
			t.Fatal(e, "pipe byte mismatch")
		}
	})
	t.Run("producer-error", func(t *testing.T) {
		want := errors.New("producer stopped")
		e := runCompositePipe(ctx, func(_ context.Context, w io.Writer) error { _, _ = w.Write(payload[:4096]); return want }, func(c context.Context, r *os.File) error { _, _ = io.Copy(io.Discard, r); <-c.Done(); return c.Err() })
		if !errors.Is(e, want) {
			t.Fatal(e)
		}
	})
	t.Run("consumer-error", func(t *testing.T) {
		want := errors.New("consumer stopped")
		entered := make(chan struct{})
		joined := make(chan struct{})
		e := runCompositePipe(ctx, func(c context.Context, w io.Writer) error {
			defer close(joined)
			close(entered)
			for c.Err() == nil {
				if _, e := w.Write(payload); e != nil {
					return e
				}
			}
			return c.Err()
		}, func(_ context.Context, _ *os.File) error { <-entered; return want })
		if !errors.Is(e, want) {
			t.Fatal(e)
		}
		select {
		case <-joined:
		default:
			t.Fatal("producer not joined")
		}
	})
	t.Run("consumer-short-success", func(t *testing.T) {
		e := runCompositePipe(ctx, func(_ context.Context, w io.Writer) error { return writeComplete(w, payload) }, func(_ context.Context, r *os.File) error { var one [1]byte; _, e := io.ReadFull(r, one[:]); return e })
		if e == nil {
			t.Fatal("early consumer silently accepted unfinished reference")
		}
	})
	t.Run("cancel-blocked-write-and-read", func(t *testing.T) {
		c, stop := context.WithCancel(ctx)
		defer stop()
		began := make(chan struct{})
		e := runCompositePipe(c, func(_ context.Context, w io.Writer) error { close(began); return writeComplete(w, payload) }, func(c context.Context, _ *os.File) error { <-began; stop(); <-c.Done(); return c.Err() })
		if !errors.Is(e, context.Canceled) {
			t.Fatal(e)
		}
	})
}

func TestCompositeStreamAdmissionPreservesGates(t *testing.T) {
	doc := compositeTestDoc()
	o := compositeTestOptions("")
	full, e := AdmitCompositeVideo(doc, o)
	if e != nil {
		t.Fatal(e)
	}
	o.MaxSpoolBytes = 1 << 20
	o.MaxOutputBytes = 1 << 20
	a, e := AdmitCompositeStreamCandidate(doc, o)
	if e != nil || a.ReferenceRGBBytes != full.ReferenceBytes || a.ReferencePasses != 3 ||
		a.ReservedBytes != 2<<20 || a.DecodeFrames != full.DecodeFrames+48 {
		t.Fatal(a, e)
	}
	if _, e = AdmitCompositeVideo(doc, o); e == nil {
		t.Fatal("reference-spool control unexpectedly admitted")
	}
	reject := func(d timeline2.Document, x DirectOptions) {
		t.Helper()
		if _, e := AdmitCompositeStreamCandidate(d, x); e == nil {
			t.Fatal("unqualified stream accepted")
		}
	}
	x := o
	x.MaxSpoolBytes = 1<<20 - 1
	reject(doc, x)
	x = o
	x.MaxDecodedFrames = a.DecodeFrames - 1
	reject(doc, x)
	x = o
	x.StyledCaptions = &DirectCaptionSpec{}
	reject(doc, x)
	x = o
	x.MaxOutputBytes = 0
	reject(doc, x)
	d := compositeTestDoc()
	d.Duration = compositeTime(31, 1)
	reject(d, o)
	d = compositeTestDoc()
	d.Output.FrameRate = compositeTime(60, 1)
	reject(d, o)
	d = compositeTestDoc()
	d.Output.Width, d.Output.Height = 3840, 2160
	reject(d, o)
	d = compositeTestDoc()
	d.Tracks[0].Kind = "audio"
	reject(d, o)
	for i := 0; i < 4; i++ {
		d = compositeTestDoc()
		for j := 0; j <= i+1; j++ {
			x := d.Tracks[0]
			x.ID = recID(400 + j)
			c := x.Clips[0]
			c.ID = recID(410 + j)
			x.Clips = []timeline2.Clip{c}
			d.Tracks = append(d.Tracks, x)
		}
		if len(d.Tracks) > 4 {
			reject(d, o)
		}
	}
}

func TestActualCompositeStreamMotionLUTAndProof(t *testing.T) {
	if testing.Short() {
		t.Skip("actual media qualification")
	}
	ff, fp := os.Getenv("CUT_TEST_FFMPEG"), os.Getenv("CUT_TEST_FFPROBE")
	if ff == "" || fp == "" {
		t.Skip("explicit media tools")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	tools := DirectTools{ff, fp}
	root := t.TempDir()
	jobs := filepath.Join(root, "jobs")
	if e := os.Mkdir(jobs, 0700); e != nil {
		t.Fatal(e)
	}
	doc := compositeTestDoc()
	assets := map[string]DirectAsset{}
	for i, fps := range []int64{24, 60} {
		path := filepath.Join(root, fmt.Sprintf("stream-pattern-%d.mp4", i))
		writeCompositeFixture(t, ff, path, i, fps, false)
		v, e := DiscoverDirectVideo(ctx, fp, path, 100)
		if e != nil {
			t.Fatal(e)
		}
		doc.Sources[i].Video = &v
		hash, info, e := digestOrdinary(ctx, path, 20<<20)
		if e != nil {
			t.Fatal(e)
		}
		assets[doc.Sources[i].AssetID] = DirectAsset{Path: path, SHA256: hash, Bytes: info.Size()}
	}
	grade, e := colorlut.Parse("cube", []byte("LUT_1D_SIZE 2\n1 1 1\n0 0 0\n"))
	if e != nil {
		t.Fatal(e)
	}
	info := grade.Info()
	ve := doc.Tracks[0].Clips[0].Video
	ve.LUT = &timeline2.LUTEdit{SourceSHA256: info.SHA256, TransformSHA256: info.TransformSHA256, Format: info.Format, IntensityPermille: 750}
	ve.Motion = &timeline2.MotionTrack{Keys: []timeline2.MotionKey{
		{At: compositeTime(0, 1), Curve: "smooth", MotionPose: timeline2.NeutralMotionPose()},
		{At: compositeTime(5, 30), Curve: "hold", MotionPose: timeline2.MotionPose{ScalePermille: 1200, OpacityPermille: 850, OffsetXPPM: 80000, BrightnessOffsetPermille: 50}},
	}}
	old := compositeTestOptions(jobs)
	old.LUTs = map[string]*colorlut.LUT{info.TransformSHA256: grade}
	o := old
	o.MaxSpoolBytes = 1 << 20
	o.MaxOutputBytes = 2 << 20
	var reserves, releases int
	var reserved int64
	o.Reserve = func(_ context.Context, path string, n int64) (func(), error) {
		if path != jobs || n != o.MaxSpoolBytes+o.MaxOutputBytes || reserved != 0 {
			return nil, fmt.Errorf("wrong streaming reservation: %d", n)
		}
		reserves++
		reserved = n
		return func() { releases++; reserved = 0 }, nil
	}
	o.OnOrphan = func(*DirectResult) { t.Error("job orphan") }
	var maxBytes int64
	phases := map[string]int64{}
	o.Progress = func(phase string, n, total int64) {
		phases[phase] = n
		var totalBytes int64
		err := filepath.WalkDir(jobs, func(p string, e os.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if !e.IsDir() {
				if strings.HasSuffix(p, ".rgb") {
					t.Error("streaming persisted an RGB reference")
				}
				i, e := e.Info()
				if e != nil {
					return e
				}
				totalBytes += i.Size()
			}
			return nil
		})
		if err != nil {
			t.Error(err)
		}
		maxBytes = max(totalBytes, maxBytes)
	}
	a, e := AdmitCompositeStreamCandidate(doc, o)
	if e != nil {
		t.Fatal(e)
	}
	start := time.Now()
	r, proof, e := RenderCompositeStreamCandidate(ctx, tools, doc, assets, o)
	if e != nil {
		t.Fatal(e)
	}
	defer r.Close()
	if proof.ReferenceRGBBytes != 14*1280*720*3 || proof.ReferencePasses != 3 || proof.ComparedFrames != 28 || !validDigest(proof.ReferenceSHA256) ||
		r.Frames != 14 || r.Bytes < 1 || phases["verify-stream-stored"] != 14 || phases["verify-stream-presented"] != 14 || maxBytes > 3<<20 {
		t.Fatal(proof, r, phases, maxBytes)
	}
	// Same immutable inputs, LUT and keyframes through the previously qualified
	// spooled renderer. Independently decode both video presentations and require
	// exact byte equality, not merely production receipt equality.
	control, e := RenderCompositeVideo(ctx, tools, doc, assets, old)
	if e != nil {
		t.Fatal(e)
	}
	defer control.Close()
	for _, raw := range []bool{false, true} {
		a, e := decodedYUV(ctx, tools, control.Path, raw)
		if e != nil {
			t.Fatal(e)
		}
		defer a.abort()
		b, e := decodedYUV(ctx, tools, r.Path, raw)
		if e != nil {
			t.Fatal(e)
		}
		defer b.abort()
		x, y := make([]byte, 1280*720*3/2), make([]byte, 1280*720*3/2)
		for i := 0; i < 14; i++ {
			if _, e := io.ReadFull(a.rd, x); e != nil {
				t.Fatal(e)
			}
			if _, e := io.ReadFull(b.rd, y); e != nil || !bytes.Equal(x, y) {
				t.Fatalf("stream changed spooled output frame=%d raw=%v err=%v", i, raw, e)
			}
		}
		if e = a.finish(); e != nil {
			t.Fatal(e)
		}
		if e = b.finish(); e != nil {
			t.Fatal(e)
		}
	}
	if e = control.Cleanup(); e != nil {
		t.Fatal(e)
	}
	t.Logf("actual 14 motion/LUT frames; RGB stream per pass %d bytes > encoded budget %d; stored/presented %d exact frame comparisons vs spooled control; SHA %s; encoded MP4 %d bytes; sampled job phase bytes <=%d; qualification wall %v", proof.ReferenceRGBBytes, o.MaxSpoolBytes, proof.ComparedFrames, proof.ReferenceSHA256, r.Bytes, maxBytes, time.Since(start))
	if e = r.Cleanup(); e != nil {
		t.Fatal(e)
	}
	if reserves != 1 || releases != 1 || reserved != 0 {
		t.Fatal(reserves, releases, reserved)
	}
	checkEmpty := func() {
		entries, e := os.ReadDir(jobs)
		if e != nil || len(entries) != 0 || reserved != 0 || reserves != releases {
			t.Fatalf("unfinished streaming job: %v reserved=%d reserves/release=%d/%d err=%v", entries, reserved, reserves, releases, e)
		}
	}
	checkEmpty()
	// Same rendering contract must refuse changed expected RGB hash and
	// changed final output. This deliberately compares the new desired
	// composition with a known non-LUT/non-motion clip rendition.
	noFX := compositeTestDoc()
	for i := range noFX.Sources {
		noFX.Sources[i].Video = doc.Sources[i].Video
	}
	wrong, e := RenderCompositeVideo(ctx, tools, noFX, assets, old)
	if e != nil {
		t.Fatal(e)
	}
	defer wrong.Close()
	src := map[string]*timeline2.Video{}
	for _, s := range doc.Sources {
		src[s.AssetID] = s.Video
	}
	ref := &streamCompositeReference{ctxSources: src, records: assets, a: a, tools: tools, expected: proof.ReferenceSHA256}
	if e = runCompositePipe(ctx, ref.produce, func(c context.Context, in *os.File) error {
		return verifyStreamingComposite(c, tools, a.Composition.Timeline, in, wrong.Path, false, nil)
	}); e == nil {
		t.Fatal("wrong output accepted")
	}
	if e = wrong.Cleanup(); e != nil {
		t.Fatal(e)
	}
	ref.expected = strings.Repeat("a", 64)
	if e = runCompositePipe(ctx, ref.produce, func(_ context.Context, in *os.File) error { _, e := io.Copy(io.Discard, in); return e }); e == nil {
		t.Fatal("different regeneration hash accepted")
	}
	checkEmpty()
	for _, rec := range assets {
		sum, _, e := digestOrdinary(ctx, rec.Path, 20<<20)
		if e != nil || sum != rec.SHA256 {
			t.Fatal("original changed", e)
		}
	}
	// Actual canceled render and capped mux both close all pipes before
	// returning and do not publish a candidate or leak the reservation.
	stopCtx, stop := context.WithCancel(ctx)
	defer stop()
	o.Progress = func(phase string, _, _ int64) {
		if phase == "composite-stream-encode" {
			stop()
		}
	}
	if r, _, e := RenderCompositeStreamCandidate(stopCtx, tools, doc, assets, o); e == nil || r != nil {
		t.Fatal("canceled render returned candidate")
	}
	checkEmpty()
	o.Progress = nil
	o.MaxOutputBytes = 64
	if r, _, e := RenderCompositeStreamCandidate(ctx, tools, doc, assets, o); e == nil || r != nil {
		t.Fatal("capped mux published candidate")
	}
	checkEmpty()
}

// Opt-in maximum duration of the CURRENT software composite profile. The
// synthetic footage is intentionally small and the overlay modest; this is
// a disk/backpressure qualification, not a native hardware throughput claim.
func TestActualCompositeStreamThirtySeconds(t *testing.T) {
	if testing.Short() || os.Getenv("CUT_TEST_STREAM_LONG") != "1" {
		t.Skip("set CUT_TEST_STREAM_LONG=1 explicitly")
	}
	ff, fp := os.Getenv("CUT_TEST_FFMPEG"), os.Getenv("CUT_TEST_FFPROBE")
	if !filepath.IsAbs(ff) || !filepath.IsAbs(fp) {
		t.Fatal("explicit absolute media tools required")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Minute)
	defer cancel()
	tools := DirectTools{ff, fp}
	root := t.TempDir()
	jobs := filepath.Join(root, "jobs")
	if e := os.Mkdir(jobs, 0700); e != nil {
		t.Fatal(e)
	}
	src := filepath.Join(root, "motion.mp4")
	c := exec.CommandContext(ctx, ff, "-v", "error", "-nostdin", "-n", "-f", "lavfi", "-i", "testsrc2=size=320x180:rate=30:duration=30", "-vf", "setsar=1,format=yuv420p", "-threads", "2", "-c:v", "libx264", "-preset", "ultrafast", "-bf", "0", "-g", "60", "-color_range", "tv", "-color_primaries", "bt709", "-color_trc", "bt709", "-colorspace", "bt709", "-x264-params", "colorprim=bt709:transfer=bt709:colormatrix=bt709:range=tv", "-video_track_timescale", "30000", src)
	if b, e := c.CombinedOutput(); e != nil {
		t.Fatal(e, string(b))
	}
	v, e := DiscoverDirectVideo(ctx, fp, src, 900)
	if e != nil {
		t.Fatal(e)
	}
	h, i, e := digestOrdinary(ctx, src, 20<<20)
	if e != nil {
		t.Fatal(e)
	}
	id := recID(1)
	assets := map[string]DirectAsset{id: {Path: src, SHA256: h, Bytes: i.Size()}}
	grade, e := colorlut.Parse("cube", []byte("LUT_1D_SIZE 2\n1 1 1\n0 0 0\n"))
	if e != nil {
		t.Fatal(e)
	}
	inf := grade.Info()
	n := timeline2.NeutralMotionPose()
	m := n
	m.OffsetXPPM = 200000
	m.OffsetYPPM = -100000
	m.OpacityPermille = 850
	ve := timeline2.VideoEdit{Fit: "contain", OpacityPermille: 1000, Transform: &timeline2.TransformEdit{ScalePermille: 250}, Motion: &timeline2.MotionTrack{Keys: []timeline2.MotionKey{{At: compositeTime(0, 1), Curve: "smooth", MotionPose: n}, {At: compositeTime(899, 30), Curve: "hold", MotionPose: m}}}, LUT: &timeline2.LUTEdit{SourceSHA256: inf.SHA256, TransformSHA256: inf.TransformSHA256, Format: inf.Format, IntensityPermille: 500}}
	doc := compositeTestDoc()
	doc.Duration = compositeTime(30, 1)
	doc.Sources = []timeline2.Source{{AssetID: id, Video: &v}}
	doc.Tracks = []timeline2.Track{{ID: recID(9), Name: "Animated LUT", Kind: "video", Enabled: true, Clips: []timeline2.Clip{{ID: recID(18), AssetID: id, At: compositeTime(0, 1), Start: compositeTime(0, 1), End: doc.Duration, Speed: compositeTime(1, 1), Enabled: true, Video: &ve}}}}
	o := compositeTestOptions(jobs)
	o.MaxDecodedFrames = 20000
	o.MaxSpoolBytes = 8 << 20
	o.MaxOutputBytes = 8 << 20
	o.LUTs = map[string]*colorlut.LUT{inf.TransformSHA256: grade}
	var reserved int64
	o.Reserve = func(_ context.Context, p string, n int64) (func(), error) {
		if p != jobs || n != 16<<20 || reserved != 0 {
			return nil, fmt.Errorf("storage reservation differs")
		}
		reserved = n
		return func() { reserved = 0 }, nil
	}
	type metrics struct {
		disk, rss uint64
		children  int
	}
	stop := make(chan struct{})
	done := make(chan metrics, 1)
	go func() {
		var pk metrics
		tick := time.NewTicker(250 * time.Millisecond)
		defer tick.Stop()
		for {
			var total uint64
			_ = filepath.WalkDir(root, func(p string, d os.DirEntry, e error) error {
				if e == nil && !d.IsDir() {
					if i, e := d.Info(); e == nil && i.Mode().IsRegular() {
						total += uint64(i.Size())
					}
				}
				return nil
			})
			pk.disk = max(pk.disk, total)
			rss, children := longProcessTreeRSS(os.Getpid())
			pk.rss = max(pk.rss, rss)
			pk.children = max(pk.children, children)
			select {
			case <-stop:
				done <- pk
				return
			case <-tick.C:
			}
		}
	}()
	defer func() {
		close(stop)
		p := <-done
		t.Logf("sampled 30s total fixture+job logical peak=%d bytes; test-tree RSS=%d bytes, descendants=%d (sampled Linux sums, shared pages may double count)", p.disk, p.rss, p.children)
	}()
	start := time.Now()
	r, proof, e := RenderCompositeStreamCandidate(ctx, tools, doc, assets, o)
	if e != nil {
		t.Fatal(e)
	}
	defer r.Close()
	elapsed := time.Since(start)
	if r.Frames != 900 || proof.ComparedFrames != 1800 || proof.ReferenceRGBBytes != 900*1280*720*3 || proof.ReferencePasses != 3 || r.Bytes > 8<<20 {
		t.Fatal(proof, r)
	}
	c = exec.CommandContext(ctx, fp, "-v", "error", "-threads", "2", "-select_streams", "v:0", "-count_frames", "-show_entries", "stream=nb_read_frames", "-of", "csv=p=0", r.Path)
	b, e := c.CombinedOutput()
	if e != nil || strings.TrimSpace(string(b)) != strconv.Itoa(900) {
		t.Fatal(e, string(b))
	}
	hash, recheck, e := digestOrdinary(ctx, src, 20<<20)
	if e != nil || hash != h || !sameFile(i, recheck) {
		t.Fatal("original changed", e)
	}
	hash, recheck, e = digestOrdinary(ctx, r.Path, 8<<20)
	if e != nil || hash != r.SHA256 || recheck.Size() != r.Bytes {
		t.Fatal("output changed", e)
	}
	t.Logf("actual 30s current profile: 900 frames, motion+LUT, 1800 full-frame comparisons, %d RGB bytes/pass regenerated 3×, 16MiB private reservation, %d output bytes SHA %s, RGB SHA %s, render wall %v", proof.ReferenceRGBBytes, r.Bytes, r.SHA256, proof.ReferenceSHA256, elapsed)
	if e = r.Cleanup(); e != nil {
		t.Fatal(e)
	}
	entries, e := os.ReadDir(jobs)
	if e != nil || len(entries) != 0 || reserved != 0 {
		t.Fatal("residual private job", e, entries, reserved)
	}
}

func TestCompositeStreamWideAdmissionBounds(t *testing.T) {
	doc := compositeTestDoc()
	o := compositeTestOptions("")
	o.MaxSpoolBytes = 1 << 20
	o.MaxOutputBytes = 1 << 20
	for _, size := range [][2]int{{1280, 720}, {720, 1280}, {1920, 1080}, {1080, 1920}, {3840, 2160}, {2160, 3840}} {
		for _, fps := range []int64{30, 60, 120, 240} {
			d := doc
			d.Output.Width, d.Output.Height = size[0], size[1]
			d.Output.FrameRate = compositeTime(fps, 1)
			// Permit equal-rate near-zero clips by using the fixture selected
			// source's duration and retiming while keeping a three-frame output.
			v := *d.Sources[0].Video
			v.FrameRate = &d.Output.FrameRate
			v.TimeBase = compositeTime(1, fps*1000)
			d.Sources = []timeline2.Source{{AssetID: doc.Sources[0].AssetID, Video: &v}}
			d.Duration = compositeTime(3, fps)
			d.Tracks = []timeline2.Track{{ID: recID(50), Name: "Test", Kind: "video", Enabled: true, Clips: []timeline2.Clip{{ID: recID(51), AssetID: d.Sources[0].AssetID, At: compositeTime(0, 1), Start: compositeTime(0, 1), End: d.Duration, Speed: compositeTime(1, 1), Enabled: true, Video: &timeline2.VideoEdit{Fit: "contain", OpacityPermille: 1000}}}}}
			a, e := AdmitCompositeStreamWideCandidate(d, o)
			if e != nil || a.ReferenceBytes != 3*int64(size[0]*size[1]*3) || a.ReservedBytes != 2<<20 {
				t.Fatal(size, fps, e)
			}
			// Even a project mostly containing black gaps is constrained by
			// the total canvas work ceiling, independent of compressed file size.
			tooLong := MaxStreamWideCanvasPixels/int64(size[0]*size[1]) + 1
			d.Duration = compositeTime(tooLong, fps)
			if _, e = AdmitCompositeStreamWideCandidate(d, o); e == nil {
				t.Fatal("unbounded canvas admitted", size, fps, tooLong)
			}
		}
	}
}

func TestActualCompositeStreamWideProfiles(t *testing.T) {
	if testing.Short() || os.Getenv("CUT_TEST_STREAM_WIDE") != "1" {
		t.Skip("set CUT_TEST_STREAM_WIDE=1 explicitly")
	}
	ff, fp := os.Getenv("CUT_TEST_FFMPEG"), os.Getenv("CUT_TEST_FFPROBE")
	if !filepath.IsAbs(ff) || !filepath.IsAbs(fp) {
		t.Fatal("explicit tools required")
	}
	grade, e := colorlut.Parse("cube", []byte("LUT_1D_SIZE 2\n1 1 1\n0 0 0\n"))
	if e != nil {
		t.Fatal(e)
	}
	inf := grade.Info()
	for _, size := range [][2]int{{1920, 1080}, {1080, 1920}, {3840, 2160}, {2160, 3840}} {
		for _, fps := range []int64{30, 60, 120, 240} {
			t.Run(fmt.Sprintf("%dx%d-%d", size[0], size[1], fps), func(t *testing.T) {
				ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
				defer cancel()
				tools := DirectTools{ff, fp}
				root := t.TempDir()
				jobs := filepath.Join(root, "jobs")
				if e := os.Mkdir(jobs, 0700); e != nil {
					t.Fatal(e)
				}
				path := filepath.Join(root, "wide.mp4")
				writeCompositeFixture(t, ff, path, 1, fps, false)
				v, e := DiscoverDirectVideo(ctx, fp, path, 20)
				if e != nil {
					t.Fatal(e)
				}
				hash, old, e := digestOrdinary(ctx, path, 20<<20)
				if e != nil {
					t.Fatal(e)
				}
				id := recID(1)
				assets := map[string]DirectAsset{id: {Path: path, SHA256: hash, Bytes: old.Size()}}
				rate := compositeTime(fps, 1)
				dur := compositeTime(3, fps)
				n := timeline2.NeutralMotionPose()
				m := n
				m.OffsetXPPM = 80000
				m.ScalePermille = 1100
				m.OpacityPermille = 900
				ve := timeline2.VideoEdit{Fit: "contain", OpacityPermille: 1000, Transform: &timeline2.TransformEdit{ScalePermille: 500}, Motion: &timeline2.MotionTrack{Keys: []timeline2.MotionKey{{At: compositeTime(0, 1), Curve: "linear", MotionPose: n}, {At: compositeTime(2, fps), Curve: "hold", MotionPose: m}}}, LUT: &timeline2.LUTEdit{SourceSHA256: inf.SHA256, TransformSHA256: inf.TransformSHA256, IntensityPermille: 850, Format: inf.Format}}
				doc := compositeTestDoc()
				doc.Output.Width, doc.Output.Height = size[0], size[1]
				doc.Output.FrameRate = rate
				doc.Duration = dur
				doc.Sources = []timeline2.Source{{AssetID: id, Video: &v}}
				doc.Tracks = []timeline2.Track{{ID: recID(20), Name: "Wide grader", Kind: "video", Enabled: true, Clips: []timeline2.Clip{{ID: recID(21), AssetID: id, At: compositeTime(0, 1), Start: compositeTime(1, fps), End: compositeTime(4, fps), Speed: compositeTime(1, 1), Enabled: true, Video: &ve}}}}
				o := compositeTestOptions(jobs)
				o.MaxSpoolBytes = 8 << 20
				o.MaxOutputBytes = 8 << 20
				o.LUTs = map[string]*colorlut.LUT{inf.TransformSHA256: grade}
				var reserved int64
				o.Reserve = func(_ context.Context, p string, n int64) (func(), error) {
					if p != jobs || n != 16<<20 || reserved != 0 {
						return nil, fmt.Errorf("wide unexpected storage requirement: %d", n)
					}
					reserved = n
					return func() { reserved = 0 }, nil
				}
				start := time.Now()
				r, proof, e := RenderCompositeStreamWideCandidate(ctx, tools, doc, assets, o)
				if e != nil {
					t.Fatal(e)
				}
				defer r.Close()
				if r.Frames != 3 || r.Rate != rate || r.Width != size[0] || r.Height != size[1] || proof.ComparedFrames != 6 || proof.ReferencePasses != 3 || proof.ReferenceRGBBytes != int64(3*size[0]*size[1]*3) || !validDigest(proof.ReferenceSHA256) {
					t.Fatal(r, proof)
				}
				// Independent output decoding count/timebase and original hash.
				c := exec.CommandContext(ctx, fp, "-v", "error", "-threads", "2", "-select_streams", "v:0", "-count_frames", "-show_entries", "stream=width,height,avg_frame_rate,time_base,nb_read_frames", "-of", "csv=p=0", r.Path)
				b, e := c.CombinedOutput()
				if e != nil || strings.TrimSpace(string(b)) != fmt.Sprintf("%d,%d,%d/1,1/%d,3", size[0], size[1], fps, 1000*fps) {
					t.Fatal(e, string(b))
				}
				h, now, e := digestOrdinary(ctx, path, 20<<20)
				if e != nil || h != hash || !sameFile(old, now) {
					t.Fatal("source changed", e)
				}
				h, now, e = digestOrdinary(ctx, r.Path, 8<<20)
				if e != nil || h != r.SHA256 || now.Size() != r.Bytes {
					t.Fatal("candidate changed", e)
				}
				t.Logf("actual %dx%d %dfps motion+LUT: 3 presented frames, 6 full stored/presented pixel comparisons, RGB %d bytes/pass regenerated 3x under %d job reserve; MP4 %d bytes SHA %s, wall %v", size[0], size[1], fps, proof.ReferenceRGBBytes, reserved, r.Bytes, r.SHA256, time.Since(start))
				if e = r.Cleanup(); e != nil {
					t.Fatal(e)
				}
				entries, e := os.ReadDir(jobs)
				if e != nil || len(entries) != 0 || reserved != 0 {
					t.Fatal("wide candidate cleanup", e, entries, reserved)
				}
			})
		}
	}
}

func TestStreamCaptionPairingGuards(t *testing.T) {
	p := timeline2.Plan{Width: 2, Height: 2, Frames: 2}
	a := &compositeCaptionAdmission{spans: []captionSpan{{1, 2}}, active: 1}
	w := newStreamCaptionProofWriter(context.Background(), p, a, nil)
	frame := make([]byte, 12)
	if _, e := w.baseWriter().Write(frame); e == nil {
		t.Fatal("base written on inactive frame")
	}
	w.frame = 1
	if _, e := w.Write(frame); e == nil {
		t.Fatal("missing active base accepted")
	}
	if _, e := w.baseWriter().Write(frame[:9]); e == nil {
		t.Fatal("short base accepted")
	}
	if _, e := w.baseWriter().Write(frame); e != nil {
		t.Fatal(e)
	}
	if _, e := w.baseWriter().Write(frame); e == nil {
		t.Fatal("duplicate base accepted")
	}
	if _, e := w.Write(frame[:9]); e == nil {
		t.Fatal("short post accepted")
	}
	if _, e := w.finish(); e == nil {
		t.Fatal("unfinished paired frame accepted")
	}
}

func streamCaptionFixture(end timeline2.Time) *DirectCaptionSpec {
	style := stylev2.Style{FontID: raster.DejaVuID, FontSizeBps: 550, LineHeightBps: 12000, TextColor: "#ffffffff", Outline: stylev2.Outline{Enabled: true, WidthMilliEm: 55, Color: "#ff962aff"}, Shadow: stylev2.Shadow{Enabled: true, OffsetYMilliEm: 50, BlurMilliEm: 60, Color: "#000000cc"}, Background: stylev2.Background{Enabled: true, Color: "#142030e0", PaddingXMilliEm: 250, PaddingYMilliEm: 150, RadiusMilliEm: 140}, Position: stylev2.Position{XBps: 5000, YBps: 8500, Anchor: "bottom-center", Align: "center", MaxWidthBps: 9000, Direction: "auto"}, Animation: stylev2.Animation{Keyframes: []stylev2.Keyframe{}}}
	return &DirectCaptionSpec{Track: stylev2.Track{Version: 2, Cues: []stylev2.Cue{{ID: recID(80), Start: compositeTime(0, 1), End: end, Text: "Stream proof", Style: style}}}, Face: raster.BundledFace(), MaxCues: 8, MaxPixelWork: 6_000_000_000}
}

func TestActualCompositeStreamStyledProfiles(t *testing.T) {
	if testing.Short() || os.Getenv("CUT_TEST_STREAM_STYLED") != "1" {
		t.Skip("set CUT_TEST_STREAM_STYLED=1 explicitly")
	}
	ff, fp := os.Getenv("CUT_TEST_FFMPEG"), os.Getenv("CUT_TEST_FFPROBE")
	if !filepath.IsAbs(ff) || !filepath.IsAbs(fp) {
		t.Fatal("explicit media tools")
	}
	for _, cfg := range []struct {
		w, h int
		fps  int64
	}{{1280, 720, 30}, {3840, 2160, 240}, {2160, 3840, 240}} {
		t.Run(fmt.Sprintf("%dx%d-%d", cfg.w, cfg.h, cfg.fps), func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
			defer cancel()
			tools := DirectTools{ff, fp}
			root := t.TempDir()
			jobs := filepath.Join(root, "jobs")
			if e := os.Mkdir(jobs, 0700); e != nil {
				t.Fatal(e)
			}
			path := filepath.Join(root, "stream-styled.mp4")
			writeCompositeFixture(t, ff, path, 1, cfg.fps, false)
			v, e := DiscoverDirectVideo(ctx, fp, path, 20)
			if e != nil {
				t.Fatal(e)
			}
			hash, old, e := digestOrdinary(ctx, path, 20<<20)
			if e != nil {
				t.Fatal(e)
			}
			id := recID(1)
			assets := map[string]DirectAsset{id: {Path: path, SHA256: hash, Bytes: old.Size()}}
			grade, e := colorlut.Parse("cube", []byte("LUT_1D_SIZE 2\n1 1 1\n0 0 0\n"))
			if e != nil {
				t.Fatal(e)
			}
			inf := grade.Info()
			n := timeline2.NeutralMotionPose()
			m := n
			m.OffsetXPPM = 70000
			m.ScalePermille = 1200
			ve := timeline2.VideoEdit{Fit: "contain", OpacityPermille: 1000, Transform: &timeline2.TransformEdit{ScalePermille: 500}, Motion: &timeline2.MotionTrack{Keys: []timeline2.MotionKey{{At: compositeTime(0, 1), Curve: "linear", MotionPose: n}, {At: compositeTime(1, cfg.fps), Curve: "hold", MotionPose: m}}}, LUT: &timeline2.LUTEdit{SourceSHA256: inf.SHA256, TransformSHA256: inf.TransformSHA256, Format: inf.Format, IntensityPermille: 700}}
			doc := compositeTestDoc()
			doc.Output.Width, doc.Output.Height = cfg.w, cfg.h
			doc.Output.FrameRate = compositeTime(cfg.fps, 1)
			doc.Duration = compositeTime(3, cfg.fps)
			doc.Sources = []timeline2.Source{{AssetID: id, Video: &v}}
			doc.Tracks = []timeline2.Track{{ID: recID(35), Name: "Motion with black gap", Kind: "video", Enabled: true, Clips: []timeline2.Clip{{ID: recID(36), AssetID: id, At: compositeTime(1, cfg.fps), Start: compositeTime(1, cfg.fps), End: compositeTime(3, cfg.fps), Speed: compositeTime(1, 1), Enabled: true, Video: &ve}}}}
			o := compositeTestOptions(jobs)
			o.MaxSpoolBytes = 4 << 20
			o.MaxOutputBytes = 4 << 20
			o.LUTs = map[string]*colorlut.LUT{inf.TransformSHA256: grade}
			o.StyledCaptions = streamCaptionFixture(compositeTime(2, cfg.fps))
			if cfg.h == 3840 {
				// The same font-relative outline is 12 pixels at this
				// portrait height, exceeding the existing 8-pixel gate.
				// Refuse that request before using a qualified 7px outline.
				if _, e := AdmitCompositeStreamStyledCandidate(doc, o); e == nil {
					t.Fatal("oversized portrait outline admitted")
				}
				o.StyledCaptions.Track.Cues[0].Style.Outline.WidthMilliEm = 35
			}

			var reserved int64
			reserves, releases := 0, 0
			o.Reserve = func(_ context.Context, p string, k int64) (func(), error) {
				if p != jobs || k != o.MaxSpoolBytes+o.MaxOutputBytes+StyledCaptionScratch || reserved != 0 {
					return nil, fmt.Errorf("styled streaming reservation differs")
				}
				reserved = k
				reserves++
				return func() { reserved = 0; releases++ }, nil
			}
			o.OnOrphan = func(*DirectResult) { t.Error("styled streaming orphan") }
			a, e := AdmitCompositeStreamStyledCandidate(doc, o)
			if e != nil {
				t.Fatal(e)
			}
			if a.CaptionReferenceBytes != 2*int64(cfg.w*cfg.h*3) || a.CaptionActiveFrames != 2 || a.ReferencePasses != 3 {
				t.Fatal(a)
			}
			bad := o
			bad.MaxDecodedFrames = a.DecodeFrames - 1
			if _, e = AdmitCompositeStreamStyledCandidate(doc, bad); e == nil {
				t.Fatal("RGBA decode work omitted")
			}
			bad = o
			ss := *o.StyledCaptions
			ss.MaxPixelWork = int64(cfg.w*cfg.h*3*5) - 1
			bad.StyledCaptions = &ss
			if _, e = AdmitCompositeStreamStyledCandidate(doc, bad); e == nil {
				t.Fatal("caption pixel budget omitted")
			}
			if _, e = AdmitCompositeStreamWideCandidate(doc, o); e == nil {
				t.Fatal("silent candidate discarded caption")
			}
			maxBytes := int64(0)
			o.Progress = func(_ string, _, _ int64) {
				var total int64
				_ = filepath.WalkDir(jobs, func(p string, d os.DirEntry, e error) error {
					if e != nil {
						return e
					}
					if !d.IsDir() {
						if strings.HasSuffix(p, ".rgb") {
							t.Error("persisted raw frame reference")
						}
						if i, e := d.Info(); e == nil {
							total += i.Size()
						}
					}
					return nil
				})
				maxBytes = max(maxBytes, total)
			}
			start := time.Now()
			r, proof, e := RenderCompositeStreamStyledCandidate(ctx, tools, doc, assets, o)
			if e != nil {
				t.Fatal(e)
			}
			defer r.Close()
			if r.Styled == nil || r.Styled.ActiveFrames != 2 || r.Styled.VisibleFrames != 2 || r.Styled.StrongChangedPixels < 64 || r.Styled.Frames != 3 || !validDigest(r.Styled.ReferenceRGBA) || !validDigest(r.Styled.DecodedRGBA) || !validDigest(proof.CaptionBaseSHA256) || proof.CaptionBaseRGBBytes != a.CaptionReferenceBytes || proof.ComparedFrames != 6 || proof.StyledComparedFrames != 6 || proof.ReferencePasses != 3 {
				t.Fatal(r.Styled, proof)
			}
			c := exec.CommandContext(ctx, fp, "-v", "error", "-threads", "2", "-select_streams", "v:0", "-count_frames", "-show_entries", "stream=width,height,avg_frame_rate,time_base,nb_read_frames", "-of", "csv=p=0", r.Path)
			b, e := c.CombinedOutput()
			if e != nil || strings.TrimSpace(string(b)) != fmt.Sprintf("%d,%d,%d/1,1/%d,3", cfg.w, cfg.h, cfg.fps, 1000*cfg.fps) {
				t.Fatal(e, string(b))
			}
			h, i, e := digestOrdinary(ctx, r.Path, o.MaxOutputBytes)
			if e != nil || h != r.SHA256 || i.Size() != r.Bytes {
				t.Fatal("styled candidate changed", e)
			}
			h, i, e = digestOrdinary(ctx, path, 20<<20)
			if e != nil || h != hash || !sameFile(old, i) {
				t.Fatal("styled original changed", e)
			}
			t.Logf("actual streamed %dx%d %dfps LUT/motion + styled captions 3 frames: active/visible 2/2 (one active black gap), strong changed px=%d, post RGB=%d bytes and active base RGB=%d bytes per pass, both full YUV and RGBA stored/presented proofs, output=%d bytes, sampled job phase bytes=%d, private reserve=%d, wall=%v", cfg.w, cfg.h, cfg.fps, r.Styled.StrongChangedPixels, proof.ReferenceRGBBytes, proof.CaptionBaseRGBBytes, r.Bytes, maxBytes, reserved, time.Since(start))
			checkEmpty := func() {
				entries, e := os.ReadDir(jobs)
				if e != nil || len(entries) != 0 || reserved != 0 || reserves != releases {
					t.Fatal("styled streaming cleanup", e, entries, reserved, reserves, releases)
				}
			}
			if e = r.Cleanup(); e != nil {
				t.Fatal(e)
			}
			checkEmpty()
			if cfg.w == 1280 {
				// A missing caption must fail the *independent RGBA* gate,
				// even without relying on a YUV comparator to reject it.
				silent := o
				silent.StyledCaptions = nil
				silent.Reserve = compositeTestOptions(jobs).Reserve
				silent.Progress = nil
				wrong, _, e := RenderCompositeStreamWideCandidate(ctx, tools, doc, assets, silent)
				if e != nil {
					t.Fatal(e)
				}
				defer wrong.Close()
				ref := &streamCompositeReference{ctxSources: map[string]*timeline2.Video{id: &v}, records: assets, a: a, tools: tools, expected: proof.ReferenceSHA256, expectedBase: proof.CaptionBaseSHA256}
				ref.expectedBase = strings.Repeat("b", 64)
				if e = ref.produce(ctx, io.Discard); e == nil {
					t.Fatal("changed active-base hash accepted")
				}
				ref.expectedBase = proof.CaptionBaseSHA256
				var z DirectCaptionEvidence
				if e = ref.produceStyledProof(ctx, io.Discard, wrong.Path, false, &z); e == nil {
					t.Fatal("captionless substitute accepted")
				}
				if e = wrong.Cleanup(); e != nil {
					t.Fatal(e)
				}
				checkEmpty()
				// Stop during the real paint/verification phase; no
				// staged candidate, orphan, reservation or pipe can leak.
				stopCtx, stop := context.WithCancel(ctx)
				defer stop()
				o.Progress = func(phase string, _, _ int64) {
					if phase == "verify-stream-presented" {
						stop()
					}
				}
				if x, _, e := RenderCompositeStreamStyledCandidate(stopCtx, tools, doc, assets, o); e == nil || x != nil {
					t.Fatal("styled canceled candidate returned")
				}
				checkEmpty()
			}
		})
	}
}
