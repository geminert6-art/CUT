package timeline2

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestStyledLinkedAtomicGradeAndLinkedTrim(t *testing.T) {
	d := pairJournalDoc()
	p := pairJournalRequest()
	l := LUTEdit{SourceSHA256: strings.Repeat("a", 64), TransformSHA256: strings.Repeat("b", 64), Format: "cube", IntensityPermille: 700}
	v := NeutralVideoEdit()
	v.LUT = &l
	if e := SetStyledLinkedTrim(p, v)(&d); e != nil {
		t.Fatal(e)
	}
	if !StyledLinkedShape(d) || PairedPilotShape(d) {
		t.Fatal("old neutral path admitted grade")
	}
	plan, e := d.Plan()
	if e != nil || plan.Frames != 40 || plan.Samples != 64000 {
		t.Fatal(plan, e)
	}
	before, _ := d.Bytes()
	for _, change := range []func(*PairedPilotTrim, *VideoEdit){func(p *PairedPilotTrim, _ *VideoEdit) { p.GroupID = p.AudioClipID }, func(p *PairedPilotTrim, _ *VideoEdit) { p.EndFrameExclusive = 50 }, func(_ *PairedPilotTrim, v *VideoEdit) { v.Crop = &CropEdit{LeftPPM: 1000} }, func(_ *PairedPilotTrim, v *VideoEdit) { v.LUT = nil }} {
		r := p
		n := v
		change(&r, &n)
		if e = SetStyledLinkedTrim(r, n)(&d); e == nil {
			t.Fatal("unsupported edit")
		}
		now, _ := d.Bytes()
		if !bytes.Equal(before, now) {
			t.Fatal("partial mutation")
		}
	}
	l.IntensityPermille = 500
	p.FirstFrame, p.EndFrameExclusive = 12, 28
	if e = SetStyledLinkedTrim(p, v)(&d); e != nil {
		t.Fatal(e)
	}
	if !StyledLinkedShape(d) || d.Tracks[0].Clips[0].Video.LUT.IntensityPermille != 500 || d.Tracks[1].Clips[0].ID != p.AudioClipID {
		t.Fatal("identity/grade drift")
	}
	if runtime.GOOS != "linux" {
		return
	}
	root := filepath.Join(t.TempDir(), "private")
	if e = os.Mkdir(root, 0700); e != nil {
		t.Fatal(e)
	}
	path := filepath.Join(root, "journal")
	j, e := InitJournal(context.Background(), path, recID(980), recID(981), pairJournalDoc())
	if e != nil {
		t.Fatal(e)
	}
	head, e := j.Head()
	if e != nil {
		t.Fatal(e)
	}
	next, e := j.Apply(context.Background(), head.RevisionID, Command{Op: "paired-styled-trim-v1", PairedTrim: &p, Video: &v})
	if e != nil {
		t.Fatal(e)
	}
	if _, e = j.Apply(context.Background(), head.RevisionID, Command{Op: "paired-styled-trim-v1", PairedTrim: &p, Video: &v}); e == nil {
		t.Fatal("stale journal accepted")
	}
	if e = j.Close(); e != nil {
		t.Fatal(e)
	}
	j, e = OpenJournal(context.Background(), path)
	if e != nil {
		t.Fatal(e)
	}
	defer j.Close()
	current, e := j.Head()
	if e != nil || current.RevisionID != next.RevisionID {
		t.Fatal("reopen drift", e)
	}
}
