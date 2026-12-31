package main

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/geminert6-art/cut/bundle"
	companion "github.com/geminert6-art/cut/caption-bundle"
	"github.com/geminert6-art/cut/captions"
)

type companionReceipt struct {
	RevisionID         string `json:"revisionId"`
	CaptionRevision    string `json:"captionRevision"`
	PortableRevisionID string `json:"portableRevisionId"`
	LogicalSHA256      string `json:"logicalSha256"`
	DownloadURL        string `json:"downloadUrl"`
	Bytes              int64  `json:"bytes"`
	SHA256             string `json:"sha256"`
	CueCount           int    `json:"cueCount"`
}
type companionValue struct {
	token   string
	bytes   []byte
	receipt companionReceipt
}

func verifyPackagePath(ctx context.Context, v *packageValue) error {
	if v == nil {
		return packError("Pack the current editable project first")
	}
	h, i, e := hashFile(v.path, maxPackageBytes)
	if e != nil || h != v.result.SHA256 || !os.SameFile(i, v.info) || i.Size() != v.result.Bytes {
		return packError("Verified editable package bytes changed")
	}
	c, e := bundle.Inspect(ctx, v.path)
	if e != nil || c.RevisionID != v.result.PortableRevisionID || c.LogicalSHA256 != v.result.LogicalSHA256 {
		return packError("Editable package receipt no longer matches")
	}
	return nil
}
func (h *host) exportCompanion(w http.ResponseWriter, r *http.Request) {
	o, e := readObject(w, r)
	if e != nil || !fields(o, "revisionId", "captionRevision", "packageSha256", "confirmed") {
		fail(w, 400, "Invalid caption companion request")
		return
	}
	rev, e := revision(o)
	if e != nil {
		fail(w, 400, e.Error())
		return
	}
	expected, e := capRev(o)
	if e != nil {
		fail(w, 400, e.Error())
		return
	}
	sha, e := str(o["packageSha256"])
	confirmed, x := boolean(o["confirmed"])
	if e != nil || x != nil || !confirmed || !hexDigest.MatchString(sha) {
		fail(w, 400, "Confirm separate plaintext caption companion for the verified package")
		return
	}
	h.mu.Lock()
	p := h.Project
	cs, e := p.captionState()
	pkg := h.packageExported
	if e != nil || p.J.Head().RevisionID != rev || cs.Revision != expected || h.stopping {
		h.mu.Unlock()
		fail(w, 409, "Timeline or captions changed; review before binding companion")
		return
	}
	if h.companionBusy || h.packaging {
		h.mu.Unlock()
		fail(w, 409, "An editable package or companion operation is active")
		return
	}
	if pkg == nil || pkg.result.RevisionID != rev || pkg.result.SHA256 != sha {
		h.mu.Unlock()
		fail(w, 409, "Pack this exact visible project revision first")
		return
	}
	h.companionBusy = true
	h.mu.Unlock()
	defer func() { h.mu.Lock(); h.companionBusy = false; h.mu.Unlock() }()
	ctx, cancel := context.WithTimeout(r.Context(), 4*time.Minute)
	defer cancel()
	if e = verifyPackagePath(ctx, pkg); e != nil {
		fail(w, 400, safeError(e))
		return
	}
	bound, e := companion.BindTrack(ctx, pkg.path, cs.Track)
	if e != nil || bound.Project.ProjectID != p.Meta.ID || bound.Project.RevisionID != pkg.result.PortableRevisionID || bound.Project.LogicalSHA256 != pkg.result.LogicalSHA256 || bound.Project.DurationMS != cs.DurationMS {
		fail(w, 400, "Caption companion could not bind the exact verified project")
		return
	}
	dir, e := os.MkdirTemp("", "cut-caption-companion-")
	if e != nil {
		fail(w, 400, safeError(e))
		return
	}
	defer os.RemoveAll(dir)
	path := filepath.Join(dir, "CUT.g6caption.json")
	if e = companion.WriteCompanion(ctx, path, bound); e != nil {
		fail(w, 400, safeError(e))
		return
	}
	st, checked, e := companion.Inspect(ctx, pkg.path, path)
	if e != nil || checked == nil || st.State != companion.StateAvailable || checked.TrackSHA256 != bound.TrackSHA256 {
		fail(w, 400, "Completed caption companion did not verify")
		return
	}
	b, e := readFileBounded(path, int64(companion.MaxCompanionBytes))
	if e != nil {
		fail(w, 400, safeError(e))
		return
	}
	id, e := token()
	if e != nil {
		fail(w, 500, "Companion publication failed")
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	now, e := p.captionState()
	if e != nil || h.stopping || h.Project != p || p.J.Head().RevisionID != rev || now.Revision != expected || h.packageExported != pkg || ctx.Err() != nil {
		fail(w, 409, "Visible timeline or captions changed; bind again after review")
		return
	}
	result := companionReceipt{rev, expected, bound.Project.RevisionID, bound.Project.LogicalSHA256, "/companions/" + id, int64(len(b)), digestBytes(b), len(bound.Track.Cues)}
	h.companionExported = &companionValue{id, b, result}
	jsonBody(w, 200, result)
}
func (h *host) serveCompanion(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimPrefix(r.URL.Path, "/companions/")
	h.mu.Lock()
	v := h.companionExported
	h.mu.Unlock()
	if v == nil || !equal(id, v.token) {
		fail(w, 404, "Caption companion unavailable")
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Content-Disposition", "attachment; filename=CUT.g6caption.json")
	http.ServeContent(w, r, "CUT.g6caption.json", time.Time{}, bytes.NewReader(v.bytes))
}
func (h *host) importCompanion(w http.ResponseWriter, r *http.Request) {
	if len(r.Header.Values("Content-Type")) != 1 {
		fail(w, 400, "Select one caption companion")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, int64(companion.MaxCompanionBytes)+65536)
	defer r.Body.Close()
	m, e := r.MultipartReader()
	if e != nil {
		fail(w, 400, "Select a .g6caption.json file")
		return
	}
	a, e := m.NextPart()
	if e != nil {
		fail(w, 400, "Timeline revision required")
		return
	}
	rev, e := smallPart(a, "revisionId", 64)
	if e != nil || !assetID.MatchString(rev) {
		fail(w, 400, "Exact timeline revision required")
		return
	}
	b, e := m.NextPart()
	if e != nil {
		fail(w, 400, "Combined caption revision required")
		return
	}
	expected, e := smallPart(b, "captionRevision", 64)
	if e != nil || !hexDigest.MatchString(expected) {
		fail(w, 400, "Exact caption revision required")
		return
	}
	c, e := m.NextPart()
	if e != nil || c.FormName() != "file" || c.FileName() == "" {
		fail(w, 400, "Select one caption companion file")
		return
	}
	data, e := io.ReadAll(io.LimitReader(c, int64(companion.MaxCompanionBytes)+1))
	c.Close()
	if e != nil || len(data) > companion.MaxCompanionBytes {
		fail(w, 400, "Caption companion exceeds size cap")
		return
	}
	if extra, e := m.NextPart(); e != io.EOF {
		if extra != nil {
			extra.Close()
		}
		fail(w, 400, "Only one companion is allowed")
		return
	}
	h.mu.Lock()
	p := h.Project
	cs, e := p.captionState()
	pkg := h.packageExported
	if e != nil || h.stopping || p.J.Head().RevisionID != rev || cs.Revision != expected {
		h.mu.Unlock()
		fail(w, 409, "Timeline or captions changed; review before import")
		return
	}
	if h.companionBusy || h.packaging {
		h.mu.Unlock()
		fail(w, 409, "An editable package or companion operation is active")
		return
	}
	if pkg != nil && pkg.result.RevisionID != rev {
		pkg = nil
	}
	if pkg == nil && !p.Meta.Imported {
		h.mu.Unlock()
		fail(w, 409, "Pack the exact visible local project first to verify the companion binding")
		return
	}
	h.companionBusy = true
	h.mu.Unlock()
	defer func() { h.mu.Lock(); h.companionBusy = false; h.mu.Unlock() }()
	ctx, cancel := context.WithTimeout(r.Context(), 6*time.Minute)
	defer cancel()
	dir, e := os.MkdirTemp("", "cut-companion-selected-")
	if e != nil {
		fail(w, 400, safeError(e))
		return
	}
	defer os.RemoveAll(dir)
	cc := filepath.Join(dir, "selected.g6caption.json")
	if e = writeNew(cc, data); e != nil {
		fail(w, 400, safeError(e))
		return
	}
	projectPath := ""
	if pkg != nil {
		if e = verifyPackagePath(ctx, pkg); e != nil {
			fail(w, 400, safeError(e))
			return
		}
		projectPath = pkg.path
	} else {
		// An imported copy's portable declaration is already verified. Repack the
		// exact current local revision privately solely to validate the selected
		// companion; this is not an external export or an automatic share.
		imported, e := bundle.Open(ctx, filepath.Join(p.Dir, "bundle"))
		if e != nil {
			fail(w, 400, "Imported package receipt unavailable")
			return
		}
		defer imported.Close()
		status, e := imported.Status(ctx)
		if e != nil || status.LocalJournalRevisionID != rev {
			fail(w, 409, "Imported revision changed")
			return
		}
		projectPath = filepath.Join(dir, "current.g6project")
		cat, e := imported.Pack(ctx, projectPath)
		if e != nil || cat.RevisionID != status.RevisionID {
			fail(w, 400, "Current imported package could not verify")
			return
		}
	}
	st, match, e := companion.Inspect(ctx, projectPath, cc)
	if e != nil || match == nil || st.State != companion.StateAvailable || match.Project.ProjectID != p.Meta.ID || match.Project.DurationMS != cs.DurationMS {
		fail(w, 409, "This caption companion belongs to a different exact portable project revision, or is invalid.")
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	now, e := p.captionState()
	if e != nil || h.stopping || h.Project != p || p.J.Head().RevisionID != rev || now.Revision != expected || ctx.Err() != nil {
		fail(w, 409, "Timeline or captions changed; review before import")
		return
	}
	journal, e := p.captionJournal()
	if e != nil {
		fail(w, 400, safeError(e))
		return
	}
	out, e := journal.Apply(expected, rev, cs.DurationMS, func(captions.Track) (captions.Track, error) { return match.Track, nil })
	if e != nil {
		fail(w, 400, captionError(e))
		return
	}
	jsonBody(w, 200, captionState{out, cs.Capabilities})
}
