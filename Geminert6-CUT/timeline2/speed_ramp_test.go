package timeline2

import (
	"bytes"
	"context"
	"math/big"
	"math/rand"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/geminert6-art/cut/timeline"
)

func rampTime(n, d int64) Time {
	t, e := timeline.NewTime(n, d)
	if e != nil {
		panic(e)
	}
	return t
}
func frameRampKey(out, src int64, outputRate, sourceRate Time) SpeedRampKey {
	return SpeedRampKey{motionTime(out, outputRate), motionTime(src, sourceRate)}
}
func rampOracle(keys []SpeedRampKey, frame int64, outputRate, sourceRate, start Time, lo, hi int64) int64 {
	x := new(big.Rat).Mul(sec(frame).Rat(), new(big.Rat).Inv(outputRate.Rat()))
	for i, a := range keys[:len(keys)-1] {
		b := keys[i+1]
		if x.Cmp(b.At.Rat()) >= 0 {
			continue
		}
		u := new(big.Rat).Sub(x, a.At.Rat())
		u.Quo(u, new(big.Rat).Sub(b.At.Rat(), a.At.Rat()))
		src := new(big.Rat).Mul(u, new(big.Rat).Sub(b.SourceOffset.Rat(), a.SourceOffset.Rat()))
		src.Add(src, a.SourceOffset.Rat())
		src.Add(src, start.Rat())
		src.Mul(src, sourceRate.Rat())
		ord := new(big.Int).Div(src.Num(), src.Denom()).Int64()
		return max(lo, min(hi-1, ord))
	}
	panic("oracle frame outside")
}
func TestSpeedRampExactMixedRatesAndMotion(t *testing.T) {
	d := recDoc(1280, 720, 240, sec(240), sec(30))
	d.Duration = sec(2)
	c := &d.Tracks[0].Clips[0]
	c.At = Time{Numerator: 1, Denominator: 2}
	c.Start = rampTime(1, 8)
	c.End = rampTime(7, 8)
	// Twenty output frames: 1/2x, 3/2x and 11/12x, exact source consumption.
	// At offsets 0,4,14,20: source offsets 0,16,136,180 frames @240.
	r := SpeedRamp{[]SpeedRampKey{frameRampKey(0, 0, sec(30), sec(240)), frameRampKey(4, 16, sec(30), sec(240)), frameRampKey(14, 136, sec(30), sec(240)), frameRampKey(20, 180, sec(30), sec(240))}}
	c.Video.Motion, _ = BuildMotionPreset("zoom", 15, sec(30), 700)
	h, _ := d.Digest()
	op := SetSpeedRamp(c.ID, r)
	r.Keys[1].SourceOffset = zero
	n, err := d.Apply(h, op)
	if err != nil {
		t.Fatal(err)
	}
	nc := n.Tracks[0].Clips[0]
	if nc.Speed != rampTime(9, 8) || nc.Ramp.Keys[1].SourceOffset != rampTime(1, 15) {
		t.Fatal("average or aliases", nc.Speed, nc.Ramp)
	}
	if _, e := n.DirectVisualCutPlan(); e == nil {
		t.Fatal("direct adapter silently flattened speed")
	}
	p, e := n.PrepareAnimatedComposition()
	if e != nil {
		t.Fatal(e)
	}
	s := p.Timeline.Visuals[0]
	layer := p.Layers[0]
	if s.OutputFirstFrame != 15 || s.OutputEndFrame != 35 || s.SourceFirstFrame != 30 || s.SourceEndFrame != 210 || !layer.HasMotion() {
		t.Fatal(s)
	}
	keys := cloneRamp(s.Ramp).Keys
	nc.Ramp.Keys[1].SourceOffset = zero
	s.Ramp.Keys[2].SourceOffset = zero
	var last int64
	for f := int64(15); f < 35; f++ {
		got, e := layer.FrameMap.SourceAt(f)
		want := rampOracle(keys, f-15, sec(30), sec(240), rampTime(1, 8), 30, 210)
		if e != nil || got != want || got < last {
			t.Fatal(f, got, want, e)
		}
		last = got
		if _, _, e = layer.AtFrame(f); e != nil {
			t.Fatal("motion failed when combined", e)
		}
	}
	for _, off := range []int64{14, 35} {
		if _, e := layer.FrameMap.SourceAt(off); e == nil {
			t.Fatal("out of span accepted")
		}
	}
	t.Log("20 exact output ordinals from 180 selected source frames at 240fps, variable 0.5x/1.5x/0.9167x, nonzero clip placement, simultaneously animated geometry")
}
func TestSpeedRampRandomizedIndependentOracle(t *testing.T) {
	r := rand.New(rand.NewSource(315421))
	tested := 0
	rates := []Time{sec(24), sec(25), sec(30), sec(48), sec(60), sec(120), sec(240), rampTime(30000, 1001), rampTime(120000, 1001)}
	for i := 0; i < 500; i++ {
		out := rates[r.Intn(len(rates))]
		in := rates[r.Intn(len(rates))]
		n := int64(3 + r.Intn(70))
		split := int64(1 + r.Intn(int(n)-1))
		selected := motionTime(n, out)
		sourceFrames, err := ceil(mul(selected, in))
		if err != nil {
			t.Fatal(err)
		}
		d := recDoc(1280, 720, sourceFrames+5, in, out)
		// Source frame integer trim endpoints keep the selected source valid.
		start, end := motionTime(2, in), motionTime(2+sourceFrames, in)
		length, e := timeline.Minus(end, start)
		if e != nil {
			t.Fatal(e)
		}
		dur := motionTime(n, out)
		avg, e := rational(new(big.Rat).Quo(length.Rat(), dur.Rat()))
		if e != nil {
			t.Fatal(e)
		}
		if !speed(avg) {
			continue
		}
		// Derivatives of source offsets differ substantially from the average.
		// Keep interior positions bounded by both positive segment-rate limits.
		u := new(big.Rat).SetFrac64(split, n)
		offset := new(big.Rat).Mul(length.Rat(), new(big.Rat).Mul(u, new(big.Rat).Add(one.Rat(), new(big.Rat).Mul(new(big.Rat).SetFrac64(1, 3), new(big.Rat).Sub(one.Rat(), u)))))
		k, e := rational(offset)
		if e != nil {
			// Exact rational geometry can exceed the portable clock denominator;
			// choose an independently rounded normal-duration intermediate knot.
			ns, e := round(new(big.Rat).Mul(offset, sec(1_000_000_000).Rat()))
			if e != nil {
				t.Fatal(e)
			}
			k = rampTime(ns, 1_000_000_000)
		}
		keys := []SpeedRampKey{{zero, zero}, {motionTime(split, out), k}, {dur, length}}
		ramp := &SpeedRamp{Keys: keys}
		if _, e := validateRampKeys(ramp); e != nil {
			t.Fatal(i, e)
		}
		s := VisualInterval{VideoStream: 0, SourceStart: start, SourceEnd: end, SourceFirstFrame: 2, SourceEndFrame: 2 + sourceFrames, OutputFirstFrame: 11, OutputEndFrame: 11 + n, Speed: avg, Ramp: ramp}
		fm, e := NewFrameMap(s, *d.Sources[0].Video, out)
		if e != nil {
			t.Fatal(i, e)
		}
		prior := int64(-1)
		for f := int64(0); f < n; f++ {
			actual, e := fm.SourceAt(f + 11)
			want := rampOracle(keys, f, out, in, start, 2, 2+sourceFrames)
			if e != nil || actual != want || actual < prior {
				t.Fatalf("%d frame %d in/out %v %v : %d != %d %v", i, f, in, out, actual, want, e)
			}
			prior = actual
			tested++
		}
	}
	t.Logf("500 mixed-rate random cases, %d output ordinals vs independent rational oracle", tested)
}
func TestSpeedRampFourHourSparseAndPresetLimits(t *testing.T) {
	fps := sec(240)
	d := recDoc(1280, 720, MaxFrames, fps, fps)
	for _, name := range []string{"accelerate", "decelerate", "slow-middle", "fast-middle"} {
		r, e := BuildSpeedRampPreset(name, sec(MaxDurationSeconds), MaxFrames, fps, 1000)
		if e != nil {
			t.Fatal(name, e)
		}
		if len(r.Keys) > 17 || len(r.Keys) < 3 {
			t.Fatal("unexpected preset key allocation")
		}
		s := VisualInterval{VideoStream: 0, SourceStart: zero, SourceEnd: sec(MaxDurationSeconds), SourceFirstFrame: 0, SourceEndFrame: MaxFrames, OutputFirstFrame: 0, OutputEndFrame: MaxFrames, Speed: one, Ramp: r}
		fm, e := NewFrameMap(s, *d.Sources[0].Video, fps)
		if e != nil || len(fm.ramp) != len(r.Keys)-1 {
			t.Fatal(name, e)
		}
		nonconstant := false
		for i := int64(0); i < MaxFrames; i += 13991 {
			got, e := fm.SourceAt(i)
			want := rampOracle(r.Keys, i, fps, fps, zero, 0, MaxFrames)
			if e != nil || got != want {
				t.Fatal(name, i, got, want, e)
			}
			if got != i {
				nonconstant = true
			}
		}
		if !nonconstant {
			t.Fatal("made a constant-speed preset", name)
		}
		last, e := fm.SourceAt(MaxFrames - 1)
		if e != nil || last != rampOracle(r.Keys, MaxFrames-1, fps, fps, zero, 0, MaxFrames) {
			t.Fatal(last, e)
		}
	}
	for _, n := range []int64{1, 2, MaxFrames + 1} {
		if _, e := BuildSpeedRampPreset("fast-middle", sec(1), n, fps, 1000); e == nil {
			t.Fatal("accepted invalid frame span", n)
		}
	}
	for _, length := range []Time{rampTime(1, 8), sec(8)} {
		if _, e := BuildSpeedRampPreset("accelerate", length, 30, sec(30), 1000); e == nil {
			t.Fatal("could ramp at hard rate limit")
		}
	}
	// Fully deterministic preset preserves duration with fractional output fps.
	ntsc := rampTime(30000, 1001)
	duration := motionTime(21, ntsc)
	for _, name := range []string{"accelerate", "decelerate", "slow-middle", "fast-middle"} {
		x, e := BuildSpeedRampPreset(name, duration, 21, ntsc, 700)
		if e != nil {
			t.Fatal(name, e)
		}
		y, e := BuildSpeedRampPreset(name, duration, 21, ntsc, 700)
		if e != nil {
			t.Fatal(name, e)
		}
		a, _ := (Command{Op: "set-speed-ramp", ClipID: recID(3), Ramp: x}).Bytes()
		b, _ := (Command{Op: "set-speed-ramp", ClipID: recID(3), Ramp: y}).Bytes()
		if len(a) == 0 || !bytes.Equal(a, b) || x.Keys[len(x.Keys)-1] != (SpeedRampKey{duration, duration}) {
			t.Fatal("non deterministic preset", name)
		}
	}
	t.Log("four distinct duration-preserving presets sampled across the exact 4-hour/240fps source clock; 16 segments max, fractional FPS determinism")
}
func TestSpeedRampRejectsBoundsAndMalformedCommands(t *testing.T) {
	d := recDoc(1280, 720, 30, sec(30), sec(30))
	id := recID(3)
	h, _ := d.Digest()
	ramp := func() *SpeedRamp {
		return &SpeedRamp{Keys: []SpeedRampKey{{zero, zero}, {rampTime(1, 3), rampTime(1, 6)}, {one, one}}}
	}
	for _, change := range []func(*SpeedRamp){
		func(r *SpeedRamp) { r.Keys = nil }, func(r *SpeedRamp) { r.Keys = r.Keys[:2] }, func(r *SpeedRamp) { r.Keys = append(r.Keys, make([]SpeedRampKey, MaxSpeedRampKeys)...) },
		func(r *SpeedRamp) { r.Keys[0].At = rampTime(1, 30) }, func(r *SpeedRamp) { r.Keys[0].SourceOffset = rampTime(1, 30) }, func(r *SpeedRamp) { r.Keys[1].SourceOffset = zero },
		func(r *SpeedRamp) { r.Keys[1].At = rampTime(1, 11) }, func(r *SpeedRamp) { r.Keys[1].At = Time{Numerator: 2, Denominator: 6} },
		func(r *SpeedRamp) { r.Keys[1].At = Time{} }, func(r *SpeedRamp) { r.Keys[1].SourceOffset = rampTime(1, 1000) }, func(r *SpeedRamp) { r.Keys[1].At = rampTime(1, 60); r.Keys[1].SourceOffset = rampTime(1, 2) },
		func(r *SpeedRamp) { r.Keys[2].SourceOffset = rampTime(4, 5) }, func(r *SpeedRamp) { r.Keys[2].At = rampTime(10, 30-1) }, // off-grid or unordered
	} {
		m := ramp()
		change(m)
		if _, e := d.Apply(h, SetSpeedRamp(id, *m)); e == nil {
			t.Fatal("accepted malformed ramp", m)
		}
	}
	raw, e := (Command{Op: "set-speed-ramp", ClipID: id, Ramp: ramp()}).Bytes()
	if e != nil {
		t.Fatal(e)
	}
	if _, e := ParseCommand(raw); e != nil {
		t.Fatal(e)
	}
	for _, pair := range [][2]string{{`"sourceOffset":{"denominator":1,"numerator":0}`, `"sourceOffset":null`}, {`"sourceOffset":{"denominator":1,"numerator":0}`, `"unknown":0`}, {`"numerator":0`, `"numerator":0,"numerator":1`}, {`"denominator":1`, `"denominator":1.0`}} {
		s := strings.Replace(string(raw), pair[0], pair[1], 1)
		if s == string(raw) {
			t.Fatal("test did not mutate raw", pair, string(raw))
		}
		if _, e := ParseCommand([]byte(s)); e == nil {
			t.Fatal("accepted malformed JSON", s)
		}
	}
	n, e := d.Apply(h, SetSpeedRamp(id, *ramp()))
	if e != nil {
		t.Fatal(e)
	}
	nh, _ := n.Digest()
	if n.Tracks[0].Clips[0].Speed != one {
		t.Fatal("average not canonical")
	}
	for _, edit := range []Edit{SetSpeed(id, rampTime(1, 2)), TrimClip(id, zero, rampTime(1, 2)), SplitClip(id, recID(7), rampTime(1, 2)), MoveClip(id, recID(2), rampTime(1, 100))} {
		if _, e := n.Apply(nh, edit); e == nil {
			t.Fatal("accepted ambiguous mutation")
		}
	}
	// Rate 25 cannot represent a 1/3-second interior knot.
	o := n.Output
	o.FrameRate = sec(25)
	if _, e := n.Apply(nh, SetOutput(o)); e == nil {
		t.Fatal("accepted off-grid rate change")
	}
	// Average-one nonconstant curves MUST NOT slip into constant/direct paths.
	if _, e := n.DirectCutPlan(); e == nil {
		t.Fatal("average-one ramp flattened")
	}
	n.Tracks[0].Clips[0].Speed = sec(2)
	if _, e := n.Plan(); e == nil {
		t.Fatal("forged average accepted")
	}
	n.Tracks[0].Clips[0].Speed = one
	n.Tracks[0].Clips[0].Ramp = nil
	rt := &Track{ID: recID(6), Kind: "audio", Name: "Audio", Enabled: true, Clips: []Clip{}}
	n.Tracks = append(n.Tracks, *rt)
	if _, e := n.Apply(h, ClearSpeedRamp(id)); e == nil {
		t.Fatal("stale digest accepted")
	}
}
func TestSpeedRampTypedPersistenceAndClear(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("actual Linux journal")
	}
	d := recDoc(1280, 720, 30, sec(30), sec(30))
	orig, e := d.Digest()
	if e != nil || orig != "d2ea21ba219f7b0debf75973ad45576230988572641a30cd91309ea896e4a080" {
		t.Fatal(orig, e)
	}
	dir := filepath.Join(t.TempDir(), "private")
	if e := os.Mkdir(dir, 0700); e != nil {
		t.Fatal(e)
	}
	ctx := context.Background()
	p := filepath.Join(dir, "journal")
	j, e := InitJournal(ctx, p, recID(93), recID(94), d)
	if e != nil {
		t.Fatal(e)
	}
	start, _ := j.Head()
	cmd := Command{Op: "set-speed-ramp-preset", ClipID: recID(3), Preset: "slow-middle", StrengthPermille: 750}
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
	j, e = OpenJournal(ctx, p)
	if e != nil {
		t.Fatal(e)
	}
	defer j.Close()
	now, e := j.Head()
	if e != nil || now.DocumentSHA256 != changed.DocumentSHA256 || !bytes.Equal(now.Timeline, changed.Timeline) {
		t.Fatal("reopen drift", e)
	}
	doc, e := Parse(now.Timeline)
	if e != nil || doc.Tracks[0].Clips[0].Speed != one || len(doc.Tracks[0].Clips[0].Ramp.Keys) != 17 {
		t.Fatal("persisted concrete map", e)
	}
	undone, e := j.Undo(ctx, now.RevisionID)
	if e != nil || undone.DocumentSHA256 != orig {
		t.Fatal(e)
	}
	redone, e := j.Redo(ctx, undone.RevisionID)
	if e != nil || redone.DocumentSHA256 != changed.DocumentSHA256 {
		t.Fatal(e)
	}
	cleared, e := j.Apply(ctx, redone.RevisionID, Command{Op: "clear-speed-ramp", ClipID: recID(3)})
	if e != nil || cleared.DocumentSHA256 != orig {
		t.Fatal("clear digest", e)
	}
	t.Log("actual typed speed preset / canonical rational keys / disk reopen / undo / redo / clear restoring original exact bytes")
}

func TestSpeedRampHugeDenominatorAndTotalKeyCap(t *testing.T) {
	fps := sec(240)
	d := recDoc(1280, 720, MaxFrames, fps, fps)
	v := *d.Sources[0].Video
	v.TimeBase = rampTime(1, 720_000_000)
	v.DurationTicks = MaxFrames * 3_000_000
	// Different prime source position denominators and long prime-ish output
	// segment span deliberately exceed affine int64 clock bounds.
	start := rampTime(1, 720_000_000)
	length := sec(14399)
	end, e := start.Add(length)
	if e != nil {
		t.Fatal(e)
	}
	n := 14399 * int64(240)
	split := int64(1_700_003)
	mid := rampTime(7_099_999_111_073, 999_999_937) // about 7100 seconds
	r := &SpeedRamp{Keys: []SpeedRampKey{{zero, zero}, {motionTime(split, fps), mid}, {motionTime(n, fps), length}}}
	if _, e := validateRampKeys(r); e != nil {
		t.Fatal(e)
	}
	a, b, e := sourceRange(v, Clip{Start: start, End: end})
	if e != nil {
		t.Fatal(e)
	}
	fm, e := NewFrameMap(VisualInterval{VideoStream: 0, SourceStart: start, SourceEnd: end, SourceFirstFrame: a, SourceEndFrame: b, Speed: one, OutputFirstFrame: 0, OutputEndFrame: n, Ramp: r}, v, fps)
	if e != nil {
		t.Fatal(e)
	}
	if fm.ramp[0].fast.den != 0 {
		t.Fatal("fixture did not exercise exact arbitrary-precision fallback")
	}
	for _, f := range []int64{0, 1, split / 3, split - 1, split, split + 1, n - 2, n - 1} {
		got, e := fm.SourceAt(f)
		want := rampOracle(r.Keys, f, fps, fps, start, a, b)
		if e != nil || got != want {
			t.Fatal(f, got, want, e)
		}
	}
	// Independent admission bound: create 128-key clips, all using the same
	// immutable selected source; project itself never allocates timeline frames.
	out := sec(30)
	doc := recDoc(1280, 720, MaxSpeedRampKeys-1, out, out)
	clip := doc.Tracks[0].Clips[0]
	clip.Ramp = &SpeedRamp{Keys: make([]SpeedRampKey, MaxSpeedRampKeys)}
	for i := range clip.Ramp.Keys {
		at := motionTime(int64(i), out)
		clip.Ramp.Keys[i] = SpeedRampKey{at, at}
	}
	count := MaxDocumentSpeedRampKeys / MaxSpeedRampKeys
	doc.Duration = motionTime(int64(count+1)*(MaxSpeedRampKeys-1), out)
	doc.Tracks[0].Clips = nil
	for i := 0; i < count+1; i++ {
		c := clip
		c.ID = recID(10000 + i)
		c.At = motionTime(int64(i)*(MaxSpeedRampKeys-1), out)
		doc.Tracks[0].Clips = append(doc.Tracks[0].Clips, c)
	}
	if _, e := doc.Plan(); e == nil || !strings.Contains(e.Error(), "speed-ramp key budget") {
		t.Fatal("accepted over-budget ramp project", e)
	}
	doc.Tracks[0].Clips = doc.Tracks[0].Clips[:count]
	if p, e := doc.Plan(); e != nil || len(p.Visuals) != count {
		t.Fatal("at cap", e)
	}
	t.Logf("exact rational fallback for enormous combined denominators at ~4h; at-cap %d speed keys accepted and next clip refused", MaxDocumentSpeedRampKeys)
}
