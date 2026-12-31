// Package history stores the high-profile caption companion independently of
// the R0 caption and video formats. All publications are immutable snapshots.
package history

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"sync"

	"github.com/geminert6-art/cut/captions/stylev2"
	"github.com/geminert6-art/cut/timeline"
	"github.com/geminert6-art/cut/timeline2"
)

const MaxRevisions = 512
const MaxHistoryBytes = 128 << 20
const format = "cut.styled-captions.history.2"

var id = regexp.MustCompile("^[0-9a-f]{8}-[0-9a-f]{4}-[1-8][0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$")
var ErrStale = errors.New("styled caption revision changed; refresh and review")
var ErrReopen = errors.New("styled caption history changed or publication unconfirmed; reopen project")
var zero = timeline.Time{Numerator: 0, Denominator: 1}
var empty = []byte(`{"version":2,"cues":[]}`)

type Summary struct {
	WorkspaceID       string        `json:"workspaceId"`
	RevisionID        string        `json:"revisionId"` // the exact current timeline, not a content hash
	CaptionRevisionID string        `json:"captionRevisionId"`
	TrackSHA256       string        `json:"trackSha256"`
	Duration          timeline.Time `json:"duration"`
	Sequence          int           `json:"sequence"`
	Cues              int           `json:"cueCount"`
	CanUndo           bool          `json:"canUndo"`
	CanRedo           bool          `json:"canRedo"`
}
type Snapshot struct {
	Summary
	TrackJSON json.RawMessage `json:"track"` // detached canonical bytes
}
type record struct {
	Format, Workspace, Project, Revision, Timeline string
	Sequence                                       int
	Parent, PreviousSHA256, TrackSHA256, Action    string
	Duration                                       timeline.Time
	Track                                          json.RawMessage
}
type entry struct {
	revision, recordSHA, trackSHA string
	lastEnd                       timeline.Time
	cues                          int
}
type Journal struct {
	mu                 sync.Mutex
	log                *timeline2.CaptionRecords
	project, workspace string
	entries            []entry
	known              map[string]bool
	current            []byte
	undo, redo         []int // accepted entry indices
	bytes              int64
	poisoned           bool
}

func hash(b []byte) string { h := sha256.Sum256(b); return hex.EncodeToString(h[:]) }
func checkDuration(t timeline.Time) bool {
	return t.Valid() && t.Numerator >= 0 && t.Cmp(timeline.Time{Numerator: 14400, Denominator: 1}) <= 0
}
func (j *Journal) Close() error {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.poisoned = true
	return j.log.Close()
}
func (j *Journal) verify() error {
	if j.poisoned || len(j.entries) == 0 {
		return ErrReopen
	}
	if e := j.log.VerifyPrefix(len(j.entries)); e != nil {
		j.poisoned = true
		return errors.Join(ErrReopen, e)
	}
	last := len(j.entries)
	raw, e := j.log.Read(last)
	if e != nil || hash(raw) != j.entries[last-1].recordSHA {
		j.poisoned = true
		return ErrReopen
	}
	return nil
}
func (j *Journal) summary(timelineRevision string, d timeline.Time) (Summary, error) {
	if !id.MatchString(timelineRevision) || !checkDuration(d) {
		return Summary{}, errors.New("invalid caption timeline pin")
	}
	if e := j.verify(); e != nil {
		return Summary{}, e
	}
	last := j.entries[len(j.entries)-1]
	if last.lastEnd.Cmp(d) > 0 {
		return Summary{}, errors.New("captions extend beyond timeline; adjust them before shortening it")
	}
	fits := func(stack []int) bool { return len(stack) > 0 && j.entries[stack[len(stack)-1]].lastEnd.Cmp(d) <= 0 }
	return Summary{j.workspace, timelineRevision, last.revision, last.trackSHA, d, len(j.entries), last.cues, fits(j.undo), fits(j.redo)}, nil
}
func (j *Journal) Summary(t string, d timeline.Time) (Summary, error) {
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.summary(t, d)
}
func (j *Journal) Snapshot(t string, d timeline.Time) (Snapshot, error) {
	j.mu.Lock()
	defer j.mu.Unlock()
	s, e := j.summary(t, d)
	if e != nil {
		return Snapshot{}, e
	}
	return Snapshot{s, bytes.Clone(j.current)}, nil
}
func (j *Journal) verifyRecord(b []byte) (record, entry, error) {
	var r record
	var m entry
	if len(b) > stylev2.MaxDocument+1536 || j.bytes+int64(len(b)) > MaxHistoryBytes || len(j.entries) >= MaxRevisions {
		return r, m, errors.New("caption history capacity")
	}
	if e := json.Unmarshal(b, &r); e != nil {
		return r, m, e
	}
	canonical, e := json.Marshal(r)
	n := len(j.entries)
	if e != nil || !bytes.Equal(b, canonical) || r.Format != format || r.Workspace != j.workspace || r.Project != j.project ||
		r.Sequence != n+1 || !id.MatchString(r.Revision) || j.known[r.Revision] || !id.MatchString(r.Timeline) || !checkDuration(r.Duration) || r.TrackSHA256 != hash(r.Track) {
		return r, m, errors.New("invalid styled caption history record")
	}
	if n == 0 {
		if r.Action != "init" || r.Parent != "" || r.PreviousSHA256 != "" || !bytes.Equal(r.Track, empty) {
			return r, m, errors.New("invalid caption genesis")
		}
	} else {
		p := j.entries[n-1]
		if r.Parent != p.revision || r.PreviousSHA256 != p.recordSHA || !j.allowed(r.Action, r.TrackSHA256) {
			return r, m, errors.New("invalid caption history transition")
		}
	}
	track, e := stylev2.Decode(r.Track, r.Duration)
	if e != nil {
		return r, m, e
	}
	data, e := json.Marshal(track) // Decode just validated the entire track.
	if e != nil || !bytes.Equal(data, r.Track) {
		return r, m, errors.New("noncanonical caption content")
	}
	end := zero
	if len(track.Cues) > 0 {
		end = track.Cues[len(track.Cues)-1].End
	}
	return r, entry{r.Revision, hash(b), r.TrackSHA256, end, len(track.Cues)}, nil
}
func (j *Journal) allowed(action, digest string) bool {
	switch action {
	case "save":
		return digest != j.entries[len(j.entries)-1].trackSHA
	case "undo":
		return len(j.undo) > 0 && digest == j.entries[j.undo[len(j.undo)-1]].trackSHA
	case "redo":
		return len(j.redo) > 0 && digest == j.entries[j.redo[len(j.redo)-1]].trackSHA
	}
	return false
}
func (j *Journal) accept(r record, m entry, n int) {
	prev := len(j.entries) - 1
	switch r.Action {
	case "save":
		j.undo = append(j.undo, prev)
		j.redo = nil
	case "undo":
		j.undo = j.undo[:len(j.undo)-1]
		j.redo = append(j.redo, prev)
	case "redo":
		j.redo = j.redo[:len(j.redo)-1]
		j.undo = append(j.undo, prev)
	}
	j.current = r.Track
	j.entries = append(j.entries, m)
	j.known[r.Revision] = true
	j.bytes += int64(n)
}
func (j *Journal) publish(ctx context.Context, t string, d timeline.Time, action string, track []byte) error {
	if ctx == nil {
		return errors.New("missing context")
	}
	if e := ctx.Err(); e != nil {
		return e
	}
	rev, e := timeline.NewID()
	if e != nil {
		return e
	}
	r := record{Format: format, Workspace: j.workspace, Project: j.project, Revision: rev, Timeline: t, Sequence: len(j.entries) + 1, Duration: d, TrackSHA256: hash(track), Action: action, Track: track}
	if n := len(j.entries); n > 0 {
		p := j.entries[n-1]
		r.Parent = p.revision
		r.PreviousSHA256 = p.recordSHA
	}
	b, e := json.Marshal(r)
	if e != nil {
		return e
	}
	parsed, m, e := j.verifyRecord(b)
	if e != nil {
		return e
	}
	if e = ctx.Err(); e != nil {
		return e
	}
	if e = j.log.Append(r.Sequence, b); e != nil {
		j.poisoned = true
		return errors.Join(ErrReopen, e)
	}
	j.accept(parsed, m, len(b))
	return nil
}

// Save accepts validated exact stylev2 JSON. A no-op keeps the existing
// revision. An undo returning to old bytes always gets a fresh revision.
func (j *Journal) Save(ctx context.Context, t, expected string, d timeline.Time, b []byte) (Snapshot, error) {
	if ctx == nil {
		return Snapshot{}, errors.New("missing context")
	}
	if e := ctx.Err(); e != nil {
		return Snapshot{}, e
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	s, e := j.summary(t, d)
	if e != nil {
		return Snapshot{}, e
	}
	if expected != s.CaptionRevisionID {
		return Snapshot{}, ErrStale
	}
	tr, e := stylev2.Decode(b, d)
	if e != nil {
		return Snapshot{}, e
	}
	b, e = json.Marshal(tr) // Encode the already-validated complete shape.
	if e != nil {
		return Snapshot{}, e
	}
	if !bytes.Equal(j.current, b) {
		if e = j.publish(ctx, t, d, "save", b); e != nil {
			return Snapshot{}, e
		}
	}
	s, e = j.summary(t, d)
	if e != nil {
		return Snapshot{}, e
	}
	return Snapshot{s, bytes.Clone(j.current)}, nil
}
func (j *Journal) Move(ctx context.Context, t, expected string, d timeline.Time, redo bool) (Snapshot, error) {
	if ctx == nil {
		return Snapshot{}, errors.New("missing context")
	}
	if e := ctx.Err(); e != nil {
		return Snapshot{}, e
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	s, e := j.summary(t, d)
	if e != nil {
		return Snapshot{}, e
	}
	if expected != s.CaptionRevisionID {
		return Snapshot{}, ErrStale
	}
	stack, ok, action := j.undo, s.CanUndo, "undo"
	if redo {
		stack, ok, action = j.redo, s.CanRedo, "redo"
	}
	if !ok {
		return Snapshot{}, fmt.Errorf("no valid styled caption %s for this duration", action)
	}
	target := stack[len(stack)-1]
	b, e := j.log.Read(target + 1)
	if e != nil || hash(b) != j.entries[target].recordSHA {
		j.poisoned = true
		return Snapshot{}, ErrReopen
	}
	var r record
	if e = json.Unmarshal(b, &r); e != nil {
		return Snapshot{}, e
	}
	if e = j.publish(ctx, t, d, action, r.Track); e != nil {
		return Snapshot{}, e
	}
	s, e = j.summary(t, d)
	if e != nil {
		return Snapshot{}, e
	}
	return Snapshot{s, bytes.Clone(j.current)}, nil
}
