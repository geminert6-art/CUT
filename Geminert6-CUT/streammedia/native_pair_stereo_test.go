package streammedia

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"io"
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/geminert6-art/cut/timeline2"
)

func stereoFixturePath(samples int64) pairedStereoPath {
	return pairedStereoPath{pairedStereoModel, []pairedStereoKey{{0, -650, 900}, {samples / 3, -200, 650}, {samples / 2, 700, 900}, {samples - 1, -350, 800}}}
}
func TestPairedStereoPositionContract(t *testing.T) {
	d := pairQualificationDoc(5, 45)
	path := stereoFixturePath(64000)
	p, e := planPairedStereo(d, path)
	if e != nil || p.pathHash == "" || p.pair.plan.Samples != 64000 {
		t.Fatal(p, e)
	}
	path.Keys[0].PanPermille = 0
	if p.path.Keys[0].PanPermille != -650 {
		t.Fatal("mutable path")
	}
	d.Tracks[0].Clips[0].Video.OpacityPermille = 777
	if _, e = planPairedStereo(d, path); e == nil {
		t.Fatal("nonneutral authored visual bypassed")
	}
	for _, f := range []func(*pairedStereoPath){
		func(p *pairedStereoPath) { p.Model = "unreviewed" },
		func(p *pairedStereoPath) { p.Keys = nil },
		func(p *pairedStereoPath) { p.Keys[0].Sample = 1 },
		func(p *pairedStereoPath) { p.Keys[1].Sample = 0 },
		func(p *pairedStereoPath) { p.Keys[len(p.Keys)-1].Sample = 64000 },
		func(p *pairedStereoPath) { p.Keys[0].PanPermille = 1000 },
		func(p *pairedStereoPath) { p.Keys[0].GainPermille = 1001 },
		func(p *pairedStereoPath) { p.Keys[0].GainPermille = 0 },
		func(p *pairedStereoPath) { p.Keys = make([]pairedStereoKey, 9) },
		func(p *pairedStereoPath) { p.Keys = []pairedStereoKey{{0, 0, 1000}} },
	} {
		q := stereoFixturePath(64000)
		f(&q)
		if _, e = planPairedStereo(pairQualificationDoc(5, 45), q); e == nil {
			t.Fatal("unqualified path admitted", q)
		}
	}
	// Existing neutral protected profile still refuses other audio editing
	// state; this sidecar does not reinterpret the mono-emitter fields.
	for _, edit := range []func(*timeline2.AudioEdit){
		func(a *timeline2.AudioEdit) { a.PanPermille = 123 },
		func(a *timeline2.AudioEdit) { a.Muted = true },
		func(a *timeline2.AudioEdit) { a.GainMilliDB = 100 },
	} {
		d := pairQualificationDoc(5, 45)
		edit(d.Tracks[1].Clips[0].Audio)
		if _, e = planPairedStereo(d, stereoFixturePath(64000)); e == nil {
			t.Fatal("authored audio edit silently discarded")
		}
	}
}
func syntheticDryWAV(t *testing.T, samples int64) ([]byte, PCMEvidence) {
	t.Helper()
	h, e := wavHeader(samples)
	if e != nil {
		t.Fatal(e)
	}
	b := make([]byte, samples*4)
	// Exact counter-phase full-scale PCM demonstrates there is no accidental
	// fold-down to a mono emitter, clipping, or channel swap.
	for i := int64(0); i < samples; i++ {
		l, r := int16(-32768), int16(32767)
		if i%2 == 1 {
			l, r = 32767, -32768
		}
		binary.LittleEndian.PutUint16(b[i*4:], uint16(l))
		binary.LittleEndian.PutUint16(b[i*4+2:], uint16(r))
	}
	return append(h, b...), PCMEvidence{Samples: samples, Bytes: samples * 4, SHA256: pairHash(b)}
}
func TestPairedStereoPositionClosedAndHeadroom(t *testing.T) {
	p, e := planPairedStereo(pairQualificationDoc(5, 6), pairedStereoPath{pairedStereoModel, []pairedStereoKey{{0, 750, 1000}}})
	if e != nil {
		t.Fatal(e)
	}
	dry, proof := syntheticDryWAV(t, 1600)
	var got bytes.Buffer
	mixed, e := applyPairedStereo(context.Background(), p, bytes.NewReader(dry), proof, &got)
	if e != nil {
		t.Fatal(e)
	}
	if mixed.DryPeak != ([2]int64{32768, 32768}) || mixed.PositionedPeak != ([2]int64{8192, 32768}) || mixed.PositionedNonzero != ([2]int64{1600, 1600}) || mixed.MinCoefficient != ([2]int64{250000, 1000000}) || !bytes.Equal(dry[:44], got.Bytes()[:44]) {
		t.Fatal(mixed)
	}
	wet := got.Bytes()
	for j := 0; j < 1600; j++ {
		l := int16(binary.LittleEndian.Uint16(wet[44+j*4:]))
		r := int16(binary.LittleEndian.Uint16(wet[46+j*4:]))
		wantL, wantR := int16(-8192), int16(32767)
		if j%2 == 1 {
			wantL, wantR = 8192, -32768
		}
		if l != wantL || r != wantR {
			t.Fatalf("counter-phase pair changed channel or clipped at %d: %d %d", j, l, r)
		}
	}
	if e = pairedStereoHeadroom(p, mixed); e == nil {
		t.Fatal("full-scale position was not refused for AAC headroom")
	}
	if mixed.Positioned.SHA256 != pairHash(wet[44:]) {
		t.Fatal("wet PCM digest")
	}
	changed := bytes.Clone(dry)
	changed[45] ^= 1
	badHead := bytes.Clone(dry)
	badHead[0] = 'X'
	for _, b := range [][]byte{changed, badHead, dry[:len(dry)-4], append(bytes.Clone(dry), 1)} {
		if _, e = applyPairedStereo(context.Background(), p, bytes.NewReader(b), proof, io.Discard); e == nil {
			t.Fatal("changed/short/extra dry PCM admitted")
		}
	}
	if _, e = applyPairedStereo(context.Background(), p, bytes.NewReader(dry), proof, &cappedWriter{w: io.Discard, left: 44}); e == nil {
		t.Fatal("bounded output failure disappeared")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	got.Reset()
	if _, e = applyPairedStereo(ctx, p, bytes.NewReader(dry), proof, &got); !errors.Is(e, context.Canceled) || got.Len() != 0 {
		t.Fatal("pre-cancel wrote bytes", e)
	}
	// A whole one-bit channel could round away at a strong pan/gain.
	// The candidate must reject that interval, not claim it preserved audio.
	quiet := bytes.Clone(dry)
	for i := 44; i < len(quiet); i += 4 {
		binary.LittleEndian.PutUint16(quiet[i:], 1)
	}
	quietProof := proof
	quietProof.SHA256 = pairHash(quiet[44:])
	if _, e = applyPairedStereo(context.Background(), p, bytes.NewReader(quiet), quietProof, io.Discard); e == nil {
		t.Fatal("entire nonzero channel rounded away silently")
	}
	p.path.Keys[0].GainPermille = 500
	if _, e = applyPairedStereo(context.Background(), p, bytes.NewReader(dry), proof, io.Discard); e == nil {
		t.Fatal("mutated admitted path pin accepted")
	}
}

// Standalone continuous reference implementation. No production coefficients,
// rounding helper or sample iteration are reused by this test oracle.
func stereoReference(keys []pairedStereoKey, n int64, c int) float64 {
	coeff := func(k pairedStereoKey) float64 {
		x := float64(k.PanPermille) / 1000
		factor := 1.
		if c == 0 && x > 0 {
			factor = 1 - x
		}
		if c == 1 && x < 0 {
			factor = 1 + x
		}
		return factor * float64(k.GainPermille) / 1000
	}
	at := 0
	for at+1 < len(keys) && n >= keys[at+1].Sample {
		at++
	}
	a := keys[at]
	if at+1 == len(keys) {
		return coeff(a)
	}
	b := keys[at+1]
	x := float64(n-a.Sample) / float64(b.Sample-a.Sample)
	return coeff(a)*(1-x) + coeff(b)*x
}
func stereoOracleDecode(t *testing.T, ctx context.Context, tools DirectTools, path string) []byte {
	t.Helper()
	x, e := openAACDecode(ctx, tools, path, false)
	if e != nil {
		t.Fatal(e)
	}
	defer x.abort()
	data, e := io.ReadAll(io.LimitReader(x.rd, 1<<20+1))
	if e != nil || len(data) > 1<<20 {
		t.Fatal("bounded actual independent AAC decode", e)
	}
	if e = x.finish(); e != nil {
		t.Fatal(e)
	}
	return data
}
func stereoOracleActual(t *testing.T, ctx context.Context, tools DirectTools, original, out string, p pairedStereoPlan, wet []byte) {
	t.Helper()
	a, b := stereoOracleDecode(t, ctx, tools, original), stereoOracleDecode(t, ctx, tools, out)
	samples := p.pair.plan.Samples
	lo := p.pair.first * 1600
	if int64(len(a)) != p.pair.srcFrames*1600*4 || int64(len(b)) != ((samples+1023)/1024)*1024*4 || int64(len(wet)) != samples*4+44 {
		t.Fatal("independent AAC counts", len(a), len(b), len(wet))
	}
	var maxErr, worstCorrelation float64
	worstCorrelation = 1
	for base := int64(0); base < samples; base += 1600 {
		for c := 0; c < 2; c++ {
			var xx, xy, yy, rawx, rawy, wrongxx, wrongxy float64
			for j := int64(0); j < 1600; j++ {
				n := base + j
				srcIndex := (lo+n)*4 + int64(c*2)
				outIndex := n*4 + int64(c*2)
				x := float64(int16(binary.LittleEndian.Uint16(a[srcIndex:])))
				expected := x * stereoReference(p.path.Keys, n, c)
				z := float64(int16(binary.LittleEndian.Uint16(wet[outIndex+44:])))
				y := float64(int16(binary.LittleEndian.Uint16(b[outIndex:])))
				diff := math.Abs(z - math.Round(expected))
				maxErr = math.Max(maxErr, diff)
				if diff > 1 {
					t.Fatalf("independent dry channel/position coefficient differs at %d ch%d: %.1f", n, c, diff)
				}
				wrong := float64(int16(binary.LittleEndian.Uint16(a[(lo+n)*4+int64((1-c)*2):]))) * stereoReference(p.path.Keys, n, c)
				xx += expected * expected
				xy += expected * y
				yy += y * y
				rawx += x * x
				rawy += x * y
				wrongxx += wrong * wrong
				wrongxy += wrong * y
			}
			if xx == 0 || yy == 0 || wrongxx == 0 || rawx == 0 {
				t.Fatal("unexpected silent synthetic channel")
			}
			correlation := xy / math.Sqrt(xx*yy)
			ratio := math.Sqrt(yy / xx)
			if correlation < .96 || ratio < .85 || ratio > 1.15 {
				t.Fatalf("AAC position/timing channel %d frame %d corr=%.6f gain=%.6f", c, base/1600, correlation, ratio)
			}
			worstCorrelation = math.Min(worstCorrelation, correlation)
			if math.Abs(wrongxy/math.Sqrt(wrongxx*yy)) > .30 {
				t.Fatal("wrong/stereo-swapped reference unexpectedly matches")
			}
			// Independent authored pan must have a measurable influence on
			// the same source channel. A neutral fallback fails this check.
			if math.Sqrt(yy/rawx) > .98 || math.Abs(rawy/math.Sqrt(rawx*yy)) < .9 {
				t.Fatal("stereo position silently omitted or channel replaced")
			}
		}
	}
	t.Logf("Independent position oracle: %d stereo pairs, max PCM error %.0f, worst per-frame AAC correlation %.6f", samples, maxErr, worstCorrelation)

	// Different visual marker comparison independent of the full core proof.
	read := func(path string) []byte {
		x, e := openFrames(ctx, tools, path, 0, "scale=2:2:flags=area", false)
		if e != nil {
			t.Fatal(e)
		}
		defer x.abort()
		b, e := io.ReadAll(io.LimitReader(x.rd, 12*121))
		if e != nil || len(b)%12 != 0 || len(b) > 12*120 {
			t.Fatal("short independent RGB markers", e)
		}
		if e = x.finish(); e != nil {
			t.Fatal(e)
		}
		return b
	}
	source, rendered := read(original), read(out)
	if int64(len(source)) != p.pair.srcFrames*12 || int64(len(rendered)) != p.pair.plan.Frames*12 {
		t.Fatal("independent visual frame count")
	}
	for i, z := range rendered {
		if math.Abs(float64(z)-float64(source[int(p.pair.first)*12+i])) > 3 {
			t.Fatal("output selected picture shifted", i/12)
		}
	}
}
func TestPairedStereoPositionActual(t *testing.T) {
	tools := effectsTestTools(t)
	ctx, stop := context.WithTimeout(context.Background(), 2*time.Minute)
	defer stop()
	source := pairFixtureOriginal(t, ctx, tools)
	original, e := os.ReadFile(source)
	if e != nil {
		t.Fatal(e)
	}
	for _, r := range [][2]int64{{5, 45}, {16, 32}} {
		p, e := planPairedStereo(pairQualificationDoc(r[0], r[1]), stereoFixturePath((r[1]-r[0])*1600))
		if e != nil {
			t.Fatal(e)
		}
		var dry, wet, mp4 bytes.Buffer
		selected, e := preparePairedStereoDry(ctx, tools, p, source, bytes.NewReader(original), int64(len(original)), &dry)
		if e != nil {
			t.Fatal("exact original proof", e)
		}
		evidence, e := applyPairedStereo(ctx, p, bytes.NewReader(dry.Bytes()), selected.PCM, &wet)
		if e != nil {
			t.Fatal("positioned sample proof", e)
		}
		if evidence.Dry.SHA256 == evidence.Positioned.SHA256 || evidence.Dry.Samples != p.pair.plan.Samples || evidence.Positioned.Samples != p.pair.plan.Samples || evidence.PositionedNonzero[0] == 0 || evidence.PositionedNonzero[1] == 0 {
			t.Fatal("unproven positioned stereo", evidence)
		}
		if e = encodePairedStereo(ctx, tools, p, source, bytes.NewReader(wet.Bytes()), evidence, &mp4); e != nil {
			t.Fatal("paired positioned export", e)
		}
		out := filepath.Join(t.TempDir(), "positioned.mp4")
		if e = os.WriteFile(out, mp4.Bytes(), 0600); e != nil {
			t.Fatal(e)
		}
		proof, e := provePairedStereo(ctx, tools, p, source, out, bytes.NewReader(original), selected, bytes.NewReader(dry.Bytes()), bytes.NewReader(wet.Bytes()), evidence, bytes.NewReader(mp4.Bytes()), int64(mp4.Len()))
		if e != nil {
			t.Fatal("actual output proof", e)
		}
		if proof.Media.Frames != r[1]-r[0] || proof.Media.AACDecode.PresentedSamples != p.pair.plan.Samples || proof.Media.AACEdit.PrimingSamples != 1024 || proof.Media.AACEdit.TerminalPaddingSamples != (1024-p.pair.plan.Samples%1024)%1024 || proof.Media.Profile != pairedStereoProfile || proof.PositionPathSHA256 != p.pathHash || proof.PCM != evidence || proof.Original.SHA256 != pairHash(original) || proof.Media.SourceSHA256 != proof.Original.SHA256 || proof.Output.SHA256 != pairHash(mp4.Bytes()) || proof.Media.OutputSHA256 != proof.Output.SHA256 || proof.Media.OutputBytes != int64(mp4.Len()) {
			t.Fatal("positioned proof fields differ", proof)
		}
		for c := 0; c < 2; c++ {
			if proof.DecodedHeadroom.Peak[c] < 1 || proof.DecodedHeadroom.Peak[c] >= 32767 || proof.DecodedHeadroom.Nonzero[c] == 0 {
				t.Fatal("decoded positioned headroom/content differs", proof.DecodedHeadroom)
			}
		}
		stereoOracleActual(t, ctx, tools, source, out, p, wet.Bytes())
		// Use valid dry PCM but an altered positioned digest, and independently
		// replay the authored path: the previous neutral render is not fallback.
		if r[0] == 5 {
			bad := evidence
			bad.Positioned.SHA256 = bad.Dry.SHA256
			if _, e = provePairedStereo(ctx, tools, p, source, out, bytes.NewReader(original), selected, bytes.NewReader(dry.Bytes()), bytes.NewReader(wet.Bytes()), bad, bytes.NewReader(mp4.Bytes()), int64(mp4.Len())); e == nil {
				t.Fatal("forged positioned receipt accepted")
			}
			altered := bytes.Clone(original)
			altered[4] ^= 1
			if _, e = provePairedStereo(ctx, tools, p, source, out, bytes.NewReader(altered), selected, bytes.NewReader(dry.Bytes()), bytes.NewReader(wet.Bytes()), evidence, bytes.NewReader(mp4.Bytes()), int64(mp4.Len())); e == nil {
				t.Fatal("changed pinned original proof accepted")
			}
			if _, e = pairedStereoFileHash(ctx, bytes.NewReader(append(bytes.Clone(mp4.Bytes()), 0)), int64(mp4.Len())); e == nil {
				t.Fatal("extra sealed export byte accepted")
			}
		}
		t.Logf("%d frames / %d stereo pairs / %d priming / %d padding; %d RGB comparisons; dry != positioned; output %d bytes", proof.Media.Frames, proof.PCM.Positioned.Samples, proof.Media.AACEdit.PrimingSamples, proof.Media.AACEdit.TerminalPaddingSamples, proof.Media.PixelComparisons, mp4.Len())
		t.Logf("Actual decoded positioned digital peaks: %d / %d, nonzero pairs per channel %d / %d", proof.DecodedHeadroom.Peak[0], proof.DecodedHeadroom.Peak[1], proof.DecodedHeadroom.Nonzero[0], proof.DecodedHeadroom.Nonzero[1])
	}
	now, e := os.ReadFile(source)
	if e != nil || !bytes.Equal(original, now) {
		t.Fatal("immutable synthetic original changed", e)
	}
}
