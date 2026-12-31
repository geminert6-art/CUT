package colorlut

import (
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Optional independent interop exercise. The only inputs are generated test
// colors and an original analytic table. No outside media is used or fetched.
func TestFFmpegTrilinearFrameAndLosslessVideo(t *testing.T) {
	if testing.Short() {
		t.Skip("independent FFmpeg interop")
	}
	bin := os.Getenv("CUT_TEST_FFMPEG")
	if bin == "" {
		t.Skip("set CUT_TEST_FFMPEG to an installed FFmpeg binary")
	}
	tmp := t.TempDir()
	makeLook := func(r, g, b int) (float64, float64, float64) {
		R, G, B := float64(r)/4, float64(g)/4, float64(b)/4
		return .64*B + .26*G*R + .1*R*G*B, .6*R*R + .4*(1-G), .35*G + .65*B*R
	}
	raw := cube(5, makeLook)
	if err := os.WriteFile(filepath.Join(tmp, "local.cube"), raw, 0600); err != nil {
		t.Fatal(err)
	}
	l := mustParse(t, "cube", raw)
	grade := mustGrade(t, l, 1000)
	const w, h, frames = 160, 96, 6
	var src = make([]byte, w*h*3*frames)
	for f := 0; f < frames; f++ {
		for y := 0; y < h; y++ {
			for x := 0; x < w; x++ {
				i := 3 * ((f*h+y)*w + x)
				src[i] = byte(x*3 + y + f*17)
				src[i+1] = byte(x + y*7 + f*23)
				src[i+2] = byte(y*5 + x*11 + f*31)
			}
		}
	}
	want := bytes.Clone(src)
	if err := grade.ApplyRGB24(want); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	run := func(data []byte, args ...string) []byte {
		t.Helper()
		a := append([]string{"-nostdin", "-hide_banner", "-loglevel", "error", "-filter_threads", "1", "-threads", "1"}, args...)
		c := exec.CommandContext(ctx, bin, a...)
		c.Dir = tmp
		c.Stdin = bytes.NewReader(data)
		var errOut bytes.Buffer
		c.Stderr = &errOut
		out, e := c.Output()
		if e != nil {
			t.Fatalf("local synthetic FFmpeg: %v: %s", e, errOut.Bytes())
		}
		return out
	}
	rawArgs := []string{"-f", "rawvideo", "-pix_fmt", "rgb24", "-video_size", "160x96", "-framerate", "30", "-i", "pipe:0"}
	ref := run(src, append(append([]string{}, rawArgs...), "-vf", "lut3d=file=local.cube:interp=trilinear", "-c:v", "rawvideo", "-threads", "1", "-pix_fmt", "rgb24", "-f", "rawvideo", "pipe:1")...)
	if len(ref) != len(want) {
		t.Fatalf("reference RGB size %d != %d", len(ref), len(want))
	}
	maxErr, totalErr := 0, int64(0)
	for i := range want {
		d := abs(int(want[i]) - int(ref[i]))
		maxErr = max(maxErr, d)
		totalErr += int64(d)
	}
	mean := float64(totalErr) / float64(len(want))
	if maxErr > 2 || mean > .7 {
		t.Fatalf("FFmpeg trilinear disagreement: max %d, mean %.5f", maxErr, mean)
	}
	video := run(want, append(append([]string{}, rawArgs...), "-c:v", "ffv1", "-threads", "1", "-level", "3", "-pix_fmt", "bgr0", "-f", "matroska", "pipe:1")...)
	again := run(video, "-f", "matroska", "-i", "pipe:0", "-c:v", "rawvideo", "-threads", "1", "-pix_fmt", "rgb24", "-f", "rawvideo", "pipe:1")
	if !bytes.Equal(again, want) {
		t.Fatal("redecoded lossless video differs from intended grading")
	}
	t.Logf("actual %dx%d, %d frames, %d RGB samples vs FFmpeg trilinear, max difference %d, mean %.5f LSB; %d video bytes redecoded losslessly, output RGB SHA256 %x", w, h, frames, len(want), maxErr, mean, len(video), sha256.Sum256(again))
}
func BenchmarkTrilinear33RGB24(b *testing.B) {
	const edge = 33
	d := cube(edge, func(r, g, b int) (float64, float64, float64) {
		return float64(b) / 32, math.Abs(float64(r-g)) / 32, float64(r*g) / 1024
	})
	l, e := Parse("cube", d)
	if e != nil {
		b.Fatal(e)
	}
	g, e := l.Grade(723)
	if e != nil {
		b.Fatal(e)
	}
	p := make([]byte, 1280*720*3)
	for i := range p {
		p[i] = byte(i * 17)
	}
	b.ReportAllocs()
	b.SetBytes(int64(len(p)))
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if e = g.ApplyRGB24(p); e != nil {
			b.Fatal(e)
		}
	}
}
func ExampleLUT_Grade() {
	l, err := Parse("cube", []byte("LUT_1D_SIZE 2\n1 1 1\n0 0 0\n"))
	if err != nil {
		panic(err)
	}
	grade, err := l.Grade(1000)
	if err != nil {
		panic(err)
	}
	r, g, b := grade.RGB8(21, 82, 193)
	fmt.Println(r, g, b)
	// Output: 234 173 62
}

// Test two more common imported layouts against independent, explicit FFmpeg
// filters. Its legacy 3DL loader uses its own 4096 divisor rather than the
// declared 12-bit endpoint (4095), hence a 2-code rounding allowance here.
func TestFFmpeg1DAndHeaderlessFlame(t *testing.T) {
	if testing.Short() {
		t.Skip("independent FFmpeg interop")
	}
	bin := os.Getenv("CUT_TEST_FFMPEG")
	if bin == "" {
		t.Skip("set CUT_TEST_FFMPEG to an installed FFmpeg binary")
	}
	var flame strings.Builder
	for j := 0; j <= 16; j++ {
		fmt.Fprintf(&flame, "%d ", min(j*64, 1023))
	}
	flame.WriteByte('\n')
	for r := 0; r <= 16; r++ {
		for g := 0; g <= 16; g++ {
			for b := 0; b <= 16; b++ {
				fmt.Fprintf(&flame, "%d %d %d\n", (b*4095+8)/16, ((16-r)*4095+8)/16, (g*4095+8)/16)
			}
		}
	}
	table1 := []byte("LUT_1D_SIZE 3\n1 0 0\n.3 .5 .8\n0 1 1\n")
	cases := []struct {
		name, ext, filter string
		data              []byte
	}{{"CUBE-1D", "cube", "lut1d=file=local.cube:interp=linear", table1}, {"Flame17-12bit", "3dl", "lut3d=file=local.3dl:interp=trilinear", []byte(flame.String())}}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var l *LUT
			var e error
			if c.ext == "3dl" {
				l, e = Parse3DL(c.data, 12)
			} else {
				l, e = Parse("cube", c.data)
			}
			if e != nil {
				t.Fatal(e)
			}
			grade := mustGrade(t, l, 1000)
			dir := t.TempDir()
			if e = os.WriteFile(filepath.Join(dir, "local."+c.ext), c.data, 0600); e != nil {
				t.Fatal(e)
			}
			pix := make([]byte, 128*64*3*3)
			for i := range pix {
				pix[i] = byte(i*17 + (i/(128*3))*13 + (i >> 7))
			}
			wanted := bytes.Clone(pix)
			if e = grade.ApplyRGB24(wanted); e != nil {
				t.Fatal(e)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			cmd := exec.CommandContext(ctx, bin, "-nostdin", "-hide_banner", "-loglevel", "error", "-filter_threads", "1", "-threads", "1",
				"-f", "rawvideo", "-pix_fmt", "rgb24", "-video_size", "128x64", "-framerate", "30", "-i", "pipe:0", "-vf", c.filter, "-c:v", "rawvideo", "-threads", "1", "-pix_fmt", "rgb24", "-f", "rawvideo", "pipe:1")
			cmd.Stdin = bytes.NewReader(pix)
			cmd.Dir = dir
			var eb bytes.Buffer
			cmd.Stderr = &eb
			out, e := cmd.Output()
			if e != nil {
				t.Fatalf("reference filter failed: %v: %s", e, eb.Bytes())
			}
			if len(out) != len(wanted) {
				t.Fatal("reference length differs")
			}
			maxErr := 0
			var total int64
			for i, v := range wanted {
				d := abs(int(v) - int(out[i]))
				maxErr = max(maxErr, d)
				total += int64(d)
			}
			mean := float64(total) / float64(len(out))
			if maxErr > 2 || mean > 0.8 {
				t.Fatalf("independent filter max %d, mean %.5f", maxErr, mean)
			}
			t.Logf("3 frames %d values, reference max %d mean %.5f, intended RGB sha %x", len(out), maxErr, mean, sha256.Sum256(wanted))
		})
	}
}
