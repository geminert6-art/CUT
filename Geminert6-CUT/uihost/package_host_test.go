package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"mime/multipart"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/geminert6-art/cut/bundle"
)

func (r *running) packageUpload(t *testing.T, s state, b []byte, code int) []byte {
	t.Helper()
	var body bytes.Buffer
	w := multipart.NewWriter(&body)
	must(t, w.WriteField("revisionId", s.Snapshot.RevisionID))
	p, e := w.CreateFormFile("file", "selected.g6project")
	must(t, e)
	_, e = p.Write(b)
	must(t, e)
	must(t, w.Close())
	_, out := r.call(t, "POST", "/api/package/import", body.Bytes(), r.s.URL, map[string]string{"Content-Type": w.FormDataContentType()}, code)
	return out
}
func TestEditablePackageActualCopiesAndPortableRevision(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()
	tools, e := newMediaTools(ctx, "", "")
	if e != nil {
		t.Skipf("local media tools unavailable: %v", e)
	}
	dir := t.TempDir()
	a := synthetic(t, tools, dir, "source.mov", 30, 2, true, true)
	b := synthetic(t, tools, dir, "unused.mov", 30, 1, false, true)
	r := launch(t, tools)
	r.login(t)
	s := r.state(t)
	s = decodeState(t, r.upload(t, s, a, "source.mov", false, false, 200))
	s = decodeState(t, r.upload(t, s, b, "unused.mov", false, false, 200))
	frames(t, s, 90)
	both := s
	s = r.edit(t, s, map[string]any{"action": "remove", "clipId": s.Document.Clips[1].ID})
	frames(t, s, 60)
	original := s
	raw := r.post(t, "/api/package/preview", s, map[string]any{"includeUnused": false}, 200)
	var preview packagePreview
	must(t, json.Unmarshal(raw, &preview))
	if !preview.CanPack || len(preview.Assets) != 2 || preview.Assets[0].Storage != "embedded" || preview.Assets[1].Storage != "missing" || preview.MissingUsed != 0 || !strings.Contains(preview.Warning, "not encrypted") {
		t.Fatalf("package preview %+v", preview)
	}
	r.post(t, "/api/package/export", s, map[string]any{"includeUnused": false, "confirmed": false}, 400)
	r.post(t, "/api/package/export", both, map[string]any{"includeUnused": false, "confirmed": true}, 409)
	raw = r.post(t, "/api/package/export", s, map[string]any{"includeUnused": false, "confirmed": true}, 200)
	var packed packageReceipt
	must(t, json.Unmarshal(raw, &packed))
	_, pkg := r.call(t, "GET", packed.DownloadURL, nil, "", nil, 200)
	if int64(len(pkg)) != packed.Bytes || digestBytes(pkg) != packed.SHA256 || packed.PortableRevisionID != s.Snapshot.RevisionID {
		t.Fatal("verified local package did not match visible revision")
	}
	selected := filepath.Join(dir, "packed.g6project")
	must(t, os.WriteFile(selected, pkg, 0600))
	cat, e := bundle.Inspect(ctx, selected)
	must(t, e)
	if cat.RevisionID != packed.PortableRevisionID || cat.LogicalSHA256 != packed.LogicalSHA256 || cat.Missing != 1 || cat.EmbeddedMedia != 1 {
		t.Fatalf("independent package catalog %+v", cat)
	}
	// Explicit imported workspace copy retains portable project identity but
	// receives a different local slot and journal seed.
	s = decodeState(t, r.packageUpload(t, s, pkg, 200))
	frames(t, s, 60)
	if !s.Imported || s.WorkspaceID == original.WorkspaceID || s.Snapshot.ProjectID != original.Snapshot.ProjectID || s.Snapshot.RevisionID == original.Snapshot.RevisionID || s.Capabilities["import"] || !s.Sources[0].Available || s.Sources[1].Available {
		t.Fatalf("imported local copy state inconsistent %+v", s)
	}
	imported := s
	r.call(t, "GET", s.Sources[0].URL, nil, "", map[string]string{"Range": "bytes=0-63"}, 206)
	if !s.Capabilities["render"] {
		t.Fatal("supported selected originals should be renderable despite omitted unused original")
	}
	r.post(t, "/api/edit", s, map[string]any{"action": "insert", "assetId": s.Sources[1].AssetID, "index": 1}, 400)
	r.post(t, "/api/package/preview", s, map[string]any{"includeUnused": false}, 400)
	raw = r.post(t, "/api/package/preview", s, map[string]any{"includeUnused": true}, 200)
	must(t, json.Unmarshal(raw, &preview))
	missing := false
	for _, a := range preview.Assets {
		if a.ID == original.Document.Sources[1].AssetID && a.Storage == "missing" {
			missing = true
		}
	}
	if preview.PortableRevisionID != original.Snapshot.RevisionID || !preview.Imported || !missing {
		t.Fatalf("imported package selection changed: %+v", preview)
	}
	raw = r.post(t, "/api/package/export", s, map[string]any{"includeUnused": true, "confirmed": true}, 200)
	var repacked packageReceipt
	must(t, json.Unmarshal(raw, &repacked))
	if repacked.PortableRevisionID != packed.PortableRevisionID || repacked.LogicalSHA256 != packed.LogicalSHA256 {
		t.Fatal("unchanged imported package lost portable revision")
	}
	// Reopen native-origin local slot and repeat the exact selected package.
	s = decodeState(t, r.post(t, "/api/open", s, map[string]any{"projectId": original.WorkspaceID}, 200))
	if s.Snapshot.RevisionID != original.Snapshot.RevisionID || s.Imported {
		t.Fatal("original local project replaced")
	}
	s = decodeState(t, r.packageUpload(t, s, pkg, 200))
	if s.WorkspaceID != imported.WorkspaceID || s.Snapshot.RevisionID != imported.Snapshot.RevisionID {
		t.Fatal("identical unchanged imported package was duplicated")
	}
	_, listed := r.call(t, "GET", "/api/projects", nil, "", nil, 200)
	var list struct {
		Projects          []projectSummary `json:"projects"`
		ActiveWorkspaceID string           `json:"activeWorkspaceId"`
	}
	must(t, json.Unmarshal(listed, &list))
	if len(list.Projects) != 2 || list.ActiveWorkspaceID != imported.WorkspaceID {
		t.Fatalf("retained project slots %+v", list)
	}
	// An edit of the imported revision becomes child of the original portable
	// revision, not the private seed UUID.
	s = r.edit(t, s, map[string]any{"action": "trim", "clipId": s.Document.Clips[0].ID, "start": tm(1, 2), "end": tm(3, 2)})
	frames(t, s, 30)
	raw = r.post(t, "/api/package/export", s, map[string]any{"includeUnused": true, "confirmed": true}, 200)
	var child packageReceipt
	must(t, json.Unmarshal(raw, &child))
	_, cb := r.call(t, "GET", child.DownloadURL, nil, "", nil, 200)
	cp := filepath.Join(dir, "child.g6project")
	must(t, os.WriteFile(cp, cb, 0600))
	cc, e := bundle.Inspect(ctx, cp)
	must(t, e)
	var manifest bundle.Manifest
	must(t, json.Unmarshal(cc.Manifest, &manifest))
	if cc.RevisionID != s.Snapshot.RevisionID || manifest.ProjectID != original.Snapshot.ProjectID || len(manifest.Parents) != 1 || manifest.Parents[0] != original.Snapshot.RevisionID {
		t.Fatalf("portable child ancestry %+v", manifest.Parents)
	}
	// Actual MP4 render from the verified imported receipt, not external source path.
	raw = r.post(t, "/api/export", s, map[string]any{}, 200)
	var mp4 exportResult
	must(t, json.Unmarshal(raw, &mp4))
	if mp4.Frames != 30 {
		t.Fatal("selected imported source did not render exact frames")
	}
	// Same portable project family, different revision: keep a separate slot.
	another := decodeState(t, r.packageUpload(t, s, cb, 200))
	if another.WorkspaceID == s.WorkspaceID || another.WorkspaceID == original.WorkspaceID || another.Snapshot.ProjectID != s.Snapshot.ProjectID {
		t.Fatal("competing revision overwritten")
	}
	reopened, e := r.h.Store.open(another.WorkspaceID)
	must(t, e)
	if reopened.J.Head().ProjectID != original.Snapshot.ProjectID || !reopened.Meta.Imported || len(reopened.ImportedAssets) != 2 {
		t.Fatal("imported private slot cannot reopen")
	}
	t.Logf("actual package import/repack/child render/conflict retention: original logical=%s child=%s", packed.LogicalSHA256, child.LogicalSHA256)
}

func TestIncompleteUsedAndInconsistentSameRevision(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	tools, e := newMediaTools(ctx, "", "")
	if e != nil {
		t.Skipf("local media tools unavailable: %v", e)
	}
	dir := t.TempDir()
	a := synthetic(t, tools, dir, "alpha.mov", 30, 1, true, true)
	b := synthetic(t, tools, dir, "beta.mov", 30, 1, false, true)
	r := launch(t, tools)
	r.login(t)
	s := r.state(t)
	s = decodeState(t, r.upload(t, s, a, "alpha.mov", false, false, 200))
	s = decodeState(t, r.upload(t, s, b, "beta.mov", false, false, 200))
	frames(t, s, 60)
	local := s
	r.h.mu.Lock()
	records := cloneRecords(r.h.Project)
	title := r.h.Project.Meta.Title
	r.h.mu.Unlock()
	assets := []bundle.Asset{}
	for i, src := range s.Document.Sources {
		rec := records[src.AssetID]
		storage := "embedded"
		if i == 1 {
			storage = "missing"
		}
		assets = append(assets, bundle.Asset{ID: src.AssetID, Label: rec.Receipt.Label, MediaType: mediaType(rec, src), Bytes: rec.Receipt.Bytes, SHA256: rec.Receipt.SHA256, Storage: storage})
	}
	makePackage := func(name, label string) []byte {
		t.Helper()
		path := filepath.Join(dir, name)
		_, e := bundle.PackNew(ctx, path, label, documentUUID(s.Snapshot.ProjectID), s.Snapshot, assets, func(c context.Context, a bundle.Asset) (io.ReadCloser, error) {
			f, _, e := records[a.ID].verifiedOpen(false)
			return f, e
		})
		must(t, e)
		v, e := os.ReadFile(path)
		must(t, e)
		return v
	}
	incomplete := makePackage("incomplete.g6project", title)
	inconsistent := makePackage("inconsistent.g6project", "Different same-ID title")
	r.packageUpload(t, s, inconsistent, 400)
	if now := r.state(t); now.Snapshot.RevisionID != s.Snapshot.RevisionID {
		t.Fatal("inconsistent same local revision changed active project")
	}
	imported := decodeState(t, r.packageUpload(t, s, incomplete, 200))
	if !imported.Imported || imported.Capabilities["render"] || !imported.Sources[0].Available || imported.Sources[1].Available {
		t.Fatal("used missing original did not block actual full render")
	}
	r.post(t, "/api/export", imported, map[string]any{}, 400)
	raw := r.post(t, "/api/package/preview", imported, map[string]any{"includeUnused": true}, 200)
	var p packagePreview
	must(t, json.Unmarshal(raw, &p))
	if p.MissingUsed != 1 || !p.CanPack || !strings.Contains(p.Warning, "incomplete") {
		t.Fatal("missing used source warning not explicit")
	}
	for i := range assets {
		assets[i].Storage = "embedded"
	}
	full := makePackage("full.g6project", title)
	fullCopy := decodeState(t, r.packageUpload(t, imported, full, 200))
	if fullCopy.WorkspaceID == imported.WorkspaceID || !fullCopy.Capabilities["render"] || !fullCopy.Sources[1].Available {
		t.Fatal("newly supplied original availability was silently ignored")
	}
	identicalFull := decodeState(t, r.packageUpload(t, fullCopy, full, 200))
	if identicalFull.WorkspaceID != fullCopy.WorkspaceID {
		t.Fatal("same complete imported seed duplicated")
	}
	imported = decodeState(t, r.post(t, "/api/open", identicalFull, map[string]any{"projectId": imported.WorkspaceID}, 200))
	if imported.Capabilities["render"] {
		t.Fatal("existing incomplete variant was silently overwritten")
	}
	r.packageUpload(t, imported, inconsistent, 400)
	if now := r.state(t); now.WorkspaceID != imported.WorkspaceID {
		t.Fatal("inconsistent package replaced active copy")
	}
	restored := decodeState(t, r.post(t, "/api/open", imported, map[string]any{"projectId": local.WorkspaceID}, 200))
	if restored.Snapshot.RevisionID != local.Snapshot.RevisionID {
		t.Fatal("original local project not preserved")
	}
}
