// Package bundle joins the portable G6 envelope to the local CUT journal.
// All inputs and destinations are explicit. The caller controls its private
// workspace and keeps selected files stable for the duration of operations.
package bundle

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"sort"
	"strings"

	"github.com/geminert6-art/cut/timeline"
	format "github.com/geminert6-art/suite-format/project"
)

const metadataName = "import.json"
const manifestName = "portable-manifest.json"
const originalDocumentName = "imported-timeline.json"
const mediaDir = "originals"
const journalDir = "journal"

type Descriptor struct {
	ID          string `json:"id"`
	Kind        string `json:"kind"`
	SchemaMajor int    `json:"schemaMajor"`
	SHA256      string `json:"sha256"`
	Bytes       int64  `json:"bytes"`
}
type Asset struct {
	ID        string `json:"id"`
	Label     string `json:"label"`
	MediaType string `json:"mediaType"`
	Bytes     int64  `json:"bytes"`
	SHA256    string `json:"sha256"`
	Storage   string `json:"storage"`
}
type Manifest struct {
	Format           string          `json:"format"`
	Major            int             `json:"major"`
	Minor            int             `json:"minor"`
	ProjectID        string          `json:"projectId"`
	RevisionID       string          `json:"revisionId"`
	Parents          []string        `json:"parents"`
	Title            string          `json:"title"`
	OwnerApp         string          `json:"ownerApp"`
	Documents        []Descriptor    `json:"documents"`
	Assets           []Asset         `json:"assets"`
	RequiredFeatures []string        `json:"requiredFeatures"`
	Extensions       json.RawMessage `json:"extensions,omitempty"`
}
type importRecord struct {
	Version            int    `json:"version"`
	ManifestSHA256     string `json:"manifestSha256"`
	LogicalSHA256      string `json:"logicalSha256"`
	SeedRevisionID     string `json:"seedRevisionId"`
	SeedDocumentSHA256 string `json:"seedDocumentSha256"`
}
type Status struct {
	ProjectID                    string   `json:"projectId"`
	RevisionID                   string   `json:"revisionId"`
	Parents                      []string `json:"parents"`
	Title                        string   `json:"title"`
	LocalSequence                int      `json:"localSequence"`
	LocalJournalRevisionID       string   `json:"localJournalRevisionId"`
	Missing                      []string `json:"missingOriginals"`
	MissingUsed                  []string `json:"missingUsedOriginals"`
	FullExportBlocked            bool     `json:"fullExportBlocked"`
	DecoderQualificationRequired bool     `json:"decoderQualificationRequired"`
	Assets                       []Asset  `json:"assets"`
	ImportedLogicalSHA256        string   `json:"importedLogicalSha256"`
}
type Workspace struct {
	path     string
	root     *os.Root
	manifest Manifest
	record   importRecord
	original []byte
}

func bad(s string) error  { return fmt.Errorf("cut.bundle: %s", s) }
func sha(b []byte) string { v := sha256.Sum256(b); return hex.EncodeToString(v[:]) }
func decode(b []byte, v any) error {
	d := json.NewDecoder(bytes.NewReader(b))
	d.DisallowUnknownFields()
	if e := d.Decode(v); e != nil {
		return e
	}
	if _, e := d.Token(); e != io.EOF {
		return bad("trailing JSON")
	}
	return nil
}
func parseManifest(b []byte) (Manifest, error) {
	var m Manifest
	if _, e := format.PlanSources(b); e != nil {
		return m, e
	}
	if e := decode(b, &m); e != nil {
		return m, e
	}
	if len(m.Documents) != 1 || m.Documents[0].Kind != "cut.timeline" || m.Documents[0].SchemaMajor != 1 {
		return m, bad("expected one supported CUT timeline")
	}
	return m, nil
}
func sourceCatalog(m Manifest, d timeline.Document) error {
	if len(d.Sources) != len(m.Assets) || len(d.Sources) > timeline.MaxSources {
		return bad("source IDs must correspond exactly to declared originals")
	}
	by := map[string]Asset{}
	for _, asset := range m.Assets {
		by[asset.ID] = asset
	}
	for _, src := range d.Sources {
		a, ok := by[src.AssetID]
		if !ok {
			return bad("timeline source has no declared original")
		}
		if src.Video != nil && a.MediaType != "video/quicktime" && a.MediaType != "video/mp4" {
			return bad("unsupported video original type")
		}
		if src.Video == nil && a.MediaType != "audio/wav" && a.MediaType != "audio/x-wav" && a.MediaType != "audio/wave" && a.MediaType != "video/quicktime" && a.MediaType != "video/mp4" {
			return bad("unsupported audio original type")
		}
	}
	return nil
}
func sameSources(a, b timeline.Document) bool {
	if len(a.Sources) != len(b.Sources) {
		return false
	}
	by := map[string]timeline.Source{}
	for _, src := range a.Sources {
		by[src.AssetID] = src
	}
	for _, src := range b.Sources {
		if !reflect.DeepEqual(by[src.AssetID], src) {
			return false
		}
	}
	return true
}
func logical(b []byte) (string, error) {
	var v map[string]any
	d := json.NewDecoder(bytes.NewReader(b))
	d.UseNumber()
	if e := d.Decode(&v); e != nil {
		return "", e
	}
	for _, item := range v["assets"].([]any) {
		delete(item.(map[string]any), "storage")
	}
	var out bytes.Buffer
	enc := json.NewEncoder(&out)
	enc.SetEscapeHTML(false)
	if e := enc.Encode(v); e != nil {
		return "", e
	}
	return sha(bytes.TrimSuffix(out.Bytes(), []byte{'\n'})), nil
}
func chosenFile(p string) (*os.File, error) {
	st, e := os.Lstat(p)
	if e != nil {
		return nil, e
	}
	if !st.Mode().IsRegular() {
		return nil, bad("select a regular project file")
	}
	f, e := os.Open(p)
	if e != nil {
		return nil, e
	}
	now, e := f.Stat()
	if e != nil || !os.SameFile(st, now) {
		f.Close()
		return nil, bad("selected file changed")
	}
	return f, nil
}

type selection struct {
	f        *os.File
	snapshot *format.Snapshot
	m        Manifest
	doc      timeline.Document
	original []byte
}

func selectProject(c context.Context, path string) (*selection, error) {
	f, e := chosenFile(path)
	if e != nil {
		return nil, e
	}
	ok := false
	defer func() {
		if !ok {
			f.Close()
		}
	}()
	st, e := f.Stat()
	if e != nil {
		return nil, e
	}
	s, e := format.Open(c, f, st.Size())
	if e != nil {
		return nil, e
	}
	m, e := parseManifest(s.Catalog().Manifest)
	if e != nil {
		return nil, e
	}
	var raw bytes.Buffer
	if e = s.CopyResource(c, m.Documents[0].ID, &raw); e != nil {
		return nil, e
	}
	d, e := timeline.Parse(raw.Bytes())
	if e != nil {
		return nil, e
	}
	if e = sourceCatalog(m, d); e != nil {
		return nil, e
	}
	ok = true
	return &selection{f, s, m, d, raw.Bytes()}, nil
}
func Inspect(c context.Context, path string) (format.Catalog, error) {
	v, e := selectProject(c, path)
	if e != nil {
		return format.Catalog{}, e
	}
	defer v.f.Close()
	return v.snapshot.Catalog(), nil
}
func bounded(root *os.Root, name string, max int64) ([]byte, error) {
	f, e := root.Open(name)
	if e != nil {
		return nil, e
	}
	defer f.Close()
	st, e := f.Stat()
	if e != nil || !st.Mode().IsRegular() || st.Size() > max {
		return nil, bad("bounded ordinary entry required")
	}
	b, e := io.ReadAll(io.LimitReader(f, max+1))
	if e != nil {
		return nil, e
	}
	if int64(len(b)) != st.Size() {
		return nil, bad("entry length changed")
	}
	return b, nil
}
func create(root *os.Root, name string, write func(io.Writer) error) error {
	f, e := root.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if e != nil {
		return e
	}
	e = write(f)
	if e == nil {
		e = f.Sync()
	}
	ce := f.Close()
	if e == nil {
		e = ce
	}
	return e
}
func save(root *os.Root, name string, b []byte) error {
	return create(root, name, func(w io.Writer) error {
		n, e := w.Write(b)
		if e == nil && n != len(b) {
			return io.ErrShortWrite
		}
		return e
	})
}
func isPrivateDir(path string) bool {
	st, e := os.Lstat(path)
	return e == nil && st.IsDir() && (runtime.GOOS == "windows" || st.Mode().Perm()&0077 == 0)
}

// Import creates only a new private workspace. The final import record is the
// completion marker. Incomplete directories after cancellation are deliberately
// left unregistered for explicit review; no automatic recursive deletion.
func Import(c context.Context, selectedPackage, newWorkspace string) (*Workspace, error) {
	if e := c.Err(); e != nil {
		return nil, e
	}
	sel, e := selectProject(c, selectedPackage)
	if e != nil {
		return nil, e
	}
	defer sel.f.Close()
	if newWorkspace == "" {
		return nil, bad("explicit new workspace required")
	}
	p, e := filepath.Abs(newWorkspace)
	if e != nil {
		return nil, e
	}
	if e = c.Err(); e != nil {
		return nil, e
	}
	if e = os.Mkdir(p, 0700); e != nil {
		return nil, e
	}
	root, e := os.OpenRoot(p)
	if e != nil {
		return nil, e
	}
	keep := false
	defer func() {
		if !keep {
			root.Close()
		}
	}()
	if e = root.Mkdir(mediaDir, 0700); e != nil {
		return nil, e
	}
	seen := map[string]bool{}
	for _, a := range sel.m.Assets {
		if e = c.Err(); e != nil {
			return nil, e
		}
		if a.Storage != "embedded" || seen[a.SHA256] {
			continue
		}
		seen[a.SHA256] = true
		if e = create(root, filepath.Join(mediaDir, a.SHA256), func(w io.Writer) error { return sel.snapshot.CopyResource(c, a.ID, w) }); e != nil {
			return nil, e
		}
	}
	mf := sel.snapshot.Catalog().Manifest
	if e = save(root, manifestName, mf); e != nil {
		return nil, e
	}
	if e = save(root, originalDocumentName, sel.original); e != nil {
		return nil, e
	}
	if e = c.Err(); e != nil {
		return nil, e
	}
	j, e := timeline.Init(filepath.Join(p, journalDir), sel.m.ProjectID, sel.doc)
	if e != nil {
		return nil, e
	}
	h := j.Head()
	record := importRecord{1, sha(mf), sel.snapshot.Catalog().LogicalSHA256, h.RevisionID, h.DocumentSHA256}
	w := &Workspace{p, root, sel.m, record, sel.original}
	if e = w.verifyCache(c); e != nil {
		return nil, e
	}
	if e = c.Err(); e != nil {
		return nil, e
	}
	marker, e := json.Marshal(record)
	if e != nil {
		return nil, e
	}
	if e = save(root, metadataName, marker); e != nil {
		return nil, e
	}
	keep = true
	return w, nil
}
func Open(c context.Context, path string) (*Workspace, error) {
	if e := c.Err(); e != nil {
		return nil, e
	}
	if path == "" {
		return nil, bad("explicit workspace required")
	}
	p, e := filepath.Abs(path)
	if e != nil {
		return nil, e
	}
	if !isPrivateDir(p) {
		return nil, bad("select a private workspace")
	}
	root, e := os.OpenRoot(p)
	if e != nil {
		return nil, e
	}
	keep := false
	defer func() {
		if !keep {
			root.Close()
		}
	}()
	raw, e := bounded(root, metadataName, 8192)
	if e != nil {
		return nil, bad("workspace import has not completed")
	}
	var r importRecord
	if e = decode(raw, &r); e != nil || r.Version != 1 {
		return nil, bad("unsupported import record")
	}
	canonical, e := json.Marshal(r)
	if e != nil || !bytes.Equal(canonical, raw) {
		return nil, bad("import record changed")
	}
	mf, e := bounded(root, manifestName, format.MaxManifest)
	if e != nil || sha(mf) != r.ManifestSHA256 {
		return nil, bad("imported manifest changed")
	}
	m, e := parseManifest(mf)
	if e != nil {
		return nil, e
	}
	id, e := logical(mf)
	if e != nil || id != r.LogicalSHA256 {
		return nil, bad("imported logical fingerprint changed")
	}
	original, e := bounded(root, originalDocumentName, format.MaxDocument)
	if e != nil || sha(original) != m.Documents[0].SHA256 || int64(len(original)) != m.Documents[0].Bytes {
		return nil, bad("imported timeline changed")
	}
	doc, e := timeline.Parse(original)
	if e != nil {
		return nil, e
	}
	norm, e := doc.Bytes()
	if e != nil || sha(norm) != r.SeedDocumentSHA256 {
		return nil, bad("seed timeline changed")
	}
	if e = sourceCatalog(m, doc); e != nil {
		return nil, e
	}
	w := &Workspace{p, root, m, r, original}
	if _, e = w.journal(); e != nil {
		return nil, e
	}
	if e = w.verifyCache(c); e != nil {
		return nil, e
	}
	keep = true
	return w, nil
}
func (w *Workspace) Close() error             { return w.root.Close() }
func (w *Workspace) JournalDirectory() string { return filepath.Join(w.path, journalDir) }
func (w *Workspace) journal() (*timeline.Journal, error) {
	j, e := timeline.Open(w.JournalDirectory())
	if e != nil {
		return nil, e
	}
	b, e := bounded(w.root, filepath.Join(journalDir, "commit-00000001.json"), timeline.MaxDocument+4096)
	if e != nil {
		return nil, e
	}
	var seed timeline.Snapshot
	if e = decode(b, &seed); e != nil || seed.Sequence != 1 || seed.ProjectID != w.manifest.ProjectID || seed.RevisionID != w.record.SeedRevisionID || seed.DocumentSHA256 != w.record.SeedDocumentSHA256 || sha(seed.Timeline) != w.record.SeedDocumentSHA256 || j.Head().ProjectID != w.manifest.ProjectID {
		return nil, bad("journal is not the imported project's working history")
	}
	return j, nil
}

type contextReader struct {
	context.Context
	r io.Reader
}

func (r contextReader) Read(b []byte) (int, error) {
	if e := r.Err(); e != nil {
		return 0, e
	}
	return r.r.Read(b)
}
func (w *Workspace) find(id string) (Asset, error) {
	for _, a := range w.manifest.Assets {
		if a.ID == id {
			return a, nil
		}
	}
	return Asset{}, bad("unknown project original")
}
func (w *Workspace) openOriginal(a Asset) (*os.File, error) {
	if a.Storage == "missing" {
		return nil, format.ErrMissing
	}
	f, e := w.root.Open(filepath.Join(mediaDir, a.SHA256))
	if e != nil {
		return nil, e
	}
	st, e := f.Stat()
	if e != nil || !st.Mode().IsRegular() || st.Size() != a.Bytes {
		f.Close()
		return nil, bad("declared original unavailable or wrong size")
	}
	return f, nil
}
func (w *Workspace) copy(c context.Context, a Asset, out io.Writer) error {
	if e := c.Err(); e != nil {
		return e
	}
	f, e := w.openOriginal(a)
	if e != nil {
		return e
	}
	defer f.Close()
	h := sha256.New()
	n, e := io.CopyBuffer(io.MultiWriter(out, h), contextReader{c, f}, make([]byte, 64<<10))
	if e != nil {
		return e
	}
	if n != a.Bytes || hex.EncodeToString(h.Sum(nil)) != a.SHA256 {
		return bad("declared original bytes differ")
	}
	return c.Err()
}
func (w *Workspace) CopyOriginal(c context.Context, id string, privateWriter io.Writer) error {
	if privateWriter == nil {
		return bad("explicit output stream required")
	}
	a, e := w.find(id)
	if e != nil {
		return e
	}
	return w.copy(c, a, privateWriter)
}
func (w *Workspace) verifyCache(c context.Context) error {
	seen := map[string]bool{}
	for _, a := range w.manifest.Assets {
		if a.Storage == "missing" || seen[a.SHA256] {
			continue
		}
		seen[a.SHA256] = true
		if e := w.copy(c, a, io.Discard); e != nil {
			return e
		}
	}
	return c.Err()
}
func (w *Workspace) head() (timeline.Snapshot, timeline.Document, error) {
	j, e := w.journal()
	if e != nil {
		return timeline.Snapshot{}, timeline.Document{}, e
	}
	h := j.Head()
	d, e := timeline.Parse(h.Timeline)
	if e != nil {
		return h, d, e
	}
	original, e := timeline.Parse(w.original)
	if e != nil || !sameSources(original, d) {
		return h, d, bad("original stream declarations differ")
	}
	if e = sourceCatalog(w.manifest, d); e != nil {
		return h, d, e
	}
	return h, d, nil
}
func (w *Workspace) portable(h timeline.Snapshot) (string, []string, []byte, error) {
	if h.Sequence == 1 {
		if h.RevisionID != w.record.SeedRevisionID || h.DocumentSHA256 != w.record.SeedDocumentSHA256 {
			return "", nil, nil, bad("seed changed")
		}
		return w.manifest.RevisionID, append([]string{}, w.manifest.Parents...), append([]byte(nil), w.original...), nil
	}
	if len(h.Parents) != 1 || h.ProjectID != w.manifest.ProjectID {
		return "", nil, nil, bad("invalid working revision")
	}
	parents := append([]string{}, h.Parents...)
	if parents[0] == w.record.SeedRevisionID {
		parents[0] = w.manifest.RevisionID
	}
	return h.RevisionID, parents, append([]byte(nil), h.Timeline...), nil
}
func (w *Workspace) Status(c context.Context) (Status, error) {
	if e := w.verifyCache(c); e != nil {
		return Status{}, e
	}
	h, d, e := w.head()
	if e != nil {
		return Status{}, e
	}
	rid, parents, _, e := w.portable(h)
	if e != nil {
		return Status{}, e
	}
	used := map[string]bool{}
	for _, clip := range d.Clips {
		used[clip.AssetID] = true
	}
	if d.Voiceover != nil {
		used[d.Voiceover.AssetID] = true
	}
	missing, missingUsed := []string{}, []string{}
	for _, a := range w.manifest.Assets {
		if a.Storage == "missing" {
			missing = append(missing, a.ID)
			if used[a.ID] {
				missingUsed = append(missingUsed, a.ID)
			}
		}
	}
	sort.Strings(missing)
	sort.Strings(missingUsed)
	return Status{w.manifest.ProjectID, rid, parents, w.manifest.Title, h.Sequence, h.RevisionID, missing, missingUsed, len(missingUsed) > 0, true, append([]Asset{}, w.manifest.Assets...), w.record.LogicalSHA256}, nil
}
func (w *Workspace) Apply(edit func(*timeline.Document) error) error {
	if edit == nil {
		return bad("explicit edit required")
	}
	j, e := w.journal()
	if e != nil {
		return e
	}
	before, e := timeline.Parse(w.original)
	if e != nil {
		return e
	}
	return j.Apply(func(d *timeline.Document) error {
		if e := edit(d); e != nil {
			return e
		}
		if !sameSources(before, *d) {
			return bad("selected original declarations are immutable")
		}
		return sourceCatalog(w.manifest, *d)
	})
}
func (w *Workspace) Pack(c context.Context, approvedNewPath string) (format.Catalog, error) {
	if e := w.verifyCache(c); e != nil {
		return format.Catalog{}, e
	}
	h, _, e := w.head()
	if e != nil {
		return format.Catalog{}, e
	}
	rev, parents, doc, e := w.portable(h)
	if e != nil {
		return format.Catalog{}, e
	}
	if approvedNewPath == "" {
		return format.Catalog{}, bad("explicit output path required")
	}
	p, e := filepath.Abs(approvedNewPath)
	if e != nil {
		return format.Catalog{}, e
	}
	// Workspace is app-private; ordinary exported files go elsewhere.
	targetDir, e := filepath.EvalSymlinks(filepath.Dir(p))
	if e != nil {
		return format.Catalog{}, e
	}
	work, e := filepath.EvalSymlinks(w.path)
	if e != nil {
		return format.Catalog{}, e
	}
	rel, e := filepath.Rel(work, targetDir)
	if e == nil && (rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)))) {
		return format.Catalog{}, bad("choose output outside working workspace")
	}
	m := w.manifest
	m.RevisionID = rev
	m.Parents = parents
	m.Documents = append([]Descriptor{}, m.Documents...)
	m.Documents[0].SHA256 = sha(doc)
	m.Documents[0].Bytes = int64(len(doc))
	raw, e := json.Marshal(m)
	if e != nil {
		return format.Catalog{}, e
	}
	selected := func(c context.Context, r format.Resource) (io.ReadCloser, error) {
		if e := c.Err(); e != nil {
			return nil, e
		}
		if r.Document {
			if r.ID != m.Documents[0].ID {
				return nil, bad("unexpected timeline ID")
			}
			return io.NopCloser(bytes.NewReader(doc)), nil
		}
		a, e := w.find(r.ID)
		if e != nil {
			return nil, e
		}
		return w.openOriginal(a)
	}
	out, e := format.WriteNew(c, p, raw, selected)
	if e != nil {
		return format.Catalog{}, e
	}
	return out, nil
}
