package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"time"

	"github.com/geminert6-art/cut/bundle"
	"github.com/geminert6-art/cut/timeline"
	format "github.com/geminert6-art/suite-format/project"
)

const maxPackageBytes int64 = 1 << 30

type packageRow struct {
	bundle.Asset
	Used      bool `json:"used"`
	Available bool `json:"available"`
}
type packagePreview struct {
	RevisionID         string       `json:"revisionId"`
	PortableRevisionID string       `json:"portableRevisionId"`
	Title              string       `json:"title"`
	Assets             []packageRow `json:"assets"`
	TotalBytes         int64        `json:"totalBytes"`
	MissingUsed        int          `json:"missingUsed"`
	Warning            string       `json:"warning"`
	CanPack            bool         `json:"canPack"`
	IncludeUnused      bool         `json:"includeUnused"`
	Imported           bool         `json:"imported"`
}
type packageReceipt struct {
	RevisionID         string `json:"revisionId"`
	PortableRevisionID string `json:"portableRevisionId"`
	LogicalSHA256      string `json:"logicalSha256"`
	DownloadURL        string `json:"downloadUrl"`
	Bytes              int64  `json:"bytes"`
	SHA256             string `json:"sha256"`
}
type packageValue struct {
	token, dir, path string
	info             os.FileInfo
	result           packageReceipt
}

func (p *packageValue) close() {
	if p != nil && p.dir != "" {
		_ = os.RemoveAll(p.dir)
	}
}
func documentUUID(projectID string) string {
	// Application-defined UUIDv8 stable across local restarts and revisions;
	// separate namespace from project/revision/asset random UUIDs.
	b := sha256.Sum256([]byte("CUT timeline document/v1 " + projectID))
	b[6] = (b[6] & 15) | 128
	b[8] = (b[8] & 63) | 128
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}
func mediaType(a *assetRecord, src timeline.Source) string {
	if src.Video == nil {
		return "audio/wav"
	}
	if a != nil && strings.HasSuffix(strings.ToLower(a.Receipt.Label), ".mp4") && a.Receipt.Preserved == nil {
		return "video/mp4"
	}
	return "video/quicktime"
}
func packError(s string) error { return errors.New("package: " + s) }
func packagePreviewFor(ctx context.Context, p *project, snap timeline.Snapshot, records map[string]*assetRecord, include bool) (packagePreview, error) {
	d, e := timeline.Parse(snap.Timeline)
	if e != nil {
		return packagePreview{}, e
	}
	out := packagePreview{RevisionID: snap.RevisionID, PortableRevisionID: snap.RevisionID, Title: p.Meta.Title, Assets: []packageRow{}, CanPack: true, IncludeUnused: include, Imported: p.Meta.Imported, Warning: "Editable package is not encrypted. It can include untrimmed selected original media, file labels and original metadata. Prepared-copy input originals are retained locally, not silently included. Captions or other companion documents are not included."}
	used := map[string]bool{}
	for _, c := range d.Clips {
		used[c.AssetID] = true
	}
	if d.Voiceover != nil {
		used[d.Voiceover.AssetID] = true
	}
	seen := map[string]bool{}
	add := func(a bundle.Asset, available bool) {
		row := packageRow{a, used[a.ID], available}
		out.Assets = append(out.Assets, row)
		if a.Storage == "embedded" && !seen[a.SHA256] {
			seen[a.SHA256] = true
			out.TotalBytes += a.Bytes
		}
		if row.Used && a.Storage == "missing" {
			out.MissingUsed++
		}
	}
	if p.Meta.Imported {
		if !include {
			return out, packError("imported editable copies preserve the original package's declared asset selection; use includeUnused=true")
		}
		w, e := bundle.Open(ctx, filepath.Join(p.Dir, "bundle"))
		if e != nil {
			return out, packError("imported package receipt no longer verifies")
		}
		defer w.Close()
		status, e := w.Status(ctx)
		if e != nil || status.LocalJournalRevisionID != snap.RevisionID {
			return out, packError("imported visible revision changed")
		}
		out.PortableRevisionID = status.RevisionID
		out.Title = status.Title
		for _, a := range status.Assets {
			add(a, a.Storage == "embedded")
		}
	} else {
		for _, src := range d.Sources {
			a := records[src.AssetID]
			if a == nil || !reflect.DeepEqual(a.Receipt.Source, src) || !validReceipt(a.Receipt) {
				out.CanPack = false
				add(bundle.Asset{ID: src.AssetID, Label: "Missing receipt", MediaType: mediaType(a, src), Storage: "missing"}, false)
				continue
			}
			storage := "missing"
			available := a.Available
			if available {
				f, _, e := a.verifiedOpen(false)
				if e != nil {
					available = false
				} else {
					f.Close()
					h, i, e := hashFile(a.originalPath(), maxUpload)
					available = e == nil && h == a.Receipt.SHA256 && i.Size() == a.Receipt.Bytes
				}
			}
			if available && (include || used[src.AssetID]) {
				storage = "embedded"
			}
			add(bundle.Asset{ID: src.AssetID, Label: a.Receipt.Label, MediaType: mediaType(a, src), Bytes: a.Receipt.Bytes, SHA256: a.Receipt.SHA256, Storage: storage}, available)
		}
	}
	if out.TotalBytes > maxPackageBytes-(16<<20) {
		out.CanPack = false
	}
	if out.MissingUsed > 0 {
		out.Warning += " Some used originals are missing: this is an incomplete editable package, not a playable final video."
	}
	return out, nil
}
func packageFields(o map[string]json.RawMessage, export bool) (rev string, include, confirmed bool, e error) {
	if export && !fields(o, "revisionId", "includeUnused", "confirmed") || !export && !fields(o, "revisionId", "includeUnused") {
		return "", false, false, errors.New("invalid editable package fields")
	}
	rev, e = revision(o)
	if e != nil {
		return
	}
	include, e = boolean(o["includeUnused"])
	if e != nil {
		return
	}
	if export {
		confirmed, e = boolean(o["confirmed"])
		if e != nil || !confirmed {
			e = errors.New("explicit plaintext/original media confirmation required")
		}
	}
	return
}
func cloneRecords(p *project) map[string]*assetRecord {
	m := map[string]*assetRecord{}
	for id, a := range p.Records {
		m[id] = a
	}
	return m
}
func (h *host) previewPackage(w http.ResponseWriter, r *http.Request) {
	o, e := readObject(w, r)
	if e != nil {
		fail(w, 400, "Invalid package preview")
		return
	}
	rev, include, _, e := packageFields(o, false)
	if e != nil {
		fail(w, 400, e.Error())
		return
	}
	h.mu.Lock()
	p := h.Project
	s := p.J.Head()
	if h.stopping || s.RevisionID != rev {
		h.mu.Unlock()
		fail(w, 409, "Revision changed; review before preparing package")
		return
	}
	records := cloneRecords(p)
	h.mu.Unlock()
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Minute)
	defer cancel()
	out, e := packagePreviewFor(ctx, p, s, records, include)
	if e != nil {
		fail(w, 400, safeError(e))
		return
	}
	h.mu.Lock()
	current := h.Project == p && p.J.Head().RevisionID == rev && !h.stopping
	h.mu.Unlock()
	if !current {
		fail(w, 409, "Revision changed; review before preparing package")
		return
	}
	jsonBody(w, 200, out)
}
func (h *host) exportPackage(w http.ResponseWriter, r *http.Request) {
	o, e := readObject(w, r)
	if e != nil {
		fail(w, 400, "Invalid editable package request")
		return
	}
	rev, include, _, e := packageFields(o, true)
	if e != nil {
		fail(w, 400, e.Error())
		return
	}
	h.mu.Lock()
	p := h.Project
	s := p.J.Head()
	if h.stopping || s.RevisionID != rev {
		h.mu.Unlock()
		fail(w, 409, "Revision changed; review before packing")
		return
	}
	if h.packaging || h.companionBusy {
		h.mu.Unlock()
		fail(w, 409, "An editable package is already being created")
		return
	}
	h.packaging = true
	records := cloneRecords(p)
	h.mu.Unlock()
	defer func() { h.mu.Lock(); h.packaging = false; h.mu.Unlock() }()
	ctx, cancel := context.WithTimeout(r.Context(), 6*time.Minute)
	defer cancel()
	preview, e := packagePreviewFor(ctx, p, s, records, include)
	if e != nil || !preview.CanPack {
		if e == nil {
			e = packError("package exceeds size budget or an original receipt is absent")
		}
		fail(w, 400, safeError(e))
		return
	}
	dir, e := os.MkdirTemp("", "cut-package-export-")
	if e != nil {
		fail(w, 400, safeError(e))
		return
	}
	ok := false
	defer func() {
		if !ok {
			_ = os.RemoveAll(dir)
		}
	}()
	path := filepath.Join(dir, "CUT-editable.g6project")
	var cat format.Catalog
	if p.Meta.Imported {
		imported, e := bundle.Open(ctx, filepath.Join(p.Dir, "bundle"))
		if e != nil {
			fail(w, 400, "Imported package receipt cannot verify")
			return
		}
		status, e := imported.Status(ctx)
		if e != nil || status.LocalJournalRevisionID != s.RevisionID || status.RevisionID != preview.PortableRevisionID {
			imported.Close()
			fail(w, 409, "Imported revision changed; review before packing")
			return
		}
		cat, e = imported.Pack(ctx, path)
		imported.Close()
		if e != nil {
			fail(w, 400, safeError(e))
			return
		}
	} else {
		assets := []bundle.Asset{}
		for _, row := range preview.Assets {
			assets = append(assets, row.Asset)
		}
		cat, e = bundle.PackNew(ctx, path, p.Meta.Title, documentUUID(s.ProjectID), s, assets, func(c context.Context, a bundle.Asset) (io.ReadCloser, error) {
			if e := c.Err(); e != nil {
				return nil, e
			}
			record := records[a.ID]
			if record == nil || a.Storage != "embedded" || a.SHA256 != record.Receipt.SHA256 || a.Bytes != record.Receipt.Bytes {
				return nil, packError("selected receipt unavailable")
			}
			f, _, e := record.verifiedOpen(false)
			return f, e
		})
		if e != nil {
			fail(w, 400, safeError(e))
			return
		}
	}
	// Independent reopen of completed bytes; compare exact requested portable
	// revision and logical identity before making an opaque download token.
	checked, e := bundle.Inspect(ctx, path)
	if e != nil || checked.ProjectID != s.ProjectID || checked.RevisionID != preview.PortableRevisionID || checked.LogicalSHA256 != cat.LogicalSHA256 || checked.PackageBytes != cat.PackageBytes {
		fail(w, 400, "Completed editable package verification failed")
		return
	}
	sha, info, e := hashFile(path, maxPackageBytes)
	if e != nil || info.Size() != cat.PackageBytes {
		fail(w, 400, "Completed package bytes did not verify")
		return
	}
	id, e := token()
	if e != nil {
		fail(w, 500, "Package publication failed")
		return
	}
	result := packageReceipt{s.RevisionID, cat.RevisionID, cat.LogicalSHA256, "/packages/" + id, info.Size(), sha}
	v := &packageValue{id, dir, path, info, result}
	h.mu.Lock()
	if h.stopping || ctx.Err() != nil || h.Project != p || p.J.Head().RevisionID != rev {
		h.mu.Unlock()
		fail(w, 409, "Revision changed or package creation cancelled")
		return
	}
	old := h.packageExported
	h.packageExported = v
	ok = true
	h.mu.Unlock()
	if old != nil {
		old.close()
	}
	jsonBody(w, 200, result)
}
func (h *host) servePackage(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimPrefix(r.URL.Path, "/packages/")
	h.mu.Lock()
	v := h.packageExported
	if v == nil || !equal(id, v.token) {
		h.mu.Unlock()
		fail(w, 404, "Editable package unavailable")
		return
	}
	f, i, e := openOrdinary(v.path, maxPackageBytes)
	if e != nil || !os.SameFile(i, v.info) || i.Size() != v.result.Bytes || !i.ModTime().Equal(v.info.ModTime()) {
		if f != nil {
			f.Close()
		}
		h.mu.Unlock()
		fail(w, 404, "Editable package unavailable")
		return
	}
	h.mu.Unlock()
	defer f.Close()
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", "attachment; filename=CUT-editable.g6project")
	http.ServeContent(w, r, "CUT-editable.g6project", i.ModTime(), f)
}
func copyPackage(ctx context.Context, r io.Reader, path string) error {
	f, e := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if e != nil {
		return e
	}
	defer f.Close()
	n, e := io.Copy(f, io.LimitReader(r, maxPackageBytes+1))
	if e != nil || ctx.Err() != nil || n < 1 || n > maxPackageBytes {
		return packError("selected package cancelled or exceeds 1 GiB")
	}
	if e = f.Sync(); e != nil {
		return e
	}
	return f.Close()
}

// Existing exact imported seed copies are idempotent. A same ID/imported
// revision with a different verified logical fingerprint is inconsistent;
// never replace it or silently claim it is the same revision.
// A local journal already verifies its records; compare a matching historical
// revision and all original receipts before treating another same-ID package
// as an editable copy. Storage omission is intentionally not content identity.
func (s *store) checkLocalPortable(c context.Context, m projectMeta, cat format.Catalog) error {
	dir := filepath.Join(s.Root, "projects", m.slot())
	j, e := timeline.Open(filepath.Join(dir, "journal"))
	if e != nil {
		return packError("existing local journal cannot verify")
	}
	for n := 1; n <= j.Head().Sequence; n++ {
		if e = c.Err(); e != nil {
			return e
		}
		raw, e := readFileBounded(filepath.Join(dir, "journal", fmt.Sprintf("commit-%08d.json", n)), timeline.MaxDocument+4096)
		if e != nil {
			return e
		}
		var head timeline.Snapshot
		if e = json.Unmarshal(raw, &head); e != nil {
			return e
		}
		if head.RevisionID != cat.RevisionID {
			continue
		}
		var incoming bundle.Manifest
		if e = json.Unmarshal(cat.Manifest, &incoming); e != nil || incoming.ProjectID != m.ID || incoming.Title != m.Title || incoming.Minor != 0 || len(incoming.RequiredFeatures) != 0 || len(incoming.Extensions) != 0 || len(incoming.Documents) != 1 || incoming.Documents[0].ID != documentUUID(m.ID) || incoming.Documents[0].SHA256 != head.DocumentSHA256 || incoming.Documents[0].Bytes != int64(len(head.Timeline)) || !reflect.DeepEqual(incoming.Parents, head.Parents) {
			return packError("same local project/revision ID has different content; existing work preserved")
		}
		d, e := timeline.Parse(head.Timeline)
		if e != nil || len(d.Sources) != len(incoming.Assets) {
			return packError("same local project/revision has different source catalog")
		}
		by := map[string]bundle.Asset{}
		for _, a := range incoming.Assets {
			by[a.ID] = a
		}
		for _, src := range d.Sources {
			a, ok := by[src.AssetID]
			record, e := loadAsset(filepath.Join(dir, "assets", src.AssetID), src.AssetID)
			if !ok || e != nil || record == nil || !reflect.DeepEqual(record.Receipt.Source, src) || record.Receipt.SHA256 != a.SHA256 || record.Receipt.Bytes != a.Bytes || record.Receipt.Label != a.Label || mediaType(record, src) != a.MediaType {
				return packError("same local project/revision has different original receipt")
			}
		}
		return nil
	}
	return nil
}

func logicalManifestSame(a, b bundle.Manifest) bool {
	clean := func(m *bundle.Manifest) {
		for i := range m.Assets {
			m.Assets[i].Storage = ""
		}
		sort.Slice(m.Assets, func(i, j int) bool { return m.Assets[i].ID < m.Assets[j].ID })
		sort.Strings(m.RequiredFeatures)
		if len(m.Extensions) > 0 {
			var x any
			if json.Unmarshal(m.Extensions, &x) == nil {
				m.Extensions, _ = json.Marshal(x)
			}
		}
	}
	clean(&a)
	clean(&b)
	return reflect.DeepEqual(a, b)
}
func (s *store) checkImportedCurrent(c context.Context, m projectMeta, cat format.Catalog) error {
	path := filepath.Join(s.Root, "projects", m.slot(), "bundle")
	w, e := bundle.Open(c, path)
	if e != nil {
		return packError("retained imported receipt cannot verify")
	}
	defer w.Close()
	status, e := w.Status(c)
	if e != nil {
		return e
	}
	if status.RevisionID != cat.RevisionID {
		return nil
	}
	j, e := timeline.Open(w.JournalDirectory())
	if e != nil {
		return e
	}
	h := j.Head()
	if h.RevisionID != status.LocalJournalRevisionID {
		return packError("retained imported journal changed")
	}
	raw, e := readFileBounded(filepath.Join(path, "portable-manifest.json"), 1<<20)
	if e != nil {
		return e
	}
	var want, incoming bundle.Manifest
	if e = json.Unmarshal(raw, &want); e != nil {
		return e
	}
	if e = json.Unmarshal(cat.Manifest, &incoming); e != nil {
		return e
	}
	if len(want.Documents) != 1 {
		return packError("retained portable manifest unavailable")
	}
	want.RevisionID = status.RevisionID
	want.Parents = status.Parents
	want.Documents[0].SHA256 = h.DocumentSHA256
	want.Documents[0].Bytes = int64(len(h.Timeline))
	if !logicalManifestSame(want, incoming) {
		return packError("same imported child revision ID has different content; retained work preserved")
	}
	return nil
}

func (s *store) retainedImport(c context.Context, cat format.Catalog) (*project, error) {
	ids, e := s.projectIDs()
	if e != nil {
		return nil, e
	}
	for _, id := range ids {
		if e = c.Err(); e != nil {
			return nil, e
		}
		path := filepath.Join(s.Root, "projects", id, "project.json")
		b, e := readFileBounded(path, 8192)
		if e != nil {
			continue
		}
		var m projectMeta
		if strictStruct(b, &m) != nil || !m.valid(id) || m.ID != cat.ProjectID {
			continue
		}
		if !m.Imported {
			if e = s.checkLocalPortable(c, m, cat); e != nil {
				return nil, e
			}
			continue
		}
		if m.PortableRevisionID != cat.RevisionID {
			if e = s.checkImportedCurrent(c, m, cat); e != nil {
				return nil, e
			}
			continue
		}
		if m.LogicalSHA != cat.LogicalSHA256 {
			return nil, packError("same project/revision ID has different verified content; existing copy preserved")
		}
		j, e := timeline.Open(filepath.Join(s.Root, "projects", id, "bundle", "journal"))
		if e == nil && j.Head().Sequence == 1 {
			existing, e := s.open(id)
			if e != nil {
				return nil, e
			}
			var incoming bundle.Manifest
			if e = json.Unmarshal(cat.Manifest, &incoming); e != nil {
				return nil, e
			}
			// Equal logical identity permits intentionally different media availability.
			// A newly selected complete copy must never be mistaken for the retained
			// missing-original variant. Preserve both explicit local copies.
			storage := map[string]string{}
			for _, a := range incoming.Assets {
				storage[a.ID] = a.Storage
			}
			same := len(storage) == len(existing.ImportedAssets)
			for _, a := range existing.ImportedAssets {
				if storage[a.ID] != a.Storage {
					same = false
					break
				}
			}
			if same {
				return existing, nil
			}
		}
	}
	return nil, nil
}
func (s *store) importPackage(ctx context.Context, tools mediaTools, path string, cat format.Catalog) (*project, error) {
	ids, e := s.projectIDs()
	if e != nil {
		return nil, e
	}
	if len(ids) >= maxProjects {
		return nil, packError("local project collection limit")
	}
	slot, e := timeline.NewID()
	if e != nil {
		return nil, e
	}
	dir := filepath.Join(s.Root, "projects", slot)
	if e = os.Mkdir(dir, 0700); e != nil {
		return nil, e
	}
	if e = os.Mkdir(filepath.Join(dir, "assets"), 0700); e != nil {
		return nil, e
	}
	// A failed/cancelled import leaves no registered project.json. Its isolated
	// private workspace may be inspected manually; no old project is overwritten.
	w, e := bundle.Import(ctx, path, filepath.Join(dir, "bundle"))
	if e != nil {
		return nil, e
	}
	defer w.Close()
	status, e := w.Status(ctx)
	if e != nil || status.ProjectID != cat.ProjectID || status.RevisionID != cat.RevisionID || status.ImportedLogicalSHA256 != cat.LogicalSHA256 {
		return nil, packError("imported receipt differs from selected package")
	}
	j, e := timeline.Open(w.JournalDirectory())
	if e != nil {
		return nil, e
	}
	u, r, e := history(j, w.JournalDirectory())
	if e != nil {
		return nil, e
	}
	meta := projectMeta{ID: status.ProjectID, WorkspaceID: slot, Title: label(status.Title), Imported: true, PortableRevisionID: status.RevisionID, LogicalSHA: status.ImportedLogicalSHA256}
	p := &project{Meta: meta, Dir: dir, J: j, Records: map[string]*assetRecord{}, Undo: u, Redo: r, ImportedAssets: status.Assets}
	d, e := p.document()
	if e != nil {
		return nil, e
	}
	by := map[string]timeline.Source{}
	for _, src := range d.Sources {
		by[src.AssetID] = src
	}
	// Bundle originals remain independently verified even when a local decoder
	// is unavailable. A missing record is never searched or fabricated.
	for _, a := range status.Assets {
		if e = ctx.Err(); e != nil {
			return nil, e
		}
		src, ok := by[a.ID]
		if !ok || a.Storage != "embedded" || a.Bytes > maxUpload || p.bytesUsed()+a.Bytes > maxProjectBytes || tools.FFmpeg == "" {
			continue
		}
		stage, e := os.MkdirTemp(p.assetsDir(), ".package-asset-")
		if e != nil {
			continue
		}
		e = func() error {
			defer os.RemoveAll(stage)
			f, e := os.OpenFile(filepath.Join(stage, "original.media"), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
			if e != nil {
				return e
			}
			e = w.CopyOriginal(ctx, a.ID, f)
			if e == nil {
				e = f.Sync()
			}
			ce := f.Close()
			if e != nil {
				return e
			}
			if ce != nil {
				return ce
			}
			prepare := tools.prepare
			if src.Video == nil {
				prepare = tools.prepareAudio
			}
			receipt, e := prepare(ctx, stage, a.ID, a.Label)
			if e != nil {
				return e
			}
			if receipt.SHA256 != a.SHA256 || receipt.Bytes != a.Bytes || !sameQualifiedSource(receipt.Source, src) {
				return packError("selected original decoder does not match the package declaration")
			}
			// Decoder qualification admits only the exact verified profile
			// or the equivalent mobile canonical frame grid. The private receipt
			// retains the exact portable declaration, so all normal equality,
			// persistence and package identity checks remain strict.
			receipt.Source = src
			_, e = p.publishAsset(stage, receipt)
			return e
		}()
		if e != nil && ctx.Err() != nil {
			return nil, ctx.Err()
		}
	}
	return p, nil
}
func (h *host) importEditablePackage(w http.ResponseWriter, r *http.Request) {
	if len(r.Header.Values("Content-Type")) != 1 {
		fail(w, 400, "One multipart editable package required")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxPackageBytes+65536)
	defer r.Body.Close()
	m, e := r.MultipartReader()
	if e != nil {
		fail(w, 400, "Select one local editable package")
		return
	}
	first, e := m.NextPart()
	if e != nil {
		fail(w, 400, "Visible revision required")
		return
	}
	rev, e := smallPart(first, "revisionId", 64)
	if e != nil || !assetID.MatchString(rev) {
		fail(w, 400, "Exact visible revision required")
		return
	}
	h.mu.Lock()
	previous := h.Project
	if h.stopping || previous.J.Head().RevisionID != rev {
		h.mu.Unlock()
		fail(w, 409, "Revision changed; review before importing")
		return
	}
	if h.importing || h.packaging || h.exporting || h.companionBusy {
		h.mu.Unlock()
		fail(w, 409, "Wait for the current local media operation")
		return
	}
	h.importing = true
	h.mu.Unlock()
	defer func() { h.mu.Lock(); h.importing = false; h.mu.Unlock() }()
	stage, e := os.MkdirTemp("", "cut-selected-package-")
	if e != nil {
		fail(w, 400, safeError(e))
		return
	}
	defer os.RemoveAll(stage)
	path := filepath.Join(stage, "selected.g6project")
	part, e := m.NextPart()
	if e != nil || part.FormName() != "file" || part.FileName() == "" {
		fail(w, 400, "Select one editable package file")
		return
	}
	e = copyPackage(r.Context(), part, path)
	part.Close()
	if e != nil {
		fail(w, 400, safeError(e))
		return
	}
	if extra, e := m.NextPart(); e != io.EOF {
		if extra != nil {
			extra.Close()
		}
		fail(w, 400, "Only one editable package is allowed")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Minute)
	defer cancel()
	cat, e := bundle.Inspect(ctx, path)
	if e != nil {
		fail(w, 400, "Selected editable package failed integrity/profile verification")
		return
	}
	p, e := h.Store.retainedImport(ctx, cat)
	if e != nil {
		fail(w, 400, safeError(e))
		return
	}
	already := p != nil
	if !already {
		p, e = h.Store.importPackage(ctx, h.Tools, path, cat)
		if e != nil {
			fail(w, 400, safeError(e))
			return
		}
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.stopping || h.Project != previous || previous.J.Head().RevisionID != rev || ctx.Err() != nil {
		fail(w, 409, "Visible revision changed or package import cancelled; prior workspace preserved")
		return
	}
	if !already {
		b, e := jsonBytes(p.Meta)
		if e != nil || writeNew(filepath.Join(p.Dir, "project.json"), b) != nil || syncDir(p.Dir) != nil {
			fail(w, 400, "Could not publish verified imported project")
			return
		}
	}
	if e = h.Store.selectProject(p); e != nil {
		fail(w, 400, safeError(e))
		return
	}
	h.Project = p
	s, e := h.current()
	if e != nil {
		fail(w, 500, safeError(e))
		return
	}
	jsonBody(w, 200, s)
}
