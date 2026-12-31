package streammedia

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"github.com/geminert6-art/cut/captions/raster"
	"github.com/geminert6-art/cut/captions/stylev2"
	"github.com/geminert6-art/cut/colorlut"
	"github.com/geminert6-art/cut/timeline2"
	"image"
	"image/png"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

func previewTestTools(t *testing.T) DirectTools {
	t.Helper()
	if testing.Short() {
		t.Skip("actual local preview media tests")
	}
	ff, fp := os.Getenv("CUT_TEST_FFMPEG"), os.Getenv("CUT_TEST_FFPROBE")
	if ff == "" || fp == "" {
		t.Skip("explicit qualified local media tools required")
	}
	return DirectTools{ff, fp}
}
func previewTestOptions() ProgramPreviewOptions {
	return ProgramPreviewOptions{MaxAssetBytes: 20 << 20, MaxDecodedFrames: 4096}
}
func previewFixtures(t *testing.T, tools DirectTools, d *timeline2.Document) map[string]DirectAsset {
	t.Helper()
	ctx := context.Background()
	records := map[string]DirectAsset{}
	dir := t.TempDir()
	for i, fps := range []int64{24, 60} {
		if i >= len(d.Sources) {
			break
		}
		path := filepath.Join(dir, fmt.Sprintf("clip-%d.mp4", i))
		writeCompositeFixture(t, tools.FFmpeg, path, i, fps, false)
		v, e := DiscoverDirectVideo(ctx, tools.FFprobe, path, 100)
		if e != nil {
			t.Fatal(e)
		}
		d.Sources[i].Video = &v
		hash, info, e := digestOrdinary(ctx, path, 20<<20)
		if e != nil {
			t.Fatal(e)
		}
		records[d.Sources[i].AssetID] = DirectAsset{Path: path, SHA256: hash, Bytes: info.Size()}
	}
	return records
}
func checkedPreviewPNG(t *testing.T, d timeline2.Document, r *ProgramPreviewResult, ordinal int64) image.Image {
	t.Helper()
	if r == nil || r.Frame != ordinal || r.SHA256 != previewHash(r.PNG) || len(r.PNG) > int(MaxProgramPreviewPNGBytes) {
		t.Fatal("preview receipt differs", r == nil)
	}
	b, e := d.Bytes()
	if e != nil || previewHash(b) != r.DocumentSHA256 {
		t.Fatal("document receipt differs", e)
	}
	im, e := png.Decode(bytes.NewReader(r.PNG))
	if e != nil {
		t.Fatal(e)
	}
	if im.Bounds() != image.Rect(0, 0, r.Width, r.Height) || r.CanvasWidth != d.Output.Width || r.CanvasHeight != d.Output.Height {
		t.Fatal("wrong preview geometry")
	}
	return im
}
func pRGB(im image.Image, x, y int) [3]int {
	r, g, b, a := im.At(x, y).RGBA()
	if a != 65535 {
		panic("preview must be opaque")
	}
	return [3]int{int(r >> 8), int(g >> 8), int(b >> 8)}
}
func TestActualProgramPreviewMixedSourcesExactFrames(t *testing.T) {
	tools := previewTestTools(t)
	ctx := context.Background()
	doc := compositeTestDoc()
	records := previewFixtures(t, tools, &doc)
	o := previewTestOptions()
	points := [][2]int{{100, 100}, {740, 100}, {840, 80}, {1090, 80}, {840, 300}, {1090, 300}, {1200, 100}, {1000, 400}}
	maxErr, count := 0, 0
	start := time.Now()
	for _, f := range []int64{13, 0, 6, 2, 11, 4, 9, 12} {
		r, e := PreviewProgramFrame(ctx, tools, doc, records, f, o)
		if e != nil {
			t.Fatal(f, e)
		}
		im := checkedPreviewPNG(t, doc, r, f)
		var base float64
		var wantSrc []int64
		if f >= 2 && f < 12 {
			ord := 1 + (f-2)*4/5
			wantSrc = append(wantSrc, ord)
			base = float64(20 + ord*19)
		}
		if f >= 4 && f < 10 {
			wantSrc = append(wantSrc, 2+f-4)
		}
		if len(r.Layers) != len(wantSrc) {
			t.Fatal("layer count", f, len(r.Layers))
		}
		for j, l := range r.Layers {
			if l.SourceFrame != wantSrc[j] || l.AssetID != doc.Sources[j].AssetID || l.ClipID != doc.Tracks[j].Clips[0].ID || l.SourceSHA256 != records[l.AssetID].SHA256 {
				t.Fatal("source ordinal/digest receipt", f, l)
			}
		}
		for _, pt := range points {
			x, y := pt[0], pt[1]
			want := [3]float64{base, base, base}
			if f >= 4 && f < 10 && x >= 757 && x < 1162 && y >= 0 && y < 360 {
				sx := 80 + int(float64(y)*160/360)
				sy := 179 - int(float64(x-757)*180/405)
				red, g, b := fixtureCompositeColor(1, int(2+f-4), sx, sy)
				luma := .2126*float64(red) + .7152*float64(g) + .0722*float64(b)
				for k, v := range []int{red, g, b} {
					sat := luma + .7*(float64(v)-luma)
					grade := math.Round(math.Min(255, math.Max(0, 127.5+.9*(sat-127.5)+.05*255)))
					want[k] = math.Round(.6*grade + .4*base)
				}
			}
			got := pRGB(im, x, y)
			for k, v := range want {
				delta := absInt(got[k] - int(v))
				maxErr = max(maxErr, delta)
				if delta > 7 {
					t.Fatalf("frame %d pixel %v got %v expected %v", f, pt, got, want)
				}
				count++
			}
		}
	}
	t.Logf("8 nonsequential actual program previews, %d independent channel checks, max code delta %d; elapsed %s", count, maxErr, time.Since(start).Round(time.Millisecond))
	// Digitally prove downsample is the final exact composed image sampled at
	// preview pixel centers, NOT a source thumbnail or a separately graded proxy.
	f := int64(6)
	large, e := PreviewProgramFrame(ctx, tools, doc, records, f, o)
	if e != nil {
		t.Fatal(e)
	}
	o.MaxWidth, o.MaxHeight = 640, 360
	small, e := PreviewProgramFrame(ctx, tools, doc, records, f, o)
	if e != nil {
		t.Fatal(e)
	}
	a, b := checkedPreviewPNG(t, doc, large, f), checkedPreviewPNG(t, doc, small, f)
	for y := 0; y < 360; y++ {
		for x := 0; x < 640; x++ {
			if pRGB(b, x, y) != pRGB(a, 2*x+1, 2*y+1) {
				t.Fatal("postcomposition preview scaling differs", x, y)
			}
		}
	}
	t.Log("actual 640x360 PNG: all 230400 preview pixels match original composed raster")
}
func TestActualProgramPreviewVariableSpeedMotionAndLUT(t *testing.T) {
	tools := previewTestTools(t)
	ctx := context.Background()
	doc := compositeTestDoc()
	doc.Sources = doc.Sources[:1]
	doc.Tracks = doc.Tracks[:1]
	records := previewFixtures(t, tools, &doc)
	o := previewTestOptions()
	l, e := colorlut.Parse("cube", []byte("LUT_1D_SIZE 2\n1 1 1\n0 0 0\n"))
	if e != nil {
		t.Fatal(e)
	}
	info := l.Info()
	o.LUTs = map[string]*colorlut.LUT{info.TransformSHA256: l}
	c := &doc.Tracks[0].Clips[0]
	c.Video.LUT = &timeline2.LUTEdit{SourceSHA256: info.SHA256, TransformSHA256: info.TransformSHA256, Format: info.Format, IntensityPermille: 1000}
	left, right := timeline2.NeutralMotionPose(), timeline2.NeutralMotionPose()
	left.OffsetXPPM = -500000
	right.OffsetXPPM = 500000
	c.Video.Motion = &timeline2.MotionTrack{Keys: []timeline2.MotionKey{{At: compositeTime(0, 1), Curve: "linear", MotionPose: left}, {At: compositeTime(9, 30), Curve: "hold", MotionPose: right}}}
	// 10 output frames, 8 source frames. First 5 frames spend 2 source
	// frames, final 5 spend 6. Average speed is unchanged (=1).
	c.Ramp = &timeline2.SpeedRamp{Keys: []timeline2.SpeedRampKey{{At: compositeTime(0, 1), SourceOffset: compositeTime(0, 1)}, {At: compositeTime(5, 30), SourceOffset: compositeTime(2, 24)}, {At: compositeTime(10, 30), SourceOffset: compositeTime(8, 24)}}}
	for _, f := range []int64{2, 4, 6, 7, 9, 11} {
		r, e := PreviewProgramFrame(ctx, tools, doc, records, f, o)
		if e != nil {
			t.Fatal(f, e)
		}
		im := checkedPreviewPNG(t, doc, r, f)
		local := f - 2
		src := 1 + local*2/5
		if local >= 5 {
			src = 3 + (local-5)*6/5
		}
		if len(r.Layers) != 1 || r.Layers[0].SourceFrame != src {
			t.Fatal("speed-ramp ordinal mismatch", f, src, r.Layers)
		}
		want := 255 - (20 + int(src)*19)
		shift := int(math.Round(1280 * (-.5 + float64(local)/9)))
		for _, x := range []int{100, 400, 880, 1180} {
			exp := 0
			if x >= shift && x < shift+1280 {
				exp = want
			}
			for _, got := range pRGB(im, x, 360) {
				if absInt(got-exp) > 4 {
					t.Fatalf("frame %d src %d shift %d x %d got %d want %d", f, src, shift, x, got, exp)
				}
			}
		}
	}
	t.Log("6 independently tested variable-speed source ordinals with interpolated pose and real inverted LUT pixels")
	o.LUTs = nil
	if r, e := PreviewProgramFrame(ctx, tools, doc, records, 2, o); e == nil || r != nil {
		t.Fatal("accepted missing active LUT")
	}
}

func TestProgramPreviewBlackGapAtFourHoursAndBounds(t *testing.T) {
	// No decoder is required to show a proven black interval; the tools
	// still must be explicit absolute paths. Preview the *last* 4h ordinal.
	tools := DirectTools{filepath.Join(t.TempDir(), "ffmpeg"), filepath.Join(t.TempDir(), "ffprobe")}
	d := compositeTestDoc()
	d.Sources = []timeline2.Source{}
	d.Tracks = []timeline2.Track{}
	d.Duration = compositeTime(14400, 1)
	d.Output.FrameRate = compositeTime(240, 1)
	d.Output.Width, d.Output.Height = 2160, 3840
	o := previewTestOptions()
	o.MaxWidth, o.MaxHeight = 360, 640
	ordinal := int64(14400*240 - 1)
	r, e := PreviewProgramFrame(context.Background(), tools, d, nil, ordinal, o)
	if e != nil {
		t.Fatal(e)
	}
	im := checkedPreviewPNG(t, d, r, ordinal)
	if r.DecodeFrames != 0 || len(r.Layers) != 0 || im.Bounds() != image.Rect(0, 0, 360, 640) {
		t.Fatal("black gap metadata")
	}
	for y := 0; y < 640; y++ {
		for x := 0; x < 360; x++ {
			if pRGB(im, x, y) != [3]int{} {
				t.Fatal("black gap not black")
			}
		}
	}
	// Explicitly refuse non-exact ordinal, incomplete size caps, unsupported
	// fractional profile, non-grid duration and a fifth overlapping layer.
	for _, badOrdinal := range []int64{-1, ordinal + 1} {
		if x, e := PreviewProgramFrame(context.Background(), tools, d, nil, badOrdinal, o); e == nil || x != nil {
			t.Fatal("invalid ordinal accepted")
		}
	}
	odd := o
	odd.MaxWidth = 0
	if x, e := PreviewProgramFrame(context.Background(), tools, d, nil, 0, odd); e == nil || x != nil {
		t.Fatal("only one size cap accepted")
	}
	bad := d
	bad.Output.FrameRate = compositeTime(30000, 1001)
	if x, e := PreviewProgramFrame(context.Background(), tools, bad, nil, 0, o); e == nil || x != nil {
		t.Fatal("fractional preview accepted")
	}
	bad = d
	bad.Duration = compositeTime(5, 997)
	if x, e := PreviewProgramFrame(context.Background(), tools, bad, nil, 0, o); e == nil || x != nil {
		t.Fatal("non-frame-grid duration accepted")
	}
	bad = compositeTestDoc()
	for i := 0; i < 3; i++ {
		tr := bad.Tracks[0]
		tr.ID = recID(290 + i)
		clip := tr.Clips[0]
		clip.ID = recID(300 + i)
		tr.Clips = []timeline2.Clip{clip}
		bad.Tracks = append(bad.Tracks, tr)
	}
	if x, e := PreviewProgramFrame(context.Background(), tools, bad, nil, 0, o); e == nil || x != nil {
		t.Fatal("unsupported later 5-layer overlap silently accepted")
	}
	cancelCtx, cancel := context.WithCancel(context.Background())
	cancel()
	if x, e := PreviewProgramFrame(cancelCtx, tools, d, nil, 0, o); !errors.Is(e, context.Canceled) || x != nil {
		t.Fatal("pre-cancelled preview", e)
	}
}
func TestActualProgramPreviewCaptionsIndependentBoundAndReceipts(t *testing.T) {
	tools := previewTestTools(t)
	d := compositeTestDoc()
	d.Sources = []timeline2.Source{}
	d.Tracks = []timeline2.Track{}
	d.Duration = compositeTime(14400, 1)
	// Real caption on an otherwise black gap at the end of 4h; only one
	// frame is captioned so no export-duration raster work is necessary.
	cue := stylev2.Cue{ID: recID(800), Start: compositeTime(14399, 1), End: d.Duration, Text: "LOCAL FRAME", Style: stylev2.Style{FontID: raster.DejaVuID, FontSizeBps: 650, LineHeightBps: 12500, TextColor: "#ffffffff", Outline: stylev2.Outline{Color: "#000000ff"}, Shadow: stylev2.Shadow{Color: "#000000ff"}, Background: stylev2.Background{Color: "#000000ff"}, Position: stylev2.Position{XBps: 5000, YBps: 5000, Anchor: "center", Align: "center", MaxWidthBps: 9000, Direction: "auto"}, Animation: stylev2.Animation{Keyframes: []stylev2.Keyframe{}}}}
	face := raster.BundledFace()
	spec := &DirectCaptionSpec{Track: stylev2.Track{Version: 2, Cues: []stylev2.Cue{cue}}, Face: face, MaxCues: 2, MaxPixelWork: 3 * 1280 * 720}
	o := previewTestOptions()
	o.StyledCaptions = spec
	f := int64(14399*30 + 15)
	r, e := PreviewProgramFrame(context.Background(), tools, d, nil, f, o)
	if e != nil {
		t.Fatal(e)
	}
	im := checkedPreviewPNG(t, d, r, f)
	cb, e := spec.Track.CanonicalBytes(d.Duration)
	if e != nil || !r.CaptionActive || r.CaptionSHA256 != previewHash(cb) || r.FontSHA256 != raster.DejaVuSHA || len(r.Layers) != 0 {
		t.Fatal("caption frame proof differs", e)
	}
	count := 0
	for y := 240; y < 480; y++ {
		for x := 200; x < 1080; x++ {
			if pRGB(im, x, y)[0] > 190 {
				count++
			}
		}
	}
	if count < 900 {
		t.Fatal("actual caption does not show expected centered bright glyphs", count)
	}
	before, e := PreviewProgramFrame(context.Background(), tools, d, nil, f-30, o)
	if e != nil {
		t.Fatal(e)
	}
	bitmap := checkedPreviewPNG(t, d, before, f-30)
	if before.CaptionActive || before.CaptionSHA256 != r.CaptionSHA256 {
		t.Fatal("inactive caption receipt")
	}
	for y := 240; y < 480; y++ {
		for x := 200; x < 1080; x++ {
			if pRGB(bitmap, x, y) != [3]int{} {
				t.Fatal("caption rendered outside cue")
			}
		}
	}
	spec.Face.Bytes[0] ^= 0xff // not a safe digest-bound face anymore.
	if x, e := PreviewProgramFrame(context.Background(), tools, d, nil, f, o); e == nil || x != nil {
		t.Fatal("changed font accepted")
	}
	t.Logf("actual licensed caption at ordinal %d after nearly 4h, %d bright glyph pixels; inactive gap exact", f, count)
}
func TestActualProgramPreviewSourceRefusalAndCancellation(t *testing.T) {
	tools := previewTestTools(t)
	doc := compositeTestDoc()
	doc.Tracks = doc.Tracks[:1]
	doc.Sources = doc.Sources[:1]
	records := previewFixtures(t, tools, &doc)
	o := previewTestOptions()
	id := doc.Sources[0].AssetID
	orig := records[id]
	f := int64(3)
	reject := func(d timeline2.Document, o ProgramPreviewOptions) {
		t.Helper()
		if r, e := PreviewProgramFrame(context.Background(), tools, d, records, f, o); e == nil || r != nil {
			t.Fatal("invalid source/bounds accepted")
		}
	}
	x := orig
	x.SHA256 = string(bytes.Repeat([]byte{'d'}, 64))
	records[id] = x
	reject(doc, o)
	records[id] = orig
	x = orig
	x.Bytes++
	records[id] = x
	reject(doc, o)
	records[id] = orig
	delete(records, id)
	reject(doc, o)
	records[id] = orig
	bad := o
	bad.MaxAssetBytes = orig.Bytes - 1
	reject(doc, bad)
	bad = o
	bad.MaxDecodedFrames = 35
	reject(doc, bad) // 12 frames * 3 reads needed
	s := *doc.Sources[0].Video
	doc.Sources[0].Video = &s
	s.Width += 2
	reject(doc, o)
	s.Width -= 2
	s.Rotation = 90
	reject(doc, o)
	s.Rotation = 0
	short, cancel := context.WithTimeout(context.Background(), time.Millisecond)
	defer cancel()
	if r, e := PreviewProgramFrame(short, tools, doc, records, f, o); e == nil || r != nil {
		t.Fatal("deadline ignored")
	}
	// Keep persisted bytes intact even after refusals.
	hash, _, e := digestOrdinary(context.Background(), orig.Path, 20<<20)
	if e != nil || hash != orig.SHA256 {
		t.Fatal("preview changed original media")
	}
}

// Encoded source and displayed canvas have the real UHD/240 profile. Use
// explicit synthetic limited-range YUV samples to independently predict each
// displayed RGB value; this is still-frame qualification, not real-time.
func TestActualProgramPreviewUHD240BothOrientations(t *testing.T) {
	tools := previewTestTools(t)
	for _, wh := range [][2]int{{3840, 2160}, {2160, 3840}} {
		w, h := wh[0], wh[1]
		t.Run(fmt.Sprintf("%dx%d", w, h), func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
			defer cancel()
			dir := t.TempDir()
			src := filepath.Join(dir, "source.mp4")
			n := w * h
			raw := make([]byte, n*3/2*3)
			for f, v := range []byte{48, 112, 176} {
				frame := raw[f*n*3/2 : (f+1)*n*3/2]
				for i := 0; i < n; i++ {
					frame[i] = v
				}
				for i := n; i < len(frame); i++ {
					frame[i] = 128
				}
			}
			cmd := exec.CommandContext(ctx, tools.FFmpeg, "-v", "error", "-nostdin", "-n", "-f", "rawvideo", "-pix_fmt", "yuv420p", "-video_size", fmt.Sprintf("%dx%d", w, h), "-framerate", "240", "-i", "pipe:0", "-vf", "setsar=1", "-c:v", "libx264", "-preset", "ultrafast", "-threads", "2", "-qp", "0", "-g", "1", "-bf", "0", "-pix_fmt", "yuv420p", "-color_range", "tv", "-colorspace", "bt709", "-color_primaries", "bt709", "-color_trc", "bt709", "-x264-params", "colorprim=bt709:transfer=bt709:colormatrix=bt709:range=tv", "-video_track_timescale", "240000", src)
			cmd.Stdin = bytes.NewReader(raw)
			if out, e := cmd.CombinedOutput(); e != nil {
				t.Fatal(e, string(out))
			}
			raw = nil
			v, e := DiscoverDirectVideo(ctx, tools.FFprobe, src, 3)
			if e != nil {
				t.Fatal(e)
			}
			sha, info, e := digestOrdinary(ctx, src, 20<<20)
			if e != nil {
				t.Fatal(e)
			}
			d := compositeTestDoc()
			d.Output.Width, d.Output.Height = w, h
			d.Output.FrameRate = compositeTime(240, 1)
			d.Duration = compositeTime(3, 240)
			d.Sources = d.Sources[:1]
			d.Sources[0].Video = &v
			d.Tracks = d.Tracks[:1]
			c := &d.Tracks[0].Clips[0]
			c.At = compositeTime(0, 1)
			c.Start = compositeTime(0, 1)
			c.End = d.Duration
			o := previewTestOptions()
			// Independently decode ALL original source frames in order (no
			// selected-frame trim), validate the encoded source YUV fixture,
			// and retain RGB samples at full and final preview raster points.
			yuv := exec.CommandContext(ctx, tools.FFmpeg, "-v", "error", "-nostdin", "-i", src, "-map", "0:v:0", "-c:v", "rawvideo", "-threads", "1", "-pix_fmt", "yuv420p", "-f", "rawvideo", "pipe:1")
			yp, e := yuv.StdoutPipe()
			if e != nil {
				t.Fatal(e)
			}
			if e = yuv.Start(); e != nil {
				t.Fatal(e)
			}
			defer func() {
				if yuv.ProcessState == nil {
					_ = yuv.Process.Kill()
					_ = yuv.Wait()
				}
			}()
			plane := make([]byte, n*3/2)
			for k, v := range []byte{48, 112, 176} {
				if _, e = io.ReadFull(yp, plane); e != nil {
					t.Fatal(k, e)
				}
				for i, x := range plane {
					want := byte(128)
					if i < n {
						want = v
					}
					if absInt(int(x)-int(want)) > 5 {
						t.Fatalf("encoded UHD source fixture %d differs at %d: got %d want %d", k, i, x, want)
					}
				}
			}
			if e = exactReferenceEOF(yp); e != nil {
				t.Fatal(e)
			}
			if e = yuv.Wait(); e != nil {
				t.Fatal(e)
			}
			all, e := openFrames(ctx, tools, src, 0, "scale=in_color_matrix=bt709:in_range=tv:out_range=pc,format=rgb24", false)
			if e != nil {
				t.Fatal(e)
			}
			defer all.abort()
			px := make([]byte, n*3)
			var expected [3][3][3]int
			var gradeDigest [3]string
			for k := 0; k < 3; k++ {
				if _, e = io.ReadFull(all.rd, px); e != nil {
					t.Fatal(e)
				}
				rw, rh := w, h
				if k != 2 {
					if w > h {
						rw, rh = 960, 540
					} else {
						rw, rh = 540, 960
					}
				}
				// Full expected RGB digest of the independently decoded ordinal;
				// scaled cases apply the independently specified center sample
				// once, after decoding. No renderer-produced pixels are used.
				if k == 2 {
					gradeDigest[k] = previewHash(px)
				} else {
					shash := sha256.New()
					row := make([]byte, rw*3)
					for yy := 0; yy < rh; yy++ {
						sy := ((2*yy + 1) * h) / (2 * rh)
						for xx := 0; xx < rw; xx++ {
							sx := ((2*xx + 1) * w) / (2 * rw)
							i := (sy*w + sx) * 3
							copy(row[xx*3:xx*3+3], px[i:i+3])
						}
						shash.Write(row)
					}
					gradeDigest[k] = fmt.Sprintf("%x", shash.Sum(nil))
				}
				for i, pt := range [][2]int{{0, 0}, {rw - 1, rh - 1}, {rw / 2, rh / 2}} {
					sx, sy := ((2*pt[0]+1)*w)/(2*rw), ((2*pt[1]+1)*h)/(2*rh)
					at := (sy*w + sx) * 3
					for c := 0; c < 3; c++ {
						expected[k][i][c] = int(px[at+c])
					}
				}
			}
			if e = all.finish(); e != nil {
				t.Fatal(e)
			}
			for _, f := range []int64{2, 0, 1} {
				if f != 2 {
					o.MaxWidth, o.MaxHeight = 960, 960
				}
				r, e := PreviewProgramFrame(ctx, tools, d, map[string]DirectAsset{c.AssetID: {Path: src, SHA256: sha, Bytes: info.Size()}}, f, o)
				if e != nil {
					t.Fatal(f, e)
				}
				im := checkedPreviewPNG(t, d, r, f)
				if len(r.Layers) != 1 || r.Layers[0].SourceFrame != f {
					t.Fatal("exact UHD selected source ordinal", r.Layers)
				}
				want := int(math.Round(float64([]int{48, 112, 176}[f]-16) * 255 / 219))
				for i, pt := range [][2]int{{0, 0}, {r.Width - 1, r.Height - 1}, {r.Width / 2, r.Height / 2}} {
					got := pRGB(im, pt[0], pt[1])
					if got != expected[f][i] {
						t.Fatal("preview differs from sequential exact source decode", f, pt, got, expected[f][i])
					}
					for _, c := range got {
						if absInt(c-want) > 5 {
							t.Fatal("source SDR transfer exceeds bounded gray check", f, pt, got, want)
						}
					}
				}
				wantW, wantH := w, h
				if f != 2 {
					if w > h {
						wantW, wantH = 960, 540
					} else {
						wantW, wantH = 540, 960
					}
				}
				if r.Width != wantW || r.Height != wantH {
					t.Fatal("UHD preview shape differs", r.Width, r.Height)
				}
				shash := sha256.New()
				row := make([]byte, r.Width*3)
				for yy := 0; yy < r.Height; yy++ {
					for xx := 0; xx < r.Width; xx++ {
						got := pRGB(im, xx, yy)
						at := xx * 3
						row[at], row[at+1], row[at+2] = byte(got[0]), byte(got[1]), byte(got[2])
					}
					shash.Write(row)
				}
				digest := fmt.Sprintf("%x", shash.Sum(nil))
				if digest != gradeDigest[f] {
					t.Fatal("FULL decoded PNG differs from the exact independently decoded RGB frame/digest", f, digest, gradeDigest[f])
				}
				t.Logf("actual %dx%d 240fps source, ordinal %d, decoded PNG %dx%d, ALL RGB bytes exact SHA %s", w, h, f, r.Width, r.Height, digest)
			}
		})
	}
}
