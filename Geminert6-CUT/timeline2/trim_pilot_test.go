package timeline2

import (
	"context"
	"github.com/geminert6-art/cut/timeline"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func pilotFixture() Document {
	out := PilotOutput()
	r := out.FrameRate
	id := "1f7b2eed-3584-4e86-8a29-5646d073509f"
	return Document{SchemaMajor: 2, Profile: Profile, Output: out, Duration: Time{Numerator: 1, Denominator: 30}, Sources: []Source{{AssetID: id, Video: &Video{Codec: "h264", Width: 1280, Height: 720, Color: "bt709", BitDepth: 8, PixelAspect: Time{Numerator: 1, Denominator: 1}, TimeBase: Time{Numerator: 1, Denominator: 30000}, DurationTicks: 12000, FrameCount: 12, Timing: "cfr", FrameRate: &r}}}, Tracks: []Track{}, Transitions: []Transition{}}
}
func TestPilotExactOrdinalsAndShape(t *testing.T) {
	for n := int64(0); n <= 120; n++ {
		q, e := PilotTime(n)
		if e != nil {
			t.Fatal(e)
		}
		m, ok := PilotOrdinal(q)
		if !ok || n != m {
			t.Fatalf("lost frame %d", n)
		}
	}
	for _, q := range []Time{{1, 31}, {-1, 30}, {1, 0}, {121, 30}, {2, 60}, {901, 1}} {
		if _, ok := PilotOrdinal(q); ok {
			t.Fatal(q)
		}
	}
	d := pilotFixture()
	if !PilotShape(d) {
		t.Fatal("eligible empty trim")
	}
	a, _ := PilotTime(3)
	b, _ := PilotTime(9)
	tr, _ := timeline.NewID()
	cl, _ := timeline.NewID()
	if e := setPilotTrim(tr, cl, a, b)(&d); e != nil {
		t.Fatal(e)
	}
	if !PilotShape(d) {
		t.Fatal("eligible saved trim")
	}
	p, e := d.Plan()
	if e != nil || p.Frames != 6 {
		t.Fatalf("six-frame plan: %v", e)
	}
	for _, badv := range []func(*Document){func(d *Document) { d.Output.Width = 1920 }, func(d *Document) { d.Tracks[0].Clips[0].Video.OpacityPermille = 150 }, func(d *Document) { d.Tracks[0].Locked = true }, func(d *Document) { d.Tracks[0].Clips[0].Enabled = false }, func(d *Document) { d.Tracks[0].Clips = append(d.Tracks[0].Clips, d.Tracks[0].Clips[0]) }, func(d *Document) { d.Sources[0].Video.FrameCount = 121 }, func(d *Document) { d.Sources[0].Video.Rotation = 90 }, func(d *Document) { d.Sources[0].Video.BitDepth = 10 }, func(d *Document) { d.Sources[0].Video.Width = 1920 }, func(d *Document) { d.Sources[0].Video.Timing = "vfr" }} {
		raw, e := d.Bytes()
		if e != nil {
			t.Fatal(e)
		}
		c, e := Parse(raw)
		if e != nil {
			t.Fatal(e)
		}
		badv(&c)
		if PilotShape(c) || setPilotTrim(tr, cl, a, b)(&c) == nil {
			t.Fatal("outside configuration admitted")
		}
	}
}
func TestPilotTrimJournalAtomicAndReopened(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("portable journal behavior in Linux; native files have their own gate")
	}
	root := filepath.Join(t.TempDir(), "private")
	if err := os.Mkdir(root, 0700); err != nil {
		t.Fatal(err)
	}
	prj, _ := timeline.NewID()
	wid, _ := timeline.NewID()
	tr, _ := timeline.NewID()
	cl, _ := timeline.NewID()
	ctx := context.Background()
	dir := filepath.Join(root, "journal")
	j, e := InitJournal(ctx, dir, prj, wid, pilotFixture())
	if e != nil {
		t.Fatal(e)
	}
	old, e := j.Head()
	if e != nil {
		t.Fatal(e)
	}
	cmd := func(a, b int64) Command {
		x, _ := PilotTime(a)
		y, _ := PilotTime(b)
		return Command{Op: "pilot-trim-v1", TrackID: tr, ClipID: cl, Start: &x, End: &y}
	}
	s, e := j.Apply(ctx, old.RevisionID, cmd(3, 9))
	if e != nil || s.Sequence != old.Sequence+1 {
		t.Fatal("not one revision", e)
	}
	saved := s.RevisionID
	if _, e = j.Apply(ctx, old.RevisionID, cmd(0, 7)); e == nil {
		t.Fatal("stale save")
	}
	for _, q := range [][2]int64{{3, 3}, {9, 3}, {0, 13}} {
		if _, e = j.Apply(ctx, saved, cmd(q[0], q[1])); e == nil {
			t.Fatal("out of bounds")
		}
	}
	h, e := j.Head()
	if e != nil || h.RevisionID != saved {
		t.Fatal("failed edit changed journal")
	}
	j.Close()
	j, e = OpenJournal(ctx, dir)
	if e != nil {
		t.Fatal(e)
	}
	defer j.Close()
	h, e = j.Head()
	if e != nil || h.RevisionID != saved {
		t.Fatal("lost saved revision")
	}
	d, e := j.Document()
	if e != nil || !PilotShape(d) {
		t.Fatal(e)
	}
	p, e := d.Plan()
	if e != nil || p.Frames != 6 {
		t.Fatal("wrong export duration", e)
	}
	if r, e := j.Apply(ctx, saved, cmd(0, 12)); e != nil || r.Sequence != h.Sequence+1 {
		t.Fatal("single repeated trim edit", e)
	}
}
