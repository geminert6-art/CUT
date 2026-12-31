package streammedia

import (
	"context"
	"github.com/geminert6-art/cut/colorlut"
	"github.com/geminert6-art/cut/timeline2"
	"io"
	"os"
	"path/filepath"
	"testing"
)

func TestActualCompositeLUT(t *testing.T) {
	if testing.Short() {
		t.Skip("actual renderer")
	}
	ff, fp := os.Getenv("CUT_TEST_FFMPEG"), os.Getenv("CUT_TEST_FFPROBE")
	if ff == "" || fp == "" {
		t.Skip("explicit tools")
	}
	ctx := context.Background()
	root := t.TempDir()
	jobs := filepath.Join(root, "jobs")
	if e := os.Mkdir(jobs, 0700); e != nil {
		t.Fatal(e)
	}
	d := compositeTestDoc()
	d.Tracks = d.Tracks[:1]
	d.Sources = d.Sources[:1]
	path := filepath.Join(root, "source.mp4")
	writeCompositeFixture(t, ff, path, 0, 24, false)
	v, e := DiscoverDirectVideo(ctx, fp, path, 100)
	if e != nil {
		t.Fatal(e)
	}
	d.Sources[0].Video = &v
	sha, info, e := digestOrdinary(ctx, path, 20<<20)
	if e != nil {
		t.Fatal(e)
	}
	records := map[string]DirectAsset{d.Sources[0].AssetID: {Path: path, SHA256: sha, Bytes: info.Size()}}
	l, e := colorlut.Parse("cube", []byte("LUT_1D_SIZE 2\n1 1 1\n0 0 0\n"))
	if e != nil {
		t.Fatal(e)
	}
	li := l.Info()
	ref := timeline2.LUTEdit{SourceSHA256: li.SHA256, TransformSHA256: li.TransformSHA256, Format: li.Format, IntensityPermille: 500}
	d.Tracks[0].Clips[0].Video.LUT = &ref
	o := compositeTestOptions(jobs)
	if _, e = AdmitCompositeVideo(d, o); e == nil {
		t.Fatal("missing LUT accepted")
	}
	o.LUTs = map[string]*colorlut.LUT{li.TransformSHA256: l}
	for _, amt := range []int{500, 1000} {
		ref.IntensityPermille = amt
		r, e := RenderCompositeVideo(ctx, DirectTools{ff, fp}, d, records, o)
		if e != nil {
			t.Fatal(e)
		}
		got, e := openFrames(ctx, DirectTools{ff, fp}, r.Path, 0, "scale=in_color_matrix=bt709:in_range=tv:out_range=pc,format=rgb24", false)
		if e != nil {
			t.Fatal(e)
		}
		b := make([]byte, 1280*720*3)
		checks := 0
		for f := 0; f < 14; f++ {
			if _, e = io.ReadFull(got.rd, b); e != nil {
				t.Fatal(e)
			}
			x := int(b[(360*1280+640)*3])
			expected := 0
			if f >= 2 && f < 12 {
				sourceFrame := 1 + (f-2)*24/30
				gray := 20 + sourceFrame*19
				expected = (gray*(1000-amt) + (255-gray)*amt + 500) / 1000
			}
			if x < expected-5 || x > expected+5 {
				t.Fatal("independent inversion oracle", amt, f, x, expected)
			}
			checks++
		}
		if e = got.finish(); e != nil {
			t.Fatal(e)
		}
		if e = r.Cleanup(); e != nil {
			t.Fatal(e)
		}
		t.Logf("actual %d%% 1D invert LUT, %d independent RGB samples; full stored/presented proof passed", amt/10, checks)
	}
}
