package captionbundle

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/geminert6-art/cut/bundle"
	"github.com/geminert6-art/cut/captions"
	"github.com/geminert6-art/cut/timeline"
)

const project = "../../Geminert6-Suite-Format-Demo/cut-12s.g6project"
const missingProject = "../../Geminert6-Suite-Format-Demo/cut-12s-missing-c.g6project"

var ctx = context.Background()

func read(t *testing.T, p string) []byte {
	t.Helper()
	b, e := os.ReadFile(p)
	if e != nil {
		t.Fatal(e)
	}
	return b
}
func TestRealProjectCompanionRoundtrip(t *testing.T) {
	p := project
	root := t.TempDir()
	before := sha(read(t, p))
	x, e := Bind(ctx, p, "srt", "fixtures/lantern.srt")
	if e != nil {
		t.Fatal(e)
	}
	if x.Project.DurationMS != 12000 || len(x.Track.Cues) != 3 {
		t.Fatal(x)
	}
	v, e := Bind(ctx, p, "vtt", "fixtures/lantern.vtt")
	if e != nil || !reflect.DeepEqual(x.Track, v.Track) || x.TrackSHA256 != v.TrackSHA256 || x.Source.SHA256 == v.Source.SHA256 {
		t.Fatal("equivalent formats lost exact cue semantics", e)
	}
	path := filepath.Join(root, "captions.g6caption.json")
	if e = WriteCompanion(ctx, path, x); e != nil {
		t.Fatal(e)
	}
	s, reopened, e := Inspect(ctx, p, path)
	if e != nil || s.State != StateAvailable || s.CueCount == nil || *s.CueCount != 3 || !reflect.DeepEqual(x, *reopened) || s.PackageContainsCaptionLane {
		t.Fatal(s, e)
	}
	// Physical media presence is additive, not a new logical project revision.
	ms, mx, e := Inspect(ctx, missingProject, path)
	if e != nil || !reflect.DeepEqual(x, *mx) || ms.Project.MissingOriginals != 1 {
		t.Fatal("missing-media variant changed caption binding", e)
	}
	for _, kind := range []string{"json", "srt", "vtt"} {
		out := filepath.Join(root, "converted."+kind)
		if e = Export(ctx, p, path, kind, out); e != nil {
			t.Fatal(e)
		}
		y, e := trackFrom(read(t, out), kind, x.Project.DurationMS)
		if e != nil || !reflect.DeepEqual(y, x.Track) {
			t.Fatal(kind, "roundtrip", e)
		}
	}
	if before != sha(read(t, p)) {
		t.Fatal("base project changed")
	}
}
func TestAbsentAndEmptyAreDifferent(t *testing.T) {
	root := t.TempDir()
	s, x, e := Inspect(ctx, project, "")
	if e != nil || x != nil || s.State != StateNotSelected || s.CueCount != nil {
		t.Fatal("unselected was treated as empty", s, e)
	}
	s, x, e = Inspect(ctx, project, filepath.Join(root, "selected-but-missing"))
	if e != nil || x != nil || s.State != StateMissing || s.CueCount != nil {
		t.Fatal("missing was treated as empty", s, e)
	}
	a, e := BindTrack(ctx, project, captions.Empty())
	if e != nil {
		t.Fatal(e)
	}
	dest := filepath.Join(root, "empty.json")
	if e = WriteCompanion(ctx, dest, a); e != nil {
		t.Fatal(e)
	}
	s, x, e = Inspect(ctx, project, dest)
	if e != nil || x == nil || s.State != StateAvailable || s.CueCount == nil || *s.CueCount != 0 {
		t.Fatal("explicit empty lane not shown", s, e)
	}
}
func TestEditsRequireExplicitNewBinding(t *testing.T) {
	root := t.TempDir()
	cap, e := Bind(ctx, project, "srt", "fixtures/lantern.srt")
	if e != nil {
		t.Fatal(e)
	}
	old := filepath.Join(root, "old-caption.json")
	if e = WriteCompanion(ctx, old, cap); e != nil {
		t.Fatal(e)
	}
	w, e := bundle.Import(ctx, project, filepath.Join(root, "working"))
	if e != nil {
		t.Fatal(e)
	}
	defer w.Close()
	if e = w.Apply(func(d *timeline.Document) error {
		return d.Trim("00000000-0000-4000-8000-000000000101", timeline.Time{Numerator: 1, Denominator: 1}, timeline.Time{Numerator: 3, Denominator: 1})
	}); e != nil {
		t.Fatal(e)
	}
	edited := filepath.Join(root, "edited.g6project")
	if _, e = w.Pack(ctx, edited); e != nil {
		t.Fatal(e)
	}
	s, x, e := Inspect(ctx, edited, old)
	if !errors.Is(e, ErrDifferentRevision) || x != nil || s.State != StateDifferentRevision {
		t.Fatal("automatic rebind occurred", s, e)
	}
	fresh, e := BindTrack(ctx, edited, cap.Track)
	if e != nil || fresh.Project.RevisionID == cap.Project.RevisionID || fresh.Project.ProjectID != cap.Project.ProjectID || fresh.Project.DurationMS >= cap.Project.DurationMS || fresh.TrackSHA256 != cap.TrackSHA256 {
		t.Fatal("explicit timing-reviewed rebind", fresh, e)
	}
	late := captions.Track{Version: 1, Cues: []captions.Cue{{StartMS: 11600, EndMS: 12000, Text: "Original ending"}}}
	if _, e = BindTrack(ctx, edited, late); e == nil {
		t.Fatal("out-of-duration captions automatically clipped")
	}
}
func TestNoClobberAndCancellation(t *testing.T) {
	root := t.TempDir()
	x, e := Bind(ctx, project, "srt", "fixtures/lantern.srt")
	if e != nil {
		t.Fatal(e)
	}
	path := filepath.Join(root, "previous.json")
	if e = os.WriteFile(path, []byte("existing caption file"), 0600); e != nil {
		t.Fatal(e)
	}
	if e = WriteCompanion(ctx, path, x); e == nil || string(read(t, path)) != "existing caption file" {
		t.Fatal("existing file overwritten")
	}
	companion := filepath.Join(root, "companion.json")
	if e = WriteCompanion(ctx, companion, x); e != nil {
		t.Fatal(e)
	}
	if e = Export(ctx, project, companion, "vtt", path); e == nil || string(read(t, path)) != "existing caption file" {
		t.Fatal("existing export overwritten")
	}
	c, cancel := context.WithCancel(ctx)
	cancel()
	dest := filepath.Join(root, "never")
	if e = WriteCompanion(c, dest, x); !errors.Is(e, context.Canceled) {
		t.Fatal(e)
	}
	if _, e = os.Stat(dest); !os.IsNotExist(e) {
		t.Fatal("canceled output created")
	}
}
func TestExactFractionalDuration(t *testing.T) {
	d := timeline.FractionalFixture()
	p, e := d.Plan()
	if e != nil {
		t.Fatal(e)
	}
	ms, e := DurationMS(d)
	if e != nil {
		t.Fatal(e)
	}
	want := p.Frames * p.FrameRate.Denominator * 1000 / p.FrameRate.Numerator
	if ms != want {
		t.Fatalf("duration %d != %d", ms, want)
	}
}
func TestCanonicalCompanionRepresentation(t *testing.T) {
	x, e := Bind(ctx, project, "srt", "fixtures/lantern.srt")
	if e != nil {
		t.Fatal(e)
	}
	a, e := x.Encode()
	if e != nil {
		t.Fatal(e)
	}
	p, e := readProject(ctx, project)
	if e != nil {
		t.Fatal(e)
	}
	y, e := decode(a, p)
	if e != nil {
		t.Fatal(e)
	}
	b, e := y.Encode()
	if e != nil || !bytes.Equal(a, b) {
		t.Fatal("unstable companion", e)
	}
}
func TestSupportedDenseCaptionLane(t *testing.T) {
	cues := make([]captions.Cue, captions.MaxCues)
	for i := range cues {
		cues[i] = captions.Cue{StartMS: int64(i * 2), EndMS: int64(i*2 + 1), Text: "A small lantern on the quiet horizon. A gentle line of original synthetic caption text."}
	}
	track := captions.Track{Version: 1, Cues: cues}
	x, e := BindTrack(ctx, project, track)
	if e != nil {
		t.Fatal(e)
	}
	b, e := x.Encode()
	if e != nil {
		t.Fatal(e)
	}
	p, e := readProject(ctx, project)
	if e != nil {
		t.Fatal(e)
	}
	y, e := decode(b, p)
	if e != nil || !reflect.DeepEqual(y.Track, track) {
		t.Fatal("largest cue-count lane changed", e)
	}
}
