package raster

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"github.com/geminert6-art/cut/captions/stylev2"
	"github.com/geminert6-art/cut/timeline"
	"image"
	"image/color"
	"image/draw"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func rat(n, d int64) timeline.Time {
	t, e := timeline.NewTime(n, d)
	if e != nil {
		panic(e)
	}
	return t
}
func example() stylev2.Cue {
	return stylev2.Cue{ID: "bbbbbbbb-cafe-4123-8aaa-bbbbbbbbbbbb", Start: rat(2, 240), End: rat(6, 240), Text: "Café quiet\nCut!", Style: stylev2.Style{FontID: "dejavu-sans", FontSizeBps: 1100, LineHeightBps: 13500, TextColor: "#fff4e4ff", Outline: stylev2.Outline{Enabled: true, WidthMilliEm: 90, Color: "#176ac5ff"}, Shadow: stylev2.Shadow{Enabled: true, OffsetXMilliEm: 650, OffsetYMilliEm: 650, BlurMilliEm: 150, Color: "#dc512fff"}, Background: stylev2.Background{Enabled: true, Color: "#235222ff", PaddingXMilliEm: 340, PaddingYMilliEm: 220, RadiusMilliEm: 180}, Position: stylev2.Position{XBps: 5000, YBps: 5200, Anchor: "center", Align: "center", MaxWidthBps: 9300, Direction: "ltr"}, Animation: stylev2.Animation{Keyframes: []stylev2.Keyframe{{Offset: rat(0, 1), OpacityBps: 10000, ScaleBps: 10000, Easing: "linear"}, {Offset: rat(3, 240), OpacityBps: 6200, OffsetXBps: 1000, OffsetYBps: -400, ScaleBps: 13000, Easing: "hold"}}}}}
}
func envFixture(t *testing.T) (string, Face) {
	t.Helper()
	ff := os.Getenv("CUT_RASTER_FFMPEG")
	if ff == "" {
		ff, _ = exec.LookPath("ffmpeg")
	}
	if ff != "" {
		ff, _ = filepath.Abs(ff)
	}
	name := os.Getenv("CUT_RASTER_FONT")
	if name == "" {
		name = "/usr/share/fonts/truetype/dejavu/DejaVuSans.ttf"
	}
	data, e := os.ReadFile(name)
	if ff == "" || e != nil {
		if os.Getenv("CUT_REQUIRE_CAPTION_RASTER") == "1" {
			t.Fatal("missing real FFmpeg or explicit qualified font")
		}
		t.Skip("local FFmpeg and qualified DejaVu face are required for this integration test")
	}
	f := Face{ID: "dejavu-sans", Bytes: data, Receipt: stylev2.FontReceipt{SHA256: DejaVuSHA, License: DejaVuLicense, Qualified: true}}
	return ff, f
}
func frame() *image.RGBA {
	im := image.NewRGBA(image.Rect(0, 0, 320, 180))
	draw.Draw(im, im.Rect, &image.Uniform{color.RGBA{12, 12, 12, 255}}, image.Point{}, draw.Src)
	return im
}
func TestExactPoseAndMasks(t *testing.T) {
	ks := example().Style.Animation.Keyframes
	for _, tc := range []struct {
		e string
		x int
	}{{"hold", 0}, {"linear", 250}, {"ease-in", 63}, {"ease-out", 438}, {"ease-in-out", 125}} {
		ks[0].Easing = tc.e
		if got := tween(ks, rat(3, 960).Rat()).x; got != tc.x {
			t.Fatalf("%s quarter %d", tc.e, got)
		}
	}
	p := []byte{0, 0, 0, 0, 255, 0, 0, 0, 0}
	s := stroke(p, 3, 3, 1)
	if s[1] != 255 || s[4] != 255 || s[0] == 0 || s[0] >= s[1] {
		t.Fatalf("stroke %v", s)
	}
	b := soft(p, 3, 3, 1)
	for _, a := range b {
		if a != 28 {
			t.Fatalf("blur %v", b)
		}
	}
	if _, e := cleanLines("x\tq"); e == nil {
		t.Fatal("tab unqualified")
	}
	if _, e := cleanLines("あ"); e == nil {
		t.Fatal("unqualified glyph")
	}
}
func TestPreparedLicensedSynthetic(t *testing.T) {
	ff, f := envFixture(t)
	c := example()
	l, e := Prepare(context.Background(), ff, f, c, 320, 180)
	if e != nil {
		t.Fatal(e)
	}
	l2, e := Prepare(context.Background(), ff, f, c, 320, 180)
	if e != nil {
		t.Fatal(e)
	}
	if !bytes.Equal(l.tile.Pix, l2.tile.Pix) {
		t.Fatal("nondeterministic mask")
	}
	buf := []byte{}
	var hashes [8][32]byte
	var areas [8]image.Rectangle
	for i := 0; i < 8; i++ {
		im := frame()
		base := append([]byte(nil), im.Pix...)
		areas[i], e = l.PaintFrame(im, int64(i), rat(240, 1))
		if e != nil {
			t.Fatal(e)
		}
		active := i >= 2 && i < 6
		if active == (areas[i].Empty() || bytes.Equal(im.Pix, base)) {
			t.Fatalf("unexpected activity on frame %d: %v", i, areas[i])
		}
		colors := [4]int{}
		for y := 0; y < 180; y++ {
			for x := 0; x < 320; x++ {
				px := im.RGBAAt(x, y)
				j := im.PixOffset(x, y)
				if !image.Pt(x, y).In(areas[i]) && !bytes.Equal(im.Pix[j:j+4], base[j:j+4]) {
					t.Fatal("outside tile pixels changed")
				}
				switch {
				case px.R > 210 && px.G > 210 && px.B > 190:
					colors[0]++
				case px.B > 150 && px.R < 75 && px.G < 150:
					colors[1]++
				case px.R > 90 && px.R > px.G*2 && px.G < 100 && px.B < 75:
					colors[2]++
				case px.G > 55 && px.R < 65 && px.B < 65:
					colors[3]++
				}
			}
		}
		if i == 2 {
			for j, n := range colors {
				if n < 5 {
					t.Fatalf("style layer %d missing: %v", j, colors)
				}
			}
			t.Logf("active frame 2: fill/outline/shadow/background pixel counts %v, bounds %v", colors, areas[i])
		}
		hashes[i] = sha256.Sum256(im.Pix)
		buf = append(buf, im.Pix...)
	}
	if hashes[2] == hashes[3] || hashes[3] == hashes[4] || areas[2].Min.X >= areas[5].Min.X {
		t.Fatal("animated position/scale/opacity not visible")
	}
	if hashes[0] != hashes[7] {
		t.Fatal("inactive frames differ")
	}
	t.Logf("pre-encode frames 2 and 5: %x / %x", hashes[2], hashes[5])
	dir := t.TempDir()
	mp4 := filepath.Join(dir, "synthetic.mp4")
	cmd := exec.Command(ff, "-nostdin", "-loglevel", "error", "-f", "rawvideo", "-pix_fmt", "rgba", "-s", "320x180", "-r", "240", "-i", "pipe:0", "-frames:v", "8", "-threads:v", "1", "-c:v", "libx264", "-pix_fmt", "yuv420p", "-crf", "14", mp4)
	cmd.Stdin = bytes.NewReader(buf)
	if out, e := cmd.CombinedOutput(); e != nil {
		t.Fatalf("encode: %s %v", out, e)
	}
	probe := os.Getenv("CUT_RASTER_FFPROBE")
	if probe == "" {
		probe = filepath.Join(filepath.Dir(ff), "ffprobe"+filepath.Ext(ff))
	}
	evidence, e := exec.Command(probe, "-v", "error", "-select_streams", "v:0", "-count_frames", "-show_entries", "stream=width,height,r_frame_rate,nb_read_frames", "-of", "json", mp4).Output()
	if e != nil {
		t.Fatal(e)
	}
	var report struct {
		Streams []struct {
			Width, Height int
			Rate          string `json:"r_frame_rate"`
			Count         string `json:"nb_read_frames"`
		}
	}
	if e = json.Unmarshal(evidence, &report); e != nil || len(report.Streams) != 1 || report.Streams[0].Width != 320 || report.Streams[0].Height != 180 || report.Streams[0].Rate != "240/1" || report.Streams[0].Count != "8" {
		t.Fatalf("unexpected probe: %s", evidence)
	}
	decoded, e := exec.Command(ff, "-nostdin", "-loglevel", "error", "-i", mp4, "-threads:v", "1", "-f", "rawvideo", "-pix_fmt", "rgb24", "pipe:1").Output()
	if e != nil {
		t.Fatal(e)
	}
	const stride = 320 * 180 * 3
	if len(decoded) != 8*stride {
		t.Fatalf("decoded %d bytes not 8 frames", len(decoded))
	}
	for i := 0; i < 8; i++ {
		peak := byte(0)
		for _, v := range decoded[i*stride : (i+1)*stride] {
			peak = max(peak, v)
		}
		if (i >= 2 && i < 6) != (peak > 70) {
			t.Fatalf("decoded frame %d peak %d", i, peak)
		}
	}
	t.Log("independently decoded eight H.264 frames at 240 fps; subtitle pixels visible only on frames 2..5")
}
func TestRejectAndAlign(t *testing.T) {
	ff, f := envFixture(t)
	c := example()
	ctx := context.Background()
	copyf := f
	copyf.Receipt.Qualified = false
	if _, e := Prepare(ctx, ff, copyf, c, 320, 180); e == nil {
		t.Fatal("unqualified receipt")
	}
	copyf = f
	copyf.Bytes = append([]byte(nil), f.Bytes...)
	copyf.Bytes[0] ^= 1
	if _, e := Prepare(ctx, ff, copyf, c, 320, 180); e == nil {
		t.Fatal("wrong font bytes")
	}
	try := func(c stylev2.Cue, w, h int) {
		t.Helper()
		if _, e := Prepare(ctx, ff, f, c, w, h); e == nil {
			t.Fatalf("should reject %q %d %d", c.Text, w, h)
		}
	}
	try(c, 4096, 4096)
	bad := c
	bad.Text = strings.Repeat("W", 64)
	try(bad, 320, 180)
	bad = c
	bad.Style.Position.Direction = "rtl"
	try(bad, 320, 180)
	bad = c
	bad.Style.Outline.WidthMilliEm = 300
	try(bad, 1920, 1080)
	bad = c
	bad.Style.Outline.Enabled = false
	bad.Style.Shadow.BlurMilliEm = 1000
	try(bad, 1920, 1080)
	cancel, stop := context.WithCancel(ctx)
	stop()
	if _, e := Prepare(cancel, ff, f, c, 320, 180); e == nil {
		t.Fatal("canceled input")
	}
	c.Style.Animation.Keyframes = []stylev2.Keyframe{}
	c.Style.Background.Enabled = false
	c.Style.Shadow.Enabled = false
	c.Style.Outline.Enabled = false
	c.Text = "A much longer line\n%{x}"
	var xMin []int
	for _, align := range []string{"left", "center", "right"} {
		c.Style.Position.Align = align
		l, e := Prepare(ctx, ff, f, c, 320, 180)
		if e != nil {
			t.Fatal(e)
		}
		x0 := l.tile.Rect.Dx()
		for y := l.tile.Rect.Dy() / 2; y < l.tile.Rect.Dy(); y++ {
			for x := 0; x < l.tile.Rect.Dx(); x++ {
				if l.tile.RGBAAt(x, y).A > 0 {
					x0 = min(x0, x)
				}
			}
		}
		xMin = append(xMin, x0)
	}
	if !(xMin[0] < xMin[1] && xMin[1] < xMin[2]) {
		t.Error(fmt.Sprintf("bottom line ink does not align: %v", xMin))
	}
}

func TestUltraHDClippedTileAndLongClock(t *testing.T) {
	ff, f := envFixture(t)
	c := example()
	c.Text = "CUT 240"
	c.Start = rat(14400*240-2, 240)
	c.End = rat(14400, 1)
	c.Style.FontSizeBps = 300
	c.Style.Animation.Keyframes = []stylev2.Keyframe{}
	c.Style.Position.Anchor = "top-left"
	c.Style.Position.XBps = 9850
	c.Style.Position.YBps = 9900
	l, e := Prepare(context.Background(), ff, f, c, 3840, 2160)
	if e != nil {
		t.Fatal(e)
	}
	dst := image.NewRGBA(image.Rect(0, 0, 3840, 2160))
	const last = 14400*240 - 1
	before, e := l.PaintFrame(dst, last-2, rat(240, 1))
	if e != nil || !before.Empty() {
		t.Fatal(before, e)
	}
	area, e := l.PaintFrame(dst, last, rat(240, 1))
	if e != nil || area.Empty() || area.Max.X != 3840 || area.Max.Y != 2160 || !area.In(dst.Bounds()) {
		t.Fatal(area, e)
	}
	if dst.RGBAAt(0, 0).A != 0 {
		t.Fatal("clipped UHD overlay touched origin")
	}
	n := 0
	for y := area.Min.Y; y < area.Max.Y; y++ {
		for x := area.Min.X; x < area.Max.X; x++ {
			if dst.RGBAAt(x, y).A != 0 {
				n++
			}
		}
	}
	if n < 100 {
		t.Fatal("no visible UHD pixels")
	}
	t.Logf("3840x2160, frame %d at 240 fps: %d visible pixels at clipped %s; late seek not a four-hour encode", last, n, area)
}

func TestIndependentOpacityScaleAndLiteralGlyphs(t *testing.T) {
	ff, f := envFixture(t)
	c := example()
	c.Text = "%{x}"
	c.Style.FontSizeBps = 1050
	c.Style.Animation.Keyframes = []stylev2.Keyframe{}
	c.Style.Shadow.Enabled = false
	c.Style.Outline.Enabled = false
	c.Style.Background.Enabled = false
	c.Style.TextColor = "#ffffffff"
	base, e := Prepare(context.Background(), ff, f, c, 320, 180)
	if e != nil {
		t.Fatal(e)
	}
	cp := c
	cp.Text = "mmmm"
	other, e := Prepare(context.Background(), ff, f, cp, 320, 180)
	if e != nil {
		t.Fatal(e)
	}
	if base.tile.Bounds() == other.tile.Bounds() && bytes.Equal(base.tile.Pix, other.tile.Pix) {
		t.Fatal("distinct glyph sequences were replaced by the same placeholder")
	}
	paint := func(key stylev2.Keyframe) (image.Rectangle, byte) {
		t.Helper()
		local := *base
		local.cue.Style.Animation.Keyframes = []stylev2.Keyframe{key}
		dst := image.NewRGBA(image.Rect(0, 0, 320, 180))
		r, e := local.PaintFrame(dst, 2, rat(240, 1))
		if e != nil {
			t.Fatal(e)
		}
		var peak byte
		for j := 3; j < len(dst.Pix); j += 4 {
			a := dst.Pix[j]
			if dst.Pix[j-3] > a || dst.Pix[j-2] > a || dst.Pix[j-1] > a {
				t.Fatal("invalid premultiplied pixel")
			}
			peak = max(peak, a)
		}
		return r, peak
	}
	key := stylev2.Keyframe{Offset: rat(0, 1), ScaleBps: 10000, OpacityBps: 10000, Easing: "hold"}
	r, peak := paint(key)
	if peak < 250 {
		t.Fatalf("no solid glyph pixels: peak %d", peak)
	}
	key.OpacityBps = 5000
	rHalf, half := paint(key)
	if rHalf != r || half != byte((int(peak)+1)/2) {
		t.Fatalf("opacity did not halve coverage: %d %d", peak, half)
	}
	key.OpacityBps = 10000
	key.ScaleBps = 20000
	double, _ := paint(key)
	if double.Dx() != 2*r.Dx() || double.Dy() != 2*r.Dy() {
		t.Fatalf("scale did not double projected dimensions %v %v", r, double)
	}
	key.ScaleBps = 10000
	key.OffsetXBps = -2000
	shift, _ := paint(key)
	if shift != r.Add(image.Pt(-64, 0)) {
		t.Fatalf("expected 20%% left shift: %v and %v", r, shift)
	}
	key.OpacityBps = 0
	invis, a := paint(key)
	if !invis.Empty() || a != 0 {
		t.Fatal("zero-opacity cue touched destination")
	}
	corrupt := *base
	bad := &image.RGBA{Pix: make([]byte, 4), Stride: 1280, Rect: image.Rect(0, 0, 320, 180)}
	if _, e := corrupt.PaintFrame(bad, 2, rat(240, 1)); e == nil {
		t.Fatal("short buffer accepted")
	}
}
