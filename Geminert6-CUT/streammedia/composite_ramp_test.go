package streammedia

import (
	"context"
	"github.com/geminert6-art/cut/timeline2"
	"io"
	"os"
	"path/filepath"
	"testing"
)

func TestActualCompositeSpeedRamp(t *testing.T) {
	if testing.Short() {
		t.Skip("actual renderer")
	}
	ff, fp := os.Getenv("CUT_TEST_FFMPEG"), os.Getenv("CUT_TEST_FFPROBE")
	if ff == "" || fp == "" {
		t.Skip("explicit media tools")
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
	d.Duration = compositeTime(1, 5)
	c := &d.Tracks[0].Clips[0]
	c.At = compositeTime(0, 1)
	c.Start = compositeTime(0, 1)
	c.End = compositeTime(1, 2)
	c.Speed = compositeTime(5, 2)
	c.Ramp = &timeline2.SpeedRamp{Keys: []timeline2.SpeedRampKey{{At: compositeTime(0, 1), SourceOffset: compositeTime(0, 1)}, {At: compositeTime(1, 10), SourceOffset: compositeTime(1, 12)}, {At: compositeTime(1, 5), SourceOffset: compositeTime(1, 2)}}}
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
	r, e := RenderCompositeVideo(ctx, DirectTools{ff, fp}, d, records, compositeTestOptions(jobs))
	if e != nil {
		t.Fatal(e)
	}
	defer r.Close()
	got, e := openFrames(ctx, DirectTools{ff, fp}, r.Path, 0, "scale=in_color_matrix=bt709:in_range=tv:out_range=pc,format=rgb24", false)
	if e != nil {
		t.Fatal(e)
	}
	defer got.abort()
	b := make([]byte, 1280*720*3)
	ordinals := []int{0, 0, 1, 2, 5, 8}
	for _, src := range ordinals {
		if _, e = io.ReadFull(got.rd, b); e != nil {
			t.Fatal(e)
		}
		actual := int(b[(360*1280+640)*3])
		expected := 20 + src*19
		if actual < expected-5 || actual > expected+5 {
			t.Fatal("ramp selected wrong ordinal", src, actual, expected)
		}
	}
	if e = got.finish(); e != nil {
		t.Fatal(e)
	}
	t.Logf("actual output frames %d; independent source ordinal/color oracle %v", r.Frames, ordinals)
}
