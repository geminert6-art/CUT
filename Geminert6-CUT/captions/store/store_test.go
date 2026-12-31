package store

import (
	"github.com/geminert6-art/cut/captions"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func editText(text string, start, end int64) func(captions.Track) (captions.Track, error) {
	return func(x captions.Track) (captions.Track, error) {
		return x.Insert(captions.Cue{StartMS: start, EndMS: end, Text: text}, 5000)
	}
}
func TestPersistentEditsUndoRedo(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "captions")
	j, e := Open(dir, "project-one")
	if e != nil {
		t.Fatal(e)
	}
	s, e := j.Snapshot("timeline-1", 5000)
	if e != nil || len(s.Track.Cues) != 0 || s.CanUndo || s.CanRedo {
		t.Fatal(s, e)
	}
	a, e := j.Apply(s.Revision, "timeline-1", 5000, editText("First", 500, 1500))
	if e != nil || len(a.Track.Cues) != 1 || !a.CanUndo || a.Revision == s.Revision {
		t.Fatal(a, e)
	}
	b, e := j.Apply(a.Revision, "timeline-1", 5000, editText("Second", 2000, 3000))
	if e != nil || len(b.Track.Cues) != 2 {
		t.Fatal(b, e)
	}
	u, e := j.Undo(b.Revision, "timeline-1", 5000)
	if e != nil || len(u.Track.Cues) != 1 || !u.CanRedo {
		t.Fatal(u, e)
	}
	r, e := j.Redo(u.Revision, "timeline-1", 5000)
	if e != nil || !reflect.DeepEqual(r.Track, b.Track) || r.Revision == b.Revision {
		t.Fatal(r, e)
	}
	j2, e := Open(dir, "project-one")
	if e != nil {
		t.Fatal(e)
	}
	again, e := j2.Snapshot("timeline-1", 5000)
	if e != nil || !reflect.DeepEqual(again, r) {
		t.Fatal(again, r, e)
	}
	if _, e = Open(dir, "other-project"); e == nil {
		t.Fatal("wrong project ID accepted")
	}
	u, e = j2.Undo(again.Revision, "timeline-1", 5000)
	if e != nil {
		t.Fatal(e)
	}
	newer, e := j2.Apply(u.Revision, "timeline-1", 5000, editText("Alternative", 1500, 2500))
	if e != nil || newer.CanRedo || len(newer.Track.Cues) != 2 || newer.Track.Cues[1].Text != "Alternative" {
		t.Fatal(newer, e)
	}
}
func TestTimelinePinAndExplicitShortening(t *testing.T) {
	j, e := Open(filepath.Join(t.TempDir(), "captions"), "project")
	if e != nil {
		t.Fatal(e)
	}
	s, e := j.Snapshot("t1", 5000)
	if e != nil {
		t.Fatal(e)
	}
	a, e := j.Apply(s.Revision, "t1", 5000, editText("Cue", 1000, 3000))
	if e != nil {
		t.Fatal(e)
	}
	fresh, e := j.Snapshot("t2", 5000)
	if e != nil || fresh.Revision == a.Revision {
		t.Fatal(fresh, e)
	}
	if _, e = j.Apply(a.Revision, "t2", 5000, editText("Stale", 3500, 4000)); e == nil {
		t.Fatal("stale timeline receipt accepted")
	}
	if e = j.ValidateTimeline(2999); e == nil {
		t.Fatal("caption shortened silently")
	}
	if _, e = j.Snapshot("t3", 2999); e == nil {
		t.Fatal("invalid timeline/caption combination succeeded")
	}
	if e = j.ValidateTimeline(3000); e != nil {
		t.Fatal(e)
	}
	if b, e := j.Apply(fresh.Revision, "t2", 5000, func(t captions.Track) (captions.Track, error) {
		t.Cues[0].Text = "Mutated"
		return captions.Track{}, os.ErrInvalid
	}); e == nil || b.Track.Cues[0].Text != "Cue" {
		t.Fatal("invalid mutation escaped", b, e)
	}
}
func TestNoClobberAndRecovery(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "captions")
	j, e := Open(dir, "project")
	if e != nil {
		t.Fatal(e)
	}
	other, e := Open(dir, "project")
	if e != nil {
		t.Fatal(e)
	}
	a, _ := j.Snapshot("t1", 5000)
	b, _ := other.Snapshot("t1", 5000)
	newer, e := j.Apply(a.Revision, "t1", 5000, editText("Saved", 0, 1000))
	if e != nil {
		t.Fatal(e)
	}
	if _, e = other.Apply(b.Revision, "t1", 5000, editText("Stale", 0, 1000)); e == nil {
		t.Fatal("concurrent stale project overwrote record")
	}
	j2, e := Open(dir, "project")
	if e != nil {
		t.Fatal(e)
	}
	c, e := j2.Snapshot("t1", 5000)
	if e != nil || !reflect.DeepEqual(c, newer) {
		t.Fatal(c, e)
	}
	if e = os.WriteFile(filepath.Join(dir, "caption-staging-test"), []byte("unfinished"), 0600); e != nil {
		t.Fatal(e)
	}
	if _, e = Open(dir, "project"); e != nil {
		t.Fatal("unpublished temp affected history", e)
	}
	if e = os.Remove(filepath.Join(dir, "caption-000001.json")); e != nil {
		t.Fatal(e)
	}
	if e = os.WriteFile(filepath.Join(dir, "caption-000002.json"), []byte("{}"), 0600); e != nil {
		t.Fatal(e)
	}
	if _, e = Open(dir, "project"); e == nil {
		t.Fatal("missing revision silently recovered")
	}
}
