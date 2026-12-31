package visuals

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"
)

func pcmBytes(samples [][]int16) []byte {
	var b bytes.Buffer
	for _, f := range samples {
		for _, x := range f {
			var p [2]byte
			binary.LittleEndian.PutUint16(p[:], uint16(x))
			b.Write(p[:])
		}
	}
	return b.Bytes()
}
func expectedPCM(raw []byte, samples, channels, bins int) ([][]int16, [][]int16) {
	lo, hi := make([][]int16, channels), make([][]int16, channels)
	actual := len(raw) / (2 * channels)
	for c := 0; c < channels; c++ {
		lo[c], hi[c] = make([]int16, bins), make([]int16, bins)
		for b := 0; b < bins; b++ {
			l, h := int16(math.MaxInt16), int16(math.MinInt16)
			for i := b * samples / bins; i < (b+1)*samples/bins; i++ {
				var v int16
				if i < actual {
					p := (i*channels + c) * 2
					v = int16(binary.LittleEndian.Uint16(raw[p : p+2]))
				}
				if v < l {
					l = v
				}
				if v > h {
					h = v
				}
			}
			lo[c][b], hi[c][b] = l, h
		}
	}
	return lo, hi
}
func assertPeaks(t *testing.T, w *Waveform, raw []byte, samples, channels, bins int) {
	t.Helper()
	if w == nil || w.SampleRate != 48000 || w.Samples != samples || w.DecodedSamples != len(raw)/(2*channels) || w.Channels != channels || w.Bins != bins {
		t.Fatalf("wave shape %v", w)
	}
	lo, hi := expectedPCM(raw, samples, channels, bins)
	if !reflect.DeepEqual(w.Min, lo) || !reflect.DeepEqual(w.Max, hi) {
		t.Fatal("waveform differs from independent per-channel bin extrema")
	}
}
func TestPCMExactUnequalBinsAndCancellation(t *testing.T) {
	for n := 1; n <= 131; n++ {
		for channels := 1; channels <= 2; channels++ {
			samples := make([][]int16, n)
			for i := range samples {
				samples[i] = []int16{int16(i*7919 - 32768), int16(32767 - i*1327)}[:channels]
			}
			raw := pcmBytes(samples)
			for _, bins := range []int{1, min(n, 3), min(n, 11), n} {
				w, e := readPeaks(context.Background(), bytes.NewReader(raw), n, channels, bins, 0)
				if e != nil {
					t.Fatal(e)
				}
				assertPeaks(t, w, raw, n, channels, bins)
			}
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if w, e := readPeaks(ctx, bytes.NewReader([]byte{0, 0}), 1, 1, 1, 0); w != nil || !errors.Is(e, context.Canceled) {
		t.Fatal("cancellation not propagated", e)
	}
}
func TestPCMIncompleteOverflowAndAACTerminalAlignment(t *testing.T) {
	raw := pcmBytes([][]int16{{100, -900}, {200, -800}, {300, -700}, {400, -600}})
	for _, c := range []struct {
		raw                                []byte
		samples, channels, bins, tolerance int
		ok                                 bool
	}{
		{raw, 4, 2, 3, 0, true},
		{raw, 5, 2, 5, 0, false},
		{raw, 5, 2, 5, 1024, true},
		{raw, 3, 2, 3, 1024, true},
		{raw, 3, 2, 3, 0, false},
		{raw[:len(raw)-1], 4, 2, 3, 1024, false},
		{raw, 1030, 2, 8, 1024, false},
		{nil, 1, 1, 1, 1024, false},
		{raw, MaxAudioSamples + 1, 2, 1, 0, false},
	} {
		w, e := readPeaks(context.Background(), bytes.NewReader(c.raw), c.samples, c.channels, c.bins, c.tolerance)
		if c.ok {
			if e != nil {
				t.Fatal(e)
			}
			assertPeaks(t, w, c.raw, c.samples, c.channels, c.bins)
		} else if e == nil || w != nil {
			t.Fatal("accepted invalid sample budget/shape")
		}
	}
}
func TestSampleFramesCoverageAndLimits(t *testing.T) {
	for _, f := range []int{1, 2, 23, 24, 25, 900, MaxFrames} {
		for _, n := range []int{1, 2, 24, MaxThumbnails} {
			a := sampleFrames(f, n)
			if len(a) != min(f, n) {
				t.Fatal("wrong count")
			}
			for i, x := range a {
				if x < 0 || x >= f || (i > 0 && x <= a[i-1]) {
					t.Fatal("not unique and bounded")
				}
			}
			if len(a) > 1 && (a[0] != 0 || a[len(a)-1] != f-1) {
				t.Fatal("source endpoints missing")
			}
		}
	}
}
func installedTools(t *testing.T) Tools {
	t.Helper()
	p, e := exec.LookPath("ffmpeg")
	q, x := exec.LookPath("ffprobe")
	if e != nil || x != nil {
		if os.Getenv("CUT_REQUIRE_VISUAL_TOOLS") == "1" {
			t.Fatal("separately installed FFmpeg/ffprobe are required for requested runtime verification")
		}
		t.Skip("optional actual-media tests require separately installed FFmpeg and ffprobe")
	}
	p, e = filepath.Abs(p)
	if e != nil {
		t.Fatal(e)
	}
	q, e = filepath.Abs(q)
	if e != nil {
		t.Fatal(e)
	}
	return Tools{p, q}
}
func digestFile(t *testing.T, p string) string {
	t.Helper()
	f, e := os.Open(p)
	if e != nil {
		t.Fatal(e)
	}
	defer f.Close()
	h := sha256.New()
	if _, e = io.Copy(h, f); e != nil {
		t.Fatal(e)
	}
	return hex.EncodeToString(h.Sum(nil))
}
func fixturePCM(t *testing.T, duration int, p string) []byte {
	t.Helper()
	// Original non-musical alignment pulses and asymmetric transients. No
	// melody, asset, sample library, user content, or third-party recording.
	b := make([]byte, duration*48000*4)
	for i := 0; i < len(b)/4; i++ {
		var l, r int16
		if i%997 < 4 {
			l = int16((i%5)*6000 - 12000)
		}
		if i%1597 < 6 {
			r = int16(31000 - (i%9)*7000)
		}
		if i == 17 {
			l = math.MinInt16
			r = math.MaxInt16
		}
		binary.LittleEndian.PutUint16(b[i*4:i*4+2], uint16(l))
		binary.LittleEndian.PutUint16(b[i*4+2:i*4+4], uint16(r))
	}
	if e := os.WriteFile(p, b, 0600); e != nil {
		t.Fatal(e)
	}
	return b
}
func runFixture(t *testing.T, executable string, args ...string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	c := exec.CommandContext(ctx, executable, args...)
	b, e := c.CombinedOutput()
	if e != nil {
		t.Fatalf("synthetic fixture generation failed: %v %.1200s", e, b)
	}
}
func makeFixture(t *testing.T, tools Tools, duration, width, height int, audio bool) (path string, pcm []byte) {
	t.Helper()
	dir := t.TempDir()
	path = filepath.Join(dir, "original.media")
	// Five original color slates, fixed at exact frame boundaries. The host
	// stores extensionless .media paths, so select MOV explicitly.
	src := fmt.Sprintf("color=c=red:s=%dx%d:r=30:d=%d", width, height, duration)
	args := []string{"-hide_banner", "-loglevel", "error", "-nostdin", "-n", "-filter_threads", "1", "-f", "lavfi", "-i", src}
	if audio {
		p := filepath.Join(dir, "pulses.pcm")
		pcm = fixturePCM(t, duration, p)
		args = append(args, "-f", "s16le", "-ar", "48000", "-ac", "2", "-i", p)
	}
	n := duration * 30
	filters := []string{}
	for i, c := range []string{"lime", "blue", "yellow", "gray"} {
		start := (i + 1) * n / 5
		end := (i+2)*n/5 - 1
		filters = append(filters, fmt.Sprintf("drawbox=x=0:y=0:w=iw:h=ih:c=%s:t=fill:enable='between(n,%d,%d)'", c, start, end))
	}
	filters = append(filters, "setparams=color_primaries=bt709:color_trc=bt709:colorspace=bt709")
	args = append(args, "-map", "0:v:0", "-vf", strings.Join(filters, ","), "-c:v", "libx264", "-preset", "ultrafast", "-threads", "2", "-g", "30", "-pix_fmt", "yuv420p",
		"-color_primaries", "bt709", "-color_trc", "bt709", "-colorspace", "bt709", "-x264-params", "colorprim=bt709:transfer=bt709:colormatrix=bt709")
	if audio {
		args = append(args, "-map", "1:a:0", "-c:a", "pcm_s16le")
	} else {
		args = append(args, "-an")
	}
	args = append(args, "-video_track_timescale", "30000", "-movflags", "+faststart+write_colr", "-f", "mov", path)
	runFixture(t, tools.FFmpeg, args...)
	return
}
func assertSprite(t *testing.T, v Result, frames, thumbs int) image.Image {
	t.Helper()
	if v.Frames != frames || v.FPS != 30 || len(v.Sprite.Cells) != min(thumbs, frames) || len(v.JPEG) == 0 || len(v.JPEG) > MaxSpriteBytes {
		t.Fatal("invalid sprite contract")
	}
	im, e := jpeg.Decode(bytes.NewReader(v.JPEG))
	if e != nil {
		t.Fatal(e)
	}
	if im.Bounds().Dx() != v.Sprite.Width || im.Bounds().Dy() != v.Sprite.Height {
		t.Fatal("actual JPEG and metadata disagree")
	}
	n := len(v.Sprite.Cells)
	for i, c := range v.Sprite.Cells {
		expected := (frames - 1) / 2
		if n > 1 {
			expected = i * (frames - 1) / (n - 1)
		}
		if c.Frame != expected || c.Width != CellWidth || c.Height != CellHeight || c.X != (i%min(n, 8))*CellWidth || c.Y != (i/min(n, 8))*CellHeight || c.X+c.Width > v.Sprite.Width || c.Y+c.Height > v.Sprite.Height {
			t.Fatal("wrong timestamp or sprite rect")
		}
		r, g, b, _ := im.At(c.X+c.Width/2, c.Y+c.Height/2).RGBA()
		rr, gg, bb := int(r>>8), int(g>>8), int(b>>8)
		var match bool
		switch c.Frame * 5 / frames {
		case 0:
			match = rr > 120 && rr > gg+50 && rr > bb+50
		case 1:
			match = gg > 120 && gg > rr+50 && gg > bb+50
		case 2:
			match = bb > 120 && bb > rr+50 && bb > gg+50
		case 3:
			match = rr > 120 && gg > 120 && bb < 100
		case 4:
			match = absInt(rr-gg) < 26 && absInt(rr-bb) < 26 && rr > 50 && rr < 220
		}
		if !match {
			t.Fatalf("decoded contact cell %d at frame %d has wrong independent slate: %d,%d,%d", i, c.Frame, rr, gg, bb)
		}
	}
	return im
}
func absInt(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

func TestActualContactSheetPCMAndSparseSeek(t *testing.T) {
	tools := installedTools(t)
	path, raw := makeFixture(t, tools, 5, 320, 180, true)
	sha := digestFile(t, path)
	for _, n := range []int{12, 2} { // grouped nearby decode and distant exact seeks
		start := time.Now()
		r, e := Generate(context.Background(), tools, Request{Path: path, SHA256: sha, Thumbnails: n, WaveformBins: 97})
		if e != nil {
			t.Fatal(e)
		}
		assertSprite(t, r, 150, n)
		assertPeaks(t, r.Waveform, raw, 5*48000, 2, 97)
		b, e := json.Marshal(r)
		if e != nil || bytes.Contains(b, []byte(path)) || bytes.Contains(b, []byte("\"jpeg\"")) {
			t.Fatal("unsafe/invalid metadata JSON")
		}
		t.Logf("actual %d-frame source: %d thumbnails, %d exact PCM bins, JPEG=%d bytes JSON=%d bytes elapsed=%s", r.Frames, n, r.Waveform.Bins, len(r.JPEG), len(b), time.Since(start))
	}
	if digestFile(t, path) != sha {
		t.Fatal("source changed")
	}
	files, e := os.ReadDir(filepath.Dir(path))
	if e != nil || len(files) != 2 {
		t.Fatal("generation wrote unexpected files")
	}
}
func TestActualSilentAndAAC(t *testing.T) {
	tools := installedTools(t)
	path, _ := makeFixture(t, tools, 2, 320, 180, false)
	r, e := Generate(context.Background(), tools, Request{Path: path, SHA256: digestFile(t, path), Thumbnails: 4})
	if e != nil || r.Waveform != nil {
		t.Fatal("silent media must not fabricate a waveform", e)
	}
	assertSprite(t, r, 60, 4)
	path, _ = makeFixture(t, tools, 5, 320, 180, true)
	aac := filepath.Join(filepath.Dir(path), "aac.media")
	runFixture(t, tools.FFmpeg, "-hide_banner", "-loglevel", "error", "-nostdin", "-n", "-i", path, "-map", "0:v:0", "-map", "0:a:0", "-c:v", "copy", "-c:a", "aac", "-b:a", "128k", "-video_track_timescale", "15360", "-movflags", "+faststart+write_colr", "-f", "mp4", aac)
	r, e = Generate(context.Background(), tools, Request{Path: aac, SHA256: digestFile(t, aac), Thumbnails: 8, WaveformBins: 99})
	if e != nil || r.Waveform == nil {
		t.Fatal(e)
	}
	assertSprite(t, r, 150, 8)
	// Independent whole-decoder reference for this small synthetic fixture.
	p, e := exec.Command(tools.FFmpeg, "-v", "error", "-nostdin", "-i", aac, "-map", "0:a:0", "-f", "s16le", "-c:a", "pcm_s16le", "pipe:1").Output()
	if e != nil {
		t.Fatal(e)
	}
	assertPeaks(t, r.Waveform, p, r.Waveform.Samples, 2, 99)
	t.Logf("AAC declared=%d decoded=%d; exact timebase 1/15360 sprite verified", r.Waveform.Samples, r.Waveform.DecodedSamples)
}
func TestInputRefusalAndRealToolCancellation(t *testing.T) {
	tools := installedTools(t)
	dir := t.TempDir()
	p := filepath.Join(dir, "fake.media")
	if e := os.WriteFile(p, []byte("not media"), 0600); e != nil {
		t.Fatal(e)
	}
	sha := digestFile(t, p)
	for _, q := range []Request{
		{Path: p, SHA256: sha}, // digest is valid but forced MOV demux must refuse
		{Path: p, SHA256: strings.Repeat("0", 64)},
		{Path: "relative.media", SHA256: sha},
		{Path: p, SHA256: sha, Thumbnails: MaxThumbnails + 1},
		{Path: p, SHA256: sha, WaveformBins: -1},
	} {
		r, e := Generate(context.Background(), tools, q)
		if e == nil || len(r.JPEG) > 0 || r.Waveform != nil {
			t.Fatalf("invalid request accepted %+v", q)
		}
	}
	link := filepath.Join(dir, "link.media")
	if e := os.Symlink(p, link); e == nil {
		if _, e = Generate(context.Background(), tools, Request{Path: link, SHA256: sha}); e == nil {
			t.Fatal("accepted symlink leaf")
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
	defer cancel()
	start := time.Now()
	_, e := capture(ctx, tools.FFmpeg, 128, "-hide_banner", "-loglevel", "error", "-nostdin", "-re", "-f", "lavfi", "-i", "color=c=black:s=32x32:r=30:d=5", "-f", "null", "-")
	if !errors.Is(e, context.DeadlineExceeded) || time.Since(start) > 4*time.Second {
		t.Fatal("live FFmpeg did not cancel promptly", e)
	}
	ctx2, stop := context.WithCancel(context.Background())
	stop()
	if r, e := Generate(ctx2, tools, Request{Path: p, SHA256: sha}); len(r.JPEG) > 0 || !errors.Is(e, context.Canceled) {
		t.Fatal("cancelled generation produced data")
	}
}
func TestLongActualContactSheet(t *testing.T) {
	if os.Getenv("CUT_VISUAL_LONG") != "1" {
		t.Skip("set CUT_VISUAL_LONG=1 for the actual 120-second 720p performance fixture")
	}
	tools := installedTools(t)
	path, raw := makeFixture(t, tools, 120, 1280, 720, true)
	sha := digestFile(t, path)
	var a, b runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&a)
	start := time.Now()
	r, e := Generate(context.Background(), tools, Request{Path: path, SHA256: sha, Thumbnails: 48, WaveformBins: 2048})
	elapsed := time.Since(start)
	runtime.ReadMemStats(&b)
	if e != nil {
		t.Fatal(e)
	}
	assertSprite(t, r, 3600, 48)
	assertPeaks(t, r.Waveform, raw, 120*48000, 2, 2048)
	t.Logf("actual 120s 720p / 3600 frames, 48 exact thumbnails + 2048 PCM bins: elapsed=%s Go total allocations=%d bytes JPEG=%d bytes", elapsed, b.TotalAlloc-a.TotalAlloc, len(r.JPEG))
	if elapsed > MaxGenerationTime || b.TotalAlloc-a.TotalAlloc > 32<<20 {
		t.Fatal("visualization exceeded observed CPU-time or Go allocation budget")
	}
}

type repeatPCM struct{ remaining int }

func (r *repeatPCM) Read(p []byte) (int, error) {
	if r.remaining == 0 {
		return 0, io.EOF
	}
	n := min(len(p), r.remaining)
	clear(p[:n])
	r.remaining -= n
	return n, nil
}
func BenchmarkStreamingPeaks120Seconds(b *testing.B) {
	for i := 0; i < b.N; i++ {
		const seconds = 120
		r := &repeatPCM{remaining: seconds * 48000 * 4}
		w, e := readPeaks(context.Background(), r, seconds*48000, 2, 2048, 0)
		if e != nil || w.Samples != seconds*48000 {
			b.Fatal(e)
		}
	}
	b.ReportAllocs()
	b.SetBytes(120 * 48000 * 4)
}
