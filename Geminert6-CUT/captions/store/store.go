// Package store persists an independent CUT caption lane as immutable local
// revisions. The owning editor must serialize timeline and caption changes
// and provide the actual current project/timeline revision to this API.
package store

import (
	"bytes"
	"crypto/sha256"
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
	"sync"

	"github.com/geminert6-art/cut/captions"
)

const MaxHistory = 512
const MaxHistoryBytes = 128 << 20
const maxRecord = 2 << 20

var ErrDurabilityUnconfirmed = errors.New("caption revision saved; local directory sync could not be confirmed")

var recordName = regexp.MustCompile(`^caption-\d{6}\.json$`)
var opaque = regexp.MustCompile(`^[a-zA-Z0-9._-]{1,128}$`)

type record struct {
	Version          int            `json:"version"`
	ProjectID        string         `json:"projectId"`
	Sequence         int            `json:"sequence"`
	PreviousSHA      string         `json:"previousSha"`
	TimelineRevision string         `json:"timelineRevision"`
	DurationMS       int64          `json:"durationMs"`
	Action           string         `json:"action"`
	Track            captions.Track `json:"track"`
}
type Snapshot struct {
	Revision         string         `json:"revision"`
	TimelineRevision string         `json:"timelineRevision"`
	DurationMS       int64          `json:"durationMs"`
	Track            captions.Track `json:"track"`
	CanUndo          bool           `json:"canUndo"`
	CanRedo          bool           `json:"canRedo"`
}
type Journal struct {
	mu         sync.Mutex
	dir, id    string
	root       os.FileInfo
	seq        int
	digest     string
	size       int64
	head       captions.Track
	undo, redo []captions.Track
}

func copyTrack(t captions.Track) captions.Track {
	return captions.Track{Version: t.Version, Cues: append([]captions.Cue{}, t.Cues...)}
}
func hash(b []byte) string  { h := sha256.Sum256(b); return hex.EncodeToString(h[:]) }
func filename(i int) string { return fmt.Sprintf("caption-%06d.json", i) }
func read(p string) ([]byte, error) {
	i, e := os.Lstat(p)
	if e != nil {
		return nil, e
	}
	if !i.Mode().IsRegular() || i.Size() < 1 || i.Size() > maxRecord {
		return nil, errors.New("invalid caption revision file")
	}
	f, e := os.Open(p)
	if e != nil {
		return nil, e
	}
	defer f.Close()
	st, e := f.Stat()
	if e != nil || !os.SameFile(i, st) || i.Size() != st.Size() {
		return nil, errors.New("caption revision changed")
	}
	b, e := io.ReadAll(io.LimitReader(f, maxRecord+1))
	if e != nil || int64(len(b)) != i.Size() {
		return nil, errors.New("caption revision read failed")
	}
	return b, nil
}
func parse(b []byte) (record, error) {
	var r record
	d := json.NewDecoder(bytes.NewReader(b))
	d.DisallowUnknownFields()
	if e := d.Decode(&r); e != nil {
		return r, e
	}
	var extra any
	if d.Decode(&extra) != io.EOF {
		return r, errors.New("extra caption revision content")
	}
	if r.Version != 1 || !opaque.MatchString(r.ProjectID) || !opaque.MatchString(r.TimelineRevision) || r.Sequence < 1 || r.Sequence > MaxHistory {
		return r, errors.New("invalid caption revision metadata")
	}
	if e := r.Track.Validate(r.DurationMS); e != nil {
		return r, e
	}
	canonical, e := json.Marshal(r)
	if e != nil || !bytes.Equal(canonical, b) {
		return r, errors.New("caption revision is not canonical")
	}
	return r, nil
}

// Open uses a dedicated, application-owned new/existing caption directory.
// Never point it at an arbitrary user's media folder. A corrupt or incomplete
// history is reported without selecting an older state or deleting data.
func Open(dir, projectID string) (*Journal, error) {
	if !filepath.IsAbs(dir) || !opaque.MatchString(projectID) {
		return nil, errors.New("invalid caption workspace identity")
	}
	i, e := os.Lstat(dir)
	if os.IsNotExist(e) {
		if e = os.Mkdir(dir, 0700); e != nil && !os.IsExist(e) {
			return nil, e
		}
		i, e = os.Lstat(dir)
	}
	if e != nil || !i.IsDir() || i.Mode()&os.ModeSymlink != 0 {
		return nil, errors.New("caption workspace must be an ordinary directory")
	}
	j := &Journal{dir: dir, id: projectID, head: captions.Empty(), root: i}
	names, e := os.ReadDir(dir)
	if e != nil {
		return nil, e
	}
	var actual []string
	for _, n := range names {
		if recordName.MatchString(n.Name()) {
			actual = append(actual, n.Name())
		} else if strings.HasPrefix(n.Name(), "caption-") && !strings.HasPrefix(n.Name(), "caption-staging-") {
			return nil, errors.New("unrecognized caption history file")
		}
	}
	sort.Strings(actual)
	if len(actual) > MaxHistory {
		return nil, errors.New("caption history exceeds limit")
	}
	for k, n := range actual {
		if n != filename(k+1) {
			return nil, errors.New("caption history has missing revision")
		}
		b, e := read(filepath.Join(dir, n))
		if e != nil {
			return nil, e
		}
		j.size += int64(len(b))
		if j.size > MaxHistoryBytes {
			return nil, errors.New("caption history exceeds size limit")
		}
		r, e := parse(b)
		if e != nil || r.ProjectID != projectID || r.Sequence != k+1 || r.PreviousSHA != j.digest {
			return nil, errors.New("caption history chain mismatch")
		}
		if e = j.replay(r); e != nil {
			return nil, e
		}
		j.seq = r.Sequence
		j.digest = hash(b)
	}
	return j, nil
}
func (j *Journal) replay(r record) error {
	switch r.Action {
	case "edit":
		j.undo = append(j.undo, copyTrack(j.head))
		j.redo = nil
	case "undo":
		if len(j.undo) == 0 || !reflect.DeepEqual(j.undo[len(j.undo)-1], r.Track) {
			return errors.New("invalid caption undo history")
		}
		j.undo = j.undo[:len(j.undo)-1]
		j.redo = append(j.redo, copyTrack(j.head))
	case "redo":
		if len(j.redo) == 0 || !reflect.DeepEqual(j.redo[len(j.redo)-1], r.Track) {
			return errors.New("invalid caption redo history")
		}
		j.redo = j.redo[:len(j.redo)-1]
		j.undo = append(j.undo, copyTrack(j.head))
	default:
		return errors.New("unknown caption history action")
	}
	j.head = copyTrack(r.Track)
	return nil
}
func (j *Journal) revision(timelineRevision string, duration int64) string {
	b, _ := json.Marshal([]any{1, j.id, j.seq, j.digest, timelineRevision, duration})
	return hash(b)
}
func (j *Journal) snapshot(timelineRevision string, duration int64) (Snapshot, error) {
	if !opaque.MatchString(timelineRevision) {
		return Snapshot{}, errors.New("invalid timeline revision")
	}
	if e := j.head.Validate(duration); e != nil {
		return Snapshot{}, fmt.Errorf("captions extend outside the proposed timeline; adjust them explicitly before shortening: %w", e)
	}
	canUndo := len(j.undo) > 0 && j.undo[len(j.undo)-1].Validate(duration) == nil
	canRedo := len(j.redo) > 0 && j.redo[len(j.redo)-1].Validate(duration) == nil
	return Snapshot{Revision: j.revision(timelineRevision, duration), TimelineRevision: timelineRevision, DurationMS: duration, Track: copyTrack(j.head), CanUndo: canUndo, CanRedo: canRedo}, nil
}
func (j *Journal) Snapshot(timelineRevision string, durationMS int64) (Snapshot, error) {
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.snapshot(timelineRevision, durationMS)
}

// ValidateTimeline checks a prospective timeline duration before the host
// commits it; existing captions stay at absolute project times. No truncation
// or implicit caption deletion. Host must serialize this with timeline edits.
func (j *Journal) ValidateTimeline(durationMS int64) error {
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.head.Validate(durationMS)
}
func (j *Journal) commit(expected, timelineRevision string, duration int64, action string, change func(captions.Track) (captions.Track, error)) (Snapshot, error) {
	j.mu.Lock()
	defer j.mu.Unlock()
	s, e := j.snapshot(timelineRevision, duration)
	if e != nil {
		return Snapshot{}, e
	}
	if expected != s.Revision {
		return s, errors.New("caption or timeline revision changed; refresh and review")
	}
	if j.seq >= MaxHistory {
		return s, errors.New("caption history full; save a new project version before new edits")
	}
	var next captions.Track
	switch action {
	case "edit":
		next, e = change(copyTrack(j.head))
	case "undo":
		if !s.CanUndo {
			return s, errors.New("no valid caption undo")
		}
		next = copyTrack(j.undo[len(j.undo)-1])
	case "redo":
		if !s.CanRedo {
			return s, errors.New("no valid caption redo")
		}
		next = copyTrack(j.redo[len(j.redo)-1])
	default:
		return s, errors.New("invalid caption operation")
	}
	if e != nil {
		return s, e
	}
	if action == "edit" && reflect.DeepEqual(next, j.head) {
		return s, nil
	}
	if e = next.Validate(duration); e != nil {
		return s, e
	}
	r := record{Version: 1, ProjectID: j.id, Sequence: j.seq + 1, PreviousSHA: j.digest, TimelineRevision: timelineRevision, DurationMS: duration, Action: action, Track: copyTrack(next)}
	b, e := json.Marshal(r)
	if e != nil {
		return s, e
	}
	if len(b) > maxRecord || j.size+int64(len(b)) > MaxHistoryBytes {
		return s, errors.New("caption history exceeds size limit")
	}
	f, e := os.CreateTemp(j.dir, "caption-staging-")
	if e != nil {
		return s, e
	}
	temp := f.Name()
	defer os.Remove(temp)
	if _, e = f.Write(b); e != nil {
		_ = f.Close()
		return s, e
	}
	if e = f.Sync(); e != nil {
		_ = f.Close()
		return s, e
	}
	if e = f.Close(); e != nil {
		return s, e
	}
	current, e := os.Lstat(j.dir)
	if e != nil || !current.IsDir() || !os.SameFile(j.root, current) {
		return s, errors.New("caption workspace changed; reopen project")
	}
	if e = os.Link(temp, filepath.Join(j.dir, filename(r.Sequence))); e != nil {
		return s, errors.New("caption history changed or local storage does not support immutable publication; reopen project")
	}
	if e = j.replay(r); e != nil {
		return s, e
	}
	j.seq = r.Sequence
	j.digest = hash(b)
	j.size += int64(len(b))
	accepted, e := j.snapshot(timelineRevision, duration)
	if e != nil {
		return accepted, e
	}
	if runtime.GOOS != "windows" {
		d, e := os.Open(j.dir)
		if e != nil {
			return accepted, ErrDurabilityUnconfirmed
		}
		syncErr := d.Sync()
		closeErr := d.Close()
		if syncErr != nil || closeErr != nil {
			return accepted, ErrDurabilityUnconfirmed
		}
	}
	return accepted, nil
}
func (j *Journal) Apply(expected, timelineRevision string, durationMS int64, change func(captions.Track) (captions.Track, error)) (Snapshot, error) {
	if change == nil {
		return Snapshot{}, errors.New("caption edit missing")
	}
	return j.commit(expected, timelineRevision, durationMS, "edit", change)
}
func (j *Journal) Undo(expected, timelineRevision string, durationMS int64) (Snapshot, error) {
	return j.commit(expected, timelineRevision, durationMS, "undo", nil)
}
func (j *Journal) Redo(expected, timelineRevision string, durationMS int64) (Snapshot, error) {
	return j.commit(expected, timelineRevision, durationMS, "redo", nil)
}
