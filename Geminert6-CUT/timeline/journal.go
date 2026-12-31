package timeline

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
	"regexp"
	"runtime"
	"sort"
	"sync"
)

const MaxRevisions = 512
const maxRecord = MaxDocument + 4096
const MaxJournalBytes = 128 << 20

var commitName = regexp.MustCompile("^commit-[0-9]{8}\\.json$")

// Snapshot is a local immutable capture. ProjectID/RevisionID/Parents and the
// timeline document can be packaged by suite-format. Sequence, Action and
// PreviousSHA256 are local recovery metadata, never portable ancestry rules.
type Snapshot struct {
	ProjectID      string          `json:"projectId"`
	RevisionID     string          `json:"revisionId"`
	Parents        []string        `json:"parents"`
	Sequence       int             `json:"sequence"`
	Action         string          `json:"action"`
	PreviousSHA256 string          `json:"previousSha256"`
	DocumentSHA256 string          `json:"documentSha256"`
	Timeline       json.RawMessage `json:"timeline"`
}
type entry struct {
	revision     string
	recordHash   string
	documentHash string
}

// Journal uses no mutable HEAD file. A publication is one immutable generation
// written and flushed privately, then atomically published under a new numbered name
// without replacement. A crash leaves the old prefix or the new complete file.
// No asset bytes are written by this journal. Use an app-owned local directory;
// filesystem/provider atomicity and OS-native access gates must be qualified by
// adapters before using it in a shipping Windows/Android/Apple application.
type Journal struct {
	mu         sync.Mutex
	dir        string
	identity   os.FileInfo
	head       Snapshot
	entries    []entry
	bytes      int64
	undo, redo []int
}

var ErrPublicationUnconfirmed = errors.New("new generation publication identity or bytes are unconfirmed; reopen journal")

var ErrDurabilityUnconfirmed = errors.New("commit is published but directory durability is unconfirmed; reopen journal")

func sha(b []byte) string { h := sha256.Sum256(b); return hex.EncodeToString(h[:]) }
func name(n int) string   { return fmt.Sprintf("commit-%08d.json", n) }
func root(dir string) (string, os.FileInfo, error) {
	a, e := filepath.Abs(dir)
	if e != nil {
		return "", nil, e
	}
	i, e := os.Lstat(a)
	if e != nil {
		return "", nil, e
	}
	if !i.IsDir() || i.Mode()&os.ModeSymlink != 0 || (runtime.GOOS != "windows" && i.Mode().Perm()&0077 != 0) {
		return "", nil, bad("journal requires a real app-private local directory")
	}
	return a, i, nil
}
func (j *Journal) checkRoot() error {
	_, i, e := root(j.dir)
	if e != nil {
		return e
	}
	if !os.SameFile(j.identity, i) {
		return bad("journal directory identity changed")
	}
	return nil
}
func readBounded(path string, limit int) ([]byte, error) {
	i, e := os.Lstat(path)
	if e != nil {
		return nil, e
	}
	if !i.Mode().IsRegular() || i.Size() < 1 || i.Size() > int64(limit) {
		return nil, bad("record is not a bounded regular file")
	}
	f, e := os.Open(path)
	if e != nil {
		return nil, e
	}
	defer f.Close()
	s, e := f.Stat()
	if e != nil || !os.SameFile(i, s) {
		return nil, bad("record identity changed")
	}
	b, e := io.ReadAll(io.LimitReader(f, int64(limit)+1))
	if e != nil {
		return nil, e
	}
	if len(b) > limit || int64(len(b)) != s.Size() {
		return nil, bad("record size changed")
	}
	return b, nil
}
func (s Snapshot) bytes() ([]byte, error) {
	if !uuid.MatchString(s.ProjectID) || !uuid.MatchString(s.RevisionID) || s.Parents == nil || s.Sequence < 1 || s.Sequence > MaxRevisions {
		return nil, bad("invalid local revision identity")
	}
	d, e := Parse(s.Timeline)
	if e != nil {
		return nil, e
	}
	s.Timeline, e = d.Bytes()
	if e != nil {
		return nil, e
	}
	if s.DocumentSHA256 != sha(s.Timeline) {
		return nil, bad("document digest mismatch")
	}
	b, e := json.Marshal(s)
	if e != nil || len(b) > maxRecord {
		return nil, bad("record bound")
	}
	o, e := parseObject(b, maxRecord)
	if e != nil {
		return nil, e
	}
	return canonical(o), nil
}
func parseSnapshot(b []byte) (Snapshot, error) {
	var s Snapshot
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	if e := dec.Decode(&s); e != nil {
		return s, e
	}
	check, e := s.bytes()
	if e != nil {
		return s, e
	}
	if !bytes.Equal(check, b) {
		return Snapshot{}, bad("noncanonical or changed journal record")
	}
	return s, nil
}
func (j *Journal) read(n int) (Snapshot, []byte, error) {
	if e := j.checkRoot(); e != nil {
		return Snapshot{}, nil, e
	}
	b, e := readBounded(filepath.Join(j.dir, name(n)), maxRecord)
	if e != nil {
		return Snapshot{}, nil, e
	}
	s, e := parseSnapshot(b)
	if e != nil {
		return s, nil, e
	}
	if n <= len(j.entries) && sha(b) != j.entries[n-1].recordHash {
		return Snapshot{}, nil, bad("published immutable revision was changed")
	}
	return s, b, nil
}
func (j *Journal) validateNext(s Snapshot) ([]int, []int, error) {
	n := len(j.entries) + 1
	if s.Sequence != n {
		return nil, nil, bad("journal sequence gap")
	}
	u, r := append([]int(nil), j.undo...), append([]int(nil), j.redo...)
	if n == 1 {
		if s.Action != "init" || len(s.Parents) != 0 || s.PreviousSHA256 != "" {
			return nil, nil, bad("invalid initial local revision")
		}
		return nil, nil, nil
	}
	prev := j.entries[n-2]
	if s.ProjectID != j.head.ProjectID || len(s.Parents) != 1 || s.Parents[0] != prev.revision || s.PreviousSHA256 != prev.recordHash || s.RevisionID == s.Parents[0] {
		return nil, nil, bad("revision chain mismatch")
	}
	for _, x := range j.entries {
		if x.revision == s.RevisionID {
			return nil, nil, bad("reused revision identity")
		}
	}
	h := sha(s.Timeline)
	switch s.Action {
	case "edit":
		if h == prev.documentHash {
			return nil, nil, bad("edit does not change document")
		}
		u = append(u, n-1)
		r = nil
	case "undo":
		if len(u) == 0 || h != j.entries[u[len(u)-1]-1].documentHash {
			return nil, nil, bad("undo history mismatch")
		}
		u = u[:len(u)-1]
		r = append(r, n-1)
	case "redo":
		if len(r) == 0 || h != j.entries[r[len(r)-1]-1].documentHash {
			return nil, nil, bad("redo history mismatch")
		}
		r = r[:len(r)-1]
		u = append(u, n-1)
	default:
		return nil, nil, bad("unknown journal operation")
	}
	return u, r, nil
}
func (j *Journal) accept(s Snapshot, b []byte, u, r []int) {
	j.entries = append(j.entries, entry{s.RevisionID, sha(b), sha(s.Timeline)})
	j.head = s
	j.bytes += int64(len(b))
	j.undo, j.redo = u, r
}

func Open(dir string) (*Journal, error) {
	a, identity, e := root(dir)
	if e != nil {
		return nil, e
	}
	j := &Journal{dir: a, identity: identity}
	ls, e := os.ReadDir(a)
	if e != nil {
		return nil, e
	}
	names := []string{}
	for _, x := range ls {
		if commitName.MatchString(x.Name()) {
			names = append(names, x.Name())
			if len(names) > MaxRevisions {
				return nil, bad("revision cap")
			}
		}
	}
	sort.Strings(names)
	if len(names) == 0 {
		return nil, bad("no complete committed revision")
	}
	for i, f := range names {
		n := i + 1
		if f != name(n) {
			return nil, bad("missing revision; never silently pick a different head")
		}
		s, b, e := j.read(n)
		if e != nil {
			return nil, e
		}
		if j.bytes+int64(len(b)) > MaxJournalBytes {
			return nil, bad("journal byte capacity")
		}
		u, r, e := j.validateNext(s)
		if e != nil {
			return nil, e
		}
		j.accept(s, b, u, r)
	}
	return j, nil
}
func Init(dir, projectID string, d Document) (*Journal, error) {
	b, e := d.Bytes()
	if e != nil {
		return nil, e
	}
	if projectID == "" {
		projectID, e = NewID()
		if e != nil {
			return nil, e
		}
	}
	if !uuid.MatchString(projectID) {
		return nil, bad("invalid project ID")
	}
	if e = os.Mkdir(dir, 0700); e != nil {
		return nil, e
	}
	a, i, e := root(dir)
	if e != nil {
		return nil, e
	}
	j := &Journal{dir: a, identity: i}
	id, e := NewID()
	if e != nil {
		return nil, e
	}
	s := Snapshot{ProjectID: projectID, RevisionID: id, Parents: []string{}, Sequence: 1, Action: "init", DocumentSHA256: sha(b), Timeline: b}
	if e = j.publish(s); e != nil {
		return j, e
	}
	return j, nil
}
func (j *Journal) publish(s Snapshot) error {
	if e := j.checkRoot(); e != nil {
		return e
	}
	if len(j.entries) > 0 {
		if _, _, e := j.read(len(j.entries)); e != nil {
			return e
		}
	}
	if len(j.entries) >= MaxRevisions {
		return bad("local revision capacity; pack current revision into a new workspace")
	}
	b, e := s.bytes()
	if e != nil {
		return e
	}
	if j.bytes+int64(len(b)) > MaxJournalBytes {
		return bad("journal byte capacity")
	}
	s, e = parseSnapshot(b)
	if e != nil {
		return e
	}
	u, r, e := j.validateNext(s)
	if e != nil {
		return e
	}
	f, e := os.CreateTemp(j.dir, ".cut-stage-")
	if e != nil {
		return e
	}
	temp := f.Name()
	var stageID os.FileInfo
	defer func() { cleanupGeneration(j, temp, stageID) }()
	defer f.Close()
	stageID, e = f.Stat()
	if e != nil {
		return e
	}
	if _, e = f.Write(b); e != nil {
		return e
	}
	if e = f.Sync(); e != nil {
		return e
	}
	if e = f.Close(); e != nil {
		return e
	}
	if e = j.checkRoot(); e != nil {
		return e
	}
	dest := filepath.Join(j.dir, name(s.Sequence))
	published, e := publishGeneration(j, temp, dest, stageID, b)
	if !published {
		return e
	}
	j.accept(s, b, u, r)
	if e != nil {
		return e
	}
	// File content was already synced. Commit directory metadata where the
	// actual local filesystem exposes that capability. Nonqualified platforms
	// must not claim this proves power-loss durability.
	if runtime.GOOS != "windows" && runtime.GOOS != "android" {
		dir, e := os.Open(j.dir)
		if e != nil {
			return ErrDurabilityUnconfirmed
		}
		e = dir.Sync()
		c := dir.Close()
		if e != nil || c != nil {
			return ErrDurabilityUnconfirmed
		}
	}
	return nil
}
func (j *Journal) Head() Snapshot {
	j.mu.Lock()
	defer j.mu.Unlock()
	s := j.head
	s.Parents = append([]string{}, s.Parents...)
	s.Timeline = append(json.RawMessage(nil), s.Timeline...)
	return s
}
func (j *Journal) Document() (Document, error) { return Parse(j.Head().Timeline) }
func (j *Journal) next(action string, b []byte) error {
	id, e := NewID()
	if e != nil {
		return e
	}
	prev := j.entries[len(j.entries)-1]
	return j.publish(Snapshot{ProjectID: j.head.ProjectID, RevisionID: id, Parents: []string{prev.revision}, Sequence: len(j.entries) + 1, Action: action, PreviousSHA256: prev.recordHash, DocumentSHA256: sha(b), Timeline: b})
}

// Apply autosaves a complete new revision before returning success. A failed
// callback, validation, write or no-clobber publish leaves the prior head.
func (j *Journal) Apply(edit func(*Document) error) error {
	j.mu.Lock()
	defer j.mu.Unlock()
	if len(j.entries) == 0 || edit == nil {
		return bad("journal not initialized or no edit supplied")
	}
	d, e := Parse(j.head.Timeline)
	if e != nil {
		return e
	}
	if e = edit(&d); e != nil {
		return e
	}
	b, e := d.Bytes()
	if e != nil {
		return e
	}
	if bytes.Equal(b, j.head.Timeline) {
		return nil
	}
	return j.next("edit", b)
}
func (j *Journal) Undo() error {
	j.mu.Lock()
	defer j.mu.Unlock()
	if len(j.undo) == 0 {
		return bad("nothing to undo")
	}
	s, _, e := j.read(j.undo[len(j.undo)-1])
	if e != nil {
		return e
	}
	return j.next("undo", s.Timeline)
}
func (j *Journal) Redo() error {
	j.mu.Lock()
	defer j.mu.Unlock()
	if len(j.redo) == 0 {
		return bad("nothing to redo")
	}
	s, _, e := j.read(j.redo[len(j.redo)-1])
	if e != nil {
		return e
	}
	return j.next("redo", s.Timeline)
}
