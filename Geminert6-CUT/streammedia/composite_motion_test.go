package streammedia

import (
	"context"
	"github.com/geminert6-art/cut/timeline2"
	"io"
	"os"
	"path/filepath"
	"testing"
)

func TestActualCompositeMotion(t *testing.T) {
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
	left, right := timeline2.NeutralMotionPose(), timeline2.NeutralMotionPose()
	left.OffsetXPPM = -500000
	right.OffsetXPPM = 500000
	d.Tracks[0].Clips[0].Video.Motion = &timeline2.MotionTrack{Keys: []timeline2.MotionKey{
		{At: compositeTime(0, 1), Curve: "linear", MotionPose: left},
		{At: compositeTime(9, 30), Curve: "hold", MotionPose: right},
	}}
	path := filepath.Join(root, "motion.mp4")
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
	o := compositeTestOptions(jobs)
	a, e := AdmitCompositeVideo(d, o)
	if e != nil {
		t.Fatal(e)
	}
	if a.LayerPixels != 10*1280*720 {
		t.Fatal("dynamic admission not conservatively budgeted", a.LayerPixels)
	}
	if _, e = d.PrepareComposition(); e == nil {
		t.Fatal("static path silently discarded motion")
	}
	r, e := RenderCompositeVideo(ctx, DirectTools{ff, fp}, d, records, o)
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
	checked := 0
	for f := 0; f < 14; f++ {
		if _, e = io.ReadFull(got.rd, b); e != nil {
			t.Fatal(e)
		}
		sample := func(x, y int) int { return int(b[(y*1280+x)*3]) }
		// Known source is nonblack gray; compare clearly interior independent
		// positions, not the production transform helper/reference frame.
		switch f {
		case 0, 1, 12, 13:
			if sample(100, 360) > 4 || sample(1180, 360) > 4 {
				t.Fatal("black gap", f)
			}
			checked += 2
		case 2:
			if sample(100, 360) < 24 || sample(1180, 360) > 4 {
				t.Fatal("left pose incorrect", f, sample(100, 360), sample(1180, 360))
			}
			checked += 2
		case 6, 7:
			if sample(400, 360) < 30 || sample(880, 360) < 30 {
				t.Fatal("interpolated pose incorrect", f)
			}
			checked += 2
		case 11:
			if sample(100, 360) > 4 || sample(1180, 360) < 90 {
				t.Fatal("right pose incorrect", f, sample(100, 360), sample(1180, 360))
			}
			checked += 2
		}
	}
	if e = got.finish(); e != nil {
		t.Fatal(e)
	}
	t.Logf("actual %d frame motion composite, %d independent selected RGB samples; whole-output stored/presented proof passed", r.Frames, checked)
}
