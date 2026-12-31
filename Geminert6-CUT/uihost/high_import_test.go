//go:build linux && !android && go1.25

package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"github.com/geminert6-art/cut/timeline2"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

func TestRecoveredHighImportActualChunks(t *testing.T) {
	if testing.Short() {
		t.Skip("actual tools")
	}
	ff, fp := os.Getenv("CUT_TEST_FFMPEG"), os.Getenv("CUT_TEST_FFPROBE")
	if ff == "" || fp == "" {
		t.Skip("explicit tools required")
	}
	ttools := mediaTools{FFmpeg: ff, FFprobe: fp}
	r := launch(t, ttools)
	h, e := newHighWorkspace(filepath.Join(r.root, "high-profile"), ttools)
	must(t, e)
	r.h.High = h
	r.login(t)
	post := func(path string, v map[string]any, status int) []byte {
		b, e := json.Marshal(v)
		must(t, e)
		_, res := r.call(t, "POST", path, b, r.s.URL, nil, status)
		return res
	}
	f := timeline2.Output{Width: 1280, Height: 720, FrameRate: timeline2.Time{Numerator: 240, Denominator: 1}, SampleRate: 48000, Color: "bt709", BitDepth: 8}
	var s highState
	must(t, json.Unmarshal(post("/api/high/new", map[string]any{"workspaceId": "", "revisionId": "", "title": "240 actual", "output": f, "duration": timeline2.Time{Numerator: 1, Denominator: 20}}, 200), &s))
	d := t.TempDir()
	for i, kind := range []string{"video", "audio", "audio-normalized"} {
		path := filepath.Join(d, kind+".mov")
		var c *exec.Cmd
		if kind == "video" {
			c = exec.Command(ff, "-v", "error", "-f", "lavfi", "-i", "testsrc2=size=1280x720:rate=240", "-frames:v", "12", "-vf", "setsar=1", "-c:v", "libx264", "-preset", "ultrafast", "-threads", "2", "-bf", "0", "-pix_fmt", "yuv420p", "-x264-params", "colorprim=bt709:transfer=bt709:colormatrix=bt709:range=tv", "-color_range", "tv", "-color_primaries", "bt709", "-color_trc", "bt709", "-colorspace", "bt709", "-video_track_timescale", "240000", path)
		} else if kind == "audio-normalized" {
			c = exec.Command(ff, "-v", "error", "-f", "lavfi", "-i", "sine=frequency=997:sample_rate=44100:duration=0.05", "-ac", "1", "-c:a", "libmp3lame", "-f", "mp3", path)
		} else {
			c = exec.Command(ff, "-v", "error", "-f", "lavfi", "-i", "sine=frequency=997:sample_rate=48000:duration=0.05", "-ac", "2", "-c:a", "pcm_s16le", "-f", "mov", path)
		}
		if b, e := c.CombinedOutput(); e != nil {
			t.Fatal(e, string(b))
		}
		original, e := os.ReadFile(path)
		must(t, e)
		req := fmt.Sprintf("10000000-0000-4000-8000-%012d", i+1)
		scope := map[string]any{"workspaceId": s.WorkspaceID, "revisionId": s.RevisionID, "requestId": req}
		start := map[string]any{"workspaceId": s.WorkspaceID, "revisionId": s.RevisionID, "requestId": req, "kind": kind, "label": kind + ".mov", "bytes": len(original)}
		var j, j2 highImportView
		must(t, json.Unmarshal(post("/api/high/import/start", start, 200), &j))
		must(t, json.Unmarshal(post("/api/high/import/start", start, 200), &j2))
		if j.ID != j2.ID || j.State != "uploading" {
			t.Fatal(j, j2)
		}
		chunk := func(off int, b []byte, code int) {
			r.call(t, "POST", "/api/high/import/chunk/"+j.ID, b, r.s.URL, map[string]string{"Content-Type": "application/octet-stream", "X-CUT-Offset": fmt.Sprint(off)}, code)
		}
		mid := len(original) / 2
		chunk(1, original[:mid], 409)
		chunk(0, original[:mid], 200)
		post("/api/high/import/finish", scope, 409)
		chunk(0, original[:mid], 409)
		chunk(mid, original[mid:], 200)
		post("/api/high/import/finish", scope, 200)
		end := time.Now().Add(25 * time.Second)
		for {
			_, raw := r.call(t, "GET", "/api/high/jobs/current", nil, "", nil, 200)
			var v struct {
				Import *highImportView `json:"import"`
			}
			must(t, json.Unmarshal(raw, &v))
			if v.Import == nil {
				t.Fatal("missing job")
			}
			j = *v.Import
			if j.State != "verifying" {
				break
			}
			if time.Now().After(end) {
				t.Fatal("timeout")
			}
			time.Sleep(50 * time.Millisecond)
		}
		if j.State != "done" || !assetID.MatchString(j.AssetID) || !assetID.MatchString(j.AcceptedRevision) {
			t.Fatal(j)
		}
		_, raw := r.call(t, "GET", "/api/high/state", nil, "", nil, 200)
		must(t, json.Unmarshal(raw, &s))
		if len(s.SourceViews) != i+1 || !s.SourceViews[i].Available || s.SourceViews[i].Kind != map[string]string{"video": "video", "audio": "audio", "audio-normalized": "audio"}[kind] || s.RevisionID != j.AcceptedRevision {
			t.Fatal(s.SourceViews, s.RevisionID, j)
		}
		proxy := s.SourceViews[i].Proxy
		expectedSHA := s.SourceViews[i].SHA256
		if s.SourceViews[i].Normalized {
			expectedSHA = s.SourceViews[i].RenderSHA256
		}
		if proxy == nil || proxy.SourceSHA256 != expectedSHA || proxy.URL != "/high/media/"+s.SourceViews[i].AssetID {
			t.Fatal("missing verified proxy", proxy)
		}
		if kind == "video" && (proxy.Frames != 2 || proxy.OrdinalStep != 8 || proxy.Width != 960 || proxy.Height != 540) {
			t.Fatal(proxy)
		}
		if kind != "video" && (proxy.SourceSamples != 2400 || proxy.Bytes != 9644) {
			t.Fatal(proxy)
		}
		headers, payload := r.call(t, "GET", proxy.URL, nil, "", nil, 200)
		pSum := sha256.Sum256(payload)
		if hex.EncodeToString(pSum[:]) != proxy.SHA256 || int64(len(payload)) != proxy.Bytes || headers.Get("Content-Type") != proxy.MIME {
			t.Fatal("actual proxy bytes differ")
		}
		_, part := r.call(t, "GET", proxy.URL, nil, "", map[string]string{"Range": "bytes=0-31"}, 206)
		if len(part) != 32 {
			t.Fatal("proxy Range")
		}
		r.call(t, "GET", proxy.URL, nil, "https://example.invalid", nil, 403)
		must(t, json.Unmarshal(post("/api/high/import/start", start, 200), &j2))
		if j2.ID != j.ID || j2.AcceptedRevision != j.AcceptedRevision {
			t.Fatal("idempotent terminal replay failed")
		}
	}
	open := map[string]any{"workspaceId": s.WorkspaceID, "revisionId": s.RevisionID, "targetWorkspaceId": s.WorkspaceID}
	must(t, json.Unmarshal(post("/api/high/open", open, 200), &s))
	if len(s.SourceViews) != 3 || !s.SourceViews[0].Available || !s.SourceViews[1].Available {
		t.Fatal(s.SourceViews)
	}
	req := "10000000-0000-4000-8000-000000000099"
	scope := map[string]any{"workspaceId": s.WorkspaceID, "revisionId": s.RevisionID, "requestId": req}
	post("/api/high/jobs/cancel-request", scope, 200)
	scope["kind"] = "video"
	scope["label"] = "cancelled.mov"
	scope["bytes"] = 50
	var j highImportView
	must(t, json.Unmarshal(post("/api/high/import/start", scope, 200), &j))
	if j.State != "cancelled" {
		t.Fatal(j)
	}
	// Actual source receipts -> typed clips -> A/V render -> authenticated bytes.
	zero := timeline2.Time{Numerator: 0, Denominator: 1}
	one := timeline2.Time{Numerator: 1, Denominator: 1}
	end := timeline2.Time{Numerator: 1, Denominator: 20}
	apply := func(command any) {
		var next highState
		must(t, json.Unmarshal(post("/api/high/edit", map[string]any{"workspaceId": s.WorkspaceID, "revisionId": s.RevisionID, "command": command}, 200), &next))
		s = next
	}
	vt := "10000000-0000-4000-8000-000000000210"
	at := "10000000-0000-4000-8000-000000000211"
	apply(timeline2.Command{Op: "add-track", TrackID: vt, Kind: "video", Name: "Video"})
	vc := timeline2.Clip{ID: "10000000-0000-4000-8000-000000000310", AssetID: s.SourceViews[0].AssetID, At: zero, Start: zero, End: end, Speed: one, Enabled: true, Video: &timeline2.VideoEdit{Fit: "contain", OpacityPermille: 1000}}
	apply(timeline2.Command{Op: "insert-clip", TrackID: vt, Clip: &vc})
	apply(timeline2.Command{Op: "add-track", TrackID: at, Kind: "audio", Name: "Audio"})
	ac := timeline2.Clip{ID: "10000000-0000-4000-8000-000000000311", AssetID: s.SourceViews[2].AssetID, At: zero, Start: zero, End: end, Speed: one, Enabled: true, Audio: &timeline2.AudioEdit{FadeIn: zero, FadeOut: zero, RateMode: "none"}}
	apply(timeline2.Command{Op: "insert-clip", TrackID: at, Clip: &ac})
	scope = map[string]any{"workspaceId": s.WorkspaceID, "revisionId": s.RevisionID, "requestId": "10000000-0000-4000-8000-000000000551"}
	var rv highRenderView
	must(t, json.Unmarshal(post("/api/high/render/start", scope, 200), &rv))
	if rv.State != "rendering" {
		t.Fatal(rv)
	}
	deadline := time.Now().Add(30 * time.Second)
	for {
		_, b := r.call(t, "GET", "/api/high/jobs/current", nil, "", nil, 200)
		var jobs struct {
			Render *highRenderView `json:"render"`
			Export *highExportView `json:"export"`
		}
		must(t, json.Unmarshal(b, &jobs))
		if jobs.Render == nil {
			t.Fatal("missing render")
		}
		rv = *jobs.Render
		if rv.State != "rendering" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("render timeout")
		}
		time.Sleep(100 * time.Millisecond)
	}
	if rv.State != "done" || rv.Receipt == nil || !rv.Receipt.Audio || rv.Receipt.Frames != 12 || rv.Receipt.PresentedSamples != 2400 {
		t.Fatal(rv)
	}
	_, out := r.call(t, "GET", rv.Receipt.DownloadURL, nil, "", nil, 200)
	sum := sha256.Sum256(out)
	if hex.EncodeToString(sum[:]) != rv.Receipt.SHA256 || int64(len(out)) != rv.Receipt.Bytes {
		t.Fatal("download receipt differs")
	}
	_, part := r.call(t, "GET", rv.Receipt.DownloadURL, nil, "", map[string]string{"Range": "bytes=0-31"}, 206)
	if len(part) != 32 {
		t.Fatal("range")
	}
	t.Logf("verified actual authenticated A/V download: %d frames, %d stereo sample pairs, %d bytes", rv.Receipt.Frames, rv.Receipt.PresentedSamples, rv.Receipt.Bytes)

	testPinnedStyledAVDownload(t, r, post)

	// Corrupt only an owned synthetic derivative; the selected source must
	// remain available and no stale proxy may be served or silently reused.
	previous := s.SourceViews[0].Proxy
	if previous == nil {
		t.Fatal("proxy missing before cache invalidation")
	}
	r.h.High.mu.Lock()
	path := filepath.Join(r.h.High.active.Records[s.SourceViews[0].AssetID].Dir, "proxy.mp4")
	r.h.High.mu.Unlock()
	must(t, os.WriteFile(path, []byte("synthetic invalid derivative"), 0600))
	_, raw := r.call(t, "GET", "/api/high/state", nil, "", nil, 200)
	s = highState{}
	must(t, json.Unmarshal(raw, &s))
	if !s.SourceViews[0].Available || s.SourceViews[0].Proxy != nil {
		t.Fatal("invalid proxy exposed or original lost")
	}
	r.call(t, "GET", previous.URL, nil, "", nil, 404)
	open = map[string]any{"workspaceId": s.WorkspaceID, "revisionId": s.RevisionID, "targetWorkspaceId": s.WorkspaceID}
	must(t, json.Unmarshal(post("/api/high/open", open, 200), &s))
	if !s.SourceViews[0].Available || s.SourceViews[0].Proxy != nil {
		t.Fatal("invalid cache reloaded")
	}

}
