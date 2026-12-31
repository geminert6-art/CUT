package timeline2

import (
	"bytes"
	"context"
	"math/big"
	"math/rand"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"

	"github.com/geminert6-art/cut/timeline"
)

func motionTime(n int64, fps Time) Time {
	t, e := timeline.Frames(n, fps)
	if e != nil {
		panic(e)
	}
	return t
}

func motionOracle(a, b MotionPose, x, d int64, curve string) MotionPose {
	if x == d {
		return b
	}
	if curve == "hold" {
		return a
	}
	u := qr(x, d)
	if curve == "smooth" {
		// Independently invert the complement identity: 3*u^2 - 2*u^3.
		u2 := new(big.Rat).Mul(u, u)
		u3 := new(big.Rat).Mul(u2, u)
		u = new(big.Rat).Sub(new(big.Rat).Mul(u2, qr(3, 1)), new(big.Rat).Mul(u3, qr(2, 1)))
	}
	f := func(p, q int) int {
		return roundReference(new(big.Rat).Add(qr(int64(p), 1), new(big.Rat).Mul(qr(int64(q-p), 1), u)))
	}
	return MotionPose{f(a.OffsetXPPM, b.OffsetXPPM), f(a.OffsetYPPM, b.OffsetYPPM), f(a.ScalePermille, b.ScalePermille), f(a.OpacityPermille, b.OpacityPermille), f(a.BrightnessOffsetPermille, b.BrightnessOffsetPermille)}
}
func TestMotionExactIndependentRationalOracle(t *testing.T) {
	r := rand.New(rand.NewSource(260101))
	pose := func() MotionPose {
		return MotionPose{r.Intn(2000001) - 1000000, r.Intn(2000001) - 1000000, r.Intn(1751) + 250, r.Intn(1001), r.Intn(2001) - 1000}
	}
	count := 0
	for i := 0; i < 450; i++ {
		a, b := pose(), pose()
		d := int64(2 + r.Intn(200))
		if i%4 == 0 {
			d = 10000
		}
		if i%4 == 1 {
			d = 10001
		}
		if i%4 == 2 {
			d = MaxFrames - 5
		}
		curve := []string{"hold", "linear", "smooth"}[i%3]
		e := NeutralVideoEdit()
		e.Motion = &MotionTrack{[]MotionKey{{zero, curve, a}, {motionTime(d, sec(240)), "hold", b}}}
		eval, err := compileMotion(e, sec(240), 3, d+5)
		if err != nil {
			t.Fatal(i, err)
		}
		for _, x := range []int64{0, 1, d / 7, d / 3, d / 2, d - 1, d, int64(r.Intn(int(d))), d + 1} {
			actual, err := eval.PoseAt(3 + x)
			want := b
			if x <= d {
				want = motionOracle(a, b, x, d, curve)
			}
			if err != nil || actual != want {
				t.Fatalf("case %d frame %d/%d %s: %+v vs %+v %v", i, x, d, curve, actual, want, err)
			}
			count++
		}
	}
	t.Logf("%d random/equality/boundary samples vs independent big.Rat smoothstep, hold and linear reference; spans up to %d at 240fps", count, MaxFrames-5)
}
func TestMotionNTSCIndependentSourceAndCompiledLayout(t *testing.T) {
	ntsc := Time{Numerator: 30000, Denominator: 1001}
	for _, s := range []string{"zoom", "shake", "flash", "fade-in", "fade-out"} {
		m, e := BuildMotionPreset(s, 13, ntsc, 800)
		if e != nil {
			t.Fatal(s, e)
		}
		ed := NeutralVideoEdit()
		ed.Motion = m
		v, e := compileMotion(ed, ntsc, 27, 27+18)
		if e != nil {
			t.Fatal(s, e)
		}
		for _, k := range m.Keys {
			z := mul(k.At, ntsc)
			if !z.IsInt() {
				t.Fatal("preset off grid", k, z)
			}
			p, e := v.PoseAt(27 + z.Num().Int64())
			if e != nil || p != k.MotionPose {
				t.Fatal(s, k, p, e)
			}
		}
	}
	d := recDoc(1280, 720, 240, sec(240), sec(30))
	d.Duration = sec(3)
	c := &d.Tracks[0].Clips[0]
	c.At = sec(1)
	c.Start = Time{Numerator: 1, Denominator: 8}
	c.End = Time{Numerator: 7, Denominator: 8}
	c.Speed = Time{Numerator: 3, Denominator: 2}
	c.Video.Transform = &TransformEdit{ScalePermille: 1250, TranslateXPPM: 50000, QuarterTurns: 1}
	c.Video.Crop = &CropEdit{TopPPM: 100000}
	c.Video.Color = &ColorEdit{BrightnessPermille: -100, ContrastPermille: 900, SaturationPermille: 1300}
	c.Video.OpacityPermille = 800
	p0, e := d.PrepareAnimatedComposition()
	if e != nil {
		t.Fatal(e)
	}
	a := NeutralMotionPose()
	b := MotionPose{OffsetXPPM: -120000, OffsetYPPM: 60000, ScalePermille: 1250, OpacityPermille: 625, BrightnessOffsetPermille: 350}
	z := NeutralMotionPose()
	keys := []MotionKey{{zero, "smooth", a}, {motionTime(5, sec(30)), "hold", b}, {motionTime(14, sec(30)), "hold", z}}
	m := MotionTrack{keys}
	h, _ := d.Digest()
	set := SetMotion(c.ID, m)
	m.Keys[1].ScalePermille = 1800
	n, err := d.Apply(h, set)
	if err != nil {
		t.Fatal(err)
	}
	if n.Tracks[0].Clips[0].Video.Motion.Keys[1].ScalePermille != 1250 || d.Tracks[0].Clips[0].Video.Motion != nil {
		t.Fatal("motion edit aliased original keys or changed old document")
	}
	if _, err = n.PrepareComposition(); err == nil {
		t.Fatal("static composition accepted motion")
	}
	if _, err = n.DirectVisualCutPlan(); err == nil {
		t.Fatal("direct cuts silently discarded motion")
	}
	cp, err := n.PrepareAnimatedComposition()
	if err != nil {
		t.Fatal(err)
	}
	layer := cp.Layers[0]
	if !layer.HasMotion() || cp.Timeline.Visuals[0].OutputFirstFrame != 30 || cp.Timeline.Visuals[0].OutputEndFrame != 45 {
		t.Fatal(cp.Timeline, layer.HasMotion())
	}
	ev, err := cp.Timeline.Visuals[0].PrepareMotion(sec(30))
	if err != nil {
		t.Fatal(err)
	}
	n.Tracks[0].Clips[0].Video.Motion.Keys[0].OffsetXPPM = 999999
	cp.Timeline.Visuals[0].Edit.Motion.Keys[1].ScalePermille = 400
	for f := int64(30); f < 45; f++ {
		src, e := layer.FrameMap.SourceAt(f)
		if e != nil || src != 30+12*(f-30) {
			t.Fatal(f, src, e)
		}
		prior, _ := p0.Layers[0].FrameMap.SourceAt(f)
		if src != prior {
			t.Fatal("motion changed retimed source ordinal")
		}
		want := z
		if f < 35 {
			want = motionOracle(a, b, f-30, 5, "smooth")
		} else if f < 44 {
			want = b
		}
		pose, e := ev.PoseAt(f)
		if e != nil || pose != want {
			t.Fatal(f, pose, want, e)
		}
		wt := TransformEdit{ScalePermille: roundReference(qr(1250*int64(want.ScalePermille), 1000)), TranslateXPPM: 50000 + want.OffsetXPPM, TranslateYPPM: want.OffsetYPPM, QuarterTurns: 1}
		wc := ColorEdit{BrightnessPermille: -100 + want.BrightnessOffsetPermille, ContrastPermille: 900, SaturationPermille: 1300}
		we := VideoEdit{Fit: "contain", OpacityPermille: roundReference(qr(800*int64(want.OpacityPermille), 1000)), Transform: &wt, Color: &wc, Crop: &CropEdit{TopPPM: 100000}}
		got, e := ev.EditAt(f)
		if e != nil || !reflect.DeepEqual(got, we) {
			t.Fatal(f, got, we, e)
		}
		got.Transform.ScalePermille = 888
		got.Crop.TopPPM = 1 // returned accessors are independent
		g, p, e := layer.AtFrame(f)
		wg, _ := we.Geometry(1280, 720, 0, 1280, 720)
		rgb, bg := RGB8{128, 162, 91}, RGB8{16, 17, 18}
		if e != nil || g != wg || p.Over(rgb, bg) != colorReference(we, rgb, bg) || p.OpaqueUngraded() || p.Transparent() {
			t.Fatal(f, g, wg, p, e)
		}
	}
	for _, off := range []int64{29, 45} {
		if _, _, err := layer.AtFrame(off); err == nil {
			t.Fatal("accepted outside active range")
		}
	}
	t.Log("5 NTSC frame-exact presets; 15 real output-frame layouts, grades and independent source ordinals at 240 -> 30, 1.5x, moved clip")
}
func TestMotionRejectsAndCanonicalCommand(t *testing.T) {
	d := recDoc(1280, 720, 30, sec(30), sec(30))
	id := recID(3)
	orig, _ := d.Digest()
	base := func() *MotionTrack {
		m, e := BuildMotionPreset("zoom", 20, sec(30), 500)
		if e != nil {
			panic(e)
		}
		return m
	}
	for _, change := range []func(*MotionTrack){
		func(m *MotionTrack) { m.Keys = nil }, func(m *MotionTrack) { m.Keys = m.Keys[:1] }, func(m *MotionTrack) { m.Keys = append(m.Keys, make([]MotionKey, MaxMotionKeys)...) },
		func(m *MotionTrack) { m.Keys[0].At = sec(1) }, func(m *MotionTrack) { m.Keys[1].At = zero }, func(m *MotionTrack) { m.Keys[1].At = Time{Numerator: 1, Denominator: 7} },
		func(m *MotionTrack) { m.Keys[1].At = Time{} }, func(m *MotionTrack) { m.Keys[1].At = Time{Numerator: 2, Denominator: 10} },
		func(m *MotionTrack) { m.Keys[len(m.Keys)-1].At = sec(1) }, func(m *MotionTrack) { m.Keys[len(m.Keys)-1].Curve = "linear" },
		func(m *MotionTrack) { m.Keys[1].OffsetXPPM = 1000001 }, func(m *MotionTrack) { m.Keys[1].OffsetYPPM = -1000001 },
		func(m *MotionTrack) { m.Keys[1].ScalePermille = 2001 }, func(m *MotionTrack) { m.Keys[1].BrightnessOffsetPermille = -1001 },
		func(m *MotionTrack) { m.Keys[1].OpacityPermille = 1001 }, func(m *MotionTrack) { m.Keys[0].Curve = "random" },
	} {
		m := base()
		change(m)
		if _, err := d.Apply(orig, SetMotion(id, *m)); err == nil {
			t.Fatal("accepted bad motion", m)
		}
	}
	for _, name := range []string{"blink", "unknown", ""} {
		if _, err := BuildMotionPreset(name, 12, sec(30), 500); err == nil {
			t.Fatal("accepted unknown")
		}
	}
	for _, tt := range []struct {
		n        int64
		strength int
		name     string
	}{{0, 1, "zoom"}, {2, 1000, "zoom"}, {2, 1000, "flash"}, {7, 1000, "shake"}, {15, 1001, "fade-in"}, {15, 0, "fade-out"}, {MaxFrames + 1, 100, "zoom"}} {
		if _, e := BuildMotionPreset(tt.name, tt.n, sec(30), tt.strength); e == nil {
			t.Fatal(tt)
		}
	}
	n, e := d.Apply(orig, SetMotionPreset(id, "fade-out", 30, 1000))
	if e != nil {
		t.Fatal(e)
	}
	h, _ := n.Digest()
	for _, edit := range []Edit{SetSpeed(id, sec(2)), TrimClip(id, zero, Time{Numerator: 1, Denominator: 2}), SplitClip(id, recID(9), Time{Numerator: 1, Denominator: 2})} {
		if _, e := n.Apply(h, edit); e == nil {
			t.Fatal("out of range or silently split motion")
		}
	}
	lock := n
	lock.Tracks[0].Locked = true
	hl, _ := lock.Digest()
	if _, e := lock.Apply(hl, ClearMotion(id)); e == nil {
		t.Fatal("locked motion changed")
	}
	lock.Tracks[0].Locked = false
	clear, e := n.Apply(h, ClearMotion(id))
	if e != nil {
		t.Fatal(e)
	}
	got, _ := clear.Digest()
	if got != orig {
		t.Fatal("reset drift", orig, got)
	}
	m := base()
	raw, e := (Command{Op: "set-motion", ClipID: id, Motion: m}).Bytes()
	if e != nil {
		t.Fatal(e)
	}
	if _, e = ParseCommand(raw); e != nil {
		t.Fatal(e)
	}
	for _, change := range [][2]string{{`"offsetXPPM":0,`, ""}, {`"scalePermille":1000`, `"scalePermille":null`}, {`"opacityPermille":1000`, `"opacityPermille":1,"opacityPermille":1000`}, {`"curve":"smooth"`, `"curve":"bogus"`}, {`"offsetYPPM":0`, `"offsetYPPM":0,"unknown":true`}} {
		s := strings.Replace(string(raw), change[0], change[1], 1)
		if s == string(raw) {
			t.Fatal("bad fixture", change)
		}
		if _, e := ParseCommand([]byte(s)); e == nil {
			t.Fatal("accepted bad JSON", s)
		}
	}
	d.Tracks[0].Clips[0].Video.Transform = &TransformEdit{ScalePermille: 1750}
	h, _ = d.Digest()
	if _, e = d.Apply(h, SetMotionPreset(id, "zoom", 15, 1000)); e == nil {
		t.Fatal("compound scale exceeds bound")
	}
	d.Tracks[0].Clips[0].Video.Transform = nil
	d.Tracks[0].Clips[0].Video.Color = &ColorEdit{ContrastPermille: 1000, SaturationPermille: 1000, BrightnessPermille: 800}
	h, _ = d.Digest()
	if _, e = d.Apply(h, SetMotionPreset(id, "flash", 15, 1000)); e == nil {
		t.Fatal("compound brightness exceeds bound")
	}
}
func TestMotionJournalPreservesOldDocuments(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("actual Linux private journal")
	}
	d := recDoc(1280, 720, 30, sec(30), sec(30))
	orig, e := d.Digest()
	if e != nil || orig != "d2ea21ba219f7b0debf75973ad45576230988572641a30cd91309ea896e4a080" {
		t.Fatal(orig, e)
	}
	ctx := context.Background()
	dir := filepath.Join(t.TempDir(), "private")
	if e = os.Mkdir(dir, 0700); e != nil {
		t.Fatal(e)
	}
	p := filepath.Join(dir, "journal")
	j, e := InitJournal(ctx, p, recID(92), recID(93), d)
	if e != nil {
		t.Fatal(e)
	}
	start, _ := j.Head()
	cmd := Command{Op: "set-motion-preset", ClipID: recID(3), Preset: "shake", SpanFrames: 15, StrengthPermille: 900}
	raw, e := cmd.Bytes()
	if e != nil {
		t.Fatal(e)
	}
	cmd, e = ParseCommand(raw)
	if e != nil {
		t.Fatal(e)
	}
	mod, e := j.Apply(ctx, start.RevisionID, cmd)
	if e != nil {
		t.Fatal(e)
	}
	if e = j.Close(); e != nil {
		t.Fatal(e)
	}
	j, e = OpenJournal(ctx, p)
	if e != nil {
		t.Fatal(e)
	}
	defer j.Close()
	now, e := j.Head()
	if e != nil || now.DocumentSHA256 != mod.DocumentSHA256 || !bytes.Equal(now.Timeline, mod.Timeline) {
		t.Fatal("reopen drift", e)
	}
	doc, e := Parse(now.Timeline)
	if e != nil || len(doc.Tracks[0].Clips[0].Video.Motion.Keys) != 8 {
		t.Fatal("not canonical editable keys", e)
	}
	if _, e = j.Apply(ctx, start.RevisionID, Command{Op: "clear-motion", ClipID: recID(3)}); e == nil {
		t.Fatal("accepted stale revision")
	}
	undo, e := j.Undo(ctx, now.RevisionID)
	if e != nil || undo.DocumentSHA256 != orig {
		t.Fatal("undo", e)
	}
	redo, e := j.Redo(ctx, undo.RevisionID)
	if e != nil || redo.DocumentSHA256 != mod.DocumentSHA256 {
		t.Fatal("redo", e)
	}
	clear, e := j.Apply(ctx, redo.RevisionID, Command{Op: "clear-motion", ClipID: recID(3)})
	if e != nil || clear.DocumentSHA256 != orig {
		t.Fatal("clear digest", e)
	}
	t.Log("typed preset persisted eight ordinary keys, survived disk restart, stale command rejected, undo/redo restored both exact digests, clear restored original bytes")
}

func TestMotionTotalBudgetAndStaticConsumersCannotSilentlyFlatten(t *testing.T) {
	fps := sec(30)
	d := recDoc(1280, 720, MaxMotionKeys, fps, fps)
	k := &MotionTrack{Keys: make([]MotionKey, MaxMotionKeys)}
	for i := range k.Keys {
		k.Keys[i] = MotionKey{motionTime(int64(i), fps), "hold", NeutralMotionPose()}
	}
	clip := d.Tracks[0].Clips[0]
	clip.Video.Motion = k
	if _, err := clip.Video.Geometry(1280, 720, 0, 1280, 720); err == nil {
		t.Fatal("static geometry silently flattened motion")
	}
	if _, err := clip.Video.PixelPipeline(); err == nil {
		t.Fatal("static pixel pipeline silently flattened motion")
	}
	count := MaxDocumentMotionKeys / MaxMotionKeys
	d.Duration = motionTime(int64(count+1)*MaxMotionKeys, fps)
	d.Tracks[0].Clips = nil
	for i := 0; i < count+1; i++ {
		c := clip
		c.ID = recID(1000 + i)
		c.At = motionTime(int64(i*MaxMotionKeys), fps)
		d.Tracks[0].Clips = append(d.Tracks[0].Clips, c)
	}
	// Intentionally bypass JSON byte/complexity admission to exercise the
	// independent in-process planner cap even with shared caller slices.
	if _, e := d.Plan(); e == nil || !strings.Contains(e.Error(), "motion key budget") {
		t.Fatal("accepted project above planner cap", e)
	}
	d.Tracks[0].Clips = d.Tracks[0].Clips[:count]
	p, e := d.Plan()
	if e != nil || len(p.Visuals) != count {
		t.Fatal("at-cap plan", len(p.Visuals), e)
	}
	for _, clip := range []struct {
		name string
		span int64
	}{{"zoom", 3}, {"zoom", 80}, {"shake", 8}, {"shake", 61}, {"flash", 4}, {"fade-in", 6}, {"fade-out", 19}} {
		m, e := BuildMotionPreset(clip.name, clip.span, fps, 1000)
		if e != nil {
			t.Fatal(e)
		}
		edit := NeutralVideoEdit()
		edit.Motion = m
		ev, e := compileMotion(edit, fps, 0, clip.span)
		if e != nil {
			t.Fatal(e)
		}
		for f := int64(0); f < clip.span; f++ {
			v, e := ev.EditAt(f)
			if e != nil {
				t.Fatal(e)
			}
			geom, e := v.Geometry(1280, 720, 0, 1280, 720)
			if e != nil {
				t.Fatal(e)
			}
			// Allow at most a one-pixel rounding edge when an impact offset and
			// its scaled extent round independently to integer pixel edges.
			if clip.name == "shake" && (geom.Visible.Width < 1279 || geom.Visible.Height < 719) {
				t.Fatal("shake exposes unintended edge", f, geom)
			}
			pp, e := v.PixelPipeline()
			if e != nil {
				t.Fatal(e)
			}
			if clip.name == "fade-out" && f == clip.span-1 && !pp.Transparent() {
				t.Fatal("fade out did not reach clear")
			}
			if clip.name == "fade-in" && f == 0 && !pp.Transparent() {
				t.Fatal("fade in did not start clear")
			}
			if clip.name == "flash" && f == 1 && pp.OpaqueUngraded() {
				t.Fatal("flash failed to grade actual pixels")
			}
		}
	}
	t.Logf("independent %d project keys allowed / %d refused; five presets verified through per-frame geometry and pixel operators", MaxDocumentMotionKeys, MaxDocumentMotionKeys+MaxMotionKeys)
}
