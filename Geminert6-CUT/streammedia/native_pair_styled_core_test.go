package streammedia

import (
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/geminert6-art/cut/captions/stylev2"
	"github.com/geminert6-art/cut/colorlut"
	"github.com/geminert6-art/cut/timeline2"
)

const pairedStyledFirst = 5
const pairedStyledEnd = 17
const pairedStyledCueFirst = 2
const pairedStyledCueEnd = 10

func pairedStyledFixture(t *testing.T) (timeline2.Document, []byte, []byte) {
	t.Helper()
	d := pairQualificationDoc(pairedStyledFirst, pairedStyledEnd)
	cube := []byte(effectsTestCube)
	l, e := colorlut.Parse("cube", cube)
	if e != nil {
		t.Fatal(e)
	}
	d.Tracks[0].Clips[0].Video.LUT = &timeline2.LUTEdit{SourceSHA256: l.Info().SHA256, TransformSHA256: l.Info().TransformSHA256, Format: "cube", IntensityPermille: 1000}
	spec := streamCaptionFixture(pairClock(pairedStyledCueEnd))
	spec.Track.Cues[0].Start = pairClock(pairedStyledCueFirst)
	spec.Track.Cues[0].Text = "Linked A/V grade"
	b, e := spec.Track.CanonicalBytes(d.Duration)
	if e != nil {
		t.Fatal(e)
	}
	return d, cube, b
}
func TestNativePairedStyledAdmission(t *testing.T) {
	d, cube, b := pairedStyledFixture(t)
	before, e := d.Bytes()
	if e != nil {
		t.Fatal(e)
	}
	p, e := planNativePairedStyled(d, cube, b)
	if e != nil {
		t.Fatal(e)
	}
	after, e := d.Bytes()
	if e != nil || !bytes.Equal(before, after) {
		t.Fatal("authored linked document changed", e)
	}
	if p.docHash != pairHash(before) || p.captionHash != pairHash(b) || p.pair.first != 5 || p.pair.end != 17 || p.pair.plan.Samples != 19200 || p.compose.CaptionActiveFrames != 8 || p.compose.ReferencePasses != 3 || p.compose.ReservedBytes != 2*nativePairStreamCap+StyledCaptionScratch {
		t.Fatal("wrong combined admission", p)
	}
	if _, e = planNativePair(d); e == nil {
		t.Fatal("neutral paired path falsely accepts grade")
	}
	for name, mut := range map[string]func(*timeline2.Document){
		"audio hidden": func(d *timeline2.Document) { d.Tracks[1].Enabled = false },
		"mute audio":   func(d *timeline2.Document) { d.Tracks[1].Clips[0].Audio.Muted = true },
		"unlinked":     func(d *timeline2.Document) { d.Tracks[1].Clips[0].LinkGroup = recID(999) },
		"audio shift": func(d *timeline2.Document) {
			d.Tracks[1].Clips[0].Start = pairClock(6)
			d.Tracks[1].Clips[0].End = pairClock(18)
		},
		"silent original": func(d *timeline2.Document) { d.Sources[0].Audio = nil },
		"extra source": func(d *timeline2.Document) {
			s := d.Sources[0]
			s.AssetID = recID(997)
			d.Sources = append(d.Sources, s)
		},
		"missing grade": func(d *timeline2.Document) { d.Tracks[0].Clips[0].Video.LUT = nil },
		"zero grade":    func(d *timeline2.Document) { d.Tracks[0].Clips[0].Video.LUT.IntensityPermille = 0 },
		"wrong grade pin": func(d *timeline2.Document) {
			d.Tracks[0].Clips[0].Video.LUT.SourceSHA256 = pairHash([]byte("different"))
		},
		"untested crop": func(d *timeline2.Document) { d.Tracks[0].Clips[0].Video.Crop = &timeline2.CropEdit{LeftPPM: 100000} },
		"wrong opacity": func(d *timeline2.Document) { d.Tracks[0].Clips[0].Video.OpacityPermille = 900 },
		"wrong rate":    func(d *timeline2.Document) { d.Output.FrameRate.Numerator = 60 },
	} {
		t.Run(name, func(t *testing.T) {
			d, c, b := pairedStyledFixture(t)
			mut(&d)
			if e := AdmitWindowsProtectedPairedStyled(d, c, b); e == nil {
				t.Fatal("unsupported combined state accepted")
			}
		})
	}
	track, e := stylev2.Decode(b, d.Duration)
	if e != nil {
		t.Fatal(e)
	}
	track.Cues[0].Style.FontID = "not-the-qualified-font"
	wrongFont, e := track.CanonicalBytes(d.Duration)
	if e != nil {
		t.Fatal(e)
	}
	for _, cap := range [][]byte{nil, append([]byte(" "), b...), []byte(`{"version":2,"cues":[]}`), make([]byte, nativePairedStyledMaxCaptionBytes+1), wrongFont} {
		if e = AdmitWindowsProtectedPairedStyled(d, cube, cap); e == nil {
			t.Fatal("unqualified caption bytes accepted")
		}
	}
	for _, c := range [][]byte{nil, append(bytes.Clone(cube), []byte("# changed\n")...), make([]byte, effectsMaxLUTBytes+1)} {
		if e = AdmitWindowsProtectedPairedStyled(d, c, b); e == nil {
			t.Fatal("unqualified LUT bytes accepted")
		}
	}
	// Original caller mutations after admission cannot change detached proof.
	d.Tracks[0].Clips[0].Video.LUT.IntensityPermille = 1
	b[0] = '!'
	if p.visual.edit.IntensityPermille != 1000 || p.compose.captions.style.hash != p.captionHash {
		t.Fatal("mutable admission")
	}
}

func pairedStyledIndependentVisual(t *testing.T, ctx context.Context, tools DirectTools, source, out string) {
	t.Helper()
	filter := "scale=in_color_matrix=bt709:in_range=tv:out_range=pc,format=rgb24"
	for _, raw := range []bool{false, true} {
		orig, e := openFrames(ctx, tools, source, 0, fmt.Sprintf("trim=start_frame=%d:end_frame=%d,", pairedStyledFirst, pairedStyledEnd)+filter, raw)
		if e != nil {
			t.Fatal(e)
		}
		defer orig.abort()
		got, e := openFrames(ctx, tools, out, 0, filter, raw)
		if e != nil {
			t.Fatal(e)
		}
		defer got.abort()
		a, b := make([]byte, 1280*720*3), make([]byte, 1280*720*3)
		for n := 0; n < pairedStyledEnd-pairedStyledFirst; n++ {
			if _, e = io.ReadFull(orig.rd, a); e != nil {
				t.Fatal(e)
			}
			if _, e = io.ReadFull(got.rd, b); e != nil {
				t.Fatal(e)
			}
			// Independent analytic red inverse on uncaptioned marker regions.
			// Source is the separately constructed frame-numbered grey pattern,
			// not CUT's compositor or its stored reference.
			for _, x := range []int{100, 400, 880, 1150} {
				i := (180*1280 + x) * 3
				want := [3]int{255 - int(a[i]), int(a[i+1]), int(a[i+2])}
				for k, v := range want {
					if absInt(v-int(b[i+k])) > 6 {
						t.Fatalf("independent source marker/LUT frame=%d raw=%v x=%d channel=%d got %d want %d", n, raw, x, k, b[i+k], v)
					}
				}
			}
			strong := 0
			for y := 480; y < 666; y++ {
				for x := 250; x < 1030; x++ {
					i := (y*1280 + x) * 3
					if absInt((255-int(a[i]))-int(b[i]))+absInt(int(a[i+1])-int(b[i+1]))+absInt(int(a[i+2])-int(b[i+2])) > 65 {
						strong++
					}
				}
			}
			active := n >= pairedStyledCueFirst && n < pairedStyledCueEnd
			if active && strong < 300 || !active && strong > 30 {
				t.Fatalf("independent visible caption boundary raw=%v frame=%d changed=%d", raw, n, strong)
			}
		}
		if e = orig.finish(); e != nil {
			t.Fatal(e)
		}
		if e = got.finish(); e != nil {
			t.Fatal(e)
		}
	}
}

func pairedStyledIndependentAudio(t *testing.T, ctx context.Context, tools DirectTools, source, out string) {
	t.Helper()
	read := func(path string, raw bool) []byte {
		x, e := openAACDecode(ctx, tools, path, raw)
		if e != nil {
			t.Fatal(e)
		}
		defer x.abort()
		b, e := io.ReadAll(io.LimitReader(x.rd, 1<<20))
		if e != nil || len(b) == 1<<20 {
			t.Fatal("independent bounded audio decode", e)
		}
		if e = x.finish(); e != nil {
			t.Fatal(e)
		}
		return b
	}
	src, dst := read(source, false), read(out, false)
	r := read(out, true)
	n := int64((pairedStyledEnd - pairedStyledFirst) * 1600)
	if int64(len(dst)) != 4*((n+1023)/1024)*1024 || len(src) < pairedStyledEnd*1600*4 || len(r) != len(dst)+1024*4 || !bytes.Equal(dst, r[1024*4:]) {
		t.Fatal("independent presented/raw audio boundary", len(src), len(dst), len(r))
	}
	for i := int64(0); i < n; i += 1600 {
		for c := int64(0); c < 2; c++ {
			var xx, xy, yy float64
			for j := int64(0); j < 1600; j++ {
				o := (i+j)*4 + c*2
				x := float64(int16(binary.LittleEndian.Uint16(src[int64(pairedStyledFirst*1600*4)+o:])))
				y := float64(int16(binary.LittleEndian.Uint16(dst[o:])))
				xx += x * x
				xy += x * y
				yy += y * y
			}
			if xx == 0 || yy == 0 || xy/math.Sqrt(xx*yy) < .96 {
				t.Fatalf("wrong stereo lane or temporal selection frame=%d channel=%d", i/1600, c)
			}
		}
	}
}

func TestNativePairedStyledSharedActual(t *testing.T) {
	tools := effectsTestTools(t)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	src := pairFixtureOriginal(t, ctx, tools)
	original, e := os.ReadFile(src)
	if e != nil {
		t.Fatal(e)
	}
	asset := DirectAsset{Path: src, SHA256: pairHash(original), Bytes: int64(len(original))}
	d, cube, cap := pairedStyledFixture(t)
	p, e := planNativePairedStyled(d, cube, cap)
	if e != nil {
		t.Fatal(e)
	}
	var wav bytes.Buffer
	s, e := p.prepare(ctx, tools, asset, bytes.NewReader(original), &wav)
	if e != nil {
		t.Fatal(e)
	}
	if int64(wav.Len()) != 44+p.pair.plan.Samples*4 {
		t.Fatal("exact WAV bound differs")
	}
	wavPath := filepath.Join(t.TempDir(), "selected.wav")
	if e = os.WriteFile(wavPath, wav.Bytes(), 0600); e != nil {
		t.Fatal(e)
	}
	var mp4 bytes.Buffer
	if e = s.encode(ctx, wavPath, &mp4); e != nil {
		t.Fatal("combined encode", e)
	}
	out := filepath.Join(t.TempDir(), "combined.mp4")
	if e = os.WriteFile(out, mp4.Bytes(), 0600); e != nil {
		t.Fatal(e)
	}
	proof, e := s.verify(ctx, out, bytes.NewReader(wav.Bytes()), bytes.NewReader(mp4.Bytes()), int64(mp4.Len()))
	if e != nil {
		t.Fatal("combined proof", e)
	}
	if proof.Frames != 12 || proof.SelectedPCM.Samples != 19200 || proof.PresentedCaptions.VisibleFrames != 8 || proof.StoredCaptions != proof.PresentedCaptions || proof.ComparedRGBAFrames != 24 || proof.ComparedYUVFrames != 24 || proof.ReferencePasses != 3 || proof.AACDecode.PresentedSamples != 19200 || proof.AACDecode.PrimingSamples != 1024 || proof.AACDecode.TerminalPaddingSamples != 256 || proof.SourceSHA256 != asset.SHA256 || proof.DocumentSHA256 != p.docHash || !validDigest(proof.StoredPresentedRGBASHA256) {
		t.Fatal("combined proof incomplete", proof)
	}
	pairedStyledIndependentVisual(t, ctx, tools, src, out)
	pairedStyledIndependentAudio(t, ctx, tools, src, out)
	// Actual graded-only output with identical selected PCM and exact clocks:
	// the caption-specific verifier must reject even though the media is valid.
	omitted := s.ref
	omitted.a.captions = nil
	omitted.expected, omitted.expectedBase = "", ""
	var badMP4 bytes.Buffer
	if e = encodePairedRGB(ctx, tools, p.compose.Composition.Timeline, wavPath, omitted.produce, &badMP4); e != nil {
		t.Fatal("negative fixture encode", e)
	}
	badPath := filepath.Join(t.TempDir(), "missing-caption.mp4")
	if e = os.WriteFile(badPath, badMP4.Bytes(), 0600); e != nil {
		t.Fatal(e)
	}
	if _, e = verifyPairedAudio(ctx, tools, badPath, p.pair, bytes.NewReader(wav.Bytes()), s.pcm, bytes.NewReader(badMP4.Bytes()), int64(badMP4.Len())); e != nil {
		t.Fatal("negative must have exact paired audio/clocks", e)
	}
	bad := *s
	bad.verified = false
	if _, e = bad.verify(ctx, badPath, bytes.NewReader(wav.Bytes()), bytes.NewReader(badMP4.Bytes()), int64(badMP4.Len())); e == nil {
		t.Fatal("caption omitted despite exact audio/grade passed")
	}
	// Swapped PCM cannot validate even with the actual good captioned video.
	swapped := bytes.Clone(wav.Bytes())
	for i := 44; i < len(swapped); i += 4 {
		swapped[i], swapped[i+2] = swapped[i+2], swapped[i]
		swapped[i+1], swapped[i+3] = swapped[i+3], swapped[i+1]
	}
	if _, e = verifyPairedAudio(ctx, tools, out, p.pair, bytes.NewReader(swapped), s.pcm, bytes.NewReader(mp4.Bytes()), int64(mp4.Len())); e == nil {
		t.Fatal("swapped stereo proof accepted")
	}
	now, e := os.ReadFile(src)
	if e != nil || !bytes.Equal(original, now) {
		t.Fatal("original changed")
	}
	t.Logf("combined 720p30 %d frames/%d stereo pairs, %d active visible frames in each of two full RGBA/YUV passes, raw/presented exact decoded RGBA, AAC corr %.6f %.6f; %d-byte MP4 SHA %s; graded-only no-caption and swapped-channel proofs refused", proof.Frames, proof.SelectedPCM.Samples, proof.PresentedCaptions.VisibleFrames, proof.AACDecode.Correlation[0], proof.AACDecode.Correlation[1], mp4.Len(), pairHash(mp4.Bytes()))
}
