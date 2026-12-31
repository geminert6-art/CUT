//go:build linux && !android && go1.25

package main

import (
	"encoding/json"
	"github.com/geminert6-art/cut/timeline2"
	"net/http"
	"path/filepath"
	"testing"
)

func TestRecoveredHighWorkspaceSeparateAuthenticated(t *testing.T) {
	r := launch(t, mediaTools{})
	h, e := newHighWorkspace(filepath.Join(r.root, "high-profile"), mediaTools{})
	must(t, e)
	r.h.High = h
	r.call(t, "GET", "/api/high/state", nil, "", nil, 401)
	r.login(t)
	base := r.state(t)
	_, b := r.call(t, "GET", "/api/high/state", nil, "", nil, 200)
	var initial highState
	must(t, json.Unmarshal(b, &initial))
	if initial.WorkspaceID != "" || initial.Capabilities["render"] {
		t.Fatal(initial)
	}
	post := func(path string, v map[string]any, status int) highState {
		b, e := json.Marshal(v)
		must(t, e)
		_, res := r.call(t, http.MethodPost, path, b, r.s.URL, nil, status)
		var h highState
		if status == 200 {
			must(t, json.Unmarshal(res, &h))
		}
		return h
	}
	f := timeline2.Output{Width: 3840, Height: 2160, FrameRate: timeline2.Time{Numerator: 240, Denominator: 1}, SampleRate: 48000, Color: "bt709", BitDepth: 8}
	s := post("/api/high/new", map[string]any{"workspaceId": "", "revisionId": "", "title": "UHD240 project", "output": f, "duration": timeline2.Time{Numerator: 14400, Denominator: 1}}, 200)
	if s.Plan == nil || s.Plan.Frames != 3456000 || s.Plan.Samples != 691200000 || !s.Capabilities["edit"] || s.Capabilities["render"] {
		t.Fatal(s)
	}
	pin := func(s highState) map[string]any {
		return map[string]any{"workspaceId": s.WorkspaceID, "revisionId": s.RevisionID}
	}
	q := pin(s)
	q["command"] = map[string]any{"op": "add-track", "trackId": "10000000-0000-4000-8000-000000000222", "kind": "video", "name": "Video"}
	updated := post("/api/high/edit", q, 200)
	if len(updated.Document.Tracks) != 1 || updated.RevisionID == s.RevisionID {
		t.Fatal(updated)
	}
	post("/api/high/edit", q, 409)
	undo := post("/api/high/undo", pin(updated), 200)
	if len(undo.Document.Tracks) != 0 || undo.RevisionID == s.RevisionID {
		t.Fatal(undo)
	}
	redo := post("/api/high/redo", pin(undo), 200)
	if len(redo.Document.Tracks) != 1 {
		t.Fatal(redo)
	}
	open := pin(redo)
	open["targetWorkspaceId"] = redo.WorkspaceID
	reopened := post("/api/high/open", open, 200)
	if reopened.RevisionID != redo.RevisionID {
		t.Fatal(reopened)
	}
	bad := pin(reopened)
	bad["command"] = map[string]any{"op": "add-source", "source": map[string]any{"assetId": "10000000-0000-4000-8000-000000000111"}}
	post("/api/high/edit", bad, 400)
	if got := r.state(t); got.Snapshot.RevisionID != base.Snapshot.RevisionID || got.WorkspaceID != base.WorkspaceID {
		t.Fatal("R0 changed")
	}
	r.call(t, "GET", "/api/high/state", nil, "https://example.invalid", nil, 403)
}
