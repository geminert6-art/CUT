package timeline2

import (
	"bytes"
	"context"
	"errors"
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

func TestStaticGeometryGolden(t *testing.T) {
	e := NeutralVideoEdit()
	g, err := e.Geometry(1280, 720, 0, 720, 1280)
	if err != nil || g.Source != (PixelRect{0, 0, 1280, 720}) || g.Destination != (PixelRect{0, 437, 720, 405}) || g.Visible != g.Destination {
		t.Fatal(g, err)
	}
	e.Fit = "cover"
	g, err = e.Geometry(1280, 720, 0, 720, 1280)
	if err != nil || g.Destination != (PixelRect{-778, 0, 2276, 1280}) || g.Visible != (PixelRect{0, 0, 720, 1280}) {
		t.Fatal(g, err)
	}
	e = VideoEdit{Fit: "contain", OpacityPermille: 800, Crop: &CropEdit{LeftPPM: 250000, RightPPM: 250000}, Transform: &TransformEdit{ScalePermille: 500, QuarterTurns: 1, TranslateXPPM: 250000, TranslateYPPM: -250000}}
	g, err = e.Geometry(1280, 720, 0, 1280, 720)
	if err != nil || g.Source != (PixelRect{320, 0, 640, 720}) || g.Destination != (PixelRect{757, 0, 405, 360}) || g.Visible != g.Destination || g.QuarterTurns != 1 {
		t.Fatal(g, err)
	}
	// Almost all of the source is cropped; the virtual cover rectangle can
	// be enormous. The actual visible region stays bounded by the canvas.
	e = VideoEdit{Fit: "cover", OpacityPermille: 1000, Crop: &CropEdit{BottomPPM: 999500}, Transform: &TransformEdit{ScalePermille: 2000}}
	g, err = e.Geometry(3840, 2160, 0, 2160, 3840)
	if err != nil || g.Source.Height != 1 || g.Destination.Width != 29_491_200 || g.Visible != (PixelRect{0, 0, 2160, 3840}) {
		t.Fatal(g, err)
	}
	if x, y, ok := g.SourcePixel(2159, 3839); !ok || x < 0 || x >= 3840 || y != 0 {
		t.Fatal(x, y, ok)
	}
	e = NeutralVideoEdit()
	e.Crop = &CropEdit{LeftPPM: 250000, RightPPM: 250000}
	if _, err = e.Geometry(2, 2, 0, 1280, 720); err == nil {
		t.Fatal("subpixel crop rounded away every pixel")
	}
	e = NeutralVideoEdit()
	e.Transform = &TransformEdit{ScalePermille: 250, TranslateXPPM: 1_000_000}
	g, err = e.Geometry(1280, 720, 0, 1280, 720)
	if err != nil || g.Visible.Width != 0 || g.Visible.Height != 0 {
		t.Fatal(g, err)
	}
	if _, _, ok := g.SourcePixel(1279, 500); ok {
		t.Fatal("offscreen source sampled")
	}
}

// Physical rotation of a labelled tiny raster supplies an oracle independent
// of the inverse edge/pixel transforms in Geometry and SourcePixel.
func rotateOracle(src [][]int) [][]int {
	w, h := len(src[0]), len(src)
	o := make([][]int, w)
	for y := range o {
		o[y] = make([]int, h)
		for x := range o[y] {
			o[y][x] = src[h-1-x][y]
		}
	}
	return o
}
func qr(n, d int64) *big.Rat { return new(big.Rat).SetFrac64(n, d) }
func roundReference(r *big.Rat) int {
	// Compare 2*remainder/denominator with one without reusing production fixed point.
	q, rem := new(big.Int), new(big.Int)
	q.QuoRem(r.Num(), r.Denom(), rem)
	absRem := new(big.Int).Abs(rem)
	if new(big.Int).Lsh(absRem, 1).Cmp(r.Denom()) >= 0 {
		if r.Sign() < 0 {
			q.Sub(q, big.NewInt(1))
		} else {
			q.Add(q, big.NewInt(1))
		}
	}
	return int(q.Int64())
}
func rasterOracle(e VideoEdit, w, h, rotation, ow, oh int) ([]int, bool) {
	src := make([][]int, h)
	for y := range src {
		src[y] = make([]int, w)
		for x := range src[y] {
			src[y][x] = y*w + x + 1
		}
	}
	for i := 0; i < rotation/90; i++ {
		src = rotateOracle(src)
	}
	cw, ch := len(src[0]), len(src)
	x0, y0, x1, y1 := 0, 0, cw, ch
	rppm := func(dim, ppm int) int { return roundReference(qr(int64(dim)*int64(ppm), 1_000_000)) }
	if c := e.Crop; c != nil {
		x0, y0 = rppm(cw, c.LeftPPM), rppm(ch, c.TopPPM)
		x1, y1 = cw-rppm(cw, c.RightPPM), ch-rppm(ch, c.BottomPPM)
	}
	if x1 <= x0 || y1 <= y0 {
		return nil, false
	}
	cut := make([][]int, y1-y0)
	for y := range cut {
		cut[y] = append([]int(nil), src[y+y0][x0:x1]...)
	}
	tx := TransformEdit{ScalePermille: 1000}
	if e.Transform != nil {
		tx = *e.Transform
	}
	for i := 0; i < tx.QuarterTurns; i++ {
		cut = rotateOracle(cut)
	}
	cw, ch = len(cut[0]), len(cut)
	sw, sh := qr(int64(ow), int64(cw)), qr(int64(oh), int64(ch))
	scale := sh
	if e.Fit == "contain" && sw.Cmp(sh) < 0 || e.Fit == "cover" && sw.Cmp(sh) > 0 {
		scale = sw
	}
	scale = new(big.Rat).Mul(scale, qr(int64(tx.ScalePermille), 1000))
	dw := max(1, roundReference(new(big.Rat).Mul(scale, qr(int64(cw), 1))))
	dh := max(1, roundReference(new(big.Rat).Mul(scale, qr(int64(ch), 1))))
	// Big.Int.Div is Euclidean for positive divisor, so this independently
	// computes the low-biased center for odd positive and negative margins.
	dx := int(new(big.Int).Div(big.NewInt(int64(ow-dw)), big.NewInt(2)).Int64()) + rppm(ow, tx.TranslateXPPM)
	dy := int(new(big.Int).Div(big.NewInt(int64(oh-dh)), big.NewInt(2)).Int64()) + rppm(oh, tx.TranslateYPPM)
	out := make([]int, ow*oh)
	for y := 0; y < oh; y++ {
		for x := 0; x < ow; x++ {
			if x < dx || y < dy || x >= dx+dw || y >= dy+dh {
				continue
			}
			xx := qr(int64(2*(x-dx)+1), int64(2*dw))
			yy := qr(int64(2*(y-dy)+1), int64(2*dh))
			xx.Mul(xx, qr(int64(cw), 1))
			yy.Mul(yy, qr(int64(ch), 1))
			ix := int(new(big.Int).Quo(xx.Num(), xx.Denom()).Int64())
			iy := int(new(big.Int).Quo(yy.Num(), yy.Denom()).Int64())
			out[y*ow+x] = cut[iy][ix]
		}
	}
	return out, true
}
func TestStaticGeometryIndependentRasterOracle(t *testing.T) {
	r := rand.New(rand.NewSource(19741))
	checked, accepted := 0, 0
	for n := 0; n < 1400; n++ {
		w, h, ow, oh := 1+r.Intn(13), 1+r.Intn(15), 1+r.Intn(14), 1+r.Intn(16)
		rotation := r.Intn(4) * 90
		e := VideoEdit{Fit: []string{"contain", "cover"}[r.Intn(2)], OpacityPermille: r.Intn(1001),
			Crop:      &CropEdit{LeftPPM: r.Intn(450001), TopPPM: r.Intn(450001), RightPPM: r.Intn(450001), BottomPPM: r.Intn(450001)},
			Transform: &TransformEdit{ScalePermille: 250 + r.Intn(1751), TranslateXPPM: r.Intn(2000001) - 1000000, TranslateYPPM: r.Intn(2000001) - 1000000, QuarterTurns: r.Intn(4)}}
		want, ok := rasterOracle(e, w, h, rotation, ow, oh)
		g, err := e.Geometry(w, h, rotation, ow, oh)
		if (err == nil) != ok {
			t.Fatalf("case %d acceptance mismatch %t %v", n, ok, err)
		}
		if !ok {
			continue
		}
		accepted++
		for y := 0; y < oh; y++ {
			for x := 0; x < ow; x++ {
				sx, sy, visible := g.SourcePixel(x, y)
				got := 0
				if visible {
					got = sy*w + sx + 1
				}
				if got != want[y*ow+x] {
					t.Fatalf("case %d at %d,%d got %d want %d g=%+v", n, x, y, got, want[y*ow+x], g)
				}
				checked++
			}
		}
	}
	t.Logf("1400 geometry candidates, %d valid, %d output pixel samples versus independent physically rotated integer rasters", accepted, checked)
}
func colorReference(e VideoEdit, s, d RGB8) RGB8 {
	c := ColorEdit{ContrastPermille: 1000, SaturationPermille: 1000}
	if e.Color != nil {
		c = *e.Color
	}
	ys := new(big.Rat)
	for i, v := range []uint8{s.R, s.G, s.B} {
		ys.Add(ys, qr(int64(v)*[]int64{2126, 7152, 722}[i], 10000))
	}
	y := func(v, b uint8) uint8 {
		sat := new(big.Rat).Sub(qr(int64(v), 1), ys)
		sat.Mul(sat, qr(int64(c.SaturationPermille), 1000))
		sat.Add(sat, ys)
		sat.Sub(sat, qr(255, 2))
		sat.Mul(sat, qr(int64(c.ContrastPermille), 1000))
		sat.Add(sat, qr(255, 2))
		sat.Add(sat, qr(255*int64(c.BrightnessPermille), 1000))
		grade := max(0, min(255, roundReference(sat)))
		blend := new(big.Rat).Add(qr(int64(grade*e.OpacityPermille), 1000), qr(int64(int(b)*(1000-e.OpacityPermille)), 1000))
		return uint8(roundReference(blend))
	}
	return RGB8{y(s.R, d.R), y(s.G, d.G), y(s.B, d.B)}
}
func TestStaticColorIndependentRationalOracle(t *testing.T) {
	r := rand.New(rand.NewSource(5501))
	for i := 0; i < 4000; i++ {
		e := NeutralVideoEdit()
		e.OpacityPermille = r.Intn(1001)
		e.Color = &ColorEdit{r.Intn(2001) - 1000, r.Intn(2001), r.Intn(2001)}
		s := RGB8{uint8(r.Intn(256)), uint8(r.Intn(256)), uint8(r.Intn(256))}
		d := RGB8{uint8(r.Intn(256)), uint8(r.Intn(256)), uint8(r.Intn(256))}
		p, err := e.PixelPipeline()
		if err != nil {
			t.Fatal(err)
		}
		got, want := p.Over(s, d), colorReference(e, s, d)
		if got != want {
			t.Fatalf("%d %v over %v %+v: %v != %v", i, s, d, *e.Color, got, want)
		}
	}
	for _, test := range []struct {
		edit VideoEdit
		want RGB8
	}{
		{NeutralVideoEdit(), RGB8{255, 0, 0}},
		{VideoEdit{Fit: "contain", OpacityPermille: 0}, RGB8{0, 0, 255}},
		{VideoEdit{Fit: "contain", OpacityPermille: 500}, RGB8{128, 0, 128}},
		{VideoEdit{Fit: "contain", OpacityPermille: 1000, Color: &ColorEdit{ContrastPermille: 1000}}, RGB8{54, 54, 54}},
	} {
		p, err := test.edit.PixelPipeline()
		if err != nil || p.Over(RGB8{255, 0, 0}, RGB8{0, 0, 255}) != test.want {
			t.Fatal(test, err)
		}
	}
}
func TestStaticEditsCanonicalJournalAndFailClosed(t *testing.T) {
	d := recDoc(1280, 720, 30, sec(30), sec(30))
	orig, err := d.Digest()
	if err != nil || orig != "d2ea21ba219f7b0debf75973ad45576230988572641a30cd91309ea896e4a080" {
		t.Fatal(orig, err)
	}
	neutral := NeutralVideoEdit()
	norm := VideoEdit{Fit: "contain", OpacityPermille: 1000, Color: &ColorEdit{ContrastPermille: 1000, SaturationPermille: 1000}, Crop: &CropEdit{}, Transform: &TransformEdit{ScalePermille: 1000}}
	direct, err := d.DirectCutPlan()
	if err != nil || direct.Visuals[0].Edit != nil {
		t.Fatal(direct, err)
	}
	e2, err := d.Apply(orig, SetVideo(recID(3), norm))
	if err != nil {
		t.Fatal(err)
	}
	back, err := e2.Digest()
	if err != nil || back != orig {
		t.Fatal(back, err)
	}
	if *d.Tracks[0].Clips[0].Video != neutral {
		t.Fatal("source mutated")
	}
	e := VideoEdit{Fit: "cover", OpacityPermille: 522, Crop: &CropEdit{TopPPM: 1000}, Transform: &TransformEdit{ScalePermille: 1250, QuarterTurns: 3}, Color: &ColorEdit{BrightnessPermille: -100, ContrastPermille: 800, SaturationPermille: 980}}
	op := SetVideo(recID(3), e)
	e.Crop.TopPPM = 2222
	x, err := d.Apply(orig, op)
	if err != nil {
		t.Fatal(err)
	}
	if x.Tracks[0].Clips[0].Video.Crop.TopPPM != 1000 {
		t.Fatal("captured pointer alias")
	}
	p, err := x.PrepareComposition()
	if err != nil || len(p.Layers) != 1 || p.Layers[0].Geometry.QuarterTurns != 3 {
		t.Fatal(p, err)
	}
	x.Tracks[0].Clips[0].Video.Color.BrightnessPermille = 123
	if p.Timeline.Visuals[0].Edit.Color.BrightnessPermille != -100 {
		t.Fatal("plan alias into document")
	}
	v := p.Timeline.Visuals[0].VideoEdit()
	v.Crop.TopPPM = 1
	if p.Timeline.Visuals[0].Edit.Crop.TopPPM != 1000 {
		t.Fatal("edit accessor alias")
	}
	for _, e := range []VideoEdit{
		{Fit: "cover", OpacityPermille: 1000}, {Fit: "contain", OpacityPermille: 0},
		{Fit: "contain", OpacityPermille: 1000, Crop: &CropEdit{TopPPM: 1}},
		{Fit: "contain", OpacityPermille: 1000, Transform: &TransformEdit{ScalePermille: 1000, QuarterTurns: 1}},
		{Fit: "contain", OpacityPermille: 1000, Color: &ColorEdit{BrightnessPermille: 1, ContrastPermille: 1000, SaturationPermille: 1000}},
	} {
		n, err := d.Apply(orig, SetVideo(recID(3), e))
		if err != nil {
			t.Fatal(err)
		}
		if _, err = n.Plan(); err != nil {
			t.Fatal(err)
		}
		if _, err = n.DirectCutPlan(); err == nil {
			t.Fatal("silently flattened effect", e)
		}
	}
	raw, err := (Command{Op: "set-video", ClipID: recID(3), Video: &e}).Bytes()
	if err != nil {
		t.Fatal(err)
	}
	for _, item := range []string{
		strings.Replace(string(raw), `"leftPPM":0,`, "", 1),
		strings.Replace(string(raw), `"topPPM":2222`, `"topPPM":2222,"topPPM":1`, 1),
		strings.Replace(string(raw), `"leftPPM":0`, `"LeftPPM":0`, 1),
		strings.Replace(string(raw), `"color":`, `"unknown":0,"color":`, 1),
		strings.Replace(string(raw), `"scalePermille":1250`, `"scalePermille":null`, 1),
		strings.Replace(string(raw), `"brightnessPermille":-100`, `"brightnessPermille":1001`, 1),
		strings.Replace(string(raw), `"leftPPM":0`, `"leftPPM":1000000`, 1),
		strings.Replace(string(raw), `"scalePermille":1250`, `"scalePermille":249`, 1),
		strings.Replace(string(raw), `"quarterTurns":3`, `"quarterTurns":4`, 1),
	} {
		if item == string(raw) {
			t.Fatalf("test did not mutate canonical bytes %s", raw)
		}
		if _, err := ParseCommand([]byte(item)); err == nil {
			t.Fatal("accepted malformed command", item)
		}
	}
	d.Tracks[0].Locked = true
	h, _ := d.Digest()
	if _, err = d.Apply(h, op); err == nil {
		t.Fatal("changed locked track")
	}
	d.Tracks[0].Locked = false
	d.Tracks[0].Clips[0].LinkGroup = recID(100)
	h, _ = d.Digest()
	if _, err = d.Apply(h, op); err == nil {
		t.Fatal("changed linked clip")
	}
	d.Tracks[0].Clips[0].LinkGroup = ""
	d.Tracks[0].Clips[0].Video = &norm
	if _, err := d.Bytes(); err == nil {
		t.Fatal("stored identity block has multiple encodings")
	}
	d.Tracks[0].Clips[0].Video = &neutral
	if runtime.GOOS == "linux" {
		root := filepath.Join(t.TempDir(), "private")
		if err = os.Mkdir(root, 0700); err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(root, "edits")
		ctx := context.Background()
		j, err := InitJournal(ctx, path, recID(90), recID(91), d)
		if err != nil {
			t.Fatal(err)
		}
		start, _ := j.Head()
		cmd, err := ParseCommand(raw)
		if err != nil {
			t.Fatal(err)
		}
		mod, err := j.Apply(ctx, start.RevisionID, cmd)
		if err != nil {
			t.Fatal(err)
		}
		if err = j.Close(); err != nil {
			t.Fatal(err)
		}
		j, err = OpenJournal(ctx, path)
		if err != nil {
			t.Fatal(err)
		}
		defer j.Close()
		now, _ := j.Head()
		if now.DocumentSHA256 != mod.DocumentSHA256 || !bytes.Equal(now.Timeline, mod.Timeline) {
			t.Fatal("restart drift")
		}
		undo, err := j.Undo(ctx, now.RevisionID)
		if err != nil || undo.DocumentSHA256 != orig {
			t.Fatal(undo, err)
		}
		redo, err := j.Redo(ctx, undo.RevisionID)
		if err != nil || redo.DocumentSHA256 != mod.DocumentSHA256 {
			t.Fatal(redo, err)
		}
	}
}

func vi(track, clip int, lo, hi int64) VisualInterval {
	return VisualInterval{TrackOrder: track, TrackID: recID(50 + track), ClipID: recID(100 + clip), OutputFirstFrame: lo, OutputEndFrame: hi}
}
func TestCompositionIndependentFrameSweep(t *testing.T) {
	r := rand.New(rand.NewSource(90331))
	runCount, frameCount := 0, 0
	for i := 0; i < 600; i++ {
		frames := 1 + r.Intn(90)
		p := Plan{Frames: int64(frames)}
		id := 0
		for track := 0; track < 4; track++ {
			for at := r.Intn(9); at < frames; {
				end := min(frames, at+1+r.Intn(12))
				p.Visuals = append(p.Visuals, vi(track*2, id, int64(at), int64(end)))
				id++
				at = end + r.Intn(7)
			}
		}
		r.Shuffle(len(p.Visuals), func(i, j int) { p.Visuals[i], p.Visuals[j] = p.Visuals[j], p.Visuals[i] })
		var runs []CompositionRun
		err := p.VisitCompositionRuns(context.Background(), 4, func(run CompositionRun) error { runs = append(runs, run); return nil })
		if err != nil {
			t.Fatal(err)
		}
		at := int64(0)
		for _, run := range runs {
			if run.FirstFrame != at || run.EndFrame <= at || run.Visuals == nil {
				t.Fatal("noncontinuous or nil stack", run, at)
			}
			for f := at; f < run.EndFrame; f++ {
				expect := []int{}
				for vi, s := range p.Visuals {
					if f >= s.OutputFirstFrame && f < s.OutputEndFrame {
						expect = append(expect, vi)
					}
				}
				sort.Slice(expect, func(i, j int) bool { return p.Visuals[expect[i]].TrackOrder < p.Visuals[expect[j]].TrackOrder })
				if !reflect.DeepEqual(expect, run.Visuals) {
					t.Fatal("stack", i, f, expect, run)
				}
				frameCount++
			}
			runCount++
			at = run.EndFrame
		}
		if at != int64(frames) {
			t.Fatal("truncated timeline")
		}
	}
	t.Logf("600 schedules, %d sparse runs, %d output frames verified against independent per-frame sorted stacks", runCount, frameCount)
}
func TestCompositionRejectsAndCancelsWithoutPartial(t *testing.T) {
	for _, p := range []Plan{
		{Frames: 8, Visuals: []VisualInterval{vi(0, 0, 1, 7), vi(0, 1, 6, 8)}},
		{Frames: 8, Visuals: []VisualInterval{vi(0, 0, 1, 7), vi(1, 1, 6, 8)}}, // layer budget one
		{Frames: 8, Visuals: []VisualInterval{vi(0, 0, 0, 2), vi(1, 0, 3, 8)}},
		{Frames: 8, Visuals: []VisualInterval{vi(0, 0, 0, 9)}},
	} {
		calls := 0
		err := p.VisitCompositionRuns(context.Background(), 1, func(CompositionRun) error { calls++; return nil })
		if err == nil || calls != 0 {
			t.Fatal("invalid sparse plan partially emitted", err, calls)
		}
	}
	p := Plan{Frames: MaxFrames, Visuals: []VisualInterval{vi(0, 0, 100, 200), vi(0, 1, 200, 300)}}
	ctx, cancel := context.WithCancel(context.Background())
	calls := 0
	err := p.VisitCompositionRuns(ctx, 1, func(CompositionRun) error { calls++; cancel(); return nil })
	if !errors.Is(err, context.Canceled) || calls != 1 {
		t.Fatal(err, calls)
	}
	stop := errors.New("stop")
	err = p.VisitCompositionRuns(context.Background(), 1, func(CompositionRun) error { return stop })
	if !errors.Is(err, stop) {
		t.Fatal(err)
	}
	var runs []CompositionRun
	err = p.VisitCompositionRuns(context.Background(), 1, func(r CompositionRun) error { runs = append(runs, r); return nil })
	if err != nil || len(runs) != 4 || len(runs[0].Visuals) != 0 || runs[1].Visuals[0] != 0 || runs[2].Visuals[0] != 1 || len(runs[3].Visuals) != 0 {
		t.Fatal(err, runs)
	}
	runs[1].Visuals[0] = 123
	if runs[2].Visuals[0] != 1 {
		t.Fatal("borrowed visitor stack")
	}
}
func TestPreparedMultitrackMixedFPSAndSpeed(t *testing.T) {
	d := recDoc(1280, 720, 960, sec(240), sec(30))
	top := recDoc(720, 1280, 48, sec(24), sec(30))
	source := top.Sources[0]
	source.AssetID = recID(4)
	source.Video.Rotation = 90
	d.Sources = append(d.Sources, source)
	track := top.Tracks[0]
	track.ID = recID(5)
	c := &track.Clips[0]
	c.ID = recID(6)
	c.AssetID = source.AssetID
	c.At = sec(1)
	c.Start, c.End, c.Speed = Time{Numerator: 1, Denominator: 4}, Time{Numerator: 3, Denominator: 4}, Time{Numerator: 1, Denominator: 2}
	c.Video = &VideoEdit{Fit: "cover", OpacityPermille: 500, Crop: &CropEdit{TopPPM: 20000}}
	d.Tracks = append(d.Tracks, track)
	p, err := d.PrepareComposition()
	if err != nil || len(p.Layers) != 2 || p.Timeline.Frames != 120 {
		t.Fatal(err)
	}
	if _, err = d.DirectCutPlan(); err == nil {
		t.Fatal("direct exporter silently accepted multilayer retiming")
	}
	checks := 0
	err = p.Timeline.VisitCompositionRuns(context.Background(), 2, func(run CompositionRun) error {
		for f := run.FirstFrame; f < run.EndFrame; f++ {
			dst := RGB8{}
			for _, i := range run.Visuals {
				l := p.Layers[i]
				srcFrame, err := l.FrameMap.SourceAt(f)
				if err != nil {
					t.Fatal(err)
				}
				if i == 0 && srcFrame != 8*f || i == 1 && srcFrame != 6+(f-30)*2/5 {
					t.Fatal("wrong source frame", f, i, srcFrame)
				}
				_, _, ok := l.Geometry.SourcePixel(640, 360)
				if !ok {
					t.Fatal("missing middle pixel")
				}
				if i == 0 {
					dst = l.Pixels.Over(RGB8{255, 0, 0}, dst)
				} else {
					dst = l.Pixels.Over(RGB8{0, 0, 255}, dst)
				}
			}
			want := RGB8{255, 0, 0}
			if f >= 30 && f < 60 {
				want = RGB8{128, 0, 128}
			}
			if dst != want {
				t.Fatal("bad stacking at frame", f, dst, want)
			}
			checks++
		}
		return nil
	})
	if err != nil || checks != 120 {
		t.Fatal(err, checks)
	}
}

func TestCompositionAffineClockLongFractionalAndFallback(t *testing.T) {
	d := recDoc(1280, 720, 431568, Time{Numerator: 30000, Denominator: 1001}, sec(25))
	c := &d.Tracks[0].Clips[0]
	c.Start = Time{Numerator: 1, Denominator: 30000}
	c.Speed = Time{Numerator: 1001, Denominator: 1000}
	plan, err := d.PrepareComposition()
	if err != nil {
		t.Fatal(err)
	}
	m := plan.Layers[0].FrameMap
	if m.fast.den == 0 || m.direct {
		t.Fatal("ordinary fractional clock fell off fixed path")
	}
	for _, at := range []int64{m.lo, m.lo + 1, m.lo + 50, 60000, 120000, 230000, m.hi - 1} {
		// sourceIndex = floor( trimStart*srcFPS + offset*speed*srcFPS/outFPS )
		offset := new(big.Rat).Mul(qr(at-m.lo, 1), qr(1001, 1000))
		offset.Quo(offset, qr(25, 1))
		source := new(big.Rat).Add(offset, qr(1, 30000))
		source.Mul(source, qr(30000, 1001))
		idx := new(big.Int).Quo(source.Num(), source.Denom()).Int64()
		want := min(m.last, max(m.first, idx))
		got, err := m.SourceAt(at)
		if err != nil || got != want {
			t.Fatal("long fractional map", at, got, want, err)
		}
	}
	if allocs := testing.AllocsPerRun(500, func() { _, _ = m.SourceAt(12345) }); allocs != 0 {
		t.Fatalf("mixed-rate clock allocated %f times per source frame", allocs)
	}
	if _, err := m.SourceAt(m.hi); err == nil {
		t.Fatal("accepted exclusive end")
	}
	// Different coprime large denominators defeat compact representation; small
	// denominator alone isn't enough if the last affine numerator will overflow.
	for _, q := range []struct {
		base, step *big.Rat
		span       int64
	}{
		{qr(1, 5_000_000_003), qr(1, 5_000_000_009), 2},
		{qr(0, 1), qr(1<<50, 1), 1 << 20},
	} {
		if fast := makeAffineClock(q.base, q.step, q.span); fast.den != 0 {
			t.Fatal("unsafe fixed clock", fast)
		}
		mapper := FrameMap{base: q.base, step: q.step, first: 0, last: MaxFrames - 1, lo: 0, hi: q.span}
		got, err := mapper.SourceAt(1)
		expect := new(big.Rat).Add(q.base, q.step)
		want := min(MaxFrames-1, new(big.Int).Quo(expect.Num(), expect.Denom()).Int64())
		if err != nil || got != want {
			t.Fatal("fallback map", got, want, err)
		}
	}
}
