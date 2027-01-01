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

func TestStyledLinkedOptionalV2PreservesV1AndLinkedReplay(t *testing.T) {
	d := pairJournalDoc()
	p := pairJournalRequest()
	v := NeutralVideoEdit()
	grade := NeutralVideoEdit()
	grade.LUT = &LUTEdit{SourceSHA256: strings.Repeat("a", 64), TransformSHA256: strings.Repeat("b", 64), Format: "cube", IntensityPermille: 750}
	if e := SetOptionalStyledLinkedTrim(p, v)(&d); e != nil || !PairedPilotShape(d) || !StyledLinkedOptionalShape(d) || StyledLinkedShape(d) {
		t.Fatal("explicit neutral v2 shape", e)
	}
	if e := SetStyledLinkedTrim(p, grade)(&d); e == nil {
		t.Fatal("v1 accepted existing neutral v2 shape")
	}
	p.FirstFrame, p.EndFrameExclusive = 12, 28
	if e := SetOptionalStyledLinkedTrim(p, grade)(&d); e != nil || !StyledLinkedShape(d) || PairedPilotShape(d) {
		t.Fatal("v2 explicit grade shape", e)
	}
	before, _ := d.Bytes()
	if e := SetStyledLinkedTrim(p, v)(&d); e == nil {
		t.Fatal("v1 dropped positive grade")
	}
	badLook := v
	badLook.Crop = &CropEdit{LeftPPM: 1000}
	if e := SetOptionalStyledLinkedTrim(p, badLook)(&d); e == nil {
		t.Fatal("v2 admitted new geometry")
	}
	now, _ := d.Bytes()
	if !bytes.Equal(before, now) {
		t.Fatal("refused edit mutated prior saved look")
	}
	if e := SetOptionalStyledLinkedTrim(p, v)(&d); e != nil || !PairedPilotShape(d) || d.Tracks[0].Clips[0].ID != p.VideoClipID || d.Tracks[1].Clips[0].ID != p.AudioClipID || d.Tracks[0].Clips[0].LinkGroup != p.GroupID {
		t.Fatal("explicit grade-off linked identity differs", e)
	}
	if runtime.GOOS != "linux" {
		return
	}
	root := filepath.Join(t.TempDir(), "private")
	if e := os.Mkdir(root, 0700); e != nil {
		t.Fatal(e)
	}
	path := filepath.Join(root, "journal")
	j, e := InitJournal(context.Background(), path, recID(982), recID(983), pairJournalDoc())
	if e != nil {
		t.Fatal(e)
	}
	for _, look := range []VideoEdit{v, grade, v} {
		head, e := j.Head()
		if e != nil {
			t.Fatal(e)
		}
		if _, e = j.Apply(context.Background(), head.RevisionID, Command{Op: "paired-styled-trim-v2", PairedTrim: &p, Video: &look}); e != nil {
			t.Fatal(e)
		}
	}
	if e = j.Close(); e != nil {
		t.Fatal(e)
	}
	j, e = OpenJournal(context.Background(), path)
	if e != nil {
		t.Fatal(e)
	}
	defer j.Close()
	reopened, e := j.Document()
	if e != nil || !PairedPilotShape(reopened) || reopened.Tracks[0].Clips[0].ID != p.VideoClipID || reopened.Tracks[1].Clips[0].ID != p.AudioClipID {
		t.Fatal("v2 replay did not retain neutral linked identity", e)
	}
}
