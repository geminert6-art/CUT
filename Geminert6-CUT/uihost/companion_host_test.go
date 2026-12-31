package main

import (
	"bytes"
	"context"
	"encoding/json"
	"mime/multipart"
	"os"
	"path/filepath"
	"testing"
	"time"

	companion "github.com/geminert6-art/cut/caption-bundle"
	"github.com/geminert6-art/cut/captions"
)

func (r *running) companionUpload(t *testing.T, s state, c captionState, b []byte, code int) captionState {
	t.Helper()
	var raw bytes.Buffer
	w := multipart.NewWriter(&raw)
	must(t, w.WriteField("revisionId", s.Snapshot.RevisionID))
	must(t, w.WriteField("captionRevision", c.Revision))
	p, e := w.CreateFormFile("file", "selected.g6caption.json")
	must(t, e)
	_, e = p.Write(b)
	must(t, e)
	must(t, w.Close())
	_, out := r.call(t, "POST", "/api/captions/companion/import", raw.Bytes(), r.s.URL, map[string]string{"Content-Type": w.FormDataContentType()}, code)
	var result captionState
	if code == 200 {
		must(t, json.Unmarshal(out, &result))
	}
	return result
}
func TestActualBoundCaptionCompanion(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	tools, e := newMediaTools(ctx, "", "")
	if e != nil {
		t.Skipf("local media tools unavailable: %v", e)
	}
	dir := t.TempDir()
	source := synthetic(t, tools, dir, "bound.mov", 30, 2, true, true)
	r := launch(t, tools)
	r.login(t)
	s := r.state(t)
	s = decodeState(t, r.upload(t, s, source, "bound.mov", false, false, 200))
	if !s.Capabilities["captionCompanion"] {
		t.Fatal("actual companion capability unavailable")
	}
	c := r.captions(t, s)
	c = r.capEdit(t, s, c, map[string]any{"action": "insert", "cue": captions.Cue{StartMS: 200, EndMS: 900, Text: "Separate companion"}}, 200)
	r.post(t, "/api/captions/companion/export", s, map[string]any{"captionRevision": c.Revision, "packageSha256": digestBytes([]byte("none")), "confirmed": true}, 409)
	raw := r.post(t, "/api/package/export", s, map[string]any{"includeUnused": false, "confirmed": true}, 200)
	var pkg packageReceipt
	must(t, json.Unmarshal(raw, &pkg))
	_, media := r.call(t, "GET", pkg.DownloadURL, nil, "", nil, 200)
	projectPath := filepath.Join(dir, "selected.g6project")
	must(t, os.WriteFile(projectPath, media, 0600))
	r.post(t, "/api/captions/companion/export", s, map[string]any{"captionRevision": c.Revision, "packageSha256": pkg.SHA256, "confirmed": false}, 400)
	raw = r.post(t, "/api/captions/companion/export", s, map[string]any{"captionRevision": c.Revision, "packageSha256": pkg.SHA256, "confirmed": true}, 200)
	var receipt companionReceipt
	must(t, json.Unmarshal(raw, &receipt))
	_, capBytes := r.call(t, "GET", receipt.DownloadURL, nil, "", nil, 200)
	if int64(len(capBytes)) != receipt.Bytes || digestBytes(capBytes) != receipt.SHA256 || receipt.PortableRevisionID != pkg.PortableRevisionID || receipt.LogicalSHA256 != pkg.LogicalSHA256 || receipt.CueCount != 1 {
		t.Fatal("bound companion receipt mismatch")
	}
	cc := filepath.Join(dir, "selected.g6caption.json")
	must(t, os.WriteFile(cc, capBytes, 0600))
	status, matched, e := companion.Inspect(ctx, projectPath, cc)
	must(t, e)
	if matched == nil || status.State != companion.StateAvailable || status.PackageContainsCaptionLane || len(matched.Track.Cues) != 1 {
		t.Fatal("independent binding or separate-v1 invariant failed")
	}
	original := s
	s = decodeState(t, r.packageUpload(t, s, media, 200))
	if !s.Imported || s.CaptionCount != 0 {
		t.Fatal("base v1 package silently embedded caption track")
	}
	blank := r.captions(t, s)
	imported := r.companionUpload(t, s, blank, capBytes, 200)
	if len(imported.Track.Cues) != 1 || imported.Track.Cues[0].Text != "Separate companion" {
		t.Fatal("explicit imported companion missing")
	}
	s = r.edit(t, s, map[string]any{"action": "trim", "clipId": s.Document.Clips[0].ID, "start": tm(0, 1), "end": tm(3, 2)})
	current := r.captions(t, s)
	r.companionUpload(t, s, current, capBytes, 409)
	after := r.captions(t, s)
	if after.Revision != current.Revision || len(after.Track.Cues) != 1 {
		t.Fatal("different portable revision changed captions")
	}
	s = decodeState(t, r.post(t, "/api/open", s, map[string]any{"projectId": original.WorkspaceID}, 200))
	again := r.captions(t, s)
	if again.Revision != c.Revision || len(again.Track.Cues) != 1 {
		t.Fatal("source workspace captions changed")
	}
	t.Logf("actual separate companion bound SHA %s to portable logical %s and refused different revision", receipt.SHA256, receipt.LogicalSHA256)
}
