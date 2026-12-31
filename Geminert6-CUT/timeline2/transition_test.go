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
	"sort"
	"strings"
	"testing"
)

func crossfadeFixture(n int) Document {
	d := recDoc(1280, 720, int64(n*30), sec(30), sec(30))
	d.Tracks[0].Clips = nil
	for i := 0; i < n; i++ {
		c := Clip{ID: recID(10 + i), AssetID: recID(1), At: sec(int64(i)), Start: sec(int64(i)), End: sec(int64(i + 1)), Speed: one, Enabled: true}
		v := NeutralVideoEdit()
		c.Video = &v
		d.Tracks[0].Clips = append(d.Tracks[0].Clips, c)
	}
	return d
}
func crossfadeSpec(d Document, i int, frames int64) Transition {
	t := d.Tracks[0]
	return Transition{ID: recID(80 + i), TrackID: t.ID, FromClipID: t.Clips[i].ID, ToClipID: t.Clips[i+1].ID, Kind: "crossfade", Duration: motionTime(frames, d.Output.FrameRate)}
}
func crossfadeApply(t *testing.T, d Document, e Edit) Document {
	t.Helper()
	h, err := d.Digest()
	if err != nil {
		t.Fatal(err)
	}
	n, err := d.Apply(h, e)
	if err != nil {
		t.Fatal(err)
	}
	return n
}

func TestCrossfadeExactPlacementAndSourceOrdinals(t *testing.T) {
	d := crossfadeFixture(3)
	orig, _ := d.Digest()
	tr := crossfadeSpec(d, 0, 6)
	n := crossfadeApply(t, d, SetTransition(tr))
	if len(n.Transitions) != 1 || n.Transitions[0] != tr {
		t.Fatal(n.Transitions)
	}
	if n.Tracks[0].Clips[1].At != rampTime(4, 5) || n.Tracks[0].Clips[2].At != sec(2) || n.Duration != d.Duration {
		t.Fatal("crossfade changed unrelated clips or timeline")
	}
	for i, c := range n.Tracks[0].Clips {
		b := d.Tracks[0].Clips[i]
		if c.Start != b.Start || c.End != b.End || c.Speed != b.Speed {
			t.Fatal("changed source selection or speed")
		}
	}
	for _, e := range []func() (CompositionPlan, error){n.PrepareComposition, n.PrepareAnimatedComposition} {
		if _, e := e(); e == nil {
			t.Fatal("legacy composer accepted a crossfade")
		}
	}
	if _, e := n.DirectCutPlan(); e == nil {
		t.Fatal("direct cuts flattened crossfade")
	}
	cp, e := n.PrepareTransitionComposition()
	if e != nil {
		t.Fatal(e)
	}
	p := cp.Timeline
	calls := 0
	if e := p.VisitCompositionRuns(context.Background(), 3, func(CompositionRun) error { calls++; return nil }); e == nil || calls != 0 {
		t.Fatal("legacy visitor emitted crossfade", calls, e)
	}
	if e := p.VisitTransitionCompositionRuns(context.Background(), 1, func(CompositionRun) error { calls++; return nil }); e == nil || calls != 0 {
		t.Fatal("decoder budget emitted partial plan", calls, e)
	}
	var runs []CompositionRun
	if err := p.VisitTransitionCompositionRuns(context.Background(), 2, func(r CompositionRun) error { runs = append(runs, r); return nil }); err != nil {
		t.Fatal(err)
	}
	expected := []CompositionRun{{0, 24, []int{0}, nil}, {24, 30, []int{0, 1}, []CompositionCrossfade{{tr.ID, 0, 1, 24, 30}}}, {30, 54, []int{1}, nil}, {54, 60, []int{}, nil}, {60, 90, []int{2}, nil}}
	if !reflect.DeepEqual(runs, expected) {
		t.Fatalf("unexpected schedule %#v", runs)
	}
	for _, r := range runs {
		for f := r.FirstFrame; f < r.EndFrame; f++ {
			for _, i := range r.Visuals {
				ord, e := cp.Layers[i].FrameMap.SourceAt(f)
				want := p.Visuals[i].SourceFirstFrame + f - p.Visuals[i].OutputFirstFrame
				if e != nil || ord != want {
					t.Fatal(i, f, ord, want, e)
				}
			}
			if len(r.Crossfades) > 0 {
				w, e := r.Crossfades[0].WeightsAt(f)
				want := CrossfadeWeights{30 - 1 - f, f - 24, 5}
				if e != nil || w != want {
					t.Fatal(f, w, e)
				}
			}
		}
	}
	n = crossfadeApply(t, n, SetTransition(crossfadeSpec(d, 0, 12)))
	if n.Tracks[0].Clips[1].At != rampTime(3, 5) {
		t.Fatal("replacement overlap start")
	}
	n = crossfadeApply(t, n, RemoveTransition(tr.ID))
	h, e := n.Digest()
	if e != nil || h != orig {
		t.Fatal("remove didn't restore original", h, e)
	}
	t.Log("6- and 12-frame intervals, explicit following clip movement only, exact source ordinals, black gap preserved, opt-in/preflight/clear checks")
}

func TestCrossfadeRejectsInvalidAndAmbiguousEdits(t *testing.T) {
	d := crossfadeFixture(3)
	h, _ := d.Digest()
	tr := crossfadeSpec(d, 0, 6)
	for _, edit := range []Edit{
		func(d *Document) error { d.Tracks[0].Clips[1].At = rampTime(4, 5); return nil }, // no declared crossfade
		SetTransition(crossfadeSpec(d, 0, 0)), SetTransition(crossfadeSpec(d, 0, 1)), SetTransition(crossfadeSpec(d, 0, 30)),
		func(d *Document) error { d.Transitions = append(d.Transitions, tr); return nil }, // no overlap declared
	} {
		if _, e := d.Apply(h, edit); e == nil {
			t.Fatal("accepted invalid crossfade edit")
		}
	}
	for _, mutate := range []func(*Transition){
		func(t *Transition) { t.ID = "invalid" }, func(t *Transition) { t.Kind = "wipe" }, func(t *Transition) { t.ToClipID = t.FromClipID },
		func(t *Transition) { t.ToClipID = recID(12) }, func(t *Transition) { t.TrackID = recID(999) },
		func(t *Transition) { t.Duration = rampTime(1, 7) }, func(t *Transition) { t.Duration = Time{} },
	} {
		x := tr
		mutate(&x)
		if _, e := d.Apply(h, SetTransition(x)); e == nil {
			t.Fatal("accepted invalid transition", x)
		}
	}
	for _, mutate := range []func(*Document){
		func(d *Document) { d.Tracks[0].Locked = true }, func(d *Document) { d.Tracks[0].Enabled = false },
		func(d *Document) { d.Tracks[0].Clips[0].Enabled = false }, func(d *Document) { d.Tracks[0].Clips[1].Enabled = false },
		func(d *Document) { d.Tracks[0].Clips[1].LinkGroup = recID(999) }, func(d *Document) {
			d.Tracks[0].Clips[1].At = rampTime(11, 10)
			d.Tracks[0].Clips[2].At = rampTime(21, 10)
			d.Duration = sec(4)
		},
	} {
		x := crossfadeFixture(3)
		mutate(&x)
		xh, e := x.Digest()
		if e != nil {
			t.Fatal(e)
		}
		if _, e := x.Apply(xh, SetTransition(tr)); e == nil {
			t.Fatal("accepted disabled/linked/locked/gapped clips")
		}
	}
	n := crossfadeApply(t, d, SetTransition(tr))
	nh, _ := n.Digest()
	for _, edit := range []Edit{
		MoveClip(tr.ToClipID, tr.TrackID, rampTime(9, 10)), MoveClip(tr.FromClipID, tr.TrackID, rampTime(1, 30)),
		SetSpeed(tr.FromClipID, sec(2)), SetClipEnabled(tr.FromClipID, false), TrackEnabled(tr.TrackID, false),
		SplitClip(tr.FromClipID, recID(18), rampTime(1, 2)), RemoveClip(tr.ToClipID),
		func(d *Document) error { d.Transitions = append(d.Transitions, tr); return nil },
		func(d *Document) error {
			d.Transitions[0].ID = recID(222)
			d.Transitions[0].Duration = sec(1)
			return nil
		},
	} {
		if _, e := n.Apply(nh, edit); e == nil {
			t.Fatal("partial edit invalidated overlap but was accepted")
		}
	}
	x := tr
	x.ID = recID(777)
	if _, e := n.Apply(nh, SetTransition(x)); e == nil {
		t.Fatal("replacement changed pair ID")
	}
	// A downstream transition can be added only after explicitly moving the
	// third clip to the new cut. Its overlap may not reach the first clip.
	n = crossfadeApply(t, n, MoveClip(recID(12), tr.TrackID, rampTime(9, 5)))
	tr2 := crossfadeSpec(n, 1, 5)
	n = crossfadeApply(t, n, SetTransition(tr2))
	n2, e := n.PrepareTransitionComposition()
	if e != nil {
		t.Fatal(e)
	}
	var count int
	e = n2.Timeline.VisitTransitionCompositionRuns(context.Background(), 2, func(r CompositionRun) error { count += len(r.Crossfades); return nil })
	if e != nil || count != 2 {
		t.Fatal("two disjoint adjacent groups", count, e)
	}
	nh, _ = n.Digest()
	tooLong := tr2
	tooLong.Duration = motionTime(28, sec(30))
	if _, e := n.Apply(nh, SetTransition(tooLong)); e == nil {
		t.Fatal("accepted triple overlap")
	}
	if _, e := n.Apply(nh, RemoveTransition(tr.ID)); e == nil {
		t.Fatal("remove silently displaced a downstream transition")
	}
	n = crossfadeApply(t, n, RemoveTransition(tr2.ID))
	nh, _ = n.Digest()
	// Removal of the first would collide with the third clip now at B's old end.
	if _, e := n.Apply(nh, RemoveTransition(tr.ID)); e == nil {
		t.Fatal("removed crossfade into unspecified next overlap")
	}
	raw, e := (Command{Op: "set-transition", Transition: &tr}).Bytes()
	if e != nil {
		t.Fatal(e)
	}
	if _, e := ParseCommand(raw); e != nil {
		t.Fatal(e)
	}
	for _, change := range [][2]string{{`"kind":"crossfade"`, `"kind":"linear"`}, {`"duration":`, `"bad":`}, {`"duration":{`, `"duration":{"numerator":5,`}} {
		s := strings.Replace(string(raw), change[0], change[1], 1)
		if s == string(raw) {
			t.Fatal("did not mutate", change)
		}
		if _, e := ParseCommand([]byte(s)); e == nil {
			t.Fatal("accepted malformed command", s)
		}
	}
	t.Log("malformed/undeclared/reversed/triple/off-grid/stale/gap/disabled/linked/locked transitions rejected; multiple disjoint pairs preserved; downstream collision refused")
}

func TestCrossfadeIndependentPremultipliedRGBOracle(t *testing.T) {
	r := rand.New(rand.NewSource(119423))
	col := func() RGB8 { return RGB8{uint8(r.Intn(256)), uint8(r.Intn(256)), uint8(r.Intn(256))} }
	// Independent big.Rat weighted coverage followed by one over operation.
	oracle := func(a, b CrossfadePixel, d RGB8, w CrossfadeWeights) RGB8 {
		wa := qr(w.From, w.Denominator)
		wb := qr(w.To, w.Denominator)
		aa := new(big.Rat).Mul(wa, qr(int64(a.AlphaPermille), 1000))
		bb := new(big.Rat).Mul(wb, qr(int64(b.AlphaPermille), 1000))
		da := new(big.Rat).Sub(qr(1, 1), new(big.Rat).Add(aa, bb))
		mix := func(x, y, z uint8) uint8 {
			rr := new(big.Rat).Mul(qr(int64(x), 1), aa)
			rr.Add(rr, new(big.Rat).Mul(qr(int64(y), 1), bb))
			rr.Add(rr, new(big.Rat).Mul(qr(int64(z), 1), da))
			return uint8(roundReference(rr))
		}
		return RGB8{mix(a.RGB.R, b.RGB.R, d.R), mix(a.RGB.G, b.RGB.G, d.G), mix(a.RGB.B, b.RGB.B, d.B)}
	}
	count := 0
	for i := 0; i < 6000; i++ {
		first := int64(r.Intn(60))
		n := int64(2 + r.Intn(300))
		if i%7 == 0 {
			n = MaxFrames - first
		}
		g := CompositionCrossfade{FirstFrame: first, EndFrame: first + n}
		a, b := CrossfadePixel{col(), r.Intn(1001)}, CrossfadePixel{col(), r.Intn(1001)}
		d := col()
		for _, f := range []int64{first, first + n - 1, first + n/2, first + int64(r.Intn(int(n)))} {
			w, e := g.WeightsAt(f)
			if e != nil {
				t.Fatal(e)
			}
			got, want := w.Over(a, b, d), oracle(a, b, d, w)
			if got != want {
				t.Fatal(i, f, got, want)
			}
			count++
		}
	}
	g := CompositionCrossfade{FirstFrame: 10, EndFrame: 13}
	mid, _ := g.WeightsAt(11)
	// Transparent coverage must reveal the lower track rather than darken it;
	// full coverage interpolates pure red and blue without lower-layer leakage.
	lower := RGB8{0, 255, 0}
	red := CrossfadePixel{RGB8{255, 0, 0}, 1000}
	blue := CrossfadePixel{RGB8{0, 0, 255}, 1000}
	if got := mid.Over(red, blue, lower); got != (RGB8{128, 0, 128}) {
		t.Fatal(got)
	}
	if got := mid.Over(red, CrossfadePixel{}, lower); got != (RGB8{128, 128, 0}) {
		t.Fatal(got)
	}
	if got := mid.Over(CrossfadePixel{}, CrossfadePixel{}, lower); got != lower {
		t.Fatal(got)
	}
	if _, e := g.WeightsAt(13); e == nil {
		t.Fatal("accepted exclusive end")
	}
	t.Logf("%d independent exact rational premultiplied blends including 4h denominator and partially transparent coverage", count)
}
func TestCrossfadeSparseRandomRunOracle(t *testing.T) {
	rng := rand.New(rand.NewSource(89901))
	checks := 0
	for k := 0; k < 220; k++ {
		p := Plan{Frames: 100, FrameRate: sec(30)}
		nextID := 100
		// Three tracks, with independent sparse series of cuts and paired
		// overlaps. Do not assume Plan.Visuals are input or time sorted.
		for track := 0; track < 3; track++ {
			at := int64(rng.Intn(8))
			var prev *VisualInterval
			for at+10 < 100 {
				length := int64(8 + rng.Intn(10))
				if at+length > 100 {
					break
				}
				v := vi(track, nextID, at, at+length)
				nextID++
				if prev != nil && prev.OutputEndFrame > at {
					p.Transitions = append(p.Transitions, Transition{ID: recID(nextID + 900), TrackID: v.TrackID, FromClipID: prev.ClipID, ToClipID: v.ClipID, Kind: "crossfade", Duration: motionTime(prev.OutputEndFrame-at, p.FrameRate)})
				}
				p.Visuals = append(p.Visuals, v)
				pCopy := v
				prev = &pCopy
				// At most 3-frame overlap; middle clips at least 8 frames, never triple.
				at = v.OutputEndFrame + int64(rng.Intn(8)-3)
				if at == v.OutputEndFrame-1 {
					at++
				}
			}
		}
		rng.Shuffle(len(p.Visuals), func(i, j int) { p.Visuals[i], p.Visuals[j] = p.Visuals[j], p.Visuals[i] })
		cursor := int64(0)
		e := p.VisitTransitionCompositionRuns(context.Background(), 6, func(run CompositionRun) error {
			if run.FirstFrame != cursor || run.EndFrame <= cursor {
				t.Fatal("bad sparse range", run, cursor)
			}
			for frame := run.FirstFrame; frame < run.EndFrame; frame++ {
				exp := []int{}
				for i, v := range p.Visuals {
					if frame >= v.OutputFirstFrame && frame < v.OutputEndFrame {
						exp = append(exp, i)
					}
				}
				sort.Slice(exp, func(i, j int) bool {
					a, b := p.Visuals[exp[i]], p.Visuals[exp[j]]
					if a.TrackOrder != b.TrackOrder {
						return a.TrackOrder < b.TrackOrder
					}
					return a.OutputFirstFrame < b.OutputFirstFrame
				})
				if !reflect.DeepEqual(run.Visuals, exp) {
					t.Fatal("stack mismatch", run, exp)
				}
				pairCount := 0
				for i := 1; i < len(exp); i++ {
					a, b := p.Visuals[exp[i-1]], p.Visuals[exp[i]]
					if a.TrackOrder == b.TrackOrder {
						if pairCount >= len(run.Crossfades) {
							t.Fatal("missing group")
						}
						g := run.Crossfades[pairCount]
						if g.FromVisual != exp[i-1] || g.ToVisual != exp[i] || g.FirstFrame != b.OutputFirstFrame || g.EndFrame != a.OutputEndFrame {
							t.Fatal("bad pair", g, a, b)
						}
						w, e := g.WeightsAt(frame)
						if e != nil || w.To != frame-b.OutputFirstFrame || w.From+w.To != a.OutputEndFrame-b.OutputFirstFrame-1 {
							t.Fatal("bad weight", w, e)
						}
						pairCount++
					}
				}
				if pairCount != len(run.Crossfades) {
					t.Fatal("extra group")
				}
				checks++
			}
			cursor = run.EndFrame
			return nil
		})
		if e != nil || cursor != p.Frames {
			t.Fatal(k, e, cursor)
		}
	}
	t.Logf("%d whole-frame independent active-stack/group comparisons, input visual arrays randomized", checks)
}
func TestCrossfadeTypedJournalReopenAndRemove(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("actual Linux private journal")
	}
	d := crossfadeFixture(2)
	orig, e := d.Digest()
	if e != nil {
		t.Fatal(e)
	}
	tr := crossfadeSpec(d, 0, 9)
	ctx := context.Background()
	root := filepath.Join(t.TempDir(), "private")
	if e := os.Mkdir(root, 0700); e != nil {
		t.Fatal(e)
	}
	path := filepath.Join(root, "timeline")
	j, e := InitJournal(ctx, path, recID(91), recID(92), d)
	if e != nil {
		t.Fatal(e)
	}
	start, _ := j.Head()
	cmd := Command{Op: "set-transition", Transition: &tr}
	b, e := cmd.Bytes()
	if e != nil {
		t.Fatal(e)
	}
	cmd, e = ParseCommand(b)
	if e != nil {
		t.Fatal(e)
	}
	changed, e := j.Apply(ctx, start.RevisionID, cmd)
	if e != nil {
		t.Fatal(e)
	}
	if e = j.Close(); e != nil {
		t.Fatal(e)
	}
	j, e = OpenJournal(ctx, path)
	if e != nil {
		t.Fatal(e)
	}
	defer j.Close()
	now, _ := j.Head()
	if now.DocumentSHA256 != changed.DocumentSHA256 || !bytes.Equal(now.Timeline, changed.Timeline) {
		t.Fatal("disk reopen drift")
	}
	remove := Command{Op: "remove-transition", TransitionID: tr.ID}
	if _, e = j.Apply(ctx, start.RevisionID, remove); e == nil {
		t.Fatal("stale removal accepted")
	}
	undo, e := j.Undo(ctx, now.RevisionID)
	if e != nil || undo.DocumentSHA256 != orig {
		t.Fatal("undo", e)
	}
	redo, e := j.Redo(ctx, undo.RevisionID)
	if e != nil || redo.DocumentSHA256 != changed.DocumentSHA256 {
		t.Fatal("redo", e)
	}
	newHead, e := j.Apply(ctx, redo.RevisionID, remove)
	if e != nil || newHead.DocumentSHA256 != orig {
		t.Fatal("remove did not restore original exact bytes", e)
	}
	t.Log("actual private journal set / reopen / stale refusal / undo / redo / remove restored original digest")
}

func TestCrossfadeForgedPlanNeverLeaksCallbacks(t *testing.T) {
	d := crossfadeFixture(2)
	tr := crossfadeSpec(d, 0, 6)
	n := crossfadeApply(t, d, SetTransition(tr))
	p, e := n.Plan()
	if e != nil {
		t.Fatal(e)
	}
	for _, mutate := range []func(*Plan){
		func(p *Plan) { p.Transitions = nil }, func(p *Plan) { p.Transitions[0].Kind = "other" },
		func(p *Plan) { p.Transitions[0].Duration = motionTime(5, sec(30)) },
		func(p *Plan) { p.Transitions[0].FromClipID = recID(123) },
		func(p *Plan) { p.Transitions = append(p.Transitions, p.Transitions[0]) },
		func(p *Plan) { p.Visuals[1].TrackID = recID(123) },
		func(p *Plan) { p.Visuals[1].OutputEndFrame = 25 },
		func(p *Plan) { p.Visuals[1].OutputFirstFrame = 30 },
		func(p *Plan) {
			p.Visuals = append(p.Visuals, vi(0, 123, 26, 45))
			p.Visuals[2].TrackID = p.Visuals[0].TrackID
		},
	} {
		x := p
		x.Visuals = append([]VisualInterval(nil), p.Visuals...)
		x.Transitions = append([]Transition(nil), p.Transitions...)
		mutate(&x)
		called := 0
		if e := x.VisitTransitionCompositionRuns(context.Background(), 4, func(CompositionRun) error { called++; return nil }); e == nil || called != 0 {
			t.Fatal("malformed run leaked callback", called, e)
		}
	}
	t.Log("forged plan and mismatched declaration errors detected before first render callback")
}
func TestCrossfadeExactFractionalOutputClock(t *testing.T) {
	fps := rampTime(30000, 1001)
	d := recDoc(1280, 720, 60, fps, fps)
	a, b := d.Tracks[0].Clips[0], d.Tracks[0].Clips[0]
	a.End = motionTime(30, fps)
	b.At = a.End
	b.Start = a.End
	b.ID = recID(10)
	d.Tracks[0].Clips = []Clip{a, b}
	x := crossfadeSpec(d, 0, 7)
	n := crossfadeApply(t, d, SetTransition(x))
	p, e := n.Plan()
	if e != nil {
		t.Fatal(e)
	}
	if p.Visuals[1].OutputFirstFrame != 23 || p.Visuals[1].OutputEndFrame != 53 {
		t.Fatal(p.Visuals)
	}
	if n.Tracks[0].Clips[1].At != motionTime(23, fps) {
		t.Fatal("NTSC placement not exact")
	}
	got := 0
	e = p.VisitTransitionCompositionRuns(context.Background(), 2, func(r CompositionRun) error {
		for _, g := range r.Crossfades {
			for f := r.FirstFrame; f < r.EndFrame; f++ {
				w, e := g.WeightsAt(f)
				if e != nil || w != (CrossfadeWeights{29 - f, f - 23, 6}) {
					t.Fatal(f, w, e)
				}
				got++
			}
		}
		return nil
	})
	if e != nil || got != 7 {
		t.Fatal(e, got)
	}
	h, _ := n.Digest()
	o := n.Output
	o.FrameRate = sec(30)
	if _, e := n.Apply(h, SetOutput(o)); e == nil {
		t.Fatal("accepted FPS edit invalidating exact overlap")
	}
	t.Log("seven authored crossfade frames on exact 30000/1001 clock, impossible FPS conversion rejected")
}
