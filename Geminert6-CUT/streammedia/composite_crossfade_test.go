package streammedia

import (
	"context"
	"github.com/geminert6-art/cut/timeline2"
	"io"
	"os"
	"path/filepath"
	"testing"
)

func TestActualCompositeCrossfade(t *testing.T) {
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
	a, b := d.Tracks[0].Clips[0], d.Tracks[1].Clips[0]
	a.At = compositeTime(0, 1)
	a.Start = compositeTime(0, 1)
	a.End = compositeTime(8, 30)
	a.Speed = compositeTime(1, 1)
	b.At = compositeTime(4, 30)
	b.Start = compositeTime(0, 1)
	b.End = compositeTime(8, 30)
	b.Speed = compositeTime(1, 1)
	b.Video = &timeline2.VideoEdit{Fit: "contain", OpacityPermille: 1000}
	d.Tracks = d.Tracks[:1]
	d.Tracks[0].Clips = []timeline2.Clip{a, b}
	d.Duration = compositeTime(12, 30)
	d.Transitions = []timeline2.Transition{{ID: recID(80), TrackID: d.Tracks[0].ID, FromClipID: a.ID, ToClipID: b.ID, Kind: "crossfade", Duration: compositeTime(4, 30)}}
	records := map[string]DirectAsset{}
	for i := 0; i < 2; i++ {
		path := filepath.Join(root, []string{"one.mp4", "two.mp4"}[i])
		writeCompositeFixture(t, ff, path, 0, 30, false)
		v, e := DiscoverDirectVideo(ctx, fp, path, 100)
		if e != nil {
			t.Fatal(e)
		}
		d.Sources[i].Video = &v
		sha, info, e := digestOrdinary(ctx, path, 20<<20)
		if e != nil {
			t.Fatal(e)
		}
		records[d.Sources[i].AssetID] = DirectAsset{Path: path, SHA256: sha, Bytes: info.Size()}
	}
	o := compositeTestOptions(jobs)
	o.StreamComposite = true
	if _, e := AdmitCompositeVideo(d, o); e == nil {
		t.Fatal("legacy renderer silently accepted crossfade")
	}
	r, e := RenderConfiguredComposite(ctx, DirectTools{ff, fp}, d, records, o)
	if e != nil {
		t.Fatal(e)
	}
	defer r.Close()
	got, e := openFrames(ctx, DirectTools{ff, fp}, r.Path, 0, "scale=in_color_matrix=bt709:in_range=tv:out_range=pc,format=rgb24", false)
	if e != nil {
		t.Fatal(e)
	}
	defer got.abort()
	pixels := make([]byte, 1280*720*3)
	for f := 0; f < 12; f++ {
		if _, e = io.ReadFull(got.rd, pixels); e != nil {
			t.Fatal(e)
		}
		expected := 20 + 19*f
		if f >= 4 && f < 8 {
			expected = ((7-f)*(20+19*f) + (f-4)*(20+19*(f-4)) + 1) / 3
		} else if f >= 8 {
			expected = 20 + 19*(f-4)
		}
		actual := int(pixels[(360*1280+640)*3])
		if actual < expected-5 || actual > expected+5 {
			t.Fatal("crossfade independent pixel oracle", f, actual, expected)
		}
	}
	if e = got.finish(); e != nil {
		t.Fatal(e)
	}
	if r.Stream == nil || r.Stream.ComparedFrames != 24 {
		t.Fatal("streamed full proof missing")
	}
	t.Log("actual 12-frame crossfade, 4 overlap frames endpoints and blended interior independent RGB oracle, all 24 decoded frames verified")
}
