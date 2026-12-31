package streammedia

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"github.com/geminert6-art/cut/captions/raster"
	"github.com/geminert6-art/cut/captions/stylev2"
	"github.com/geminert6-art/cut/timeline"
	"github.com/geminert6-art/cut/timeline2"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

func compositeTime(n, d int64) timeline2.Time {
	v, e := timeline.NewTime(n, d)
	if e != nil {
		panic(e)
	}
	return v
}
func compositeTestDoc() timeline2.Document {
	one := compositeTime(1, 1)
	v := func(fps int64) *timeline2.Video {
		rate := compositeTime(fps, 1)
		return &timeline2.Video{Stream: 0, Codec: "h264", Width: 320, Height: 180, Color: "bt709", BitDepth: 8, PixelAspect: one, TimeBase: compositeTime(1, fps*1000), DurationTicks: 12000, FrameCount: 12, Timing: "cfr", FrameRate: &rate}
	}
	a := timeline2.Clip{ID: recID(101), AssetID: recID(1), At: compositeTime(2, 30), Start: compositeTime(1, 24), End: compositeTime(9, 24), Speed: one, Enabled: true, Video: &timeline2.VideoEdit{Fit: "contain", OpacityPermille: 1000}}
	b := timeline2.Clip{ID: recID(102), AssetID: recID(2), At: compositeTime(4, 30), Start: compositeTime(2, 60), End: compositeTime(8, 60), Speed: compositeTime(1, 2), Enabled: true, Video: &timeline2.VideoEdit{Fit: "contain", OpacityPermille: 600, Crop: &timeline2.CropEdit{LeftPPM: 250000, RightPPM: 250000}, Transform: &timeline2.TransformEdit{ScalePermille: 500, TranslateXPPM: 250000, TranslateYPPM: -250000, QuarterTurns: 1}, Color: &timeline2.ColorEdit{BrightnessPermille: 50, ContrastPermille: 900, SaturationPermille: 700}}}
	return timeline2.Document{SchemaMajor: 2, Profile: timeline2.Profile, Output: timeline2.Output{Width: 1280, Height: 720, FrameRate: compositeTime(30, 1), SampleRate: 48000, Color: "bt709", BitDepth: 8}, Duration: compositeTime(14, 30), Sources: []timeline2.Source{{AssetID: recID(1), Video: v(24)}, {AssetID: recID(2), Video: v(60)}}, Tracks: []timeline2.Track{{ID: recID(11), Kind: "video", Name: "Base", Enabled: true, Clips: []timeline2.Clip{a}}, {ID: recID(12), Kind: "video", Name: "Overlay", Enabled: true, Clips: []timeline2.Clip{b}}}, Transitions: []timeline2.Transition{}}
}
func compositeTestOptions(root string) DirectOptions {
	return DirectOptions{JobRoot: root, MaxAssetBytes: 20 << 20, MaxSpoolBytes: 64 << 20, MaxOutputBytes: 20 << 20, MaxFrames: 900, MaxClips: 16, MaxDecodedFrames: 10000, Reserve: func(context.Context, string, int64) (func(), error) { return func() {}, nil }}
}
func TestCompositeAdmissionRejectsUnqualifiedAndReadbackDamage(t *testing.T) {
	o := compositeTestOptions("")
	d := compositeTestDoc()
	a, e := AdmitCompositeVideo(d, o)
	if e != nil || a.ReferenceBytes != 14*1280*720*3 || len(a.Composition.Layers) != 2 || a.ReservedBytes != o.MaxSpoolBytes+o.MaxOutputBytes {
		t.Fatal(a, e)
	}
	for _, mutate := range []func(*timeline2.Document, *DirectOptions){
		func(d *timeline2.Document, o *DirectOptions) { d.Output.FrameRate = compositeTime(60, 1) },
		func(d *timeline2.Document, o *DirectOptions) { d.Output.Width, d.Output.Height = 3840, 2160 },
		func(d *timeline2.Document, o *DirectOptions) { d.Duration = compositeTime(31, 1) },
		func(d *timeline2.Document, o *DirectOptions) { d.Duration = compositeTime(15, 31) },
		func(d *timeline2.Document, o *DirectOptions) { o.MaxSpoolBytes = a.ReferenceBytes },
		func(d *timeline2.Document, o *DirectOptions) { o.MaxFrames = 13 },
		func(d *timeline2.Document, o *DirectOptions) { o.MaxDecodedFrames = 2 },
		func(d *timeline2.Document, o *DirectOptions) { o.StyledCaptions = &DirectCaptionSpec{} },
		func(d *timeline2.Document, o *DirectOptions) { d.Sources[0].Video.Rotation = 90 },
		func(d *timeline2.Document, o *DirectOptions) {
			d.Sources[0].Video.Width, d.Sources[0].Video.Height = 3840, 2160
		},
		func(d *timeline2.Document, o *DirectOptions) {
			d.Sources = append(d.Sources, timeline2.Source{AssetID: recID(99), Audio: &timeline2.Audio{Stream: 0, Codec: "pcm_s16le", Channels: 2, SampleRate: 48000, StartOffset: compositeTime(0, 1), DurationSamples: 4800}})
		},
		func(d *timeline2.Document, o *DirectOptions) {
			for i := 0; i < 4; i++ {
				track := d.Tracks[0]
				track.ID = recID(50 + i)
				c := track.Clips[0]
				c.ID = recID(70 + i)
				track.Clips = []timeline2.Clip{c}
				d.Tracks = append(d.Tracks, track)
			}
		},
	} {
		d := compositeTestDoc()
		o := compositeTestOptions("")
		mutate(&d, &o)
		if _, e := AdmitCompositeVideo(d, o); e == nil {
			t.Fatal("unqualified composition accepted", d, o.MaxSpoolBytes)
		}
	}
	w, h := 64, 64
	expected := bytes.Repeat([]byte{90}, w*h*3/2)
	actual := append([]byte(nil), expected...)
	if e := compareCompositeYUV(expected, actual, w, h); e != nil {
		t.Fatal(e)
	}
	for y := 16; y < 32; y++ {
		for x := 16; x < 32; x++ {
			actual[y*w+x] = 130
		}
	}
	if e := compareCompositeYUV(expected, actual, w, h); e == nil {
		t.Fatal("readback accepted erase of small luma tile")
	}
	copy(actual, expected)
	for y := 0; y < 16; y++ {
		for x := 0; x < 16; x++ {
			actual[w*h+y*w/2+x] = 190
		}
	}
	if e := compareCompositeYUV(expected, actual, w, h); e == nil {
		t.Fatal("readback accepted wrong chroma tile")
	}
}

func fixtureCompositeColor(i, frame, x, y int) (int, int, int) {
	if i == 0 {
		v := 20 + frame*19
		return v, v, v
	}
	// The two source axes are independent, so a wrong turn or crop cannot
	// masquerade as a correct blend. Time also changes each source color.
	red := 45 + 18*frame
	green := 65
	if x >= 160 {
		green = 180
	}
	blue := 55
	if y >= 90 {
		blue = 205
	}
	return red, green, blue
}

func writeCompositeFixture(t *testing.T, ff string, path string, i int, fps int64, pattern bool) {
	t.Helper()
	src := filepath.Join(filepath.Dir(path), fmt.Sprintf("original-%d.rgb", i))
	f, e := os.OpenFile(src, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if e != nil {
		t.Fatal(e)
	}
	buf := make([]byte, 320*180*3)
	for n := 0; n < 12; n++ {
		for y := 0; y < 180; y++ {
			for x := 0; x < 320; x++ {
				r, g, b := fixtureCompositeColor(i, n, x, y)
				if pattern {
					r = (r + 3*x + y) % 256
					g = (g + 2*y + x) % 256
					b = (b + x + y) % 256
				}
				idx := (y*320 + x) * 3
				buf[idx], buf[idx+1], buf[idx+2] = byte(r), byte(g), byte(b)
			}
		}
		if e = writeComplete(f, buf); e != nil {
			t.Fatal(e)
		}
	}
	if e = f.Close(); e != nil {
		t.Fatal(e)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, ff, "-v", "error", "-nostdin", "-n", "-f", "rawvideo", "-pix_fmt", "rgb24", "-video_size", "320x180", "-framerate", fmt.Sprint(fps), "-i", src, "-vf", "scale=in_range=pc:out_color_matrix=bt709:out_range=tv,format=yuv420p,setsar=1", "-c:v", "libx264", "-preset", "ultrafast", "-threads", "2", "-crf", "12", "-bf", "0", "-pix_fmt", "yuv420p", "-x264-params", "colorprim=bt709:transfer=bt709:colormatrix=bt709:range=tv", "-color_range", "tv", "-color_primaries", "bt709", "-color_trc", "bt709", "-colorspace", "bt709", "-video_track_timescale", fmt.Sprint(fps*1000), path)
	if b, e := cmd.CombinedOutput(); e != nil {
		t.Fatal(e, string(b))
	}
	if e = os.Remove(src); e != nil {
		t.Fatal(e)
	}
}
func TestActualCompositeVideoMixedLayersAndPixelOracle(t *testing.T) {
	if testing.Short() {
		t.Skip("actual qualified local FFmpeg tools")
	}
	ff, fp := os.Getenv("CUT_TEST_FFMPEG"), os.Getenv("CUT_TEST_FFPROBE")
	if ff == "" || fp == "" {
		t.Skip("explicit tools required")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Second)
	defer cancel()
	tools := DirectTools{ff, fp}
	root := t.TempDir()
	jobs := filepath.Join(root, "jobs")
	if e := os.Mkdir(jobs, 0700); e != nil {
		t.Fatal(e)
	}
	sentinel := filepath.Join(jobs, "user-existing")
	if e := os.WriteFile(sentinel, []byte("unchanged"), 0600); e != nil {
		t.Fatal(e)
	}
	doc := compositeTestDoc()
	records := map[string]DirectAsset{}
	for i, fps := range []int64{24, 60} {
		path := filepath.Join(root, fmt.Sprintf("clip-%d.mp4", i))
		writeCompositeFixture(t, ff, path, i, fps, false)
		v, e := DiscoverDirectVideo(ctx, fp, path, 100)
		if e != nil {
			t.Fatal(e)
		}
		doc.Sources[i].Video = &v
		sha, info, e := digestOrdinary(ctx, path, 20<<20)
		if e != nil {
			t.Fatal(e)
		}
		records[doc.Sources[i].AssetID] = DirectAsset{Path: path, SHA256: sha, Bytes: info.Size()}
	}
	o := compositeTestOptions(jobs)
	var reservations, released int
	o.Reserve = func(ctx context.Context, path string, n int64) (func(), error) {
		reservations++
		if path != jobs || n != o.MaxSpoolBytes+o.MaxOutputBytes {
			t.Fatal("wrong storage reservation")
		}
		return func() { released++ }, nil
	}
	start := time.Now()
	r, e := RenderCompositeVideo(ctx, tools, doc, records, o)
	if e != nil {
		t.Fatal(e)
	}
	defer r.Close()
	if r.Frames != 14 || r.Width != 1280 || r.Height != 720 || r.Rate != compositeTime(30, 1) || len(r.SHA256) != 64 || r.Bytes <= 0 {
		t.Fatal(r)
	}
	// Not a hash of production's own compositor: check independently computed
	// fixture colors at interior coordinates of both axes on every actual
	// output frame. The source patterns were authored above, before encoding.
	got, e := openFrames(ctx, tools, r.Path, 0, "scale=in_color_matrix=bt709:in_range=tv:out_range=pc,format=rgb24", false)
	if e != nil {
		t.Fatal(e)
	}
	defer got.abort()
	buf := make([]byte, 1280*720*3)
	points := [][2]int{{100, 100}, {740, 100}, {760 + 80, 80}, {760 + 330, 80}, {760 + 80, 300}, {760 + 330, 300}, {1200, 100}, {1000, 400}}
	count, maxError := 0, 0
	for f := 0; f < 14; f++ {
		if _, e = io.ReadFull(got.rd, buf); e != nil {
			t.Fatal(e)
		}
		for _, pt := range points {
			x, y := pt[0], pt[1]
			base := float64(0)
			if f >= 2 && f < 12 {
				base = float64(20 + (1+(f-2)*4/5)*19)
			}
			want := [3]float64{base, base, base}
			if f >= 4 && f < 10 && x >= 757 && x < 1162 && y >= 0 && y < 360 {
				// Destination dimensions and rect solved analytically:
				// crop raw x=[80,240), rotate, contain 810x720 then half-size,
				// low-biased center + (320,-180). The source axes exchange.
				sx := 80 + int(float64(y)*160/360)
				sy := 179 - int(float64(x-757)*180/405)
				red, g, b := fixtureCompositeColor(1, 2+f-4, sx, sy)
				luma := .2126*float64(red) + .7152*float64(g) + .0722*float64(b)
				for k, v := range []int{red, g, b} {
					sat := luma + .7*(float64(v)-luma)
					grade := math.Round(math.Min(255, math.Max(0, 127.5+.9*(sat-127.5)+.05*255)))
					want[k] = math.Round(.6*grade + .4*base)
				}
			}
			idx := (y*1280 + x) * 3
			for k, v := range want {
				delta := absInt(int(buf[idx+k]) - int(v))
				maxError = max(maxError, delta)
				if delta > 10 {
					t.Fatalf("actual frame=%d x=%d y=%d channel=%d got=%d want=%.0f delta=%d", f, x, y, k, buf[idx+k], v, delta)
				}
				count++
			}
		}
	}
	if e = got.finish(); e != nil {
		t.Fatal(e)
	}
	t.Logf("real composite: %d frames, %d bytes; %d independent channel checks, max abs error %d, elapsed %s", r.Frames, r.Bytes, count, maxError, time.Since(start).Round(time.Millisecond))
	if e = r.Cleanup(); e != nil || released != 1 {
		t.Fatal(e, released)
	}
	entries, e := os.ReadDir(jobs)
	if e != nil || len(entries) != 1 || entries[0].Name() != "user-existing" {
		t.Fatal("job escaped cleanup", entries, e)
	}
	// A failed source receipt and cancelled render release working storage
	// without creating a publication or changing the synthetic original.
	wrong := map[string]DirectAsset{}
	for k, v := range records {
		wrong[k] = v
	}
	x := wrong[recID(1)]
	x.SHA256 = string(bytes.Repeat([]byte{'f'}, 64))
	wrong[recID(1)] = x
	if bad, e := RenderCompositeVideo(ctx, tools, doc, wrong, o); e == nil || bad != nil {
		t.Fatal("accepted wrong original")
	}
	if released != 2 || reservations != 2 {
		t.Fatal(released, reservations)
	}
	stopCtx, stop := context.WithCancel(ctx)
	o.Progress = func(phase string, frame, total int64) {
		if phase == "composite-reference" {
			stop()
		}
	}
	if bad, e := RenderCompositeVideo(stopCtx, tools, doc, records, o); e == nil || bad != nil || !errors.Is(stopCtx.Err(), context.Canceled) {
		t.Fatal("cancellation did not fail closed", bad, e)
	}
	if released != 3 || reservations != 3 {
		t.Fatal(released, reservations)
	}
	entries, e = os.ReadDir(jobs)
	if e != nil || len(entries) != 1 || entries[0].Name() != "user-existing" {
		t.Fatal("cancellation leaked job", entries, e)
	}
	o.Progress = nil
	o.MaxOutputBytes = 64
	if bad, e := RenderCompositeVideo(ctx, tools, doc, records, o); e == nil || bad != nil {
		t.Fatal("actual mux output cap did not fail closed", bad, e)
	}
	if released != 4 || reservations != 4 {
		t.Fatal(released, reservations)
	}
	entries, e = os.ReadDir(jobs)
	if e != nil || len(entries) != 1 || entries[0].Name() != "user-existing" {
		t.Fatal("output cap leaked job", entries, e)
	}
	for _, a := range records {
		sum, _, e := digestOrdinary(ctx, a.Path, 20<<20)
		if e != nil || sum != a.SHA256 {
			t.Fatal("original changed", e)
		}
	}
}

func TestActualCompositePortraitCoverRepeatAndFourLayers(t *testing.T) {
	if testing.Short() {
		t.Skip("actual qualified local FFmpeg tools")
	}
	ff, fp := os.Getenv("CUT_TEST_FFMPEG"), os.Getenv("CUT_TEST_FFPROBE")
	if ff == "" || fp == "" {
		t.Skip("explicit tools required")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
	defer cancel()
	tools := DirectTools{ff, fp}
	root := t.TempDir()
	jobs := filepath.Join(root, "jobs")
	if e := os.Mkdir(jobs, 0700); e != nil {
		t.Fatal(e)
	}
	doc := compositeTestDoc()
	doc.Output.Width, doc.Output.Height = 720, 1280
	path := filepath.Join(root, "pattern.mp4")
	writeCompositeFixture(t, ff, path, 1, 60, true)
	v, e := DiscoverDirectVideo(ctx, fp, path, 100)
	if e != nil {
		t.Fatal(e)
	}
	doc.Sources = []timeline2.Source{{AssetID: recID(1), Video: &v}}
	doc.Duration = compositeTime(12, 30)
	doc.Tracks = []timeline2.Track{}
	for i := 0; i < 4; i++ {
		edit := timeline2.VideoEdit{Fit: "cover", OpacityPermille: 1000}
		clip := timeline2.Clip{ID: recID(200 + i), AssetID: recID(1), At: compositeTime(0, 1), Start: compositeTime(0, 1), End: compositeTime(12, 60), Speed: compositeTime(1, 2), Enabled: true, Video: &edit}
		switch i {
		case 0:
			clip.Speed = compositeTime(2, 1) // skip three intermediate source ordinals per output frame
		case 1:
			edit.Fit = "contain"
			edit.OpacityPermille = 700
			edit.Transform = &timeline2.TransformEdit{ScalePermille: 750, QuarterTurns: 2, TranslateYPPM: 125000}
			edit.Color = &timeline2.ColorEdit{BrightnessPermille: -80, ContrastPermille: 1100, SaturationPermille: 1200}
		case 2:
			edit.Fit = "contain"
			edit.OpacityPermille = 0
		case 3:
			edit.Fit = "contain"
			edit.OpacityPermille = 1000
			edit.Transform = &timeline2.TransformEdit{ScalePermille: 250, TranslateXPPM: 1_000_000}
		}
		doc.Tracks = append(doc.Tracks, timeline2.Track{ID: recID(300 + i), Kind: "video", Name: fmt.Sprintf("Layer %d", i+1), Enabled: true, Clips: []timeline2.Clip{clip}})
	}
	sum, info, e := digestOrdinary(ctx, path, 20<<20)
	if e != nil {
		t.Fatal(e)
	}
	records := map[string]DirectAsset{recID(1): {Path: path, SHA256: sum, Bytes: info.Size()}}
	o := compositeTestOptions(jobs)
	r, e := RenderCompositeVideo(ctx, tools, doc, records, o)
	if e != nil {
		t.Fatal(e)
	}
	defer r.Close()
	if r.Frames != 12 || r.Width != 720 || r.Height != 1280 || r.Bytes < 1 {
		t.Fatal(r)
	}
	// Rendering with redundant transparent/offscreen layers must make the
	// same pixel bytes as the first two intended layers. Compare actual
	// decoded outputs, not just plan equality.
	reduced := doc
	reduced.Tracks = reduced.Tracks[:2]
	s, e := RenderCompositeVideo(ctx, tools, reduced, records, o)
	if e != nil {
		t.Fatal(e)
	}
	defer s.Close()
	a, e := openFrames(ctx, tools, r.Path, 0, "scale=in_color_matrix=bt709:in_range=tv:out_range=pc,format=rgb24", false)
	if e != nil {
		t.Fatal(e)
	}
	defer a.abort()
	b, e := openFrames(ctx, tools, s.Path, 0, "scale=in_color_matrix=bt709:in_range=tv:out_range=pc,format=rgb24", false)
	if e != nil {
		t.Fatal(e)
	}
	defer b.abort()
	buf1, buf2 := make([]byte, 720*1280*3), make([]byte, 720*1280*3)
	for i := 0; i < 12; i++ {
		if _, e = io.ReadFull(a.rd, buf1); e != nil {
			t.Fatal(e)
		}
		if _, e = io.ReadFull(b.rd, buf2); e != nil {
			t.Fatal(e)
		}
		if !bytes.Equal(buf1, buf2) {
			t.Fatal("transparent/offscreen layers changed decoded frame", i)
		}
	}
	if e = a.finish(); e != nil {
		t.Fatal(e)
	}
	if e = b.finish(); e != nil {
		t.Fatal(e)
	}
	t.Logf("portrait cover + rotated, graded textured layer: 12/12 frames; redundant third/fourth layer identical over %d decoded RGB bytes", 12*720*1280*3)
}

func TestActualCompositeStyledCaptionsAcrossLayersAndBlack(t *testing.T) {
	if testing.Short() {
		t.Skip("actual qualified local FFmpeg tools and bundled font")
	}
	ff, fp, font := os.Getenv("CUT_TEST_FFMPEG"), os.Getenv("CUT_TEST_FFPROBE"), os.Getenv("CUT_TEST_FONT")
	if ff == "" || fp == "" || font == "" {
		t.Skip("explicit tools and font required")
	}
	face, err := os.ReadFile(font)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 55*time.Second)
	defer cancel()
	tools := DirectTools{ff, fp}
	root := t.TempDir()
	jobs := filepath.Join(root, "jobs")
	if err = os.Mkdir(jobs, 0700); err != nil {
		t.Fatal(err)
	}
	doc := compositeTestDoc()
	records := map[string]DirectAsset{}
	videos := map[string]*timeline2.Video{}
	for i, fps := range []int64{24, 60} {
		path := filepath.Join(root, fmt.Sprintf("clip-%d.mp4", i))
		writeCompositeFixture(t, ff, path, i, fps, false)
		v, e := DiscoverDirectVideo(ctx, fp, path, 100)
		if e != nil {
			t.Fatal(e)
		}
		doc.Sources[i].Video = &v
		videos[doc.Sources[i].AssetID] = &v
		sha, info, e := digestOrdinary(ctx, path, 20<<20)
		if e != nil {
			t.Fatal(e)
		}
		records[doc.Sources[i].AssetID] = DirectAsset{Path: path, SHA256: sha, Bytes: info.Size()}
	}
	ft := func(n int64) timeline2.Time { return compositeTime(n, 30) }
	st := stylev2.Style{FontID: "dejavu-sans", FontSizeBps: 650, LineHeightBps: 12500, TextColor: "#ffffffff",
		Outline:    stylev2.Outline{Enabled: true, WidthMilliEm: 55, Color: "#ff962aff"},
		Shadow:     stylev2.Shadow{Enabled: true, OffsetXMilliEm: 50, OffsetYMilliEm: 50, BlurMilliEm: 60, Color: "#222222cc"},
		Background: stylev2.Background{Enabled: true, Color: "#142030e0", PaddingXMilliEm: 250, PaddingYMilliEm: 150, RadiusMilliEm: 140},
		Position:   stylev2.Position{XBps: 5000, YBps: 9000, Anchor: "bottom-center", Align: "center", MaxWidthBps: 9000, Direction: "auto"},
		Animation:  stylev2.Animation{Keyframes: []stylev2.Keyframe{{Offset: ft(0), OpacityBps: 9500, ScaleBps: 10000, Easing: "linear"}, {Offset: ft(3), OpacityBps: 10000, ScaleBps: 10500, OffsetXBps: 100, Easing: "linear"}}}}
	spec := &DirectCaptionSpec{Track: stylev2.Track{Version: 2, Cues: []stylev2.Cue{{ID: recID(502), Start: ft(0), End: ft(6), Text: "Quiet arrival", Style: st}, {ID: recID(503), Start: ft(10), End: ft(14), Text: "Over the horizon", Style: st}}},
		Face: raster.Face{ID: "dejavu-sans", Bytes: face, Receipt: stylev2.FontReceipt{SHA256: raster.DejaVuSHA, License: raster.DejaVuLicense, Qualified: true}}, MaxCues: 32, MaxPixelWork: 6_000_000_000}
	o := compositeTestOptions(jobs)
	plain, err := RenderCompositeVideo(ctx, tools, doc, records, o)
	if err != nil {
		t.Fatal(err)
	}
	defer plain.Close()
	o.StyledCaptions = spec
	o.MaxSpoolBytes = 112 << 20
	a, err := AdmitCompositeVideo(doc, o)
	if err != nil || a.CaptionActiveFrames != 10 || a.CaptionReferenceBytes != 10*1280*720*3 || a.ReservedBytes != o.MaxSpoolBytes+o.MaxOutputBytes+StyledCaptionScratch {
		t.Fatal(a, err)
	}
	tooSmall := o
	tooSmall.MaxSpoolBytes = a.ReferenceBytes + a.CaptionReferenceBytes
	if _, e := AdmitCompositeVideo(doc, tooSmall); e == nil {
		t.Fatal("missing encoded spool reserve accepted")
	}
	wrongSpec := *spec
	wrongSpec.Face = spec.Face
	wrongSpec.Face.Bytes = append([]byte(nil), face...)
	wrongSpec.Face.Bytes[0] ^= 1
	wrong := o
	wrong.StyledCaptions = &wrongSpec
	if _, e := AdmitCompositeVideo(doc, wrong); e == nil {
		t.Fatal("modified face admitted")
	}
	o.Reserve = func(_ context.Context, _ string, n int64) (func(), error) {
		if n != a.ReservedBytes {
			t.Fatal("incorrect styled reservation", n, a.ReservedBytes)
		}
		return func() {}, nil
	}
	styled, err := RenderCompositeVideo(ctx, tools, doc, records, o)
	if err != nil {
		t.Fatal(err)
	}
	defer styled.Close()
	proof := styled.Styled
	if proof == nil || proof.Frames != 14 || proof.ActiveFrames != 10 || proof.VisibleFrames != 10 || proof.StrongChangedPixels < 5000 || proof.TrackSHA256 == "" || !validDigest(proof.ReferenceRGBA) || !validDigest(proof.DecodedRGBA) {
		t.Fatal(proof)
	}
	plainPipe, err := openRGBAFrames(ctx, tools, plain.Path, 0, "", false)
	if err != nil {
		t.Fatal(err)
	}
	defer plainPipe.abort()
	styledPipe, err := openRGBAFrames(ctx, tools, styled.Path, 0, "", false)
	if err != nil {
		t.Fatal(err)
	}
	defer styledPipe.abort()
	before, after := make([]byte, 1280*720*4), make([]byte, 1280*720*4)
	var unchangedChecks, changedChecks, maxUpperDelta int
	for f := 0; f < 14; f++ {
		if _, err = io.ReadFull(plainPipe.rd, before); err != nil {
			t.Fatal(err)
		}
		if _, err = io.ReadFull(styledPipe.rd, after); err != nil {
			t.Fatal(err)
		}
		on := f < 6 || f >= 10
		// Check fixed points over the top half; they include the transformed
		// overlay and its exterior. Caption positioning may not change them.
		for _, pt := range [][2]int{{100, 100}, {840, 70}, {1100, 270}, {1200, 200}, {700, 290}} {
			for k := 0; k < 3; k++ {
				idx := (pt[1]*1280+pt[0])*4 + k
				delta := absInt(int(before[idx]) - int(after[idx]))
				maxUpperDelta = max(maxUpperDelta, delta)
				if delta > 8 {
					t.Fatal("caption altered lower layer geometry/color", f, pt, k, delta)
				}
				unchangedChecks++
			}
		}
		count := 0
		for y := 500; y < 690; y++ {
			for x := 350; x < 950; x++ {
				idx := (y*1280 + x) * 4
				d := 0
				for k := 0; k < 3; k++ {
					d += absInt(int(before[idx+k]) - int(after[idx+k]))
				}
				if d >= 48 {
					count++
				}
			}
		}
		if on && count < 250 {
			t.Fatal("caption missing on active frame (including black gaps)", f, count)
		}
		if !on && count > 0 {
			t.Fatal("visible caption leaked into inactive frame", f, count)
		}
		changedChecks += count
	}
	if err = plainPipe.finish(); err != nil {
		t.Fatal(err)
	}
	if err = styledPipe.finish(); err != nil {
		t.Fatal(err)
	}
	// Produce independent owned base/post reference streams and deliberately
	// feed the uncaptioned encoded output to the styled verifier. It must
	// reject, even though both outputs have matching profile/duration/clocks.
	refpath, basepath := filepath.Join(root, "test-intended.rgb"), filepath.Join(root, "test-underlying.rgb")
	ref, err := os.OpenFile(refpath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		t.Fatal(err)
	}
	defer ref.Close()
	base, err := os.OpenFile(basepath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		t.Fatal(err)
	}
	defer base.Close()
	if err = writeCompositeReference(ctx, tools, a, videos, records, ref, base, nil); err != nil {
		t.Fatal(err)
	}
	if err = ref.Close(); err != nil {
		t.Fatal(err)
	}
	if err = base.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err = verifyCompositeStyled(ctx, tools, refpath, basepath, plain.Path, a.Composition.Timeline, a.captions, false, nil); err == nil {
		t.Fatal("captionless same-clock movie passed styled fidelity")
	}
	t.Logf("verified styled composite %d/14 visible frames incl. four black-gap frames; strong pixel count %d; independently sampled %d unchanged layer channels (max delta %d) and %d independent strongly changed caption-region pixels; missing-caption substitution rejected", proof.VisibleFrames, proof.StrongChangedPixels, unchangedChecks, maxUpperDelta, changedChecks)
}
