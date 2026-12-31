//go:build windows && (amd64 || arm64) && go1.25

package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/geminert6-art/cut/timeline2"
)

func windowsHighFixture(t *testing.T, tools mediaTools) (*running, string) {
	t.Helper()
	r := launch(t, tools)
	// A native Windows test runner may assign Administrators as the owner
	// of an ordinary Go TempDir. Never reinterpret that harness directory
	// as private application state or try to rewrite its ACL.
	private, e := timeline2.MakeWindowsHighQualificationParent(t.TempDir())
	if e != nil {
		t.Fatalf("native qualification fixture private-root bootstrap: %v", e)
	}
	path := filepath.Join(private, "high-profile")
	h, e := newWindowsHighWorkspaceForTests(path, tools)
	if e != nil {
		t.Fatalf("native qualification protected collection initialize: %v", e)
	}
	r.h.High = h
	return r, path
}
func nativeHighPost(t *testing.T, r *running, path string, v map[string]any, code int) []byte {
	t.Helper()
	b, e := json.Marshal(v)
	must(t, e)
	_, out := r.call(t, "POST", path, b, r.s.URL, nil, code)
	return out
}
func nativeHighState(t *testing.T, r *running) highState {
	t.Helper()
	_, b := r.call(t, "GET", "/api/high/state", nil, "", nil, 200)
	var s highState
	must(t, json.Unmarshal(b, &s))
	return s
}
func nativeHighNew(t *testing.T, r *running) highState {
	t.Helper()
	output := timeline2.Output{Width: 1280, Height: 720, FrameRate: timeline2.Time{Numerator: 240, Denominator: 1}, SampleRate: 48000, Color: "bt709", BitDepth: 8}
	b := nativeHighPost(t, r, "/api/high/new", map[string]any{"workspaceId": "", "revisionId": "", "title": "Native storage qualification", "output": output, "duration": timeline2.Time{Numerator: 1, Denominator: 20}}, 200)
	var s highState
	must(t, json.Unmarshal(b, &s))
	if s.WorkspaceID == "" || s.RevisionID == "" || !s.Capabilities["edit"] || s.Capabilities["render"] {
		t.Fatal(s)
	}
	return s
}
func TestWindowsHighStorageAuthenticatedCollection(t *testing.T) {
	r, path := windowsHighFixture(t, mediaTools{})
	r.call(t, "GET", "/api/high/state", nil, "", nil, 401)
	r.login(t)
	r0 := r.state(t)
	initial := nativeHighNew(t, r)
	// A malicious/accidental request cannot enable unqualified media routes.
	for _, route := range []string{"/api/high/render/start", "/api/high/render/cancel", "/api/high/lut/import", "/api/high/beat-markers", "/api/high/program-frame"} {
		nativeHighPost(t, r, route, map[string]any{}, 409)
	}
	nativeHighPost(t, r, "/api/high/reopen", map[string]any{"workspaceId": initial.WorkspaceID}, 200)
	s := nativeHighState(t, r)
	if s.WorkspaceID != initial.WorkspaceID || s.RevisionID != initial.RevisionID || !reflect.DeepEqual(s.Document, initial.Document) {
		t.Fatal("native reopen changed project")
	}
	if !reflect.DeepEqual(r0.Snapshot, r.state(t).Snapshot) {
		t.Fatal("V2 changed ordinary project")
	}
	r.h.High.close()
	h, e := newWindowsHighWorkspaceForTests(path, mediaTools{})
	must(t, e)
	r.h.High = h
	nativeHighPost(t, r, "/api/high/open", map[string]any{"workspaceId": "", "revisionId": "", "targetWorkspaceId": initial.WorkspaceID}, 200)
	s = nativeHighState(t, r)
	if s.RevisionID != initial.RevisionID {
		t.Fatal("fresh collection reopen changed project")
	}
}
func TestWindowsHighAssetAuthenticatedOriginalImport(t *testing.T) {
	if testing.Short() {
		t.Skip("actual media fixtures")
	}
	ff, fp := os.Getenv("CUT_TEST_FFMPEG"), os.Getenv("CUT_TEST_FFPROBE")
	if ff == "" || fp == "" {
		t.Skip("explicit native media tools required")
	}
	r, path := windowsHighFixture(t, mediaTools{FFmpeg: ff, FFprobe: fp})
	r.login(t)
	s := nativeHighNew(t, r)
	fixtureDir := t.TempDir()
	for i, kind := range []string{"video", "audio"} {
		fixture := filepath.Join(fixtureDir, kind+".mov")
		var cmd *exec.Cmd
		if kind == "video" {
			cmd = exec.Command(ff, "-v", "error", "-f", "lavfi", "-i", "testsrc2=size=1280x720:rate=240", "-frames:v", "12", "-vf", "setsar=1", "-c:v", "libx264", "-preset", "ultrafast", "-threads", "2", "-bf", "0", "-pix_fmt", "yuv420p", "-x264-params", "colorprim=bt709:transfer=bt709:colormatrix=bt709:range=tv", "-color_range", "tv", "-color_primaries", "bt709", "-color_trc", "bt709", "-colorspace", "bt709", "-video_track_timescale", "240000", fixture)
		} else {
			cmd = exec.Command(ff, "-v", "error", "-f", "lavfi", "-i", "sine=frequency=997:sample_rate=48000:duration=0.05", "-ac", "2", "-c:a", "pcm_s16le", "-f", "mov", fixture)
		}
		if b, e := cmd.CombinedOutput(); e != nil {
			t.Fatal(e, string(b))
		}
		original, e := os.ReadFile(fixture)
		must(t, e)
		req := fmt.Sprintf("44112233-4455-4677-8899-0011223344%02d", i)
		scope := map[string]any{"workspaceId": s.WorkspaceID, "revisionId": s.RevisionID, "requestId": req}
		start := map[string]any{"workspaceId": s.WorkspaceID, "revisionId": s.RevisionID, "requestId": req, "kind": "audio-normalized", "label": "Synthetic source", "bytes": len(original)}
		nativeHighPost(t, r, "/api/high/import/start", start, 409)
		start["kind"] = kind
		var j highImportView
		must(t, json.Unmarshal(nativeHighPost(t, r, "/api/high/import/start", start, 200), &j))
		chunk := func(off int, b []byte, code int) {
			r.call(t, "POST", "/api/high/import/chunk/"+j.ID, b, r.s.URL, map[string]string{"Content-Type": "application/octet-stream", "X-CUT-Offset": fmt.Sprint(off)}, code)
		}
		mid := len(original) / 2
		chunk(1, original[:mid], 409)
		chunk(0, original[:mid], 200)
		nativeHighPost(t, r, "/api/high/import/finish", scope, 409)
		chunk(mid, original[mid:], 200)
		nativeHighPost(t, r, "/api/high/import/finish", scope, 200)
		deadline := time.Now().Add(90 * time.Second)
		for {
			_, b := r.call(t, "GET", "/api/high/jobs/current", nil, "", nil, 200)
			v := struct {
				Import *highImportView `json:"import"`
			}{}
			must(t, json.Unmarshal(b, &v))
			if v.Import == nil {
				t.Fatal("missing native job")
			}
			j = *v.Import
			if j.State != "verifying" {
				break
			}
			if time.Now().After(deadline) {
				t.Fatal("native job timeout", j)
			}
			time.Sleep(50 * time.Millisecond)
		}
		if j.State != "done" || !assetID.MatchString(j.AssetID) {
			t.Fatal("native original import did not complete", j)
		}
		s = nativeHighState(t, r)
		h := sha256.Sum256(original)
		v := s.SourceViews[i]
		if len(s.SourceViews) != i+1 || !v.Available || v.SHA256 != hex.EncodeToString(h[:]) || v.Bytes != int64(len(original)) || v.Proxy != nil || v.Normalized || s.Capabilities["render"] {
			t.Fatal("native receipt/capability mismatch", v)
		}
		after, e := os.ReadFile(fixture)
		must(t, e)
		if !bytes.Equal(after, original) {
			t.Fatal("selected original fixture changed")
		}
	}
	saved := s
	r.h.High.close()
	h, e := newWindowsHighWorkspaceForTests(path, mediaTools{FFmpeg: ff, FFprobe: fp})
	must(t, e)
	r.h.High = h
	nativeHighPost(t, r, "/api/high/open", map[string]any{"workspaceId": "", "revisionId": "", "targetWorkspaceId": saved.WorkspaceID}, 200)
	s = nativeHighState(t, r)
	if s.RevisionID != saved.RevisionID || !reflect.DeepEqual(s.SourceViews, saved.SourceViews) {
		t.Fatal("native reopened sources differ", s.SourceViews)
	}
	if s.Capabilities["preview"] || s.Capabilities["render"] || s.Capabilities["programPreview"] || s.Capabilities["beatMarkers"] {
		t.Fatal("unqualified native capabilities advertised")
	}
}
