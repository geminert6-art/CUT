//go:build go1.25 && linux && !android

package history

import (
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/geminert6-art/cut/timeline"
)

const project = "10000000-0000-4000-8000-000000000031"
const workspace = "10000000-0000-4000-8000-000000000033"
const revision = "10000000-0000-4000-8000-000000000035"

var duration = timeline.Time{Numerator: 2, Denominator: 1}

func private(t *testing.T) string {
	t.Helper()
	path := t.TempDir()
	if e := os.Chmod(path, 0700); e != nil {
		t.Fatal(e)
	}
	return path
}
func openTest(t *testing.T, path string) *Journal {
	t.Helper()
	j, e := Open(context.Background(), path, project, workspace, revision, duration)
	if e != nil {
		t.Fatal(e)
	}
	return j
}
func doc(t *testing.T) []byte {
	t.Helper()
	b, e := os.ReadFile("../testdata/styled-track.json")
	if e != nil {
		t.Fatal(e)
	}
	return b
}
func TestPinnedHistoryReopenAndBranch(t *testing.T) {
	path := private(t)
	ctx := context.Background()
	j := openTest(t, path)
	gen, e := j.Snapshot(revision, duration)
	if e != nil {
		t.Fatal(e)
	}
	if gen.Cues != 0 || gen.Sequence != 1 || gen.CanUndo || gen.CanRedo {
		t.Fatal(gen)
	}
	add, e := j.Save(ctx, revision, gen.CaptionRevisionID, duration, doc(t))
	if e != nil {
		t.Fatal(e)
	}
	if !add.CanUndo || add.CanRedo || fmt.Sprintf("%x", sha256.Sum256(add.TrackJSON)) != add.TrackSHA256 {
		t.Fatal(add)
	}
	// Returned bytes are not the journal's memory.
	keep := bytes.Clone(add.TrackJSON)
	add.TrackJSON[1] = 'X'
	snap, e := j.Snapshot(revision, duration)
	if e != nil || !bytes.Equal(keep, snap.TrackJSON) {
		t.Fatal("mutable receipt", e)
	}
	bad, stop := context.WithCancel(ctx)
	stop()
	if _, e = j.Move(bad, revision, add.CaptionRevisionID, duration, false); e == nil {
		t.Fatal("cancelled undo")
	}
	undo, e := j.Move(ctx, revision, add.CaptionRevisionID, duration, false)
	if e != nil || undo.TrackSHA256 != gen.TrackSHA256 || undo.CaptionRevisionID == gen.CaptionRevisionID || !undo.CanRedo {
		t.Fatal("undo/ABA", undo, e)
	}
	if _, e = j.Save(ctx, revision, gen.CaptionRevisionID, duration, doc(t)); e == nil {
		t.Fatal("stale same-content pin")
	}
	if e = j.Close(); e != nil {
		t.Fatal(e)
	}
	j = openTest(t, path)
	defer j.Close()
	reopened, e := j.Snapshot(revision, duration)
	if e != nil || reopened.Summary != undo.Summary {
		t.Fatal("history changed on reopen", e)
	}
	redo, e := j.Move(ctx, revision, undo.CaptionRevisionID, duration, true)
	if e != nil || !bytes.Equal(redo.TrackJSON, keep) || redo.CaptionRevisionID == add.CaptionRevisionID {
		t.Fatal("redo did not recover all effects and exact timing", e)
	}
	nodiff, e := j.Save(ctx, revision, redo.CaptionRevisionID, duration, keep)
	if e != nil || nodiff.CaptionRevisionID != redo.CaptionRevisionID {
		t.Fatal("no-op revision changed")
	}
	if _, e = j.Summary(revision, timeline.Time{Numerator: 1, Denominator: 100}); e == nil {
		t.Fatal("timeline truncation allowed")
	}
	u, e := j.Move(ctx, revision, redo.CaptionRevisionID, duration, false)
	if e != nil {
		t.Fatal(e)
	}
	branch := bytes.Replace(keep, []byte("First light"), []byte("Branch light"), 1)
	b, e := j.Save(ctx, revision, u.CaptionRevisionID, duration, branch)
	if e != nil || b.CanRedo {
		t.Fatal("invalid redo after branch", e)
	}
}
func TestHistoryExternalRevisionAndLostCompanion(t *testing.T) {
	ctx := context.Background()
	path := private(t)
	a := openTest(t, path)
	old, _ := a.Snapshot(revision, duration)
	b := openTest(t, path)
	if _, e := a.Save(ctx, revision, old.CaptionRevisionID, duration, doc(t)); e != nil {
		t.Fatal(e)
	}
	if _, e := b.Save(ctx, revision, old.CaptionRevisionID, duration, doc(t)); e == nil {
		t.Fatal("separate stale handle overwrote")
	}
	a.Close()
	b.Close()
	if e := os.Rename(filepath.Join(path, "styled-captions-v2"), filepath.Join(path, "retained")); e != nil {
		t.Fatal(e)
	}
	if j, e := Open(ctx, path, project, workspace, revision, duration); e == nil {
		j.Close()
		t.Fatal("missing history was silently recreated")
	}
	if e := os.Rename(filepath.Join(path, "retained"), filepath.Join(path, "styled-captions-v2")); e != nil {
		t.Fatal(e)
	}
	f := filepath.Join(path, "styled-captions-v2", "cut-v2-00000002.json")
	data, e := os.ReadFile(f)
	if e != nil {
		t.Fatal(e)
	}
	if e = os.WriteFile(f, bytes.Replace(data, []byte("First light"), []byte("Other light"), 1), 0600); e != nil {
		t.Fatal(e)
	}
	if j, e := Open(ctx, path, project, workspace, revision, duration); e == nil {
		j.Close()
		t.Fatal("corrupt retained record was silently accepted")
	}
}
