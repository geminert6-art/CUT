//go:build linux && !android && go1.25

package main

import (
	"encoding/json"
	"github.com/geminert6-art/cut/timeline2"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

func TestActualHighCompositeDelivery(t *testing.T) {
	if testing.Short() {
		t.Skip("actual local composition")
	}
	ff, fp := os.Getenv("CUT_TEST_FFMPEG"), os.Getenv("CUT_TEST_FFPROBE")
	if ff == "" || fp == "" {
		t.Skip("explicit media tools")
	}
	tools := mediaTools{FFmpeg: ff, FFprobe: fp}
	r := launch(t, tools)
	h, e := newHighWorkspace(filepath.Join(r.root, "high-profile"), tools)
	must(t, e)
	r.h.High = h
	r.login(t)
	post := func(path string, v map[string]any, status int) []byte {
		b, e := json.Marshal(v)
		must(t, e)
		_, q := r.call(t, "POST", path, b, r.s.URL, nil, status)
		return q
	}
	rate := timeline2.Time{Numerator: 30, Denominator: 1}
	one := timeline2.Time{Numerator: 1, Denominator: 1}
	zero := timeline2.Time{Numerator: 0, Denominator: 1}
	end := timeline2.Time{Numerator: 1, Denominator: 5}
	var s highState
	must(t, json.Unmarshal(post("/api/high/new", map[string]any{"workspaceId": "", "revisionId": "", "title": "Static composite", "output": timeline2.Output{Width: 1280, Height: 720, FrameRate: rate, SampleRate: 48000, Color: "bt709", BitDepth: 8}, "duration": end}, 200), &s))
	path := filepath.Join(t.TempDir(), "source.mp4")
	c := exec.Command(ff, "-v", "error", "-f", "lavfi", "-i", "testsrc2=size=1280x720:rate=240", "-frames:v", "12", "-vf", "setsar=1", "-c:v", "libx264", "-preset", "ultrafast", "-threads", "2", "-bf", "0", "-pix_fmt", "yuv420p", "-x264-params", "colorprim=bt709:transfer=bt709:colormatrix=bt709:range=tv", "-color_range", "tv", "-color_primaries", "bt709", "-color_trc", "bt709", "-colorspace", "bt709", "-video_track_timescale", "240000", path)
	if b, e := c.CombinedOutput(); e != nil {
		t.Fatal(e, string(b))
	}
	b, e := os.ReadFile(path)
	must(t, e)
	req := "10000000-0000-4000-8000-000000008001"
	var j highImportView
	scope := map[string]any{"workspaceId": s.WorkspaceID, "revisionId": s.RevisionID, "requestId": req}
	must(t, json.Unmarshal(post("/api/high/import/start", map[string]any{"workspaceId": s.WorkspaceID, "revisionId": s.RevisionID, "requestId": req, "kind": "video", "label": "source.mp4", "bytes": len(b)}, 200), &j))
	r.call(t, "POST", "/api/high/import/chunk/"+j.ID, b, r.s.URL, map[string]string{"Content-Type": "application/octet-stream", "X-CUT-Offset": "0"}, 200)
	post("/api/high/import/finish", scope, 200)
	deadline := time.Now().Add(30 * time.Second)
	for {
		_, raw := r.call(t, "GET", "/api/high/jobs/current", nil, "", nil, 200)
		var jobs struct {
			Import *highImportView `json:"import"`
		}
		must(t, json.Unmarshal(raw, &jobs))
		if jobs.Import != nil && jobs.Import.State != "verifying" {
			if jobs.Import.State != "done" {
				t.Fatal(jobs.Import)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("import timeout")
		}
		time.Sleep(50 * time.Millisecond)
	}
	_, raw := r.call(t, "GET", "/api/high/state", nil, "", nil, 200)
	must(t, json.Unmarshal(raw, &s))
	apply := func(c timeline2.Command) {
		var next highState
		must(t, json.Unmarshal(post("/api/high/edit", map[string]any{"workspaceId": s.WorkspaceID, "revisionId": s.RevisionID, "command": c}, 200), &next))
		s = next
	}
	tid := "10000000-0000-4000-8000-000000008101"
	cid := "10000000-0000-4000-8000-000000008111"
	apply(timeline2.Command{Op: "add-track", TrackID: tid, Kind: "video", Name: "Layer"})
	clip := timeline2.Clip{ID: cid, AssetID: s.SourceViews[0].AssetID, At: zero, Start: zero, End: timeline2.Time{Numerator: 1, Denominator: 20}, Speed: timeline2.Time{Numerator: 1, Denominator: 4}, Enabled: true, Video: &timeline2.VideoEdit{Fit: "contain", OpacityPermille: 1000}}
	apply(timeline2.Command{Op: "insert-clip", TrackID: tid, Clip: &clip})
	fx := timeline2.VideoEdit{Fit: "cover", OpacityPermille: 650, Crop: &timeline2.CropEdit{LeftPPM: 150000, TopPPM: 100000}, Transform: &timeline2.TransformEdit{ScalePermille: 800, TranslateXPPM: 100000, QuarterTurns: 1}, Color: &timeline2.ColorEdit{BrightnessPermille: 100, ContrastPermille: 1100, SaturationPermille: 900}}
	apply(timeline2.Command{Op: "set-video", ClipID: cid, Video: &fx})
	if !s.Capabilities["render"] || s.RenderProfile != "static-composite" {
		t.Fatal(s.RenderProfile, s.Capabilities)
	}
	var rv highRenderView
	must(t, json.Unmarshal(post("/api/high/render/start", map[string]any{"workspaceId": s.WorkspaceID, "revisionId": s.RevisionID, "captionRevisionId": s.Caption.CaptionRevisionID, "requestId": "10000000-0000-4000-8000-000000008201"}, 200), &rv))
	deadline = time.Now().Add(40 * time.Second)
	for {
		_, raw := r.call(t, "GET", "/api/high/jobs/current", nil, "", nil, 200)
		var jobs struct {
			Render *highRenderView `json:"render"`
		}
		must(t, json.Unmarshal(raw, &jobs))
		if jobs.Render != nil && jobs.Render.State != "rendering" {
			rv = *jobs.Render
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("render timeout")
		}
		time.Sleep(100 * time.Millisecond)
	}
	if rv.State != "done" || rv.Receipt == nil || rv.Receipt.RenderProfile != "static-composite" || rv.Receipt.Audio || rv.Receipt.Frames != 6 {
		t.Fatal(rv)
	}
	_, out := r.call(t, "GET", rv.Receipt.DownloadURL, nil, "", nil, 200)
	if digestBytes(out) != rv.Receipt.SHA256 {
		t.Fatal("download hash differs")
	}
	_ = one
	t.Logf("actual authenticated static 240→30 composite delivery: %d frames %d bytes", rv.Receipt.Frames, rv.Receipt.Bytes)
}
