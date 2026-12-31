package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/geminert6-art/cut/bundle"
	"github.com/geminert6-art/cut/timeline"
)

func mobileClockFixture(t *testing.T, ctx context.Context, tools mediaTools, dir string) (string, timeline.Source, []byte) {
	t.Helper()
	source := filepath.Join(dir, "mobile.mp4")
	pcm := filepath.Join(dir, "clicks.wav")
	wav(t, pcm, 3)
	args := ffbase()
	args = append(args, "-f", "lavfi", "-i", "testsrc2=size=1280x720:rate=30", "-i", pcm,
		"-map", "0:v:0", "-map", "1:a:0", "-frames:v", "64", "-af", "atrim=end_sample=102400", "-c:v", "libx264", "-preset", "fast", "-threads", "2", "-crf", "20", "-pix_fmt", "yuv420p", "-video_track_timescale", "90000", "-movie_timescale", "48000", "-colorspace", "bt709", "-color_primaries", "bt709", "-color_trc", "bt709", "-x264-params", "colorprim=bt709:transfer=bt709:colormatrix=bt709", "-c:a", "aac", "-ar", "48000", "-ac", "2", "-movflags", "+faststart+write_colr", source)
	must(t, run(ctx, tools.FFmpeg, args...))
	actual, e := tools.sourceProbe(ctx, source, "00000000-0000-4000-8000-000000000001")
	must(t, e)
	if actual.Video.TimeBase != tm(1, 90000) || actual.Video.Duration != tm(32, 15) || actual.Audio == nil || actual.Audio.Codec != "aac" {
		t.Fatalf("unexpected literal source decoder proof %+v %+v", actual.Video, actual.Audio)
	}
	presented := actual.Audio.Duration.Numerator * 48000 / actual.Audio.Duration.Denominator
	decoded, e := tools.decodeAudioCount(ctx, source, actual.Audio.Channels, presented+1024, false)
	must(t, e)
	if decoded != presented || decoded != 102400 {
		t.Fatalf("fixture must have exact audio duration, got %d vs %d", decoded, presented)
	}
	selected, e := os.ReadFile(source)
	must(t, e)
	return source, actual, selected
}
func cloneClockSource(a timeline.Source) timeline.Source {
	if a.Video != nil {
		v := *a.Video
		a.Video = &v
	}
	if a.Audio != nil {
		x := *a.Audio
		a.Audio = &x
	}
	return a
}
func TestMobileClockQualificationAndPackage(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()
	tools, e := newMediaTools(ctx, "", "")
	if e != nil {
		t.Skipf("local media tools unavailable: %v", e)
	}
	dir := t.TempDir()
	_, actual, selected := mobileClockFixture(t, ctx, tools, dir)
	declared := cloneClockSource(actual)
	declared.Video.TimeBase = tm(1, 30)
	if !sameQualifiedSource(actual, declared) || !sameQualifiedSource(actual, actual) || actual.Video.TimeBase != tm(1, 90000) {
		t.Fatal("clock qualification or immutable decoder evidence invalid")
	}
	// All non-clock fields remain exact, and arbitrary alternate tick
	// declarations are refused even if mathematically a CFR subdivision.
	cases := map[string]func(*timeline.Source){
		"other declared grid": func(d *timeline.Source) { d.Video.TimeBase = tm(1, 60) },
		"duration":            func(d *timeline.Source) { d.Video.Duration = tm(21, 10) },
		"audio duration":      func(d *timeline.Source) { d.Audio.Duration = tm(264, 125) },
		"audio offset":        func(d *timeline.Source) { d.Audio.StartOffset = tm(1, 48000) },
		"audio layout":        func(d *timeline.Source) { d.Audio.Channels = 1 },
		"video geometry":      func(d *timeline.Source) { d.Video.Height = 718 },
		"video rotation":      func(d *timeline.Source) { d.Video.Rotation = 90 },
		"codec":               func(d *timeline.Source) { d.Video.Codec = "hevc" },
		"different rate":      func(d *timeline.Source) { rate := tm(30000, 1001); d.Video.FrameRate = &rate },
		"removed audio":       func(d *timeline.Source) { d.Audio = nil },
	}
	for name, edit := range cases {
		t.Run(name, func(t *testing.T) {
			d := cloneClockSource(declared)
			edit(&d)
			if sameQualifiedSource(actual, d) {
				t.Fatal("mismatched decoder metadata accepted")
			}
		})
	}
	altered := cloneClockSource(actual)
	altered.Video.Width = 320
	altered.Video.Height = 180
	nonmobile := cloneClockSource(altered)
	nonmobile.Video.TimeBase = tm(1, 30)
	if sameQualifiedSource(altered, nonmobile) {
		t.Fatal("non-qualified mobile shape relaxed")
	}
	// Ordinary Go host regression does not require adding the mobile bridge
	// to the production workspace. It uses the exact versioned canonical
	// portable source document separately confirmed through the real bridge
	// in the tagged interoperability test.
	pack := func(name string, src timeline.Source) ([]byte, bundle.Manifest) {
		t.Helper()
		d := emptyDocument()
		cid, e := timeline.NewID()
		must(t, e)
		d.Sources = []timeline.Source{src}
		d.Clips = []timeline.Clip{{ID: cid, AssetID: src.AssetID, Start: tm(1, 10), End: tm(2, 1)}}
		j, e := timeline.Init(filepath.Join(dir, name+"-journal"), "", d)
		must(t, e)
		docID, e := timeline.NewID()
		must(t, e)
		head := j.Head()
		path := filepath.Join(dir, name+".g6project")
		catalog, e := bundle.PackNew(ctx, path, name, docID, head, []bundle.Asset{{ID: src.AssetID, Label: "mobile.mp4", MediaType: "video/mp4", Bytes: int64(len(selected)), SHA256: digestBytes(selected), Storage: "embedded"}}, func(c context.Context, a bundle.Asset) (io.ReadCloser, error) {
			return io.NopCloser(bytes.NewReader(selected)), nil
		})
		must(t, e)
		var manifest bundle.Manifest
		must(t, json.Unmarshal(catalog.Manifest, &manifest))
		b, e := os.ReadFile(path)
		must(t, e)
		return b, manifest
	}
	valid, manifest := pack("canonical", declared)
	r := launch(t, tools)
	r.login(t)
	s := r.state(t)
	s = decodeState(t, r.packageUpload(t, s, valid, 200))
	frames(t, s, 57)
	if !s.Sources[0].Available || !s.Capabilities["render"] || s.Document.Sources[0].Video.TimeBase != tm(1, 30) {
		t.Fatal("verified canonical package cannot preview/render")
	}
	r.call(t, "GET", s.Sources[0].PreviewURL, nil, "", map[string]string{"Range": "bytes=0-31"}, 206)
	var rendered exportResult
	must(t, json.Unmarshal(r.post(t, "/api/export", s, map[string]any{}, 200), &rendered))
	if rendered.Frames != 57 {
		t.Fatal(rendered)
	}
	_, out := r.call(t, "GET", rendered.DownloadURL, nil, "", nil, 200)
	if digestBytes(out) != rendered.SHA256 {
		t.Fatal("verified exported bytes differ")
	}
	var repacked packageReceipt
	must(t, json.Unmarshal(r.post(t, "/api/package/export", s, map[string]any{"confirmed": true, "includeUnused": true}, 200), &repacked))
	if repacked.PortableRevisionID != manifest.RevisionID {
		t.Fatal("portable revision changed")
	}
	slot := s.WorkspaceID
	// A valid manifest with a different exact-looking grid must remain
	// unavailable even with a matching original hash; no preview or render.
	mismatch := cloneClockSource(declared)
	mismatch.Video.TimeBase = tm(1, 60)
	wrong, _ := pack("different-clock", mismatch)
	s = decodeState(t, r.packageUpload(t, s, wrong, 200))
	if s.Sources[0].Available || s.Capabilities["render"] {
		t.Fatal("non-canonical mismatched timescale qualified")
	}
	r.call(t, "GET", "/media/"+s.Sources[0].AssetID, nil, "", nil, 404)
	r.post(t, "/api/export", s, map[string]any{}, 400)
	mismatch = cloneClockSource(declared)
	mismatch.Audio.StartOffset = tm(1, 48000)
	wrong, _ = pack("different-audio", mismatch)
	s = decodeState(t, r.packageUpload(t, s, wrong, 200))
	if s.Sources[0].Available || s.Capabilities["render"] {
		t.Fatal("audio mismatch qualified")
	}
	r.post(t, "/api/export", s, map[string]any{}, 400)
	s = decodeState(t, r.post(t, "/api/open", s, map[string]any{"projectId": slot}, 200))
	if !s.Sources[0].Available || !s.Capabilities["render"] || s.Document.Sources[0].Video.TimeBase != tm(1, 30) {
		t.Fatal("verified canonical source did not reopen")
	}
	t.Logf("ordinary regression: actual 57-frame output %s; canonical declaration/revision retained; alternative grid and shifted audio refused", rendered.SHA256)
}
