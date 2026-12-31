package ingest

import (
	"context"
	"encoding/binary"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func installed(t *testing.T) Tools {
	t.Helper()
	f, e := exec.LookPath("ffmpeg")
	if e != nil {
		t.Skip("separate FFmpeg unavailable")
	}
	p, e := exec.LookPath("ffprobe")
	if e != nil {
		t.Skip("separate FFprobe unavailable")
	}
	return Tools{f, p}
}
func generate(t *testing.T, tools Tools, name string, speed string, color string, audio bool) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), name)
	args := []string{"-hide_banner", "-v", "error", "-nostdin", "-n", "-f", "lavfi", "-i", "testsrc2=size=320x240:rate=" + speed + ":duration=1.2"}
	if audio {
		args = append(args, "-f", "lavfi", "-i", "aevalsrc=exprs='if(between(t,0.4,0.403),0.7,0)':s=44100:d=1.2")
	}
	args = append(args, "-c:v", "libx264", "-pix_fmt", "yuv420p", "-preset", "fast", "-video_track_timescale", "60000")
	if color != "" {
		args = append(args, "-colorspace", color, "-color_trc", color, "-color_primaries", color, "-x264-params", "colorprim="+color+":transfer="+color+":colormatrix="+color, "-movflags", "+write_colr")
	}
	if audio {
		args = append(args, "-c:a", "pcm_s16le")
	}
	args = append(args, p)
	b, e := exec.Command(tools.FFmpeg, args...).CombinedOutput()
	if e != nil {
		t.Fatalf("fixture: %v %s", e, b)
	}
	return p
}
func TestNormalizeActualVideoAndAudio(t *testing.T) {
	tools := installed(t)
	src := generate(t, tools, "24.mov", "24", "bt709", true)
	dest := filepath.Join(t.TempDir(), "normalized.mov")
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	r, e := Normalize(ctx, tools, src, dest, Options{1280, 720, false})
	if e != nil {
		t.Fatal(e)
	}
	t.Logf("actual normalized result %+v", r)
	if r.Frames != 36 || r.AudioSamples != 57600 || r.Width != 1280 || r.Height != 720 || r.SourceColorAssumed {
		t.Fatalf("unexpected output: %+v", r)
	}
	raw, e := exec.Command(tools.FFmpeg, "-v", "error", "-i", dest, "-map", "0:a:0", "-f", "s16le", "-").Output()
	if e != nil {
		t.Fatal(e)
	}
	if len(raw) != 57600*4 {
		t.Fatalf("wrong decoded PCM length %d", len(raw))
	}
	first := -1
	for i := 0; i < len(raw)/4; i++ {
		left := int16(binary.LittleEndian.Uint16(raw[i*4 : i*4+2]))
		right := int16(binary.LittleEndian.Uint16(raw[i*4+2 : i*4+4]))
		if left != right {
			t.Fatal("mono channel conversion differed")
		}
		if left > 5000 && first < 0 {
			first = i
		}
	}
	if first < 19180 || first > 19220 {
		t.Fatalf("alignment pulse shifted to sample %d", first)
	}
	t.Logf("decoded original alignment pulse at sample %d (expected 19200)", first)
	o, _ := digest(src)
	d, _ := digest(dest)
	if o != r.OriginalSHA256 || d != r.NormalizedSHA256 || o == d {
		t.Fatal("wrong original/normalized digests")
	}
	if _, e = Normalize(ctx, tools, src, dest, Options{1280, 720, false}); e == nil {
		t.Fatal("overwrote existing destination")
	}
	after, _ := digest(dest)
	if after != d {
		t.Fatal("previous output changed")
	}
}
func TestNormalizeNoAudioAndConsent(t *testing.T) {
	tools := installed(t)
	src := generate(t, tools, "60.mov", "60", "", false)
	dest := filepath.Join(t.TempDir(), "normalized.mov")
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	if _, e := Normalize(ctx, tools, src, dest, Options{1280, 720, false}); e == nil || !strings.Contains(e.Error(), "unspecified") {
		t.Fatalf("expected explicit color confirmation: %v", e)
	}
	if _, e := os.Stat(dest); !os.IsNotExist(e) {
		t.Fatal("output exists despite rejection")
	}
	r, e := Normalize(ctx, tools, src, dest, Options{1280, 720, true})
	if e != nil {
		t.Fatal(e)
	}
	t.Logf("actual normalized no-audio result %+v", r)
	if r.Frames != 36 || r.AudioSamples != 0 || !r.SourceColorAssumed {
		t.Fatalf("unexpected result %+v", r)
	}
}
func TestCancelledAndInvalidOutput(t *testing.T) {
	tools := installed(t)
	src := generate(t, tools, "a.mov", "30", "bt709", false)
	dir := t.TempDir()
	d := filepath.Join(dir, "out.mov")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, e := Normalize(ctx, tools, src, d, Options{1280, 720, false}); e == nil {
		t.Fatal("expected cancellation")
	}
	if _, e := os.Stat(d); !os.IsNotExist(e) {
		t.Fatal("output exists after cancellation")
	}
	if _, e := Normalize(context.Background(), tools, src, filepath.Join(dir, "out.mp4"), Options{1280, 720, false}); e == nil {
		t.Fatal("wrong extension accepted")
	}
	if _, e := Normalize(context.Background(), tools, src, d, Options{1024, 768, false}); e == nil {
		t.Fatal("wrong resolution accepted")
	}
}

func TestNonRec709Rejected(t *testing.T) {
	tools := installed(t)
	src := generate(t, tools, "other.mov", "25", "smpte170m", false)
	d := filepath.Join(t.TempDir(), "new.mov")
	if _, e := Normalize(context.Background(), tools, src, d, Options{1280, 720, true}); e == nil || !strings.Contains(e.Error(), "only Rec.709") {
		t.Fatalf("expected explicit color policy rejection, got %v", e)
	}
	if _, e := os.Stat(d); !os.IsNotExist(e) {
		t.Fatal("output exists for unsupported source")
	}
}
func TestWebMAndVFR(t *testing.T) {
	tools := installed(t)
	src := filepath.Join(t.TempDir(), "variable.webm")
	args := []string{"-v", "error", "-f", "lavfi", "-i", "testsrc2=s=320x180:r=30:d=1.2", "-vf", "select='not(eq(mod(n,5),1))'", "-fps_mode", "vfr", "-c:v", "libvpx-vp9", "-deadline", "realtime", "-cpu-used", "5", "-pix_fmt", "yuv420p", "-colorspace", "bt709", "-color_primaries", "bt709", "-color_trc", "bt709", src}
	if b, e := exec.Command(tools.FFmpeg, args...).CombinedOutput(); e != nil {
		t.Fatalf("WebM fixture: %v %s", e, b)
	}
	dst := filepath.Join(t.TempDir(), "variable-normalized.mov")
	r, e := Normalize(context.Background(), tools, src, dst, Options{1280, 720, true})
	if e != nil {
		t.Fatal(e)
	}
	t.Logf("normalized variable WebM %+v", r)
	if r.Frames < 34 || r.Frames > 37 || r.AudioSamples != 0 {
		t.Fatalf("wrong duration %+v", r)
	}
}

func TestBoundedVideoPolicy(t *testing.T) {
	tools := installed(t)
	src := generate(t, tools, "bounded.mov", "30", "bt709", false)
	dir := t.TempDir()
	d := filepath.Join(dir, "new.mov")
	if _, e := NormalizeBounded(context.Background(), tools, src, d, Options{1280, 720, false}, 1, 4<<20); e == nil {
		t.Fatal("oversized duration accepted")
	}
	if _, e := NormalizeBounded(context.Background(), tools, src, d, Options{1280, 720, false}, 2, 65536); e == nil {
		t.Fatal("size guard reached but output published")
	}
	if _, e := os.Stat(d); !os.IsNotExist(e) {
		t.Fatal("rejected conversion published")
	}
	r, e := NormalizeBounded(context.Background(), tools, src, d, Options{1280, 720, false}, 2, 4<<20)
	if e != nil || r.Frames != 36 {
		t.Fatal(r, e)
	}
	st, e := os.Stat(d)
	if e != nil || st.Size() > 4<<20 {
		t.Fatal("output bound")
	}
}

func TestUnsupportedSelectedFileRejected(t *testing.T) {
	tools := installed(t)
	dir := t.TempDir()
	source := filepath.Join(dir, "not-media.txt")
	if e := os.WriteFile(source, []byte("This is a local plain text note, not media.\n"), 0600); e != nil {
		t.Fatal(e)
	}
	for _, dest := range []string{"out.mov", "out.wav"} {
		p := filepath.Join(dir, dest)
		var e error
		if strings.HasSuffix(dest, ".mov") {
			_, e = NormalizeBounded(context.Background(), tools, source, p, Options{1280, 720, true}, 10, 4<<20)
		} else {
			_, e = NormalizeAudioBounded(context.Background(), tools, source, p, 10, 4<<20)
		}
		if e == nil {
			t.Fatal("unselected format accepted")
		}
		if _, e = os.Stat(p); !os.IsNotExist(e) {
			t.Fatal("rejected file published")
		}
	}
}
