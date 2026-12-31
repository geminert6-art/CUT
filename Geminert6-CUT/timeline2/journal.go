package timeline2

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"github.com/geminert6-art/cut/timeline"
	"sync"
)

var ErrStaleRevision = errors.New("stale V2 revision; reload and review")
var ErrReopenJournal = errors.New("local journal publication/identity unconfirmed; reopen before another edit")

type journalStore interface {
	count() (int, error)
	read(int) ([]byte, error)
	publish(int, []byte) error
	close() error
}
type journalEntry struct {
	revision, documentHash, recordHash string
	content, parentContent, depth      int
}
type journalCandidate struct {
	e          journalEntry
	data       []byte
	undo, redo []int
}
type Journal struct {
	mu                 sync.Mutex
	store              journalStore
	entries            []journalEntry
	ids                map[string]bool
	project, workspace string
	data               []byte
	undo, redo         []int
	used               int64
	poisoned           bool
}
type Head struct {
	WorkspaceID    string          `json:"workspaceId"`
	ProjectID      string          `json:"projectId"`
	RevisionID     string          `json:"revisionId"`
	Sequence       int             `json:"sequence"`
	DocumentSHA256 string          `json:"documentSha256"`
	Timeline       json.RawMessage `json:"timeline"`
	CanUndo        bool            `json:"canUndo"`
	CanRedo        bool            `json:"canRedo"`
}

func emptyJournal(s journalStore) *Journal {
	return &Journal{store: s, entries: []journalEntry{{}}, ids: map[string]bool{}}
}
func (j *Journal) n() int { return len(j.entries) - 1 }
func (j *Journal) readAccepted(n int) (journalRecord, error) {
	if n < 1 || n > j.n() {
		return journalRecord{}, bad("unknown committed record")
	}
	b, e := j.store.read(n)
	if e != nil {
		return journalRecord{}, e
	}
	if jhash(b) != j.entries[n].recordHash {
		return journalRecord{}, bad("immutable record changed")
	}
	return parseJournalRecord(b)
}
func executeCommand(data, raw []byte) ([]byte, error) {
	c, e := ParseCommand(raw)
	if e != nil {
		return nil, e
	}
	op, e := c.edit()
	if e != nil {
		return nil, e
	}
	d, e := Parse(data)
	if e != nil {
		return nil, e
	}
	next, e := d.Apply(jhash(data), op)
	if e != nil {
		return nil, e
	}
	return next.Bytes()
}
func (j *Journal) materialize(ctx context.Context, seq int) ([]byte, error) {
	if seq < 1 || seq > j.n() {
		return nil, bad("unknown history target")
	}
	content := j.entries[seq].content
	path := []int{}
	var data []byte
	for {
		if e := ctx.Err(); e != nil {
			return nil, e
		}
		if content < 1 || content > j.n() || len(path) > CheckpointDepth {
			return nil, bad("checkpoint path bound")
		}
		ce := j.entries[content]
		if ce.content != content {
			return nil, bad("invalid content anchor")
		}
		r, e := j.readAccepted(content)
		if e != nil {
			return nil, e
		}
		if len(r.Timeline) > 0 {
			if ce.depth != 0 {
				return nil, bad("checkpoint depth")
			}
			data = r.Timeline
			break
		}
		if r.Action != "edit" || ce.depth < 1 || ce.parentContent < 1 || ce.parentContent >= content {
			return nil, bad("invalid delta anchor")
		}
		path = append(path, content)
		content = ce.parentContent
	}
	for i := len(path) - 1; i >= 0; i-- {
		if e := ctx.Err(); e != nil {
			return nil, e
		}
		r, e := j.readAccepted(path[i])
		if e != nil {
			return nil, e
		}
		data, e = executeCommand(data, r.Command)
		if e != nil {
			return nil, e
		}
		if jhash(data) != j.entries[path[i]].documentHash {
			return nil, bad("delta replay digest mismatch")
		}
	}
	if jhash(data) != j.entries[seq].documentHash {
		return nil, bad("history target digest mismatch")
	}
	return data, nil
}
func (j *Journal) candidate(ctx context.Context, r journalRecord, b []byte) (journalCandidate, error) {
	var c journalCandidate
	if e := ctx.Err(); e != nil {
		return c, e
	}
	n := j.n() + 1
	if n != r.Sequence || n > MaxJournalRevisions || j.ids[r.RevisionID] || j.used+int64(len(b)) > MaxJournalBytes {
		return c, bad("journal capacity or revision identity")
	}
	c.e = journalEntry{revision: r.RevisionID, documentHash: r.DocumentSHA256, recordHash: jhash(b), content: n}
	c.undo = append([]int(nil), j.undo...)
	c.redo = append([]int(nil), j.redo...)
	if n == 1 {
		if r.Action != "init" {
			return c, bad("missing genesis")
		}
		c.data = r.Timeline
		return c, nil
	}
	prev := j.entries[n-1]
	if r.ProjectID != j.project || r.WorkspaceID != j.workspace || r.ParentRevision != prev.revision || r.PreviousSHA256 != prev.recordHash {
		return c, bad("journal chain mismatch")
	}
	switch r.Action {
	case "edit":
		var e error
		c.data, e = executeCommand(j.data, r.Command)
		if e != nil {
			return c, e
		}
		if bytes.Equal(c.data, j.data) {
			return c, bad("no-op delta")
		}
		parent := j.entries[prev.content]
		if parent.depth >= CheckpointDepth {
			if !bytes.Equal(c.data, r.Timeline) {
				return c, bad("required checkpoint mismatch")
			}
		} else {
			if len(r.Timeline) != 0 {
				return c, bad("unexpected checkpoint")
			}
			c.e.parentContent = prev.content
			c.e.depth = parent.depth + 1
		}
		c.undo = append(c.undo, n-1)
		c.redo = nil
	case "undo":
		if len(c.undo) == 0 || r.Target != c.undo[len(c.undo)-1] {
			return c, bad("undo target mismatch")
		}
		c.undo = c.undo[:len(c.undo)-1]
		c.redo = append(c.redo, n-1)
	case "redo":
		if len(c.redo) == 0 || r.Target != c.redo[len(c.redo)-1] {
			return c, bad("redo target mismatch")
		}
		c.redo = c.redo[:len(c.redo)-1]
		c.undo = append(c.undo, n-1)
	default:
		return c, bad("invalid action")
	}
	if r.Action != "edit" {
		var e error
		c.data, e = j.materialize(ctx, r.Target)
		if e != nil {
			return c, e
		}
		c.e.content = j.entries[r.Target].content
	}
	if jhash(c.data) != r.DocumentSHA256 {
		return c, bad("journal result digest mismatch")
	}
	return c, nil
}
func (j *Journal) accept(r journalRecord, b []byte, c journalCandidate) {
	j.entries = append(j.entries, c.e)
	j.ids[r.RevisionID] = true
	j.project = r.ProjectID
	j.workspace = r.WorkspaceID
	j.data = c.data
	j.undo, j.redo = c.undo, c.redo
	j.used += int64(len(b))
}
func openJournal(ctx context.Context, s journalStore) (*Journal, error) {
	if ctx == nil || s == nil {
		return nil, bad("journal context or store missing")
	}
	j := emptyJournal(s)
	ok := false
	defer func() {
		if !ok {
			_ = s.close()
		}
	}()
	n, e := s.count()
	if e != nil {
		return nil, e
	}
	if n < 1 || n > MaxJournalRevisions {
		return nil, bad("no complete journal or revision cap")
	}
	for i := 1; i <= n; i++ {
		if e = ctx.Err(); e != nil {
			return nil, e
		}
		b, x := s.read(i)
		if x != nil {
			return nil, x
		}
		r, x := parseJournalRecord(b)
		if x != nil {
			return nil, x
		}
		c, x := j.candidate(ctx, r, b)
		if x != nil {
			return nil, x
		}
		j.accept(r, b, c)
	}
	if again, x := s.count(); x != nil || again != n {
		return nil, bad("journal changed during open; reopen")
	}
	ok = true
	return j, nil
}
func initJournal(ctx context.Context, s journalStore, project, workspace string, d Document) (*Journal, error) {
	if ctx == nil || s == nil {
		return nil, bad("journal context or store missing")
	}
	j := emptyJournal(s)
	ok := false
	defer func() {
		if !ok {
			_ = s.close()
		}
	}()
	n, e := s.count()
	if e != nil {
		return nil, e
	}
	if n != 0 {
		return nil, bad("refuse to initialize existing journal")
	}
	if project == "" {
		project, e = timeline.NewID()
		if e != nil {
			return nil, e
		}
	}
	if workspace == "" {
		workspace, e = timeline.NewID()
		if e != nil {
			return nil, e
		}
	}
	data, e := d.Bytes()
	if e != nil {
		return nil, e
	}
	id, e := timeline.NewID()
	if e != nil {
		return nil, e
	}
	r := journalRecord{Format: JournalFormat, ProjectID: project, WorkspaceID: workspace, RevisionID: id, Sequence: 1, Action: "init", DocumentSHA256: jhash(data), Timeline: data}
	if e = j.commit(ctx, r); e != nil {
		return nil, e
	}
	ok = true
	return j, nil
}
func (j *Journal) head() (Head, error) {
	if j.poisoned || j.n() == 0 {
		return Head{}, ErrReopenJournal
	}
	e := j.entries[j.n()]
	return Head{WorkspaceID: j.workspace, ProjectID: j.project, RevisionID: e.revision, Sequence: j.n(), DocumentSHA256: e.documentHash, Timeline: append(json.RawMessage(nil), j.data...), CanUndo: len(j.undo) > 0, CanRedo: len(j.redo) > 0}, nil
}
func (j *Journal) Head() (Head, error) {
	j.mu.Lock()
	defer j.mu.Unlock()
	if e := j.checkHead(); e != nil {
		return Head{}, e
	}
	return j.head()
}
func (j *Journal) Document() (Document, error) {
	h, e := j.Head()
	if e != nil {
		return Document{}, e
	}
	return Parse(h.Timeline)
}
func (j *Journal) Close() error {
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.store == nil {
		return nil
	}
	s := j.store
	j.store = nil
	j.poisoned = true
	return s.close()
}
func (j *Journal) checkHead() error {
	if j.poisoned || j.n() == 0 || j.store == nil {
		return ErrReopenJournal
	}
	n, e := j.store.count()
	if e != nil || n != j.n() {
		j.poisoned = true
		return ErrReopenJournal
	}
	if checker, ok := j.store.(interface{ checkPrefix(int) error }); ok {
		if e = checker.checkPrefix(j.n()); e != nil {
			j.poisoned = true
			return errors.Join(ErrReopenJournal, e)
		}
	} else {
		for index := 1; index <= j.n(); index++ {
			b, x := j.store.read(index)
			if x != nil || jhash(b) != j.entries[index].recordHash {
				j.poisoned = true
				return ErrReopenJournal
			}
		}
	}
	if _, e = j.readAccepted(j.n()); e != nil {
		j.poisoned = true
		return errors.Join(ErrReopenJournal, e)
	}
	return nil
}
func (j *Journal) expected(revision string) error {
	if e := j.checkHead(); e != nil {
		return e
	}
	if revision != j.entries[j.n()].revision {
		return ErrStaleRevision
	}
	return nil
}
func (j *Journal) commit(ctx context.Context, r journalRecord) error {
	b, e := r.bytes()
	if e != nil {
		return e
	}
	r, e = parseJournalRecord(b)
	if e != nil {
		return e
	}
	c, e := j.candidate(ctx, r, b)
	if e != nil {
		return e
	}
	if j.n() > 0 {
		if e = j.checkHead(); e != nil {
			return e
		}
	}
	if e = ctx.Err(); e != nil {
		return e
	}
	if e = j.store.publish(r.Sequence, b); e != nil {
		j.poisoned = true
		return errors.Join(ErrReopenJournal, e)
	}
	j.accept(r, b, c)
	return nil
}
func (j *Journal) next(ctx context.Context, action string, raw, data []byte, target int) (Head, error) {
	id, e := timeline.NewID()
	if e != nil {
		return Head{}, e
	}
	prev := j.entries[j.n()]
	r := journalRecord{Format: JournalFormat, ProjectID: j.project, WorkspaceID: j.workspace, RevisionID: id, Sequence: j.n() + 1, ParentRevision: prev.revision, PreviousSHA256: prev.recordHash, DocumentSHA256: jhash(data), Action: action, Command: raw, Target: target}
	if action == "edit" && j.entries[prev.content].depth >= CheckpointDepth {
		r.Timeline = data
	}
	if e = j.commit(ctx, r); e != nil {
		return Head{}, e
	}
	return j.head()
}
func (j *Journal) Apply(ctx context.Context, expected string, c Command) (Head, error) {
	j.mu.Lock()
	defer j.mu.Unlock()
	if ctx == nil {
		return Head{}, bad("missing context")
	}
	if e := j.expected(expected); e != nil {
		return Head{}, e
	}
	if e := ctx.Err(); e != nil {
		return Head{}, e
	}
	raw, e := c.Bytes()
	if e != nil {
		return Head{}, e
	}
	data, e := executeCommand(j.data, raw)
	if e != nil {
		return Head{}, e
	}
	if bytes.Equal(data, j.data) {
		return j.head()
	}
	return j.next(ctx, "edit", raw, data, 0)
}
func (j *Journal) history(ctx context.Context, expected, action string) (Head, error) {
	j.mu.Lock()
	defer j.mu.Unlock()
	if ctx == nil {
		return Head{}, bad("missing context")
	}
	if e := j.expected(expected); e != nil {
		return Head{}, e
	}
	stack := j.undo
	if action == "redo" {
		stack = j.redo
	}
	if len(stack) == 0 {
		return Head{}, bad("nothing to " + action)
	}
	target := stack[len(stack)-1]
	data, e := j.materialize(ctx, target)
	if e != nil {
		return Head{}, e
	}
	return j.next(ctx, action, nil, data, target)
}
func (j *Journal) Undo(ctx context.Context, expected string) (Head, error) {
	return j.history(ctx, expected, "undo")
}
func (j *Journal) Redo(ctx context.Context, expected string) (Head, error) {
	return j.history(ctx, expected, "redo")
}
