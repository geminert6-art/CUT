//go:build windows && (amd64 || arm64) && go1.25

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

type winJournal struct {
	path, user         string
	dir                *os.File
	parentID, identity syscall.ByHandleFileInformation
	accepted           map[int]syscall.ByHandleFileInformation
}

func newWinJournal(raw string, create bool) (*winJournal, error) {
	path, parts, e := wPath(raw)
	if e != nil || len(parts) == 0 {
		return nil, bad("private journal path required")
	}
	user, e := wCurrentSID()
	if e != nil {
		return nil, e
	}
	parent, e := wWalk(filepath.Dir(path), wDirUse)
	if e != nil {
		return nil, e
	}
	defer parent.Close()
	pi, e := wInfo(parent, true)
	if e != nil || wPrivate(parent, user, false) != nil {
		return nil, bad("ordinary current-account private journal parent required")
	}
	disp := uint32(wOpen)
	var sd uintptr
	if create {
		disp = wCreateNew
		sd, e = wPrivateDescriptor(user, true)
		if e != nil {
			return nil, e
		}
		defer syscall.LocalFree(syscall.Handle(sd))
	}
	f, e := wOpenRelative(parent, filepath.Base(path), wDirUse, wShare, disp, true, sd)
	if e != nil {
		return nil, e
	}
	i, e := wInfo(f, true)
	if e != nil {
		_ = f.Close()
		return nil, e
	}
	s := &winJournal{path: path, user: user, dir: f, parentID: pi, identity: i, accepted: map[int]syscall.ByHandleFileInformation{}}
	if e = s.check(); e != nil {
		_ = f.Close()
		return nil, e
	}
	return s, nil
}
func (s *winJournal) checked() (*os.File, error) {
	i, e := wInfo(s.dir, true)
	if e != nil || !wSame(i, s.identity) || wPrivate(s.dir, s.user, true) != nil {
		return nil, bad("held Windows V2 journal identity/policy changed")
	}
	p, e := wWalk(filepath.Dir(s.path), wDirUse)
	if e != nil {
		return nil, e
	}
	defer p.Close()
	pi, e := wInfo(p, true)
	if e != nil || !wSame(pi, s.parentID) || wPrivate(p, s.user, false) != nil {
		return nil, bad("Windows journal parent identity/policy changed")
	}
	f, e := wOpenRelative(p, filepath.Base(s.path), wDirUse, wShare, wOpen, true, 0)
	if e != nil {
		return nil, e
	}
	i, e = wInfo(f, true)
	if e != nil || !wSame(i, s.identity) || wPrivate(f, s.user, true) != nil {
		_ = f.Close()
		return nil, bad("named Windows V2 journal identity/policy changed")
	}
	return f, nil
}
func (s *winJournal) check() error {
	f, e := s.checked()
	if e != nil {
		return e
	}
	return f.Close()
}
func (s *winJournal) close() error { return s.dir.Close() }
func (s *winJournal) count() (int, error) {
	f, e := s.checked()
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
				return 0, bad("unexpected Windows V2 directory entry")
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
			return 0, bad("missing Windows V2 committed record")
		}
	}
	return len(known), s.check()
}
func (s *winJournal) openLeaf(name string) (*os.File, error) {
	if !commitV2.MatchString(name) && !isV2Stage(name) {
		return nil, bad("invalid journal record name")
	}
	share := uint32(syscall.FILE_SHARE_READ | syscall.FILE_SHARE_DELETE)
	if isV2Stage(name) {
		share = wShare
	}
	return wOpenRelative(s.dir, name, wGenericRead, share, wOpen, false, 0)
}
func (s *winJournal) readName(name string) ([]byte, syscall.ByHandleFileInformation, error) {
	var empty syscall.ByHandleFileInformation
	if e := s.check(); e != nil {
		return nil, empty, e
	}
	f, e := s.openLeaf(name)
	if e != nil {
		return nil, empty, e
	}
	defer f.Close()
	a, e := wInfo(f, false)
	if e != nil || a.VolumeSerialNumber != s.identity.VolumeSerialNumber || wSize(a) < 1 || wSize(a) > MaxJournalRecord || wPrivate(f, s.user, true) != nil {
		return nil, empty, bad("bounded private ordinary Windows record required")
	}
	b, e := io.ReadAll(io.LimitReader(f, MaxJournalRecord+1))
	if e != nil || uint64(len(b)) != wSize(a) {
		return nil, empty, bad("Windows record length changed")
	}
	after, e := wInfo(f, false)
	if e != nil || !wRecordSame(a, after) || wPrivate(f, s.user, true) != nil {
		return nil, empty, bad("Windows record changed during read")
	}
	leaf, e := s.openLeaf(name)
	if e != nil {
		return nil, empty, e
	}
	defer leaf.Close()
	i, e := wInfo(leaf, false)
	if e != nil || !wRecordSame(after, i) {
		return nil, empty, bad("Windows record name changed")
	}
	if e = s.check(); e != nil {
		return nil, empty, e
	}
	return b, after, nil
}
func (s *winJournal) read(n int) ([]byte, error) {
	if n < 1 || n > MaxJournalRevisions {
		return nil, bad("revision bound")
	}
	b, i, e := s.readName(journalName(n))
	if e != nil {
		return nil, e
	}
	if old, ok := s.accepted[n]; ok && !wRecordSame(old, i) {
		return nil, bad("Windows committed record identity changed")
	}
	s.accepted[n] = i
	return b, nil
}
func (s *winJournal) checkPrefix(n int) error {
	if len(s.accepted) != n {
		return bad("incomplete accepted Windows journal identity ledger")
	}
	if e := s.check(); e != nil {
		return e
	}
	for index := 1; index <= n; index++ {
		old, ok := s.accepted[index]
		if !ok {
			return bad("missing accepted Windows record")
		}
		f, e := s.openLeaf(journalName(index))
		if e != nil {
			return e
		}
		at, e := wInfo(f, false)
		private := wPrivate(f, s.user, true)
		closeErr := f.Close()
		if e != nil || private != nil || closeErr != nil || !wRecordSame(old, at) {
			return bad("Windows committed history identity/policy changed")
		}
	}
	return s.check()
}
func (s *winJournal) publish(n int, b []byte) error {
	if n < 1 || n > MaxJournalRevisions || len(b) < 1 || len(b) > MaxJournalRecord {
		return bad("publication bound")
	}
	if _, known := s.accepted[n]; known {
		return bad("refuse known committed record")
	}
	if e := s.check(); e != nil {
		return e
	}
	id, e := timeline.NewID()
	if e != nil {
		return e
	}
	stage := ".cut-v2-stage-" + id
	sd, e := wPrivateDescriptor(s.user, false)
	if e != nil {
		return e
	}
	defer syscall.LocalFree(syscall.Handle(sd))
	f, e := wOpenRelative(s.dir, stage, wGenericRead|wGenericWrite|wDelete, syscall.FILE_SHARE_READ|syscall.FILE_SHARE_DELETE, wCreateNew, false, sd)
	if e != nil {
		return e
	}
	defer f.Close()
	i, e := wInfo(f, false)
	if e != nil || i.VolumeSerialNumber != s.identity.VolumeSerialNumber || wPrivate(f, s.user, true) != nil {
		return bad("Windows stage identity or ACL")
	}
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
	actual, a, e := s.readName(stage)
	if e != nil || !wSame(i, a) || !bytes.Equal(actual, b) {
		return bad("Windows stage verification")
	}
	dest := journalName(n)
	if e = wMoveNoReplace(f, s.dir, dest); e != nil {
		return fmt.Errorf("Windows no-replace journal publication: %w", e)
	}
	if e = f.Sync(); e != nil {
		return ErrReopenJournal
	}
	if e = f.Close(); e != nil {
		return ErrReopenJournal
	}
	if old, e := s.openLeaf(stage); !errors.Is(e, os.ErrNotExist) {
		if old != nil {
			_ = old.Close()
		}
		return ErrReopenJournal
	}
	actual, a, e = s.readName(dest)
	if e != nil || !wSame(i, a) || !bytes.Equal(actual, b) || s.check() != nil {
		return ErrReopenJournal
	}
	s.accepted[n] = a
	return nil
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
	s, e := newWinJournal(path, true)
	if e != nil {
		return nil, e
	}
	return initJournal(ctx, s, project, workspace, d)
}
func OpenJournal(ctx context.Context, path string) (*Journal, error) {
	if ctx == nil {
		return nil, bad("missing context")
	}
	if e := ctx.Err(); e != nil {
		return nil, e
	}
	s, e := newWinJournal(path, false)
	if e != nil {
		return nil, e
	}
	return openJournal(ctx, s)
}
func CreatePrivateJournalParent(raw string) error {
	path, parts, e := wPath(raw)
	if e != nil || len(parts) == 0 {
		return bad("private parent path required")
	}
	user, e := wCurrentSID()
	if e != nil {
		return e
	}
	p, e := wWalk(filepath.Dir(path), wDirUse)
	if e != nil {
		return e
	}
	defer p.Close()
	if e = wPrivate(p, user, false); e != nil {
		return e
	}
	sd, e := wPrivateDescriptor(user, true)
	if e != nil {
		return e
	}
	defer syscall.LocalFree(syscall.Handle(sd))
	f, e := wOpenRelative(p, filepath.Base(path), wDirUse, wShare, wCreateNew, true, sd)
	if e != nil {
		return e
	}
	defer f.Close()
	a, e := wInfo(f, true)
	if e != nil || wPrivate(f, user, true) != nil {
		return bad("private parent creation unconfirmed")
	}
	g, e := wWalk(path, wDirUse)
	if e != nil {
		return e
	}
	defer g.Close()
	b, e := wInfo(g, true)
	if e != nil || !wSame(a, b) || wPrivate(g, user, true) != nil {
		return bad("private parent identity changed")
	}
	return nil
}
