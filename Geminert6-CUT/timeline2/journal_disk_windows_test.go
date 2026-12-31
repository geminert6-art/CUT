//go:build windows && (amd64 || arm64) && go1.25

package timeline2

import (
	"bytes"
	"context"
	"errors"
	"github.com/geminert6-art/cut/timeline"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"testing"
	"unsafe"
)

func winTestHead(t *testing.T, j *Journal) Head {
	t.Helper()
	h, e := j.Head()
	if e != nil {
		t.Fatal(e)
	}
	return h
}
func winTestRename(t *testing.T, j *Journal, name string) Head {
	t.Helper()
	h, e := j.Apply(context.Background(), winTestHead(t, j).RevisionID, Command{Op: "rename-track", TrackID: recID(2), Name: name})
	if e != nil {
		t.Fatal(e)
	}
	return h
}
func winTestParent(t *testing.T) string {
	t.Helper()
	base := t.TempDir()
	user, e := wCurrentSID()
	if e != nil {
		t.Fatal(e)
	}
	p, e := wWalk(base, wDirUse)
	if e != nil {
		t.Fatal(e)
	}
	defer p.Close()
	sd, e := wPrivateDescriptor(user, true)
	if e != nil {
		t.Fatal(e)
	}
	defer syscall.LocalFree(syscall.Handle(sd))
	f, e := wOpenRelative(p, "private", wDirUse, wShare, wCreateNew, true, sd)
	if e != nil {
		t.Fatal(e)
	}
	if e = wPrivate(f, user, true); e != nil {
		t.Fatal(e)
	}
	if e = f.Close(); e != nil {
		t.Fatal(e)
	}
	return filepath.Join(base, "private")
}
func winTestInit(t *testing.T, parent string) (string, *Journal) {
	t.Helper()
	path := filepath.Join(parent, "journal")
	j, e := InitJournal(context.Background(), path, recID(91), recID(92), recDoc(1280, 720, 30, sec(30), sec(30)))
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() { _ = j.Close() })
	return path, j
}
func TestWindowsJournalABIAndLexical(t *testing.T) {
	if unsafe.Sizeof(wObject{}) != 48 || unsafe.Sizeof(wIO{}) != 16 || unsafe.Sizeof(wName{}) != 544 || unsafe.Offsetof(wName{}.Name) != 20 || unsafe.Sizeof(wUnicode{}) != 16 {
		t.Fatal("unexpected native Windows ABI")
	}
	for _, p := range []string{`C:relative`, `\\server\share\dir`, `\\?\C:\dir`, `C:\dir\..\other`, `C:\file:stream`, `C:\dir.\child`, `C:\dir \child`, `C:\NUL`} {
		if _, _, e := wPath(p); e == nil {
			t.Fatal("accepted ambiguous path", p)
		}
	}
}
func TestWindowsJournalNoReplacePrefixAndPrevalidation(t *testing.T) {
	ctx := context.Background()
	parent := winTestParent(t)
	path := filepath.Join(parent, "journal")
	d := recDoc(1280, 720, 30, sec(30), sec(30))
	badDoc := d
	badDoc.SchemaMajor = 1
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	for _, c := range []struct {
		ctx context.Context
		id  string
		d   Document
	}{{ctx, recID(91), badDoc}, {ctx, "invalid", d}, {cancelled, recID(91), d}} {
		if _, e := InitJournal(c.ctx, path, c.id, recID(92), c.d); e == nil {
			t.Fatal("invalid genesis accepted")
		}
		if _, e := os.Lstat(path); !errors.Is(e, os.ErrNotExist) {
			t.Fatal("invalid genesis created slot", e)
		}
	}
	_, j := winTestInit(t, parent)
	h := winTestHead(t, j)
	before, e := os.ReadFile(filepath.Join(path, journalName(1)))
	if e != nil {
		t.Fatal(e)
	}
	raw, e := newWinJournal(path, false)
	if e != nil {
		t.Fatal(e)
	}
	if e = raw.publish(1, []byte("collision sentinel")); !errors.Is(e, os.ErrExist) {
		_ = raw.close()
		t.Fatal("native no-replace must report collision", e)
	}
	_ = raw.close()
	after, e := os.ReadFile(filepath.Join(path, journalName(1)))
	if e != nil || !bytes.Equal(before, after) {
		t.Fatal("existing record replaced", e)
	}
	other, e := OpenJournal(ctx, path)
	if e != nil {
		t.Fatal(e)
	}
	defer other.Close()
	win := winTestRename(t, j, "Winner")
	if _, e = other.Apply(ctx, h.RevisionID, Command{Op: "rename-track", TrackID: recID(2), Name: "Loser"}); !errors.Is(e, ErrReopenJournal) {
		t.Fatal("stale independent writer", e)
	}
	last := winTestRename(t, j, "Second")
	reopened, e := OpenJournal(ctx, path)
	if e != nil {
		t.Fatal(e)
	}
	defer reopened.Close()
	if winTestHead(t, reopened).RevisionID != last.RevisionID || win.RevisionID == last.RevisionID {
		t.Fatal("reopen mismatch")
	}
	if e = os.WriteFile(filepath.Join(path, journalName(1)), []byte("damaged prefix"), 0600); e != nil {
		t.Fatal(e)
	}
	if _, e = j.Apply(ctx, last.RevisionID, Command{Op: "rename-track", TrackID: recID(2), Name: "Never"}); !errors.Is(e, ErrReopenJournal) {
		t.Fatal("earlier-prefix corruption not rejected", e)
	}
	if _, e = os.Lstat(filepath.Join(path, journalName(4))); !errors.Is(e, os.ErrNotExist) {
		t.Fatal("appended to damaged prefix", e)
	}
}
func TestWindowsJournalHardLinkAndRootReplacement(t *testing.T) {
	ctx := context.Background()
	parent := winTestParent(t)
	path, j := winTestInit(t, parent)
	h := winTestHead(t, j)
	alias := filepath.Join(parent, "outside-alias")
	if e := os.Link(filepath.Join(path, journalName(1)), alias); e != nil {
		t.Fatal(e)
	}
	if _, e := j.Head(); !errors.Is(e, ErrReopenJournal) {
		t.Fatal("hard-linked record accepted", e)
	}
	if e := os.Remove(alias); e != nil {
		t.Fatal(e)
	}
	other, e := OpenJournal(ctx, path)
	if e != nil {
		t.Fatal(e)
	}
	defer other.Close()
	if e = os.Rename(path, path+"-moved"); e != nil {
		t.Fatal(e)
	}
	if e = CreatePrivateJournalParent(path); e != nil {
		t.Fatal(e)
	}
	if _, e = other.Apply(ctx, h.RevisionID, Command{Op: "rename-track", TrackID: recID(2), Name: "Unexpected"}); !errors.Is(e, ErrReopenJournal) {
		t.Fatal("replacement mutation accepted", e)
	}
	ls, e := os.ReadDir(path)
	if e != nil || len(ls) != 0 {
		t.Fatal("replacement written into", ls, e)
	}
}
func TestWindowsJournalCrashChild(t *testing.T) {
	phase, path := os.Getenv("CUT_JOURNAL_TEST_PHASE"), os.Getenv("CUT_JOURNAL_TEST_PATH")
	if phase == "" {
		return
	}
	if phase != "before" && phase != "after" {
		t.Fatal("invalid phase")
	}
	ctx := context.Background()
	j, e := OpenJournal(ctx, path)
	if e != nil {
		t.Fatal(e)
	}
	s, ok := j.store.(*winJournal)
	if !ok || j.n() != 1 {
		t.Fatal("invalid crash fixture")
	}
	prev := j.entries[1]
	raw, e := (Command{Op: "rename-track", TrackID: recID(2), Name: "Crashed complete"}).Bytes()
	if e != nil {
		t.Fatal(e)
	}
	data, e := executeCommand(j.data, raw)
	if e != nil {
		t.Fatal(e)
	}
	rid, e := timeline.NewID()
	if e != nil {
		t.Fatal(e)
	}
	r := journalRecord{Format: JournalFormat, ProjectID: j.project, WorkspaceID: j.workspace, RevisionID: rid, Sequence: 2, ParentRevision: prev.revision, PreviousSHA256: prev.recordHash, DocumentSHA256: jhash(data), Action: "edit", Command: raw}
	b, e := r.bytes()
	if e != nil {
		t.Fatal(e)
	}
	sd, e := wPrivateDescriptor(s.user, false)
	if e != nil {
		t.Fatal(e)
	}
	defer syscall.LocalFree(syscall.Handle(sd))
	stage := ".cut-v2-stage-" + recID(98)
	f, e := wOpenRelative(s.dir, stage, wGenericRead|wGenericWrite|wDelete, syscall.FILE_SHARE_READ|syscall.FILE_SHARE_DELETE, wCreateNew, false, sd)
	if e != nil {
		t.Fatal(e)
	}
	if n, e := f.Write(b); e != nil || n != len(b) {
		t.Fatal("stage write", e)
	}
	if e = f.Sync(); e != nil {
		t.Fatal(e)
	}
	if phase == "after" {
		if e = wMoveNoReplace(f, s.dir, journalName(2)); e != nil {
			t.Fatal(e)
		}
		if e = f.Sync(); e != nil {
			t.Fatal(e)
		}
		if e = f.Close(); e != nil {
			t.Fatal(e)
		}
	}
	os.Exit(91)
}
func TestWindowsJournalActualProcessExitPrefix(t *testing.T) {
	for _, phase := range []string{"before", "after"} {
		t.Run(phase, func(t *testing.T) {
			path, j := winTestInit(t, winTestParent(t))
			head := winTestHead(t, j)
			_ = j.Close()
			exe, e := os.Executable()
			if e != nil {
				t.Fatal(e)
			}
			cmd := exec.Command(exe, "-test.run=^TestWindowsJournalCrashChild$")
			cmd.Env = append(os.Environ(), "CUT_JOURNAL_TEST_PHASE="+phase, "CUT_JOURNAL_TEST_PATH="+path)
			out, e := cmd.CombinedOutput()
			var exit *exec.ExitError
			if !errors.As(e, &exit) || exit.ExitCode() != 91 {
				t.Fatalf("child did not exit at selected publication boundary: %v %s", e, out)
			}
			q, e := OpenJournal(context.Background(), path)
			if e != nil {
				t.Fatal(e)
			}
			defer q.Close()
			got := winTestHead(t, q)
			if phase == "before" {
				if got.RevisionID != head.RevisionID || got.Sequence != 1 {
					t.Fatal("old prefix lost")
				}
				if _, e = os.Lstat(filepath.Join(path, ".cut-v2-stage-"+recID(98))); e != nil {
					t.Fatal("orphan stage removed", e)
				}
			} else {
				d, e := q.Document()
				if e != nil || got.Sequence != 2 || got.RevisionID == head.RevisionID || d.Tracks[0].Name != "Crashed complete" {
					t.Fatal("new complete prefix lost", got.Sequence, e)
				}
			}
		})
	}
}
