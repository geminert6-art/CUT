//go:build go1.25 && ((linux && !android) || (android && (amd64 || arm64)))

package timeline2

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"github.com/geminert6-art/cut/timeline"
	"io"
	"os"
	"path/filepath"
	"syscall"
)

func privateInfo(i os.FileInfo, dir bool) bool {
	if i == nil || i.Mode().Perm()&0077 != 0 {
		return false
	}
	st, ok := i.Sys().(*syscall.Stat_t)
	return ok && int(st.Uid) == os.Geteuid() && ((dir && i.IsDir()) || (!dir && i.Mode().IsRegular()))
}

type diskJournal struct {
	path     string
	root     *os.Root
	identity os.FileInfo
	accepted map[int]os.FileInfo
}

func newDiskJournal(path string, create bool) (*diskJournal, error) {
	a, e := filepath.Abs(path)
	if e != nil {
		return nil, e
	}
	parent, leaf := filepath.Dir(a), filepath.Base(a)
	pi, e := os.Lstat(parent)
	if e != nil || !privateInfo(pi, true) {
		return nil, bad("journal requires existing app-owned private parent")
	}
	p, e := os.OpenRoot(parent)
	if e != nil {
		return nil, e
	}
	defer p.Close()
	anchored, e := p.Stat(".")
	if e != nil || !os.SameFile(pi, anchored) {
		return nil, bad("parent identity changed")
	}
	if create {
		if e = p.Mkdir(leaf, 0700); e != nil {
			return nil, e
		}
		f, x := p.Open(".")
		if x != nil {
			return nil, x
		}
		x = f.Sync()
		y := f.Close()
		if x != nil || y != nil {
			return nil, errors.Join(x, y)
		}
	}
	li, e := p.Lstat(leaf)
	if e != nil || !privateInfo(li, true) {
		return nil, bad("private V2 directory required")
	}
	r, e := p.OpenRoot(leaf)
	if e != nil {
		return nil, e
	}
	s := &diskJournal{path: a, root: r, identity: li, accepted: map[int]os.FileInfo{}}
	if e = s.check(); e != nil {
		_ = r.Close()
		return nil, e
	}
	return s, nil
}
func (s *diskJournal) check() error {
	a, e := os.Lstat(s.path)
	if e != nil || !privateInfo(a, true) || !os.SameFile(a, s.identity) {
		return bad("V2 directory identity changed")
	}
	b, e := s.root.Stat(".")
	if e != nil || !privateInfo(b, true) || !os.SameFile(a, b) {
		return bad("V2 held root identity changed")
	}
	return nil
}
func (s *diskJournal) close() error { return s.root.Close() }
func (s *diskJournal) count() (int, error) {
	if e := s.check(); e != nil {
		return 0, e
	}
	f, e := s.root.Open(".")
	if e != nil {
		return 0, e
	}
	defer f.Close()
	known := map[string]bool{}
	total := 0
	for {
		ls, x := f.ReadDir(128)
		for _, entry := range ls {
			total++
			if total > 2*MaxJournalRevisions+128 {
				return 0, bad("directory entry cap")
			}
			name := entry.Name()
			if commitV2.MatchString(name) {
				known[name] = true
				if len(known) > MaxJournalRevisions {
					return 0, bad("revision cap")
				}
			} else if !isV2Stage(name) {
				return 0, bad("unexpected V2 directory entry")
			}
		}
		if x == io.EOF {
			break
		}
		if x != nil {
			return 0, x
		}
	}
	for n := 1; n <= len(known); n++ {
		if !known[journalName(n)] {
			return 0, bad("missing V2 committed record")
		}
	}
	return len(known), s.check()
}
func (s *diskJournal) readName(name string) ([]byte, os.FileInfo, error) {
	if e := s.check(); e != nil {
		return nil, nil, e
	}
	i, e := s.root.Lstat(name)
	if e != nil || !privateInfo(i, false) || i.Size() < 1 || i.Size() > MaxJournalRecord {
		return nil, nil, bad("bounded ordinary private record required")
	}
	f, e := s.root.OpenFile(name, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if e != nil {
		return nil, nil, e
	}
	defer f.Close()
	a, e := f.Stat()
	if e != nil || !privateInfo(a, false) || !os.SameFile(i, a) || a.Size() != i.Size() {
		return nil, nil, bad("record identity changed")
	}
	b, e := io.ReadAll(io.LimitReader(f, MaxJournalRecord+1))
	if e != nil || int64(len(b)) != a.Size() {
		return nil, nil, bad("record bytes changed")
	}
	after, e := f.Stat()
	if e != nil || !privateInfo(after, false) || !os.SameFile(a, after) || after.Size() != a.Size() || !after.ModTime().Equal(a.ModTime()) {
		return nil, nil, bad("record changed during read")
	}
	leaf, e := s.root.Lstat(name)
	if e != nil || !privateInfo(leaf, false) || !os.SameFile(after, leaf) || leaf.Size() != after.Size() {
		return nil, nil, bad("record name changed")
	}
	if e = s.check(); e != nil {
		return nil, nil, e
	}
	return b, after, nil
}
func (s *diskJournal) read(n int) ([]byte, error) {
	if n < 1 || n > MaxJournalRevisions {
		return nil, bad("revision bound")
	}
	b, i, e := s.readName(journalName(n))
	if e != nil {
		return nil, e
	}
	if old := s.accepted[n]; old != nil && (!os.SameFile(old, i) || old.Size() != i.Size() || !old.ModTime().Equal(i.ModTime())) {
		return nil, bad("committed record identity changed")
	}
	s.accepted[n] = i
	return b, nil
}
func (s *diskJournal) publish(n int, b []byte) error {
	if n < 1 || n > MaxJournalRevisions || len(b) < 1 || len(b) > MaxJournalRecord {
		return bad("publication bound")
	}
	if e := s.check(); e != nil {
		return e
	}
	id, e := timeline.NewID()
	if e != nil {
		return e
	}
	stage := ".cut-v2-stage-" + id
	f, e := s.root.OpenFile(stage, os.O_WRONLY|os.O_CREATE|os.O_EXCL|syscall.O_NOFOLLOW, 0600)
	if e != nil {
		return e
	}
	i, e := f.Stat()
	if e != nil || !privateInfo(i, false) {
		_ = f.Close()
		return bad("stage identity")
	}
	defer f.Close()
	safeCleanup := true
	defer func() {
		if !safeCleanup || s.check() != nil {
			return
		}
		if a, x := s.root.Lstat(stage); x == nil && privateInfo(a, false) && os.SameFile(i, a) {
			_ = s.root.Remove(stage)
		}
	}()
	m, e := f.Write(b)
	if e != nil {
		return e
	}
	if m != len(b) {
		return io.ErrShortWrite
	}
	if e = f.Sync(); e != nil {
		return e
	}
	if e = f.Close(); e != nil {
		return e
	}
	actual, a, e := s.readName(stage)
	if e != nil || !os.SameFile(i, a) || !bytes.Equal(actual, b) {
		return bad("stage verification")
	}
	safeCleanup = false
	if e = s.publishStage(stage, journalName(n)); e != nil {
		return fmt.Errorf("no-replace V2 publication failed: %w", e)
	}
	safeCleanup = false
	actual, a, e = s.readName(journalName(n))
	if e != nil || !os.SameFile(i, a) || !bytes.Equal(actual, b) {
		return ErrReopenJournal
	}
	d, e := s.root.Open(".")
	if e != nil {
		return ErrReopenJournal
	}
	e = d.Sync()
	c := d.Close()
	if e != nil || c != nil || s.check() != nil {
		return ErrReopenJournal
	}
	s.accepted[n] = a
	safeCleanup = true
	return nil
}
func (s *diskJournal) checkPrefix(n int) error {
	if len(s.accepted) != n {
		return bad("incomplete accepted journal identity ledger")
	}
	for i := 1; i <= n; i++ {
		old := s.accepted[i]
		at, e := s.root.Lstat(journalName(i))
		if e != nil || !privateInfo(at, false) || old == nil || !os.SameFile(old, at) || old.Size() != at.Size() || !old.ModTime().Equal(at.ModTime()) {
			return bad("committed history changed")
		}
	}
	return s.check()
}
func InitJournal(ctx context.Context, path, project, workspace string, d Document) (*Journal, error) {
	if ctx == nil {
		return nil, bad("missing context")
	}
	if e := ctx.Err(); e != nil {
		return nil, e
	}
	if _, e := d.Bytes(); e != nil {
		return nil, e
	}
	if (project != "" && !uuid.MatchString(project)) || (workspace != "" && !uuid.MatchString(workspace)) {
		return nil, bad("invalid genesis identity")
	}
	s, e := newDiskJournal(path, true)
	if e != nil {
		return nil, e
	}
	return initJournal(ctx, s, project, workspace, d)
}
func OpenJournal(ctx context.Context, path string) (*Journal, error) {
	if ctx == nil {
		return nil, bad("missing context")
	}
	s, e := newDiskJournal(path, false)
	if e != nil {
		return nil, e
	}
	return openJournal(ctx, s)
}
