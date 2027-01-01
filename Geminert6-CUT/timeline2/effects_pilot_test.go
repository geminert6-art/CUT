package timeline2

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/geminert6-art/cut/timeline"
)

func TestEffectsRoomAtomicEditAndReplay(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("portable journal; native route tested separately")
	}
	d := pilotFixture()
	tr, _ := timeline.NewID()
	cl, _ := timeline.NewID()
	pr, _ := timeline.NewID()
	ws, _ := timeline.NewID()
	a, _ := PilotTime(2)
	b, _ := PilotTime(7)
	last, _ := PilotTime(4)
	v := NeutralVideoEdit()
	v.LUT = &LUTEdit{SourceSHA256: strings.Repeat("a", 64), TransformSHA256: strings.Repeat("b", 64), Format: "cube", IntensityPermille: 750}
	v.Crop = &CropEdit{LeftPPM: 250000, RightPPM: 250000}
	l, r := NeutralMotionPose(), NeutralMotionPose()
	l.OffsetXPPM = -125000
	r.OffsetXPPM = 125000
	v.Motion = &MotionTrack{Keys: []MotionKey{{At: Time{Denominator: 1}, Curve: "linear", MotionPose: l}, {At: last, Curve: "hold", MotionPose: r}}}
	if !PilotEffectsShape(d) || !PilotShape(d) {
		t.Fatal("empty pilot shape")
	}
	next, e := PreparePilotEffects(d, tr, cl, a, b, v)
	if e != nil || !PilotEffectsShape(next) || PilotShape(next) || len(d.Tracks) != 0 {
		t.Fatal("pure effects shape failed", e)
	}
	for name, edit := range map[string]func(*VideoEdit){
		"missing LUT":   func(v *VideoEdit) { v.LUT = nil },
		"zero strength": func(v *VideoEdit) { v.LUT.IntensityPermille = 0 },
		"3dl":           func(v *VideoEdit) { v.LUT.Format = "3dl"; v.LUT.OutputBits = 12 },
		"unsupported color": func(v *VideoEdit) {
			v.Color = &ColorEdit{BrightnessPermille: 1, ContrastPermille: 1000, SaturationPermille: 1000}
		},
		"unsupported crop precision":  func(v *VideoEdit) { v.Crop.LeftPPM++ },
		"unsupported scale":           func(v *VideoEdit) { v.Motion.Keys[0].ScalePermille = 1200 },
		"unsupported easing":          func(v *VideoEdit) { v.Motion.Keys[0].Curve = "smooth" },
		"position key off last frame": func(v *VideoEdit) { v.Motion.Keys[1].At = a },
	} {
		t.Run(name, func(t *testing.T) {
			bad := v.normalized()
			edit(&bad)
			if _, e := PreparePilotEffects(d, tr, cl, a, b, bad); e == nil {
				t.Fatal("unsupported edit accepted")
			}
		})
	}
	dir := filepath.Join(t.TempDir(), "private")
	if e = os.Mkdir(dir, 0700); e != nil {
		t.Fatal(e)
	}
	path := filepath.Join(dir, "journal")
	ctx := context.Background()
	j, e := InitJournal(ctx, path, pr, ws, d)
	if e != nil {
		t.Fatal(e)
	}
	head, e := j.Head()
	if e != nil {
		t.Fatal(e)
	}
	cmd := Command{Op: "pilot-effects-v1", TrackID: tr, ClipID: cl, Start: &a, End: &b, Video: &v}
	written, e := j.Apply(ctx, head.RevisionID, cmd)
	if e != nil || written.Sequence != head.Sequence+1 {
		t.Fatal("not atomic", e)
	}
	if _, e = j.Apply(ctx, head.RevisionID, cmd); e == nil {
		t.Fatal("stale room edit accepted")
	}
	bad := cmd
	bad.ClipID = pr
	if _, e = j.Apply(ctx, written.RevisionID, bad); e == nil {
		t.Fatal("replaced clip identity")
	}
	j.Close()
	j, e = OpenJournal(ctx, path)
	if e != nil {
		t.Fatal(e)
	}
	defer j.Close()
	after, e := j.Head()
	if e != nil || after.RevisionID != written.RevisionID || after.Sequence != written.Sequence {
		t.Fatal("saved transaction not replayed", e)
	}
	doc, e := j.Document()
	if e != nil || !PilotEffectsShape(doc) || doc.Tracks[0].Clips[0].Video.LUT.IntensityPermille != 750 {
		t.Fatal("saved effects lost", e)
	}
}
