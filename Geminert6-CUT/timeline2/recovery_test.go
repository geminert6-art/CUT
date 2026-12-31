package timeline2

import (
	"context"
	"errors"
	"fmt"
	"github.com/geminert6-art/cut/timeline"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func recID(n int) string { return fmt.Sprintf("10000000-0000-4000-8000-%012d", n) }
func recDoc(w, h int, n int64, in, out Time) Document {
	dur, _ := timeline.Frames(n, in)
	v := Video{Stream: 0, Codec: "h264", Width: w, Height: h, Color: "bt709", BitDepth: 8, PixelAspect: one, TimeBase: Time{Numerator: 1, Denominator: in.Numerator}, DurationTicks: n * in.Denominator, FrameCount: n, Timing: "cfr", FrameRate: &in}
	return Document{SchemaMajor: 2, Profile: Profile, Output: Output{Width: w, Height: h, FrameRate: out, SampleRate: 48000, Color: "bt709", BitDepth: 8}, Duration: dur, Sources: []Source{{AssetID: recID(1), Video: &v}}, Tracks: []Track{{ID: recID(2), Kind: "video", Name: "Video", Enabled: true, Clips: []Clip{{ID: recID(3), AssetID: recID(1), At: zero, Start: zero, End: dur, Speed: one, Enabled: true, Video: &VideoEdit{Fit: "contain", OpacityPermille: 1000}}}}}, Transitions: []Transition{}}
}
func TestRecoveredExactClocks(t *testing.T) {
	d := recDoc(1280, 720, 3456000, sec(240), sec(240))
	p, e := d.DirectCutPlan()
	if e != nil || p.Frames != 3456000 || p.Samples != 691200000 {
		t.Fatal(p, e)
	}
	m, e := NewFrameMap(p.Visuals[0], *d.Sources[0].Video, p.FrameRate)
	if e != nil {
		t.Fatal(e)
	}
	var at int64
	chunks := 0
	e = p.VisitVisualChunks(context.Background(), 4096, func(s VisualInterval, start, end int64) error {
		if start != at || end-start > 4096 {
			t.Fatal("chunk discontinuity")
		}
		f, x := m.SourceAt(start)
		if x != nil || f != start {
			t.Fatal("source start")
		}
		l, x := m.SourceAt(end - 1)
		if x != nil || l != end-1 {
			t.Fatal("source end")
		}
		at = end
		chunks++
		return nil
	})
	if e != nil || at != 3456000 || chunks != 844 {
		t.Fatal(e, at, chunks)
	}
	d = recDoc(1280, 720, 1200, sec(240), sec(30))
	p, e = d.Plan()
	if e != nil || p.Frames != 150 {
		t.Fatal(p, e)
	}
	m, e = NewFrameMap(p.Visuals[0], *d.Sources[0].Video, p.FrameRate)
	if e != nil {
		t.Fatal(e)
	}
	for i := int64(0); i < 150; i++ {
		x, e := m.SourceAt(i)
		if e != nil || x != i*8 {
			t.Fatal(i, x, e)
		}
	}
	if _, e = d.DirectCutPlan(); e == nil {
		t.Fatal("retiming unqualified")
	}
}
func TestRecoveredNativeJournalLinux(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("Linux development journal gate")
	}
	ctx := context.Background()
	p := filepath.Join(t.TempDir(), "private")
	if e := os.Mkdir(p, 0700); e != nil {
		t.Fatal(e)
	}
	j, e := InitJournal(ctx, filepath.Join(p, "journal"), recID(91), recID(92), recDoc(1280, 720, 30, sec(30), sec(30)))
	if e != nil {
		t.Fatal(e)
	}
	defer j.Close()
	h, e := j.Head()
	if e != nil {
		t.Fatal(e)
	}
	initial := h
	for i := 0; i < 35; i++ {
		h, e = j.Apply(ctx, h.RevisionID, Command{Op: "rename-track", TrackID: recID(2), Name: fmt.Sprintf("Track %d", i)})
		if e != nil {
			t.Fatal(i, e)
		}
	}
	r, e := OpenJournal(ctx, filepath.Join(p, "journal"))
	if e != nil {
		t.Fatal(e)
	}
	defer r.Close()
	now, e := r.Head()
	if e != nil || now.RevisionID != h.RevisionID || now.DocumentSHA256 != h.DocumentSHA256 {
		t.Fatal(now, e)
	}
	u, e := r.Undo(ctx, now.RevisionID)
	if e != nil || u.RevisionID == now.RevisionID {
		t.Fatal(u, e)
	}
	if _, e = j.Apply(ctx, h.RevisionID, Command{Op: "rename-track", TrackID: recID(2), Name: "competing edit"}); !errors.Is(e, ErrReopenJournal) {
		t.Fatal(e)
	}
	for i := 0; i < 34; i++ {
		u, e = r.Undo(ctx, u.RevisionID)
		if e != nil {
			t.Fatal(i, e)
		}
	}
	if u.DocumentSHA256 != initial.DocumentSHA256 || u.RevisionID == initial.RevisionID {
		t.Fatal(u)
	}
}
