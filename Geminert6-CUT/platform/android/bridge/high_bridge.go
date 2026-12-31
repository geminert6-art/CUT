package cutnative

// Separate experimental Android V2 single-clip collection. It uses the same
// timeline2 journal as the high-profile desk, never R0's project directories.
// Native Java must establish actual source and render evidence; this broker
// validates clocks, private bytes, revision, and direct render semantics.
import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync"

	"github.com/geminert6-art/cut/timeline"
	"github.com/geminert6-art/cut/timeline2"
)

const highMaxBytes int64 = 256 << 30

type HighStore struct {
	mu   sync.Mutex
	root string
}
type HighProject struct {
	store   *HighStore
	id, dir string
}
type highVideoReceipt struct {
	ID     string `json:"id"`
	Title  string `json:"title"`
	Asset  string `json:"asset"`
	Clip   string `json:"clip"`
	SHA256 string `json:"sha256"`
	Bytes  int64  `json:"bytes"`
	Width  int    `json:"width"`
	Height int    `json:"height"`
	FPS    int64  `json:"fps"`
	Frames int64  `json:"frames"`
}
type highVideoState struct {
	highVideoReceipt
	Revision       string `json:"revision"`
	First          int64  `json:"first"`
	End            int64  `json:"end"`
	SourceRevision string `json:"sourceRevision"`
}

type highSelection struct {
	Revision       string `json:"revision"`
	SourceRevision string `json:"sourceRevision"`
	Asset          string `json:"asset"`
	SourceSHA256   string `json:"sourceSHA256"`
	First          int64  `json:"first"`
	End            int64  `json:"end"`
}

func OpenHighStore(dir string) (*HighStore, error) {
	if !filepath.IsAbs(dir) || filepath.Clean(dir) != dir || filepath.Dir(dir) == dir {
		return nil, bad
	}
	if err := ensureDir(dir); err != nil {
		return nil, err
	}
	// Existing R0 collection can never be mistaken for V2.
	marker := filepath.Join(dir, "format.json")
	const format = "cut.android.high.2"
	var actual string
	if err := readJSON(marker, 128, &actual); os.IsNotExist(err) {
		entries, e := os.ReadDir(dir)
		if e != nil || len(entries) != 0 {
			return nil, bad
		}
		if e = writeJSON(marker, format); e != nil {
			return nil, e
		}
	} else if err != nil || actual != format {
		return nil, bad
	}
	for _, part := range []string{"projects", "stage"} {
		if err := ensureDir(filepath.Join(dir, part)); err != nil {
			return nil, err
		}
	}
	return &HighStore{root: dir}, nil
}

func (s *HighStore) stagePath(p string) bool {
	return s != nil && filepath.IsAbs(p) && filepath.Clean(p) == p &&
		filepath.Dir(p) == filepath.Join(s.root, "stage") &&
		filepath.Ext(p) == ".mp4" && idPattern.MatchString(filepath.Base(p)[:len(filepath.Base(p))-4])
}
func (s *HighStore) MakeImportStage() (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := privateDir(filepath.Join(s.root, "stage")); err != nil {
		return "", err
	}
	id, err := timeline.NewID()
	if err != nil {
		return "", err
	}
	path := filepath.Join(s.root, "stage", id+".mp4")
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return "", err
	}
	return path, f.Close()
}
func (s *HighStore) RemoveImportStage(path string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.stagePath(path) {
		return bad
	}
	err := os.Remove(path)
	if os.IsNotExist(err) {
		return nil
	}
	return err
}
func highGeometry(w, h int) bool {
	return (w == 1280 && h == 720) || (w == 720 && h == 1280) || (w == 1920 && h == 1080) || (w == 1080 && h == 1920) || (w == 3840 && h == 2160) || (w == 2160 && h == 3840)
}
func highRate(n int64) bool { return n == 30 || n == 60 || n == 120 || n == 240 }
func highReceiptValid(r highVideoReceipt) bool {
	return idPattern.MatchString(r.ID) && idPattern.MatchString(r.Asset) && idPattern.MatchString(r.Clip) &&
		r.Title == safeLabel(r.Title) && digestPattern.MatchString(r.SHA256) && r.Bytes > 0 && r.Bytes <= highMaxBytes &&
		highGeometry(r.Width, r.Height) && highRate(r.FPS) && r.Frames >= 1 && r.Frames <= timeline2.MaxDurationSeconds*r.FPS
}
func highDocument(r highVideoReceipt, track string) (timeline2.Document, error) {
	if !highReceiptValid(r) || !idPattern.MatchString(track) {
		return timeline2.Document{}, bad
	}
	rate := timeline.Time{Numerator: r.FPS, Denominator: 1}
	unit := timeline.Time{Numerator: 1, Denominator: 1}
	zero := timeline.Time{Numerator: 0, Denominator: 1}
	duration, err := timeline.NewTime(r.Frames, r.FPS)
	if err != nil {
		return timeline2.Document{}, err
	}
	d := timeline2.Document{
		SchemaMajor: 2, Profile: timeline2.Profile,
		Output:   timeline2.Output{Width: r.Width, Height: r.Height, FrameRate: rate, SampleRate: 48000, Color: "bt709", BitDepth: 8},
		Duration: duration, Sources: []timeline2.Source{{AssetID: r.Asset, Video: &timeline2.Video{
			Stream: 0, Codec: "h264", Width: r.Width, Height: r.Height, Color: "bt709", BitDepth: 8, PixelAspect: unit,
			TimeBase: timeline.Time{Numerator: 1, Denominator: r.FPS}, DurationTicks: r.Frames, FrameCount: r.Frames,
			Timing: "cfr", FrameRate: &rate}}},
		Tracks: []timeline2.Track{{ID: track, Kind: "video", Name: "Video", Enabled: true, Clips: []timeline2.Clip{{
			ID: r.Clip, AssetID: r.Asset, At: zero, Start: zero, End: duration, Speed: unit, Enabled: true,
			Video: &timeline2.VideoEdit{Fit: "contain", OpacityPermille: 1000}}}}},
		Transitions: []timeline2.Transition{},
	}
	_, err = d.DirectCutPlan()
	return d, err
}

// ImportVideo is called only after native full-source MediaCodec verification.
// The SHA-256 is from the authorized import stream; verify the exact private
// bytes again before committing. No path stored in documents or metadata.
func (s *HighStore) ImportVideo(stage, title string, w, h int, fps, frames int64, digest string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.stagePath(stage) || !digestPattern.MatchString(digest) {
		return "", bad
	}
	if err := privateDir(filepath.Join(s.root, "stage")); err != nil {
		return "", err
	}
	if err := privateDir(filepath.Join(s.root, "projects")); err != nil {
		return "", err
	}
	entries, err := os.ReadDir(filepath.Join(s.root, "projects"))
	if err != nil {
		return "", err
	}
	if len(entries) >= maxProjects {
		return "", errors.New("24 experimental private projects limit")
	}
	id, err := timeline.NewID()
	if err != nil {
		return "", err
	}
	asset, err := timeline.NewID()
	if err != nil {
		return "", err
	}
	clip, err := timeline.NewID()
	if err != nil {
		return "", err
	}
	track, err := timeline.NewID()
	if err != nil {
		return "", err
	}
	actual, n, err := hashed(stage, highMaxBytes)
	if err != nil || actual != digest {
		return "", bad
	}
	r := highVideoReceipt{ID: id, Title: safeLabel(title), Asset: asset, Clip: clip, SHA256: actual, Bytes: n, Width: w, Height: h, FPS: fps, Frames: frames}
	d, err := highDocument(r, track)
	if err != nil {
		return "", err
	}
	dir := filepath.Join(s.root, "projects", id)
	if err = os.Mkdir(dir, 0700); err != nil {
		return "", err
	}
	committed := false
	defer func() {
		if !committed {
			_ = os.RemoveAll(dir)
		}
	}()
	// Exclusive generated destination in private directory. From this point
	// the staged original is owned by the project collection.
	if err = os.Rename(stage, filepath.Join(dir, "original.mp4")); err != nil {
		return "", err
	}
	if err = syncDirectory(filepath.Join(s.root, "stage")); err != nil {
		return "", err
	}
	if err = syncDirectory(dir); err != nil {
		return "", err
	}
	j, err := timeline2.InitJournal(context.Background(), filepath.Join(dir, "journal"), id, id, d)
	if err != nil {
		return "", err
	}
	if err = j.Close(); err != nil {
		return "", err
	}
	if err = writeJSON(filepath.Join(dir, "project.json"), r); err != nil {
		return "", err
	}
	if err = syncDirectory(filepath.Join(s.root, "projects")); err != nil {
		return "", err
	}
	committed = true
	return id, nil
}

func (s *HighStore) List() (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := privateDir(filepath.Join(s.root, "projects")); err != nil {
		return "", err
	}
	entries, err := os.ReadDir(filepath.Join(s.root, "projects"))
	if err != nil {
		return "", err
	}
	if len(entries) > maxProjects {
		return "", bad
	}
	list := []summary{}
	for _, ent := range entries {
		if !ent.IsDir() || !idPattern.MatchString(ent.Name()) {
			return "", bad
		}
		p, err := s.open(ent.Name())
		if os.IsNotExist(err) {
			continue
		} // interrupted unpublished import, not an approved project
		if err != nil {
			return "", err
		}
		r, err := p.receipt()
		if err != nil {
			return "", err
		}
		list = append(list, summary{ID: r.ID, Title: r.Title})
	}
	return encode(list)
}
func (s *HighStore) open(id string) (*HighProject, error) {
	if !idPattern.MatchString(id) {
		return nil, bad
	}
	if err := privateDir(filepath.Join(s.root, "projects")); err != nil {
		return nil, err
	}
	p := &HighProject{store: s, id: id, dir: filepath.Join(s.root, "projects", id)}
	if _, err := p.receipt(); err != nil {
		return nil, err
	}
	return p, nil
}
func (s *HighStore) Open(id string) (*HighProject, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.open(id)
}
func (p *HighProject) receipt() (highVideoReceipt, error) {
	var r highVideoReceipt
	if err := privateDir(p.dir); err != nil {
		return r, err
	}
	if err := readJSON(filepath.Join(p.dir, "project.json"), 4096, &r); err != nil {
		return r, err
	}
	if r.ID != p.id || !highReceiptValid(r) {
		return r, bad
	}
	return r, nil
}
func (p *HighProject) journal() (*timeline2.Journal, error) {
	if _, err := p.receipt(); err != nil {
		return nil, err
	}
	return timeline2.OpenJournal(context.Background(), filepath.Join(p.dir, "journal"))
}
func (p *HighProject) state(j *timeline2.Journal) (highVideoState, error) {
	var st highVideoState
	r, err := p.receipt()
	if err != nil {
		return st, err
	}
	d, err := j.Document()
	if err != nil {
		return st, err
	}
	h, err := j.Head()
	if err != nil {
		return st, err
	}
	if h.ProjectID != r.ID || h.WorkspaceID != r.ID || len(d.Sources) != 1 || len(d.Tracks) != 1 || len(d.Tracks[0].Clips) != 1 ||
		d.Sources[0].AssetID != r.Asset || d.Sources[0].Audio != nil || d.Sources[0].Video == nil || d.Tracks[0].Clips[0].ID != r.Clip ||
		d.Sources[0].Video.FrameCount != r.Frames || d.Output.FrameRate.Numerator != r.FPS || d.Output.FrameRate.Denominator != 1 ||
		d.Output.Width != r.Width || d.Output.Height != r.Height {
		return st, bad
	}
	plan, err := d.DirectCutPlan()
	if err != nil || len(plan.Visuals) != 1 || len(plan.Audio) != 0 {
		return st, errors.New("V2 Android native candidate admits only an unchanged-size, one-clip video-only cut")
	}
	v := plan.Visuals[0]
	if v.SourceFirstFrame != 0 || v.SourceEndFrame != r.Frames || plan.Frames != r.Frames || d.Sources[0].Video.TimeBase != (timeline.Time{Numerator: 1, Denominator: r.FPS}) {
		return st, bad
	}
	st = highVideoState{highVideoReceipt: r, Revision: h.RevisionID, SourceRevision: h.RevisionID, First: 0, End: r.Frames}
	var selection highSelection
	if err = readJSON(filepath.Join(p.dir, "selection.json"), 4096, &selection); os.IsNotExist(err) {
		return st, nil
	}
	if err != nil || !idPattern.MatchString(selection.Revision) || selection.SourceRevision != h.RevisionID ||
		selection.Asset != r.Asset || selection.SourceSHA256 != r.SHA256 || selection.First < 0 ||
		selection.First >= selection.End || selection.End > r.Frames {
		return highVideoState{}, bad
	}
	st.Revision, st.First, st.End = selection.Revision, selection.First, selection.End
	return st, nil
}
func (p *HighProject) State() (string, error) {
	p.store.mu.Lock()
	defer p.store.mu.Unlock()
	j, err := p.journal()
	if err != nil {
		return "", err
	}
	defer j.Close()
	st, err := p.state(j)
	if err != nil {
		return "", err
	}
	return encode(st)
}

// Original rehashes the private original and returns only its generated path.
func (p *HighProject) Original(expected string) (string, error) {
	p.store.mu.Lock()
	defer p.store.mu.Unlock()
	j, err := p.journal()
	if err != nil {
		return "", err
	}
	defer j.Close()
	st, err := p.state(j)
	if err != nil || st.Revision != expected {
		return "", bad
	}
	path := filepath.Join(p.dir, "original.mp4")
	digest, n, err := hashed(path, highMaxBytes)
	if err != nil || digest != st.SHA256 || n != st.Bytes {
		return "", bad
	}
	return path, nil
}

// Trim persists an exact half-open source selection separately from the shared
// immutable V2 journal. No full-source revision is rewritten and no migration
// or two-command duration/trim window exists. An outdated selection cannot be
// reused after either the exact source journal or the private bytes change.
func (p *HighProject) Trim(expected string, first, end int64) (string, error) {
	p.store.mu.Lock()
	defer p.store.mu.Unlock()
	j, err := p.journal()
	if err != nil {
		return "", err
	}
	defer j.Close()
	st, err := p.state(j)
	if err != nil || st.Revision != expected || first < 0 || first >= end || end > st.Frames {
		return "", bad
	}
	if first == st.First && end == st.End {
		return encode(st)
	}
	id, err := timeline.NewID()
	if err != nil {
		return "", err
	}
	record := highSelection{Revision: id, SourceRevision: st.SourceRevision, Asset: st.Asset, SourceSHA256: st.SHA256, First: first, End: end}
	temp := filepath.Join(p.dir, "selection-"+id+".tmp")
	defer os.Remove(temp)
	if err = writeJSON(temp, record); err != nil {
		return "", err
	}
	if err = os.Rename(temp, filepath.Join(p.dir, "selection.json")); err != nil {
		return "", err
	}
	if err = syncDirectory(p.dir); err != nil {
		return "", err
	}
	st, err = p.state(j)
	if err != nil {
		return "", err
	}
	return encode(st)
}
