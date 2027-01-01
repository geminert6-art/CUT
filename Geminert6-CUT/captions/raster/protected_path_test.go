package raster

import (
	"bytes"
	"context"
	"image"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

func TestGeneratedCaptionPathScope(t *testing.T) {
	for _, p := range []string{"face.ttf", ".media-bbbbbbbb-cafe-4123-8aaa-bbbbbbbbbbbb/face.ttf"} {
		if !approvedCaptionPath(p, "face.ttf") {
			t.Fatal("fixed generated font rejected")
		}
	}
	for _, p := range []string{"../face.ttf", "C:/face.ttf", ".media-bbbbbbbb-cafe-4123-8aaa-bbbbbbbbbbbb/line.txt", ".media-bbbbbbbb-cafe-4123-8aaa-bbbbbbbbbbbb/face.ttf:textfile=x", ".media-../../face.ttf", "fontfile=face.ttf"} {
		if approvedCaptionPath(p, "face.ttf") {
			t.Fatal("unsafe filter path accepted")
		}
	}
}

// Ordinary synthetic fixture only: relative-path drawtext is pixel-identical
// with a job-root path containing spaces and literal expansion-looking text.
// Windows NTFS qualification is separate.
func TestGeneratedCaptionRelativePathActual(t *testing.T) {
	if testing.Short() {
		t.Skip("explicit actual raster gate")
	}
	ff := os.Getenv("CUT_TEST_FFMPEG")
	if ff == "" {
		ff, _ = exec.LookPath("ffmpeg")
	}
	if ff == "" {
		t.Skip("local FFmpeg")
	}
	ff, e := filepath.Abs(ff)
	if e != nil {
		t.Fatal(e)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	f := BundledFace()
	cue := example()
	cue.Text = "literal %{localtime}"
	ordinary, e := Prepare(ctx, ff, f, cue, 1280, 720)
	if e != nil {
		t.Fatal(e)
	}
	root := filepath.Join(t.TempDir(), "caption files with spaces")
	if e = os.Mkdir(root, 0700); e != nil {
		t.Fatal(e)
	}
	fontRel := ".media-bbbbbbbb-cafe-4123-8aaa-bbbbbbbbbbbb/face.ttf"
	textRel := ".media-cccccccc-cafe-4123-8aaa-cccccccccccc/line.txt"
	for _, p := range []string{fontRel, textRel} {
		if e = os.MkdirAll(filepath.Join(root, filepath.Dir(filepath.FromSlash(p))), 0700); e != nil {
			t.Fatal(e)
		}
	}
	n := 0
	got, e := prepare(ctx, ff, f, cue, 1280, 720, func(_ context.Context, font, line []byte, use func(string, string, string) error) error {
		n++
		if e := os.WriteFile(filepath.Join(root, filepath.FromSlash(fontRel)), font, 0600); e != nil {
			return e
		}
		if e := os.WriteFile(filepath.Join(root, filepath.FromSlash(textRel)), line, 0600); e != nil {
			return e
		}
		return use(root, fontRel, textRel)
	})
	if e != nil || n != 1 {
		t.Fatal("generated relative input raster", e, n)
	}
	for _, l := range []*Layer{ordinary, got} {
		if l == nil {
			t.Fatal("missing layer")
		}
	}
	a, b := image.NewRGBA(image.Rect(0, 0, 1280, 720)), image.NewRGBA(image.Rect(0, 0, 1280, 720))
	if _, e = ordinary.PaintFrame(a, 3, rat(240, 1)); e != nil {
		t.Fatal(e)
	}
	if _, e = got.PaintFrame(b, 3, rat(240, 1)); e != nil {
		t.Fatal(e)
	}
	if !bytes.Equal(a.Pix, b.Pix) {
		t.Fatal("generated relative path mask differs from original literal raster")
	}
}
