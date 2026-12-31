// CUT's development host owns a private local receipt store outside the
// portable timeline. Files selected by a person are copied, never modified.
package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/geminert6-art/cut/bundle"
	captionstore "github.com/geminert6-art/cut/captions/store"
	"github.com/geminert6-art/cut/timeline"
)

const maxUpload int64 = 256 << 20
const maxProjectBytes int64 = 1 << 30
const maxProjects = 32
const maxReceipt = 1 << 20
const maxPreview int64 = 256 << 20
const workspaceMarker = "CUT local private development workspace v1\n"

var assetID = regexp.MustCompile("^[0-9a-f]{8}-[0-9a-f]{4}-[1-8][0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$")
var hexDigest = regexp.MustCompile("^[0-9a-f]{64}$")

func token() (string, error) {
	var b [32]byte
	_, e := rand.Read(b[:])
	return base64.RawURLEncoding.EncodeToString(b[:]), e
}
func digestBytes(b []byte) string { h := sha256.Sum256(b); return hex.EncodeToString(h[:]) }
func ordinaryDir(p string) error {
	i, e := os.Lstat(p)
	if e != nil {
		return e
	}
	if !i.IsDir() || i.Mode()&os.ModeSymlink != 0 {
		return errors.New("ordinary private directory required")
	}
	if runtime.GOOS != "windows" && i.Mode().Perm()&0077 != 0 {
		return errors.New("workspace must be private (0700)")
	}
	return nil
}
func openOrdinary(p string, limit int64) (*os.File, os.FileInfo, error) {
	i, e := os.Lstat(p)
	if e != nil {
		return nil, nil, e
	}
	if !i.Mode().IsRegular() || i.Size() < 0 || i.Size() > limit {
		return nil, nil, errors.New("bounded ordinary file required")
	}
	f, e := os.Open(p)
	if e != nil {
		return nil, nil, e
	}
	s, e := f.Stat()
	if e != nil || !os.SameFile(i, s) || s.Size() != i.Size() {
		f.Close()
		return nil, nil, errors.New("file identity changed")
	}
	return f, s, nil
}
func readFileBounded(p string, limit int64) ([]byte, error) {
	f, i, e := openOrdinary(p, limit)
	if e != nil {
		return nil, e
	}
	defer f.Close()
	b, e := io.ReadAll(io.LimitReader(f, limit+1))
	if e != nil || int64(len(b)) != i.Size() || int64(len(b)) > limit {
		return nil, errors.New("file length changed")
	}
	return b, nil
}
func hashFile(p string, limit int64) (string, os.FileInfo, error) {
	f, i, e := openOrdinary(p, limit)
	if e != nil {
		return "", nil, e
	}
	defer f.Close()
	h := sha256.New()
	n, e := io.Copy(h, io.LimitReader(f, limit+1))
	if e != nil || n != i.Size() || n > limit {
		return "", nil, errors.New("file length changed")
	}
	after, e := f.Stat()
	if e != nil || !os.SameFile(after, i) || after.Size() != i.Size() || !after.ModTime().Equal(i.ModTime()) {
		return "", nil, errors.New("file changed while hashing")
	}
	return hex.EncodeToString(h.Sum(nil)), i, nil
}
func writeNew(p string, b []byte) error {
	f, e := os.OpenFile(p, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if e != nil {
		return e
	}
	defer f.Close()
	if _, e = f.Write(b); e != nil {
		return e
	}
	if e = f.Sync(); e != nil {
		return e
	}
	return f.Close()
}
func syncDir(p string) error {
	if runtime.GOOS == "windows" {
		return nil
	}
	f, e := os.Open(p)
	if e != nil {
		return e
	}
	defer f.Close()
	return f.Sync()
}
func jsonBytes(v any) ([]byte, error) { return json.Marshal(v) }
func strictStruct(b []byte, v any) error {
	d := json.NewDecoder(bytes.NewReader(b))
	d.DisallowUnknownFields()
	if e := d.Decode(v); e != nil {
		return e
	}
	var x any
	if e := d.Decode(&x); e != io.EOF {
		return errors.New("trailing record")
	}
	return nil
}
func emptyDocument() timeline.Document {
	return timeline.Document{SchemaMajor: 1, Profile: timeline.Profile, FrameRate: timeline.Time{Numerator: 30, Denominator: 1}, Width: 1280, Height: 720, SampleRate: 48000, Sources: []timeline.Source{}, Clips: []timeline.Clip{}}
}
func label(s string) string {
	// Browser-provided filename is display text only; never preserve a path.
	s = strings.ReplaceAll(s, "\\", "/")
	if i := strings.LastIndex(s, "/"); i >= 0 {
		s = s[i+1:]
	}
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.In(r, unicode.Cf) || r == utf8.RuneError {
			return -1
		}
		return r
	}, s)
	s = strings.TrimSpace(s)
	if !utf8.ValidString(s) {
		return "Untitled"
	}
	r := []rune(s)
	if len(r) > 100 {
		s = string(r[:100])
	}
	for len(s) > 256 {
		_, n := utf8.DecodeLastRuneInString(s)
		s = s[:len(s)-n]
	}
	if s == "" || s == "." || s == ".." {
		return "Untitled"
	}
	return s
}

type projectMeta struct {
	ID                 string `json:"projectId"`
	Title              string `json:"title"`
	WorkspaceID        string `json:"workspaceId,omitempty"`
	Imported           bool   `json:"imported,omitempty"`
	PortableRevisionID string `json:"portableRevisionId,omitempty"`
	LogicalSHA         string `json:"logicalSha256,omitempty"`
}

func (m projectMeta) slot() string {
	if m.WorkspaceID != "" {
		return m.WorkspaceID
	}
	return m.ID
}
func (m projectMeta) valid(slot string) bool {
	return assetID.MatchString(m.ID) && m.slot() == slot && assetID.MatchString(slot) && label(m.Title) == m.Title && ((m.Imported && assetID.MatchString(m.PortableRevisionID) && hexDigest.MatchString(m.LogicalSHA)) || (!m.Imported && m.ID == slot && m.PortableRevisionID == "" && m.LogicalSHA == ""))
}

type projectSummary struct {
	ProjectID   string `json:"projectId"`
	WorkspaceID string `json:"workspaceId"`
	Title       string `json:"title"`
	RevisionID  string `json:"revisionId"`
	Imported    bool   `json:"imported"`
}
type preservedInput struct {
	Bytes        int64  `json:"bytes"`
	SHA256       string `json:"sha256"`
	ColorAssumed bool   `json:"colorAssumed"`
}
type receipt struct {
	ID            string          `json:"assetId"`
	Label         string          `json:"label"`
	Bytes         int64           `json:"bytes"`
	SHA256        string          `json:"sha256"`
	PreviewBytes  int64           `json:"previewBytes"`
	PreviewSHA256 string          `json:"previewSha256"`
	Source        timeline.Source `json:"source"`
	Preserved     *preservedInput `json:"preservedInput,omitempty"`
}
type assetRecord struct {
	Receipt                   receipt
	Dir                       string
	OriginalInfo, PreviewInfo os.FileInfo
	Available                 bool
}

func (a *assetRecord) originalPath() string { return filepath.Join(a.Dir, "original.media") }
func previewName(src timeline.Source) string {
	if src.Video == nil {
		return "preview.wav"
	}
	return "preview.mp4"
}
func (a *assetRecord) previewPath() string {
	return filepath.Join(a.Dir, previewName(a.Receipt.Source))
}
func (a *assetRecord) matches(src timeline.Source) bool {
	return a != nil && a.Available && reflect.DeepEqual(a.Receipt.Source, src)
}
func (a *assetRecord) verifiedOpen(preview bool) (*os.File, os.FileInfo, error) {
	if a == nil || !a.Available {
		return nil, nil, errors.New("asset unavailable")
	}
	p, limit, old := a.originalPath(), maxUpload, a.OriginalInfo
	if preview {
		p, limit, old = a.previewPath(), maxPreview, a.PreviewInfo
	}
	f, i, e := openOrdinary(p, limit)
	if e != nil {
		return nil, nil, e
	}
	if old == nil || !os.SameFile(i, old) || i.Size() != old.Size() || !i.ModTime().Equal(old.ModTime()) {
		f.Close()
		return nil, nil, errors.New("asset changed; reopen and verify")
	}
	return f, i, nil
}
func validReceipt(r receipt) bool {
	if !assetID.MatchString(r.ID) || r.Source.AssetID != r.ID || label(r.Label) != r.Label || r.Bytes < 1 || r.Bytes > maxUpload || r.PreviewBytes < 1 || r.PreviewBytes > maxPreview || !hexDigest.MatchString(r.SHA256) || !hexDigest.MatchString(r.PreviewSHA256) {
		return false
	}
	if r.Preserved != nil && (r.Preserved.Bytes < 1 || r.Preserved.Bytes > maxUpload || !hexDigest.MatchString(r.Preserved.SHA256)) {
		return false
	}
	d := emptyDocument()
	d.Sources = []timeline.Source{r.Source}
	return d.Validate() == nil
}
func loadAsset(dir, id string) (*assetRecord, error) {
	if !assetID.MatchString(id) || ordinaryDir(dir) != nil {
		return nil, errors.New("invalid private asset directory")
	}
	b, e := readFileBounded(filepath.Join(dir, "receipt.json"), maxReceipt)
	if e != nil {
		return nil, e
	}
	var r receipt
	if e = strictStruct(b, &r); e != nil || r.ID != id || !validReceipt(r) {
		return nil, errors.New("invalid private receipt")
	}
	a := &assetRecord{Receipt: r, Dir: dir}
	h, i, e := hashFile(a.originalPath(), maxUpload)
	if e != nil || h != r.SHA256 || i.Size() != r.Bytes {
		return a, nil
	}
	q, j, e := hashFile(a.previewPath(), maxPreview)
	if e != nil || q != r.PreviewSHA256 || j.Size() != r.PreviewBytes {
		return a, nil
	}
	if r.Preserved != nil {
		ph, pi, pe := hashFile(filepath.Join(dir, "input.original"), maxUpload)
		if pe != nil || ph != r.Preserved.SHA256 || pi.Size() != r.Preserved.Bytes {
			return a, nil
		}
	}
	a.OriginalInfo, a.PreviewInfo, a.Available = i, j, true
	return a, nil
}

type project struct {
	Meta           projectMeta
	Dir            string
	J              *timeline.Journal
	Records        map[string]*assetRecord
	Undo, Redo     int
	ImportedAssets []bundle.Asset
	Caption        *captionstore.Journal
}

func (p *project) assetsDir() string { return filepath.Join(p.Dir, "assets") }
func (p *project) summary() projectSummary {
	return projectSummary{ProjectID: p.Meta.ID, WorkspaceID: p.Meta.slot(), Title: p.Meta.Title, RevisionID: p.J.Head().RevisionID, Imported: p.Meta.Imported}
}
func (p *project) document() (timeline.Document, error) { return p.J.Document() }
func (p *project) bytesUsed() int64 {
	var n int64
	for _, a := range p.Records {
		n += a.Receipt.Bytes
		if a.Receipt.Preserved != nil {
			n += a.Receipt.Preserved.Bytes
		}
	}
	return n
}
func history(j *timeline.Journal, dir string) (u, r int, e error) {
	for n := 1; n <= j.Head().Sequence; n++ {
		b, x := readFileBounded(filepath.Join(dir, fmt.Sprintf("commit-%08d.json", n)), timeline.MaxDocument+4096)
		if x != nil {
			return 0, 0, x
		}
		var s struct {
			Sequence int    `json:"sequence"`
			Action   string `json:"action"`
		}
		if x = json.Unmarshal(b, &s); x != nil || s.Sequence != n {
			return 0, 0, errors.New("invalid history")
		}
		switch s.Action {
		case "init":
			if n != 1 {
				return 0, 0, errors.New("invalid history")
			}
		case "edit":
			u++
			r = 0
		case "undo":
			u--
			r++
		case "redo":
			u++
			r--
		default:
			return 0, 0, errors.New("invalid history")
		}
		if u < 0 || r < 0 {
			return 0, 0, errors.New("invalid history")
		}
	}
	return
}
func (p *project) after(before int, action string) {
	if p.J.Head().Sequence <= before {
		return
	}
	switch action {
	case "undo":
		p.Undo--
		p.Redo++
	case "redo":
		p.Redo--
		p.Undo++
	default:
		p.Undo++
		p.Redo = 0
	}
}
func openProject(dir, id string) (*project, error) {
	if !assetID.MatchString(id) || ordinaryDir(dir) != nil || ordinaryDir(filepath.Join(dir, "assets")) != nil {
		return nil, errors.New("invalid local project")
	}
	b, e := readFileBounded(filepath.Join(dir, "project.json"), 8192)
	if e != nil {
		return nil, e
	}
	var meta projectMeta
	if e = strictStruct(b, &meta); e != nil || !meta.valid(id) {
		return nil, errors.New("invalid local project metadata")
	}
	jd := filepath.Join(dir, "journal")
	var imported []bundle.Asset
	if meta.Imported {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
		defer cancel()
		w, e := bundle.Open(ctx, filepath.Join(dir, "bundle"))
		if e != nil {
			return nil, e
		}
		defer w.Close()
		status, e := w.Status(ctx)
		if e != nil || status.ProjectID != meta.ID || status.ImportedLogicalSHA256 != meta.LogicalSHA {
			return nil, errors.New("imported bundle receipt could not verify")
		}
		jd = w.JournalDirectory()
		imported = status.Assets
	}
	j, e := timeline.Open(jd)
	if e != nil || j.Head().ProjectID != meta.ID {
		return nil, errors.New("could not verify project journal")
	}
	u, r, e := history(j, jd)
	if e != nil {
		return nil, e
	}
	p := &project{Meta: meta, Dir: dir, J: j, Records: map[string]*assetRecord{}, Undo: u, Redo: r, ImportedAssets: imported}
	listed, e := os.ReadDir(p.assetsDir())
	if e != nil {
		return nil, e
	}
	if len(listed) > timeline.MaxSources*2 {
		return nil, errors.New("private asset count cap")
	}
	for _, ent := range listed {
		if !assetID.MatchString(ent.Name()) {
			continue
		}
		a, e := loadAsset(filepath.Join(p.assetsDir(), ent.Name()), ent.Name())
		if e != nil {
			continue
		}
		if len(p.Records) >= timeline.MaxSources {
			return nil, errors.New("asset count cap")
		}
		p.Records[ent.Name()] = a
	}
	if p.bytesUsed() > maxProjectBytes {
		return nil, errors.New("private project exceeds bytes cap")
	}
	return p, nil
}

type store struct {
	Root, Lock string
	lockInfo   os.FileInfo
}

func openStore(root string) (*store, bool, error) {
	a, e := filepath.Abs(root)
	if e != nil {
		return nil, false, e
	}
	fresh := false
	if _, e = os.Lstat(a); errors.Is(e, os.ErrNotExist) {
		if e = os.Mkdir(a, 0700); e != nil {
			return nil, false, e
		}
		fresh = true
		if e = writeNew(filepath.Join(a, "WORKSPACE"), []byte(workspaceMarker)); e != nil {
			return nil, false, e
		}
		if e = os.Mkdir(filepath.Join(a, "projects"), 0700); e != nil {
			return nil, false, e
		}
		if e = syncDir(a); e != nil {
			return nil, false, e
		}
	} else if e != nil {
		return nil, false, e
	}
	if e = ordinaryDir(a); e != nil {
		return nil, false, e
	}
	if e = ordinaryDir(filepath.Join(a, "projects")); e != nil {
		return nil, false, e
	}
	b, e := readFileBounded(filepath.Join(a, "WORKSPACE"), 128)
	if e != nil || string(b) != workspaceMarker {
		return nil, false, errors.New("choose a CUT private workspace")
	}
	lock := filepath.Join(a, ".active-host")
	if e = writeNew(lock, []byte("CUT local host is running\n")); e != nil {
		return nil, false, errors.New("workspace already in use or previous host stopped without releasing lock; choose another workspace or inspect it before recovery")
	}
	i, e := os.Lstat(lock)
	if e != nil {
		return nil, false, e
	}
	return &store{a, lock, i}, fresh, nil
}
func (s *store) close() {
	if s == nil {
		return
	}
	i, e := os.Lstat(s.Lock)
	if e == nil && os.SameFile(i, s.lockInfo) {
		_ = os.Remove(s.Lock)
	}
}
func (s *store) projectIDs() ([]string, error) {
	d := filepath.Join(s.Root, "projects")
	if e := ordinaryDir(d); e != nil {
		return nil, e
	}
	list, e := os.ReadDir(d)
	if e != nil {
		return nil, e
	}
	if len(list) > maxProjects {
		return nil, errors.New("local project limit")
	}
	ids := []string{}
	for _, a := range list {
		if assetID.MatchString(a.Name()) && a.IsDir() {
			ids = append(ids, a.Name())
		}
	}
	sort.Strings(ids)
	return ids, nil
}
func (s *store) open(id string) (*project, error) {
	if !assetID.MatchString(id) {
		return nil, errors.New("invalid project ID")
	}
	return openProject(filepath.Join(s.Root, "projects", id), id)
}
func (s *store) create(title string) (*project, error) {
	ids, e := s.projectIDs()
	if e != nil {
		return nil, e
	}
	if len(ids) >= maxProjects {
		return nil, errors.New("local project limit")
	}
	id, e := timeline.NewID()
	if e != nil {
		return nil, e
	}
	dir := filepath.Join(s.Root, "projects", id)
	if e = os.Mkdir(dir, 0700); e != nil {
		return nil, e
	}
	// Incomplete, unreferenced private init directories are preserved on failure
	// rather than deleting a potentially competing project.
	if e = os.Mkdir(filepath.Join(dir, "assets"), 0700); e != nil {
		return nil, e
	}
	m := projectMeta{ID: id, Title: label(title), WorkspaceID: id}
	b, e := jsonBytes(m)
	if e != nil {
		return nil, e
	}
	if e = writeNew(filepath.Join(dir, "project.json"), b); e != nil {
		return nil, e
	}
	j, e := timeline.Init(filepath.Join(dir, "journal"), id, emptyDocument())
	if e != nil {
		return nil, e
	}
	if e = syncDir(dir); e != nil {
		return nil, e
	}
	return &project{Meta: m, Dir: dir, J: j, Records: map[string]*assetRecord{}}, nil
}
func (s *store) active() (*project, error) {
	b, e := readFileBounded(filepath.Join(s.Root, "active"), 64)
	if e == nil && assetID.MatchString(strings.TrimSpace(string(b))) {
		return s.open(strings.TrimSpace(string(b)))
	}
	if e != nil && !errors.Is(e, os.ErrNotExist) {
		return nil, e
	}
	ids, e := s.projectIDs()
	if e != nil {
		return nil, e
	}
	if len(ids) == 0 {
		return s.create("Untitled project")
	}
	return s.open(ids[0])
}
func (s *store) selectProject(p *project) error {
	// Mutable selection receipt is only a launcher convenience; actual saved
	// edits are independently immutable journals. No existing project is replaced.
	old := filepath.Join(s.Root, "active")
	if i, e := os.Lstat(old); e == nil && !i.Mode().IsRegular() {
		return errors.New("invalid active selection")
	} else if e != nil && !errors.Is(e, os.ErrNotExist) {
		return e
	}
	f, e := os.CreateTemp(s.Root, ".selection-")
	if e != nil {
		return e
	}
	tmp := f.Name()
	defer os.Remove(tmp)
	if _, e = f.WriteString(p.Meta.slot() + "\n"); e != nil {
		f.Close()
		return e
	}
	if e = f.Sync(); e != nil {
		f.Close()
		return e
	}
	if e = f.Close(); e != nil {
		return e
	}
	if e = os.Rename(tmp, old); e != nil {
		return e
	}
	return syncDir(s.Root)
}
func (s *store) list(current *project) ([]projectSummary, error) {
	ids, e := s.projectIDs()
	if e != nil {
		return nil, e
	}
	out := []projectSummary{}
	for _, id := range ids {
		if current != nil && current.Meta.slot() == id {
			out = append(out, current.summary())
			continue
		}
		b, e := readFileBounded(filepath.Join(s.Root, "projects", id, "project.json"), 8192)
		if e != nil {
			continue
		}
		var m projectMeta
		if strictStruct(b, &m) != nil || !m.valid(id) {
			continue
		}
		jd := filepath.Join(s.Root, "projects", id, "journal")
		if m.Imported {
			jd = filepath.Join(s.Root, "projects", id, "bundle", "journal")
		}
		j, e := timeline.Open(jd)
		if e != nil {
			continue
		}
		out = append(out, projectSummary{ProjectID: m.ID, WorkspaceID: m.slot(), Title: m.Title, RevisionID: j.Head().RevisionID, Imported: m.Imported})
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].Title < out[j].Title || out[i].Title == out[j].Title && out[i].ProjectID < out[j].ProjectID
	})
	return out, nil
}

// publishAsset claims a fresh UUID directory with exclusive mkdir, links each
// already-fsynced verified staging file and only then commits the document.
// A failed commit never alters previous asset bytes or the old visible head.
func (p *project) publishAsset(stage string, r receipt) (*assetRecord, error) {
	add := r.Bytes
	if r.Preserved != nil {
		add += r.Preserved.Bytes
	}
	if len(p.Records) >= timeline.MaxSources || p.bytesUsed()+add > maxProjectBytes || !validReceipt(r) {
		return nil, errors.New("project asset limit or invalid receipt")
	}
	dest := filepath.Join(p.assetsDir(), r.ID)
	if e := os.Mkdir(dest, 0700); e != nil {
		return nil, e
	}
	claimed, e := os.Lstat(dest)
	if e != nil {
		return nil, e
	}
	ok := false
	// Only this fresh owned destination can be removed on failure. The source
	// upload was already isolated and the previous journal has not changed.
	defer func() {
		if !ok {
			if current, x := os.Lstat(dest); x == nil && os.SameFile(claimed, current) {
				_ = os.RemoveAll(dest)
			}
		}
	}()
	rb, e := jsonBytes(r)
	if e != nil {
		return nil, e
	}
	if e = writeNew(filepath.Join(stage, "receipt.json"), rb); e != nil {
		return nil, e
	}
	names := []string{"original.media", previewName(r.Source), "receipt.json"}
	if r.Preserved != nil {
		names = append(names, "input.original")
	}
	for _, name := range names {
		if e = os.Link(filepath.Join(stage, name), filepath.Join(dest, name)); e != nil {
			return nil, e
		}
	}
	if e = syncDir(dest); e != nil {
		return nil, e
	}
	if e = syncDir(p.assetsDir()); e != nil {
		return nil, e
	}
	a, e := loadAsset(dest, r.ID)
	if e != nil || !a.Available {
		return nil, errors.New("published asset did not verify")
	}
	ok = true
	p.Records[r.ID] = a
	return a, nil
}
func (p *project) addAsset(stage string, r receipt, appendClip bool) error {
	a, e := p.publishAsset(stage, r)
	if e != nil {
		return e
	}
	before := p.J.Head().Sequence
	e = p.J.Apply(func(d *timeline.Document) error {
		d.Sources = append(d.Sources, r.Source)
		if appendClip {
			if r.Source.Video == nil {
				return errors.New("selected asset has no video")
			}
			id, e := timeline.NewID()
			if e != nil {
				return e
			}
			d.Clips = append(d.Clips, timeline.Clip{ID: id, AssetID: r.ID, Start: timeline.Time{Numerator: 0, Denominator: 1}, End: r.Source.Video.Duration})
		}
		return nil
	})
	p.after(before, "edit")
	if e != nil && p.J.Head().Sequence == before {
		// Preserve this unreferenced verified local receipt. A failed edit
		// must not delete media, including a path another process changed.
		_ = a
	}
	return e
}
