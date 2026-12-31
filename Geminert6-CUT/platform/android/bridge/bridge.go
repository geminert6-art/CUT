// Package cutnative is a gomobile-facing private storage/portable editing broker.
// Only the native Activity invokes it. It never receives paths from a project.
package cutnative

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"sync"
	"unicode"

	"github.com/geminert6-art/cut/bundle"
	"github.com/geminert6-art/cut/timeline"
)

const maxAsset int64 = 256 << 20
const maxWorkspace int64 = 500 << 20
const maxPackage int64 = 512 << 20
const maxProjects = 24
const maxFrames = 3600 // native decoder qualification profile, 120 seconds per source/output
var idPattern = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[1-8][0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)
var digestPattern = regexp.MustCompile(`^[0-9a-f]{64}$`)
var bad = errors.New("unsafe or unavailable private CUT entry")

// Store and Project are serialized by the Activity's single work queue. The
// mutex also prevents two callers from committing the same private capture.
type Store struct {
	mu   sync.Mutex
	root string
}
type Project struct {
	store        *Store
	localID, dir string
	meta         metadata
}
type metadata struct {
	Title      string `json:"title"`
	DocumentID string `json:"documentId"`
	Imported   bool   `json:"imported"`
}
type receipt struct {
	Asset  bundle.Asset    `json:"asset"`
	Source timeline.Source `json:"source"`
}
type summary struct {
	ID       string `json:"id"`
	Title    string `json:"title"`
	Imported bool   `json:"imported"`
}
type projectState struct {
	ID       string            `json:"id"`
	Title    string            `json:"title"`
	Imported bool              `json:"imported"`
	Revision string            `json:"revision"`
	Document timeline.Document `json:"document"`
	Assets   []bundle.Asset    `json:"assets"`
	Missing  []string          `json:"missing"`
}

// probe is produced by a complete native decoder run, never by a portable file.
// Every video sample has a proven zero-origin, 30 fps presentation index; the
// normalized tick base is 1/30. Audio must be decoded mono/stereo 48 kHz PCM.
type probe struct {
	ID                 string `json:"assetId"`
	Width              int    `json:"width"`
	Height             int    `json:"height"`
	VideoStream        int    `json:"videoStream"`
	Frames             int64  `json:"frames"`
	AudioStream        int    `json:"audioStream"`
	AudioChannels      int    `json:"audioChannels"`
	AudioSamples       int64  `json:"audioSamples"`
	AudioCodec         string `json:"audioCodec"`
	AudioOffsetSamples int64  `json:"audioOffsetSamples"`
}

func privateDir(p string) error {
	st, e := os.Lstat(p)
	if e != nil {
		return e
	}
	if !st.IsDir() || st.Mode().Perm()&0077 != 0 {
		return bad
	}
	return nil
}
func ensureDir(p string) error {
	if e := os.Mkdir(p, 0700); e != nil && !os.IsExist(e) {
		return e
	}
	return privateDir(p)
}
func OpenStore(dir string) (*Store, error) {
	if !filepath.IsAbs(dir) || filepath.Clean(dir) != dir || filepath.Dir(dir) == dir {
		return nil, bad
	}
	if e := ensureDir(dir); e != nil {
		return nil, e
	}
	for _, folder := range []string{"projects", "stage"} {
		if e := ensureDir(filepath.Join(dir, folder)); e != nil {
			return nil, e
		}
	}
	return &Store{root: dir}, nil
}
func encode(v any) (string, error) { b, e := json.Marshal(v); return string(b), e }
func readJSON(p string, limit int64, v any) error {
	f, st, e := ordinary(p, limit)
	if e != nil {
		return e
	}
	defer f.Close()
	raw, e := io.ReadAll(io.LimitReader(f, st.Size()+1))
	if e != nil || int64(len(raw)) != st.Size() {
		return bad
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if e = d.Decode(v); e != nil {
		return e
	}
	if e = d.Decode(new(any)); e != io.EOF {
		return bad
	}
	canonical, e := json.Marshal(v)
	if e != nil || !bytes.Equal(canonical, raw) {
		return bad
	}
	return nil
}
func parseJSON(s string, max int, v any) error {
	if len(s) > max {
		return bad
	}
	d := json.NewDecoder(strings.NewReader(s))
	d.DisallowUnknownFields()
	if e := d.Decode(v); e != nil {
		return e
	}
	if e := d.Decode(new(any)); e != io.EOF {
		return bad
	}
	return nil
}
func writeJSON(p string, v any) error {
	b, e := json.Marshal(v)
	if e != nil {
		return e
	}
	f, e := os.OpenFile(p, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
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
	if e = f.Close(); e != nil {
		return e
	}
	return syncDirectory(filepath.Dir(p))
}
func syncDirectory(dir string) error {
	f, e := os.Open(dir)
	if e != nil {
		return e
	}
	defer f.Close()
	return f.Sync()
}
func ordinary(p string, limit int64) (*os.File, os.FileInfo, error) {
	before, e := os.Lstat(p)
	if e != nil {
		return nil, nil, e
	}
	if !before.Mode().IsRegular() || before.Size() < 1 || before.Size() > limit {
		return nil, nil, bad
	}
	f, e := os.Open(p)
	if e != nil {
		return nil, nil, e
	}
	after, e := f.Stat()
	if e != nil || !os.SameFile(before, after) || before.Size() != after.Size() {
		f.Close()
		return nil, nil, bad
	}
	return f, after, nil
}
func hashed(p string, limit int64) (string, int64, error) {
	f, s, e := ordinary(p, limit)
	if e != nil {
		return "", 0, e
	}
	defer f.Close()
	h := sha256.New()
	n, e := io.Copy(h, io.LimitReader(f, limit+1))
	if e != nil || n != s.Size() || n > limit {
		return "", 0, bad
	}
	after, e := f.Stat()
	if e != nil || !os.SameFile(s, after) || s.Size() != after.Size() || !s.ModTime().Equal(after.ModTime()) {
		return "", 0, bad
	}
	return hex.EncodeToString(h.Sum(nil)), n, nil
}
func safeLabel(s string) string {
	r := []rune(strings.TrimSpace(s))
	if len(r) > 80 {
		r = r[:80]
	}
	s = strings.Map(func(x rune) rune {
		if unicode.IsControl(x) || unicode.In(x, unicode.Cf) || x == '/' || x == '\\' || x == '\uFFFD' {
			return -1
		}
		return x
	}, string(r))
	s = strings.TrimSpace(s)
	for len(s) > 256 {
		r := []rune(s)
		s = string(r[:len(r)-1])
	}
	if s == "" || s == "." || s == ".." {
		return "Untitled"
	}
	return s
}
func empty() timeline.Document {
	return timeline.Document{SchemaMajor: 1, Profile: timeline.Profile, FrameRate: timeline.Time{Numerator: 30, Denominator: 1}, Width: 1280, Height: 720, SampleRate: 48000, Sources: []timeline.Source{}, Clips: []timeline.Clip{}}
}

// MakeStage is called only after a user authorizes a picker/import or export.
// Input stages are created empty by the app. Output names do not exist yet.
func (s *Store) MakeStage(output bool) (string, error) {
	if !s.valid() {
		return "", bad
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	id, e := timeline.NewID()
	if e != nil {
		return "", e
	}
	p := filepath.Join(s.root, "stage", id)
	if !output {
		f, e := os.OpenFile(p, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if e != nil {
			return "", e
		}
		if e = f.Close(); e != nil {
			return "", e
		}
	}
	return p, nil
}
func (s *Store) valid() bool {
	return s != nil && filepath.IsAbs(s.root) && filepath.Dir(s.root) != s.root && privateDir(s.root) == nil && privateDir(filepath.Join(s.root, "stage")) == nil && privateDir(filepath.Join(s.root, "projects")) == nil
}
func (s *Store) stage(p string) bool {
	return s.valid() && filepath.Dir(p) == filepath.Join(s.root, "stage") && idPattern.MatchString(filepath.Base(p)) && filepath.Clean(p) == p
}

// StageDigest authenticates a finished private export before a picker copy.
func (s *Store) StageDigest(p string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.stage(p) {
		return "", bad
	}
	digest, _, err := hashed(p, maxPackage)
	return digest, err
}

// SweepStages cleans only app-generated, UUID-named regular stage files
// after process restart, preserving the recorded pending user save.
func (s *Store) SweepStages(keep string) error {
	if !s.valid() {
		return bad
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if keep != "" && !s.stage(keep) {
		return bad
	}
	dir := filepath.Join(s.root, "stage")
	entries, e := os.ReadDir(dir)
	if e != nil {
		return e
	}
	if len(entries) > 2000 {
		return errors.New("too many private staging records; cleanup requires review")
	}
	for _, entry := range entries {
		if !idPattern.MatchString(entry.Name()) || entry.IsDir() {
			continue
		}
		p := filepath.Join(dir, entry.Name())
		if p == keep {
			continue
		}
		st, e := os.Lstat(p)
		if e != nil {
			return e
		}
		if st.Mode().IsRegular() {
			if e = os.Remove(p); e != nil {
				return e
			}
		}
	}
	return syncDirectory(dir)
}
func (s *Store) RemoveStage(p string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.stage(p) {
		return bad
	}
	info, e := os.Lstat(p)
	if os.IsNotExist(e) {
		return nil
	}
	if e != nil {
		return e
	}
	if !info.Mode().IsRegular() {
		return bad
	}
	return os.Remove(p)
}
func (s *Store) list() ([]summary, error) {
	if !s.valid() {
		return nil, bad
	}
	entries, e := os.ReadDir(filepath.Join(s.root, "projects"))
	if e != nil {
		return nil, e
	}
	if len(entries) > maxProjects {
		return nil, errors.New("private project cap reached")
	}
	out := []summary{}
	for _, x := range entries {
		if !idPattern.MatchString(x.Name()) || !x.IsDir() {
			return nil, bad
		}
		var m metadata
		if e = readJSON(filepath.Join(s.root, "projects", x.Name(), "project.json"), 8192, &m); e != nil {
			if os.IsNotExist(e) {
				continue
			}
			return nil, e
		}
		if !idPattern.MatchString(m.DocumentID) || m.Title != safeLabel(m.Title) {
			return nil, bad
		}
		out = append(out, summary{x.Name(), m.Title, m.Imported})
	}
	return out, nil
}
func (s *Store) List() (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	v, e := s.list()
	if e != nil {
		return "", e
	}
	return encode(v)
}
func (s *Store) newProject(title string, isImport bool) (*Project, error) {
	if !s.valid() {
		return nil, bad
	}
	entries, e := os.ReadDir(filepath.Join(s.root, "projects"))
	if e != nil {
		return nil, e
	}
	if len(entries) >= maxProjects {
		return nil, errors.New("24 private project limit; save previous projects first")
	}
	id, e := timeline.NewID()
	if e != nil {
		return nil, e
	}
	doc, e := timeline.NewID()
	if e != nil {
		return nil, e
	}
	dir := filepath.Join(s.root, "projects", id)
	if e = os.Mkdir(dir, 0700); e != nil {
		return nil, e
	}
	p := &Project{store: s, localID: id, dir: dir, meta: metadata{safeLabel(title), doc, isImport}}
	return p, nil
}
func (s *Store) Create(title string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	p, e := s.newProject(title, false)
	if e != nil {
		return "", e
	}
	ok := false
	defer func() {
		if !ok {
			_ = os.RemoveAll(p.dir)
		}
	}()
	if e = os.Mkdir(filepath.Join(p.dir, "assets"), 0700); e != nil {
		return "", e
	}
	if _, e = timeline.Init(filepath.Join(p.dir, "journal"), "", empty()); e != nil {
		return "", e
	}
	if e = writeJSON(filepath.Join(p.dir, "project.json"), p.meta); e != nil {
		return "", e
	}
	ok = true
	return p.localID, nil
}
func (s *Store) Open(id string) (*Project, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.valid() || !idPattern.MatchString(id) {
		return nil, bad
	}
	dir := filepath.Join(s.root, "projects", id)
	if e := privateDir(dir); e != nil {
		return nil, e
	}
	var m metadata
	if e := readJSON(filepath.Join(dir, "project.json"), 8192, &m); e != nil {
		return nil, e
	}
	if m.Title != safeLabel(m.Title) || !idPattern.MatchString(m.DocumentID) {
		return nil, bad
	}
	p := &Project{s, id, dir, m}
	if _, e := p.journal(); e != nil {
		return nil, e
	}
	return p, nil
}
func (s *Store) ImportPackage(stage string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.stage(stage) {
		return "", bad
	}
	f, _, e := ordinary(stage, maxPackage)
	if e != nil {
		return "", e
	}
	f.Close()
	p, e := s.newProject("Imported", true)
	if e != nil {
		return "", e
	}
	ok := false
	defer func() {
		if !ok {
			_ = os.RemoveAll(p.dir)
		}
	}()
	w, e := bundle.Import(context.Background(), stage, filepath.Join(p.dir, "imported"))
	if e != nil {
		return "", e
	}
	defer w.Close()
	status, e := w.Status(context.Background())
	if e != nil {
		return "", e
	}
	if len(status.Assets) > timeline.MaxSources {
		return "", bad
	}
	for _, a := range status.Assets {
		if a.Bytes < 1 || a.Bytes > maxAsset {
			return "", errors.New("portable original exceeds Android qualification limit")
		}
	}
	p.meta.Title = safeLabel(status.Title)
	if e = writeJSON(filepath.Join(p.dir, "project.json"), p.meta); e != nil {
		return "", e
	}
	ok = true
	return p.localID, nil
}
func (p *Project) journal() (*timeline.Journal, error) {
	d := filepath.Join(p.dir, "journal")
	if p.meta.Imported {
		d = filepath.Join(p.dir, "imported", "journal")
	}
	return timeline.Open(d)
}
func (p *Project) assets(d timeline.Document) ([]bundle.Asset, []string, error) {
	a := []bundle.Asset{}
	missing := []string{}
	if p.meta.Imported {
		w, e := bundle.Open(context.Background(), filepath.Join(p.dir, "imported"))
		if e != nil {
			return nil, nil, e
		}
		defer w.Close()
		st, e := w.Status(context.Background())
		return st.Assets, st.Missing, e
	}
	for _, src := range d.Sources {
		var r receipt
		if e := readJSON(filepath.Join(p.dir, "assets", src.AssetID, "receipt.json"), 8192, &r); e != nil {
			return nil, nil, e
		}
		if r.Asset.ID != src.AssetID || !reflect.DeepEqual(src, r.Source) || !digestPattern.MatchString(r.Asset.SHA256) || r.Asset.MediaType != "video/mp4" || r.Asset.Label != safeLabel(r.Asset.Label) || r.Asset.Bytes < 1 || r.Asset.Bytes > maxAsset {
			return nil, nil, bad
		}
		h, n, e := hashed(filepath.Join(p.dir, "assets", r.Asset.ID, "original"), maxAsset)
		if e != nil || n != r.Asset.Bytes || h != r.Asset.SHA256 {
			r.Asset.Storage = "missing"
			missing = append(missing, r.Asset.ID)
		}
		a = append(a, r.Asset)
	}
	return a, missing, nil
}
func (p *Project) State() (string, error) {
	if p == nil || p.store == nil || !p.store.valid() {
		return "", bad
	}
	p.store.mu.Lock()
	defer p.store.mu.Unlock()
	j, e := p.journal()
	if e != nil {
		return "", e
	}
	d, e := j.Document()
	if e != nil {
		return "", e
	}
	a, m, e := p.assets(d)
	if e != nil {
		return "", e
	}
	return encode(projectState{p.localID, p.meta.Title, p.meta.Imported, j.Head().RevisionID, d, a, m})
}
func (p *Project) Document() (string, error) {
	if p == nil || p.store == nil || !p.store.valid() {
		return "", bad
	}
	p.store.mu.Lock()
	defer p.store.mu.Unlock()
	j, e := p.journal()
	if e != nil {
		return "", e
	}
	return string(j.Head().Timeline), nil
}
func (p *Project) apply(edit func(*timeline.Document) error) error {
	j, e := p.journal()
	if e != nil {
		return e
	}
	return j.Apply(edit)
}
func frame(n int64) (timeline.Time, error) { return timeline.NewTime(n, 30) }
func (p *Project) Trim(id string, a, b int64) error {
	if p == nil || p.store == nil || !p.store.valid() {
		return bad
	}
	p.store.mu.Lock()
	defer p.store.mu.Unlock()
	x, e := frame(a)
	if e != nil {
		return e
	}
	y, e := frame(b)
	if e != nil {
		return e
	}
	return p.apply(func(d *timeline.Document) error { return d.Trim(id, x, y) })
}
func (p *Project) Split(id string, n int64) error {
	if p == nil || p.store == nil || !p.store.valid() {
		return bad
	}
	p.store.mu.Lock()
	defer p.store.mu.Unlock()
	a, e := frame(n)
	if e != nil {
		return e
	}
	newID, e := timeline.NewID()
	if e != nil {
		return e
	}
	return p.apply(func(d *timeline.Document) error { return d.Split(id, a, newID) })
}
func (p *Project) Reorder(id string, index int) error {
	if p == nil || p.store == nil || !p.store.valid() {
		return bad
	}
	p.store.mu.Lock()
	defer p.store.mu.Unlock()
	return p.apply(func(d *timeline.Document) error { return d.Reorder(id, index) })
}
func (p *Project) Audio(id string, muted bool, mdb int) error {
	if p == nil || p.store == nil || !p.store.valid() {
		return bad
	}
	p.store.mu.Lock()
	defer p.store.mu.Unlock()
	return p.apply(func(d *timeline.Document) error { return d.Audio(id, muted, mdb) })
}
func (p *Project) Remove(id string) error {
	if p == nil || p.store == nil || !p.store.valid() {
		return bad
	}
	p.store.mu.Lock()
	defer p.store.mu.Unlock()
	return p.apply(func(d *timeline.Document) error { return d.Remove(id) })
}
func (p *Project) Undo() error {
	if p == nil || p.store == nil || !p.store.valid() {
		return bad
	}
	p.store.mu.Lock()
	defer p.store.mu.Unlock()
	j, e := p.journal()
	if e != nil {
		return e
	}
	return j.Undo()
}
func (p *Project) Redo() error {
	if p == nil || p.store == nil || !p.store.valid() {
		return bad
	}
	p.store.mu.Lock()
	defer p.store.mu.Unlock()
	j, e := p.journal()
	if e != nil {
		return e
	}
	return j.Redo()
}
func nativeSource(pr probe, id string) (timeline.Source, error) {
	src := timeline.Source{AssetID: id}
	if !idPattern.MatchString(id) || pr.Frames < 1 || pr.Frames > maxFrames || pr.VideoStream != 0 || pr.Width != 1280 || pr.Height != 720 {
		return src, errors.New("native profile requires zero-origin 1280×720 H.264 at 30 fps, up to 120 seconds")
	}
	fps := timeline.Time{Numerator: 30, Denominator: 1}
	duration, e := frame(pr.Frames)
	if e != nil {
		return src, e
	}
	one := timeline.Time{Numerator: 1, Denominator: 1}
	zero := timeline.Time{Numerator: 0, Denominator: 1}
	src.Video = &timeline.Video{Stream: 0, Codec: "h264", Width: pr.Width, Height: pr.Height, Rotation: 0, Color: "bt709", BitDepth: 8, PixelAspect: one, TimeBase: timeline.Time{Numerator: 1, Denominator: 30}, FirstPTS: zero, Duration: duration, Timing: "cfr", FrameRate: &fps}
	if pr.AudioChannels != 0 {
		if (pr.AudioChannels != 1 && pr.AudioChannels != 2) || pr.AudioStream != 1 || pr.AudioCodec != "aac" || pr.AudioSamples < 1 || pr.AudioSamples > maxFrames*1600+1024 {
			return src, errors.New("audio must be decoded mono/stereo 48 kHz AAC")
		}
		ad, e := timeline.NewTime(pr.AudioSamples, 48000)
		if e != nil {
			return src, e
		}
		off, e := timeline.NewTime(pr.AudioOffsetSamples, 48000)
		if e != nil {
			return src, e
		}
		src.Audio = &timeline.Audio{Stream: 1, Codec: "aac", Channels: pr.AudioChannels, SampleRate: 48000, StartOffset: off, Duration: ad}
	} else if pr.AudioSamples != 0 || pr.AudioOffsetSamples != 0 {
		return src, bad
	}
	doc := empty()
	doc.Sources = append(doc.Sources, src)
	if e = doc.Validate(); e != nil {
		return src, e
	}
	return src, nil
}
func (p *Project) AddVideo(stage, label, proofJSON string) error {
	if p == nil || p.store == nil || !p.store.valid() {
		return bad
	}
	p.store.mu.Lock()
	defer p.store.mu.Unlock()
	if p.meta.Imported {
		return errors.New("portable originals are immutable; create a new project to add local material")
	}
	if !p.store.stage(stage) {
		return bad
	}
	var pr probe
	if e := parseJSON(proofJSON, 8192, &pr); e != nil {
		return e
	}
	id, e := timeline.NewID()
	if e != nil {
		return e
	}
	src, e := nativeSource(pr, id)
	if e != nil {
		return e
	}
	sha, n, e := hashed(stage, maxAsset)
	if e != nil {
		return e
	}
	parent := filepath.Join(p.dir, "assets")
	ents, e := os.ReadDir(parent)
	if e != nil {
		return e
	}
	if len(ents) >= timeline.MaxSources {
		return errors.New("private asset cap reached")
	}
	total := n
	for _, x := range ents {
		st, e := os.Lstat(filepath.Join(parent, x.Name(), "original"))
		if e == nil {
			total += st.Size()
		}
		if total > maxWorkspace {
			return errors.New("private media capacity reached")
		}
	}
	dir := filepath.Join(parent, id)
	if e = os.Mkdir(dir, 0700); e != nil {
		return e
	}
	keep := false
	defer func() {
		if !keep {
			_ = os.RemoveAll(dir)
		}
	}()
	dst := filepath.Join(dir, "original")
	in, _, e := ordinary(stage, maxAsset)
	if e != nil {
		return e
	}
	defer in.Close()
	out, e := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if e != nil {
		return e
	}
	defer out.Close()
	actual, e := io.Copy(out, io.LimitReader(in, maxAsset+1))
	if e != nil || actual != n {
		return bad
	}
	if e = out.Sync(); e != nil {
		return e
	}
	if e = out.Close(); e != nil {
		return e
	}
	dstHash, dstBytes, e := hashed(dst, maxAsset)
	if e != nil || dstHash != sha || dstBytes != n {
		return bad
	}
	r := receipt{bundle.Asset{ID: id, Label: safeLabel(label), MediaType: "video/mp4", Bytes: n, SHA256: sha, Storage: "embedded"}, src}
	if e = writeJSON(filepath.Join(dir, "receipt.json"), r); e != nil {
		return e
	}
	clipID, e := timeline.NewID()
	if e != nil {
		return e
	}
	clip := timeline.Clip{ID: clipID, AssetID: id, Start: timeline.Time{Numerator: 0, Denominator: 1}, End: src.Video.Duration, Muted: false, GainMilliDB: 0}
	keep = true // journal may have committed while directory-sync confirmation failed
	return p.apply(func(d *timeline.Document) error { d.Sources = append(d.Sources, src); return d.Append(clip) })
}
func (p *Project) original(id string, d timeline.Document) (string, bundle.Asset, error) {
	a, _, e := p.assets(d)
	if e != nil {
		return "", bundle.Asset{}, e
	}
	for _, item := range a {
		if item.ID == id && item.Storage == "embedded" {
			f := filepath.Join(p.dir, "assets", id, "original")
			if p.meta.Imported {
				f = filepath.Join(p.dir, "imported", "originals", item.SHA256)
			}
			sha, n, e := hashed(f, maxAsset)
			if e != nil || sha != item.SHA256 || n != item.Bytes {
				return "", item, bad
			}
			return f, item, nil
		}
	}
	return "", bundle.Asset{}, errors.New("selected original is missing")
}
func (p *Project) Original(id string) (string, error) {
	if p == nil || p.store == nil || !p.store.valid() {
		return "", bad
	}
	p.store.mu.Lock()
	defer p.store.mu.Unlock()
	if !idPattern.MatchString(id) {
		return "", bad
	}
	j, e := p.journal()
	if e != nil {
		return "", e
	}
	d, e := j.Document()
	if e != nil {
		return "", e
	}
	f, _, e := p.original(id, d)
	return f, e
}
func (p *Project) Pack(output string) error {
	if p == nil || p.store == nil || !p.store.valid() {
		return bad
	}
	p.store.mu.Lock()
	defer p.store.mu.Unlock()
	if !p.store.stage(output) {
		return bad
	}
	ctx := context.Background()
	if p.meta.Imported {
		w, e := bundle.Open(ctx, filepath.Join(p.dir, "imported"))
		if e != nil {
			return e
		}
		defer w.Close()
		_, e = w.Pack(ctx, output)
		return e
	}
	j, e := p.journal()
	if e != nil {
		return e
	}
	d, e := j.Document()
	if e != nil {
		return e
	}
	assets, _, e := p.assets(d)
	if e != nil {
		return e
	}
	_, e = bundle.PackNew(ctx, output, p.meta.Title, p.meta.DocumentID, j.Head(), assets, func(c context.Context, a bundle.Asset) (io.ReadCloser, error) {
		f, _, e := ordinary(filepath.Join(p.dir, "assets", a.ID, "original"), maxAsset)
		return f, e
	})
	return e
}
func (p *Project) Plan() (string, error) {
	if p == nil || p.store == nil || !p.store.valid() {
		return "", bad
	}
	p.store.mu.Lock()
	defer p.store.mu.Unlock()
	j, e := p.journal()
	if e != nil {
		return "", e
	}
	d, e := j.Document()
	if e != nil {
		return "", e
	}
	plan, e := d.Plan()
	if e != nil {
		return "", e
	}
	return string(plan.Bytes()), nil
}

// Admit checks fresh complete native decoder probes against the existing portable
// document and current original digest receipts. Only the deliberately bounded
// 720p30 native profile may proceed to actual codec/muxer work.
func (p *Project) Admit(probesJSON string) (string, error) {
	if p == nil || p.store == nil || !p.store.valid() {
		return "", bad
	}
	p.store.mu.Lock()
	defer p.store.mu.Unlock()
	j, e := p.journal()
	if e != nil {
		return "", e
	}
	d, e := j.Document()
	if e != nil {
		return "", e
	}
	if d.Width != 1280 || d.Height != 720 || d.FrameRate != (timeline.Time{Numerator: 30, Denominator: 1}) || d.Voiceover != nil {
		return "", errors.New("Android export: only 720p30 without voiceover is qualified")
	}
	var probes []probe
	if e = parseJSON(probesJSON, 1<<20, &probes); e != nil || len(probes) > timeline.MaxSources {
		return "", bad
	}
	by := map[string]probe{}
	for _, pr := range probes {
		if !idPattern.MatchString(pr.ID) || by[pr.ID].ID != "" {
			return "", bad
		}
		by[pr.ID] = pr
	}
	plan, e := d.Plan()
	if e != nil {
		return "", e
	}
	if plan.Frames > maxFrames || len(plan.Segments) > 64 {
		return "", errors.New("Android export limit: 120 seconds and 64 clips")
	}
	used := map[string]bool{}
	for _, seg := range plan.Segments {
		used[seg.AssetID] = true
		if seg.SourceEndFrame-seg.SourceFirstFrame != seg.OutputEndFrame-seg.OutputFirstFrame {
			return "", errors.New("native export cannot infer resampled frames")
		}
	}
	digest := map[string]string{}
	fresh := []timeline.AssetProbe{}
	for _, s := range d.Sources {
		if !used[s.AssetID] {
			continue
		}
		pr, ok := by[s.AssetID]
		if !ok {
			return "", bad
		}
		norm, e := nativeSource(pr, s.AssetID)
		if e != nil {
			return "", e
		}
		if s.Video == nil || s.Video.Timing != "cfr" || s.Video.TimeBase.Numerator <= 0 {
			return "", errors.New("native export requires verified CFR source")
		}
		norm.Video.TimeBase = s.Video.TimeBase // equivalent exact frame clock of the same verified original
		if !reflect.DeepEqual(s, norm) {
			return "", errors.New("native probe differs from declared source profile")
		}
		_, a, e := p.original(s.AssetID, d)
		if e != nil {
			return "", e
		}
		digest[s.AssetID] = a.SHA256
		fresh = append(fresh, timeline.AssetProbe{AssetID: s.AssetID, Sha256: a.SHA256, DecoderVerified: true, Video: s.Video, Audio: s.Audio})
	}
	plan, e = d.RequireExport(digest, fresh, timeline.HostProfile{H264AACMP4: true, SDR720or1080: true, ExactFrameAndSample: true, PhysicallyCuts: true, GainMute: true})
	if e != nil {
		return "", e
	}
	return encode(struct {
		Revision string        `json:"revision"`
		Plan     timeline.Plan `json:"plan"`
	}{j.Head().RevisionID, plan})
}
func (p *Project) VerifyOutput(revision string, frames, samples int64) error {
	if p == nil || p.store == nil || !p.store.valid() {
		return bad
	}
	p.store.mu.Lock()
	defer p.store.mu.Unlock()
	j, e := p.journal()
	if e != nil {
		return e
	}
	if revision != j.Head().RevisionID {
		return errors.New("timeline changed while exporting")
	}
	d, e := j.Document()
	if e != nil {
		return e
	}
	plan, e := d.Plan()
	if e != nil {
		return e
	}
	return plan.CheckOutput(timeline.OutputEvidence{VideoCodec: "h264", AudioCodec: "aac", Container: "mp4", VideoTracks: 1, AudioTracks: 1, Width: 1280, Height: 720, FrameRate: timeline.Time{Numerator: 30, Denominator: 1}, SampleRate: 48000, Frames: frames, PresentedAudioSamples: samples, CompleteDecode: true, NoHiddenSourceSamples: true, OrientationBaked: true})
}
