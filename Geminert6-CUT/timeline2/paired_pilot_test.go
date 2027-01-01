package timeline2

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func pairJournalDoc() Document {
	r := PilotOutput().FrameRate
	s := Source{AssetID: recID(990), Video: &Video{Stream: 0, Codec: "h264", Width: 1280, Height: 720, Color: "bt709", BitDepth: 8, PixelAspect: one, TimeBase: Time{Numerator: 1, Denominator: 30000}, DurationTicks: 48000, FrameCount: 48, Timing: "cfr", FrameRate: &r}, Audio: &Audio{Stream: 1, Codec: "aac", Channels: 2, SampleRate: 48000, StartOffset: zero, DurationSamples: 48 * 1600}}
	return Document{SchemaMajor: 2, Profile: Profile, Output: PilotOutput(), Duration: Time{Numerator: 1, Denominator: 30}, Sources: []Source{s}, Tracks: []Track{}, Transitions: []Transition{}}
}
func pairJournalRequest() PairedPilotTrim {
	return PairedPilotTrim{recID(990), recID(991), recID(992), recID(993), recID(994), recID(995), 5, 45}
}
func TestPairedPilotAtomicDocument(t *testing.T) {
	d := pairJournalDoc()
	p := pairJournalRequest()
	if e := SetPairedPilotTrim(p)(&d); e != nil {
		t.Fatal(e)
	}
	plan, e := d.Plan()
	if e != nil || plan.Frames != 40 || plan.Samples != 64000 || plan.Audio[0].SourceStartSample != 8000 || plan.Visuals[0].SourceFirstFrame != 5 {
		t.Fatal(plan, e)
	}
	b, _ := d.Bytes()
	for _, change := range []func(*PairedPilotTrim){func(p *PairedPilotTrim) { p.GroupID = p.VideoClipID }, func(p *PairedPilotTrim) { p.AudioTrackID = recID(989) }, func(p *PairedPilotTrim) { p.EndFrameExclusive = 49 }, func(p *PairedPilotTrim) { p.FirstFrame = p.EndFrameExclusive }} {
		reject := p
		change(&reject)
		if e = SetPairedPilotTrim(reject)(&d); e == nil {
			t.Fatal("invalid pair trim")
		}
		now, _ := d.Bytes()
		if !bytes.Equal(now, b) {
			t.Fatal("partial trim committed")
		}
	}
	p.FirstFrame, p.EndFrameExclusive = 16, 32
	if e = SetPairedPilotTrim(p)(&d); e != nil {
		t.Fatal(e)
	}
	if !pairedPilotShape(d) {
		t.Fatal("shape drift")
	}
}
func TestPairedPilotJournalRoundTrip(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("portable Linux journal test; native Windows HTTP qualification separate")
	}
	ctx := context.Background()
	parent := filepath.Join(t.TempDir(), "private")
	if e := os.Mkdir(parent, 0700); e != nil {
		t.Fatal(e)
	}
	path := filepath.Join(parent, "journal")
	j, e := InitJournal(ctx, path, recID(980), recID(981), pairJournalDoc())
	if e != nil {
		t.Fatal(e)
	}
	defer j.Close()
	start, e := j.Head()
	if e != nil {
		t.Fatal(e)
	}
	p := pairJournalRequest()
	c := Command{Op: "paired-pilot-trim-v1", PairedTrim: &p}
	raw, e := c.Bytes()
	if e != nil {
		t.Fatal(e)
	}
	if _, e = ParseCommand(raw); e != nil {
		t.Fatal(e)
	}
	first, e := j.Apply(ctx, start.RevisionID, c)
	if e != nil {
		t.Fatal(e)
	}
	p.FirstFrame, p.EndFrameExclusive = 16, 32
	if _, e = j.Apply(ctx, start.RevisionID, c); e == nil {
		t.Fatal("stale revision accepted")
	}
	second, e := j.Apply(ctx, first.RevisionID, c)
	if e != nil {
		t.Fatal(e)
	}
	u, e := j.Undo(ctx, second.RevisionID)
	if e != nil || u.DocumentSHA256 != first.DocumentSHA256 {
		t.Fatal("atomic undo", e)
	}
	redo, e := j.Redo(ctx, u.RevisionID)
	if e != nil || redo.DocumentSHA256 != second.DocumentSHA256 {
		t.Fatal("atomic redo", e)
	}
	if e = j.Close(); e != nil {
		t.Fatal(e)
	}
	j, e = OpenJournal(ctx, path)
	if e != nil {
		t.Fatal(e)
	}
	defer j.Close()
	head, e := j.Head()
	if e != nil || head.DocumentSHA256 != redo.DocumentSHA256 || head.RevisionID != redo.RevisionID {
		t.Fatal("reopen changed group", e)
	}
	d, e := j.Document()
	if e != nil {
		t.Fatal(e)
	}
	plan, e := d.Plan()
	if e != nil || plan.Frames != 16 || plan.Samples != 25600 || plan.Audio[0].SourceStartSample != 25600 || plan.Visuals[0].SourceFirstFrame != 16 {
		t.Fatal("replayed pair differs", e)
	}
}
