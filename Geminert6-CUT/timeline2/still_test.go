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
)

func stillDoc(s Still, fps Time) Document {
	src, err := NewStillSource(recID(1001), s)
	if err != nil {
		panic(err)
	}
	v := NeutralVideoEdit()
	return Document{SchemaMajor: 2, Profile: Profile, Output: Output{Width: 1280, Height: 720, FrameRate: fps, SampleRate: 48000, Color: "bt709", BitDepth: 8}, Duration: sec(3), Sources: []Source{src}, Tracks: []Track{{ID: recID(1002), Kind: "video", Name: "Sticker", Enabled: true, Clips: []Clip{{ID: recID(1003), AssetID: src.AssetID, At: zero, Start: zero, End: sec(3), Speed: one, Enabled: true, Video: &v}}}}, Transitions: []Transition{}}
}
func TestStillExplicitRasterAndClock(t *testing.T) {
	formats := []Still{{"png", 1, 1, true}, {"png", 359, 239, true}, {"png", 3840, 2160, false}, {"jpeg", 2160, 3840, false}, {"jpeg", 37, 19, false}}
	for _, s := range formats {
		d := stillDoc(s, sec(240))
		source := d.Sources[0]
		if source.Video != nil || source.Audio != nil || *source.Still != s {
			t.Fatal("still masquerades as recorded media")
		}
		v, e := source.VisualDescriptor()
		if e != nil || v.Stream != -1 || v.Codec != "still" || v.Timing != "virtual-hold" || v.FrameCount != StillHoldFrames || *v.FrameRate != sec(240) || v.TimeBase != rampTime(1, 720000) || v.DurationTicks != StillHoldSeconds*720000 {
			t.Fatal(v, e)
		}
		duration, e := v.duration()
		if e != nil || duration != sec(StillHoldSeconds) {
			t.Fatal(duration, e)
		}
		if v.validate() == nil {
			t.Fatal("virtual hold accepted as recorded H264")
		}
		p, e := d.Plan()
		if e != nil || p.Frames != 720 || p.Visuals[0].SourceFirstFrame != 0 || p.Visuals[0].SourceEndFrame != 720 || p.Visuals[0].VideoStream != -1 || *p.Visuals[0].Still != s {
			t.Fatal(p, e)
		}
		for _, legacy := range []func() (CompositionPlan, error){d.PrepareComposition, d.PrepareAnimatedComposition, d.PrepareTransitionComposition} {
			if _, e := legacy(); e == nil {
				t.Fatal("unqualified renderer accepted still")
			}
		}
		if _, e := d.DirectVisualCutPlan(); e == nil {
			t.Fatal("direct H264 adapter accepted still")
		}
		cp, e := d.PrepareStillComposition()
		if e != nil {
			t.Fatal(e)
		}
		if cp.Layers[0].Geometry.Source.Width != s.Width || cp.Layers[0].Geometry.Source.Height != s.Height {
			t.Fatal(cp.Layers[0].Geometry)
		}
		for _, f := range []int64{0, 1, 359, 719} {
			got, e := cp.Layers[0].FrameMap.SourceAt(f)
			if e != nil || got != f {
				t.Fatal(f, got, e)
			}
		}
		a, _ := d.Bytes()
		round, e := Parse(a)
		if e != nil {
			t.Fatal(e)
		}
		b, _ := round.Bytes()
		if !bytes.Equal(a, b) {
			t.Fatal("still document canonical JSON roundtrip")
		}
		source.Still.Width = 999999
		p.Visuals[0].Still.Width = 100
		if cp.Timeline.Visuals[0].Still.Width != s.Width || cp.Layers[0].Geometry.Source.Width != s.Width {
			t.Fatal("prepared plan aliases source metadata")
		}
	}
	t.Log("PNG/JPEG odd-pixel and UHD metadata, fixed virtual 30s editing clock, no H264 stream, canonical save/reload and detached prepared layers")
}
func TestStillFractionalPlacementAndCombinedMotionRamp(t *testing.T) {
	// One sticker at the final exact frame of a 4-hour/240fps project,
	// with a trim that falls within one logical still frame.
	d := stillDoc(Still{"png", 51, 73, true}, sec(240))
	d.Duration = sec(MaxDurationSeconds)
	c := &d.Tracks[0].Clips[0]
	c.At = motionTime(MaxFrames-1, sec(240))
	c.Start = rampTime(1, 720000)
	c.End = rampTime(3001, 720000)
	p, e := d.PrepareStillComposition()
	if e != nil {
		t.Fatal(e)
	}
	s := p.Timeline.Visuals[0]
	if s.OutputFirstFrame != MaxFrames-1 || s.OutputEndFrame != MaxFrames || s.SourceFirstFrame != 0 || s.SourceEndFrame != 2 {
		t.Fatal(s)
	}
	got, e := p.Layers[0].FrameMap.SourceAt(MaxFrames - 1)
	if e != nil || got != 0 {
		t.Fatal(got, e)
	}
	if _, e := p.Layers[0].FrameMap.SourceAt(MaxFrames); e == nil {
		t.Fatal("accepted exclusive output end")
	}
	// More typical meme sticker: odd dimensions, output NTSC, per-clip LUT,
	// smooth movement, speed curve and lower alpha. No recorded media claims.
	fps := rampTime(30000, 1001)
	d = stillDoc(Still{"png", 77, 53, true}, fps)
	d.Duration = sec(2)
	c = &d.Tracks[0].Clips[0]
	c.At = motionTime(4, fps)
	c.Start = motionTime(2, fps)
	c.End = motionTime(22, fps)
	c.Video.OpacityPermille = 700
	c.Video.LUT = &LUTEdit{SourceSHA256: strings.Repeat("a", 64), TransformSHA256: strings.Repeat("b", 64), Format: "cube", IntensityPermille: 650} // pin metadata only, renderer must verify actual LUT file
	c.Video.Motion, _ = BuildMotionPreset("zoom", 9, fps, 750)
	// Endpoint/source trim exact and average one, with nonconstant mapping.
	c.Ramp, _ = BuildSpeedRampPreset("slow-middle", motionTime(20, fps), 20, fps, 900)
	cp, e := d.PrepareStillComposition()
	if e != nil {
		t.Fatal(e)
	}
	layer := cp.Layers[0]
	s = cp.Timeline.Visuals[0]
	if !layer.HasMotion() || s.Still == nil || s.Ramp == nil || s.OutputFirstFrame != 4 || s.OutputEndFrame != 24 || s.Edit.LUT == nil || s.Edit.LUT.IntensityPermille != 650 {
		t.Fatal(s, layer.HasMotion())
	}
	for f := int64(4); f < 24; f++ {
		ord, e := layer.FrameMap.SourceAt(f)
		want := rampOracle(s.Ramp.Keys, f-4, fps, sec(240), s.SourceStart, s.SourceFirstFrame, s.SourceEndFrame)
		if e != nil || ord != want {
			t.Fatal(f, ord, want, e)
		}
		g, pp, e := layer.AtFrame(f)
		if e != nil || g.Source.Width != 77 || g.Source.Height != 53 || pp.AlphaPermille() != 700 {
			t.Fatal(g, pp, e)
		}
	}
	t.Log("single still at final exact project frame with sub-virtual trim; NTSC sticker motion+speed-ramp geometry, LUT pin retention and 20 independently mapped logical ordinals")
}

func TestStillCrossfadeWithAdjacentRecordedVideo(t *testing.T) {
	d := crossfadeFixture(2)
	jpg, e := NewStillSource(recID(104), Still{"jpeg", 31, 27, false})
	if e != nil {
		t.Fatal(e)
	}
	d.Sources = append(d.Sources, jpg)
	c := &d.Tracks[0].Clips[1]
	c.AssetID = jpg.AssetID
	c.Start = zero
	c.End = one
	tr := crossfadeSpec(d, 0, 5)
	n := crossfadeApply(t, d, SetTransition(tr))
	cp, e := n.PrepareStillComposition()
	if e != nil {
		t.Fatal(e)
	}
	if cp.Timeline.Visuals[0].Still != nil || cp.Timeline.Visuals[1].Still == nil || cp.Timeline.Visuals[1].VideoStream != -1 || len(cp.Timeline.Transitions) != 1 {
		t.Fatal(cp.Timeline)
	}
	if _, e := n.PrepareTransitionComposition(); e == nil {
		t.Fatal("crossfade adapter without image opt-in accepted still")
	}
	count := 0
	e = cp.Timeline.VisitTransitionCompositionRuns(context.Background(), 2, func(r CompositionRun) error {
		for _, g := range r.Crossfades {
			for f := r.FirstFrame; f < r.EndFrame; f++ {
				v, e := cp.Layers[g.FromVisual].FrameMap.SourceAt(f)
				if e != nil || v != f {
					t.Fatal(v, e)
				}
				logical, e := cp.Layers[g.ToVisual].FrameMap.SourceAt(f)
				if e != nil || logical != (f-25)*8 {
					t.Fatal(logical, e)
				}
				w, e := g.WeightsAt(f)
				if e != nil || w.To != f-25 {
					t.Fatal(w, e)
				}
				count++
			}
		}
		return nil
	})
	if e != nil || count != 5 {
		t.Fatal(e, count)
	}
	t.Log("recorded CFR to independently classified still transition, separate mapped clocks and five exact overlap weights")
}

func TestStillRejectsMisclassifiedMetadata(t *testing.T) {
	for _, s := range []Still{
		{"gif", 1, 1, false}, {"webp", 12, 12, true}, {"PNG", 100, 200, true}, {"jpg", 10, 10, false},
		{"jpeg", 1, 1, true}, {"png", 0, 1, false}, {"png", 1, 0, false}, {"png", -1, 4, true}, {"png", 3841, 20, true}, {"png", 3000, 3000, true}, {"png", 2300, 2300, true},
	} {
		if _, e := NewStillSource(recID(1), s); e == nil {
			t.Fatal("accepted malformed still", s)
		}
	}
	d := stillDoc(Still{"png", 13, 17, true}, sec(30))
	h, _ := d.Digest()
	src := d.Sources[0]
	v, e := src.VisualDescriptor()
	if e != nil {
		t.Fatal(e)
	}
	for _, modify := range []func(*Document){
		func(d *Document) { d.Sources[0].Still = nil },
		func(d *Document) { d.Sources[0].Still = nil; d.Sources[0].Video = &v }, // fake recorded media
		func(d *Document) { d.Sources[0].Video = &v },
		func(d *Document) {
			d.Sources[0].Audio = &Audio{Stream: 0, Codec: "pcm_s16le", Channels: 2, SampleRate: 48000, StartOffset: zero, DurationSamples: 48000}
		},
		func(d *Document) { d.Sources[0].Still.Width = 0 },
		func(d *Document) { d.Tracks[0].Clips[0].End = sec(31); d.Duration = sec(32) },
		func(d *Document) { d.Tracks[0].Clips[0].Start = rampTime(1, 13) },
		func(d *Document) {
			d.Tracks[0].Kind = "audio"
			d.Tracks[0].Clips[0].Video = nil
			d.Tracks[0].Clips[0].Audio = &AudioEdit{FadeIn: zero, FadeOut: zero, RateMode: "none"}
		},
	} {
		if _, e := d.Apply(h, func(d *Document) error { modify(d); return nil }); e == nil {
			t.Fatal("accepted malformed source or clip")
		}
	}
	p, e := d.Plan()
	if e != nil {
		t.Fatal(e)
	}
	for _, mutate := range []func(*Video, *VisualInterval){
		func(v *Video, s *VisualInterval) { s.Still = nil },
		func(v *Video, s *VisualInterval) { v.Codec = "h264" },
		func(v *Video, s *VisualInterval) { v.Stream = 0 },
		func(v *Video, s *VisualInterval) { v.Width++ },
		func(v *Video, s *VisualInterval) { v.FrameCount++ },
		func(v *Video, s *VisualInterval) { v.Timing = "cfr" },
		func(v *Video, s *VisualInterval) { v.FrameRate = nil },
		func(v *Video, s *VisualInterval) { s.VideoStream = 0 },
	} {
		x, s := v, p.Visuals[0]
		mutate(&x, &s)
		if _, e := NewFrameMap(s, x, p.FrameRate); e == nil {
			t.Fatal("accepted forged virtual mapping", x, s)
		}
	}
	raw, e := (Command{Op: "add-source", Source: &src}).Bytes()
	if e != nil {
		t.Fatal(e)
	}
	for _, change := range [][2]string{
		{`"format":"png"`, `"format":"gif"`}, {`"hasAlpha":true`, `"hasAlpha":null`}, {`"width":13`, `"width":0`},
		{`"height":17`, `"height":17,"height":18`}, {`"hasAlpha":true,`, ""}, {`"width":13`, `"width":13,"unknownField":1`},
	} {
		s := strings.Replace(string(raw), change[0], change[1], 1)
		if s == string(raw) {
			t.Fatal("not mutated", string(raw), change)
		}
		if _, e := ParseCommand([]byte(s)); e == nil {
			t.Fatal("accepted invalid still command", s)
		}
	}
}
func TestStillSourceJournalReopenAndMetadataSnapshot(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("actual Linux journal")
	}
	d := recDoc(1280, 720, 30, sec(30), sec(30))
	old, e := d.Digest()
	if e != nil || old != "d2ea21ba219f7b0debf75973ad45576230988572641a30cd91309ea896e4a080" {
		t.Fatal("legacy digest drift", old, e)
	}
	src, e := NewStillSource(recID(1001), Still{"png", 21, 31, true})
	if e != nil {
		t.Fatal(e)
	}
	op := AddSource(src)
	src.Still.Width = 99999
	n, e := d.Apply(old, op)
	if e != nil || n.Sources[1].Still.Width != 21 {
		t.Fatal("source snapshot aliased caller metadata", e)
	}
	src.Still.Width = 21
	ctx := context.Background()
	dir := filepath.Join(t.TempDir(), "private")
	if e := os.Mkdir(dir, 0700); e != nil {
		t.Fatal(e)
	}
	path := filepath.Join(dir, "journal")
	j, e := InitJournal(ctx, path, recID(91), recID(92), d)
	if e != nil {
		t.Fatal(e)
	}
	start, _ := j.Head()
	cmd := Command{Op: "add-source", Source: &src}
	raw, e := cmd.Bytes()
	if e != nil {
		t.Fatal(e)
	}
	cmd, e = ParseCommand(raw)
	if e != nil {
		t.Fatal(e)
	}
	a, e := j.Apply(ctx, start.RevisionID, cmd)
	if e != nil {
		t.Fatal(e)
	}
	b, e := j.Apply(ctx, a.RevisionID, Command{Op: "add-track", TrackID: recID(1002), Kind: "video", Name: "Sticker"})
	if e != nil {
		t.Fatal(e)
	}
	v := NeutralVideoEdit()
	clip := Clip{ID: recID(1003), AssetID: src.AssetID, At: zero, Start: zero, End: one, Speed: one, Enabled: true, Video: &v}
	changed, e := j.Apply(ctx, b.RevisionID, Command{Op: "insert-clip", TrackID: recID(1002), Clip: &clip})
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
		t.Fatal("still journal reopened with drift")
	}
	doc, e := Parse(now.Timeline)
	if e != nil {
		t.Fatal(e)
	}
	cp, e := doc.PrepareStillComposition()
	if e != nil || cp.Timeline.Visuals[1].Still == nil || cp.Timeline.Visuals[1].Still.Format != "png" {
		t.Fatal(cp, e)
	}
	for i := 0; i < 3; i++ {
		now, e = j.Undo(ctx, now.RevisionID)
		if e != nil {
			t.Fatal(i, e)
		}
	}
	if now.DocumentSHA256 != old {
		t.Fatal("undo did not restore original exact bytes")
	}
	for i := 0; i < 3; i++ {
		now, e = j.Redo(ctx, now.RevisionID)
		if e != nil {
			t.Fatal(i, e)
		}
	}
	if now.DocumentSHA256 != changed.DocumentSHA256 {
		t.Fatal("redo did not restore original still metadata and placement")
	}
	t.Log("actual source/track/sticker insertion, reopen, three undo+redo steps preserving exact legacy and new document digests")
}

func TestStillAlphaCoverageIndependentRationalOracle(t *testing.T) {
	rng := rand.New(rand.NewSource(31010117))
	col := func() RGB8 { return RGB8{uint8(rng.Intn(256)), uint8(rng.Intn(256)), uint8(rng.Intn(256))} }
	cover := func() uint8 { return uint8(rng.Intn(256)) }
	mix := func(x, y, z uint8, a, b *big.Rat) uint8 {
		rest := new(big.Rat).Sub(qr(1, 1), new(big.Rat).Add(a, b))
		u := new(big.Rat).Mul(qr(int64(x), 1), a)
		u.Add(u, new(big.Rat).Mul(qr(int64(y), 1), b))
		u.Add(u, new(big.Rat).Mul(qr(int64(z), 1), rest))
		return uint8(roundReference(u))
	}
	for i := 0; i < 5000; i++ {
		a, b, d := col(), col(), col()
		ca, cb := cover(), cover()
		oa, ob := rng.Intn(1001), rng.Intn(1001)
		ed := NeutralVideoEdit()
		ed.OpacityPermille = oa
		ed.Color = &ColorEdit{BrightnessPermille: rng.Intn(2001) - 1000, ContrastPermille: rng.Intn(2001), SaturationPermille: rng.Intn(2001)}
		pipe, e := ed.PixelPipeline()
		if e != nil {
			t.Fatal(e)
		}
		opaque := ed
		opaque.OpacityPermille = 1000
		graded := colorReference(opaque, a, RGB8{})
		weight := qr(int64(ca)*int64(oa), 255000)
		expected := RGB8{mix(graded.R, 0, d.R, weight, qr(0, 1)), mix(graded.G, 0, d.G, weight, qr(0, 1)), mix(graded.B, 0, d.B, weight, qr(0, 1))}
		if got := pipe.OverRGBA(a, ca, d); got != expected {
			t.Fatal("ordinary RGBA grade", got, expected)
		}
		if pipe.OverRGBA(a, 255, d) != pipe.Over(a, d) || pipe.OverRGBA(a, 0, d) != d {
			t.Fatal("coverage endpoints")
		}
		den := int64(1 + rng.Intn(300))
		if i%10 == 0 {
			den = MaxFrames - 1
		}
		n := int64(rng.Intn(int(den) + 1))
		w := CrossfadeWeights{den - n, n, den}
		aw := new(big.Rat).Mul(qr(den-n, den), qr(int64(ca)*int64(oa), 255000))
		bw := new(big.Rat).Mul(qr(n, den), qr(int64(cb)*int64(ob), 255000))
		aa, bb := CoveredPixel{a, oa, ca}, CoveredPixel{b, ob, cb}
		actual := w.OverRGBA(aa, bb, d)
		want := RGB8{mix(a.R, b.R, d.R, aw, bw), mix(a.G, b.G, d.G, aw, bw), mix(a.B, b.B, d.B, aw, bw)}
		if actual != want {
			t.Fatal("coverage crossfade", actual, want)
		}
		// Existing recorded-only API must remain exact at full alpha.
		if w.OverRGBA(CoveredPixel{a, oa, 255}, CoveredPixel{b, ob, 255}, d) != w.Over(CrossfadePixel{a, oa}, CrossfadePixel{b, ob}, d) {
			t.Fatal("full alpha legacy equivalence")
		}
	}
	t.Log("5,000 independently graded straight-alpha blends and 5,000 transition blends with exact native RGBA × 1000 opacity × rational fade; no permille re-quantization")
}
