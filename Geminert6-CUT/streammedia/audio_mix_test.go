package streammedia

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/geminert6-art/cut/timeline2"
)

func mixInterval(id string, out, start, length int64) timeline2.AudioInterval {
	return timeline2.AudioInterval{AssetID: id, ClipID: id, TrackID: id, SourceStartSample: start, SourceEndSample: start + length, OutputStartSample: out, OutputEndSample: out + length}
}
func pairs(values ...int16) []byte {
	b := make([]byte, len(values)*2)
	for i, v := range values {
		binary.LittleEndian.PutUint16(b[i*2:], uint16(v))
	}
	return b
}
func constantPairs(n int, l, r int16) []byte {
	b := make([]byte, n*4)
	for i := 0; i < n; i++ {
		binary.LittleEndian.PutUint16(b[i*4:], uint16(l))
		binary.LittleEndian.PutUint16(b[i*4+2:], uint16(r))
	}
	return b
}
func toneSlices(data map[string][]byte) PCMSlice {
	return func(ctx context.Context, a timeline2.AudioInterval) (io.ReadCloser, error) {
		return io.NopCloser(bytes.NewReader(data[a.AssetID][a.SourceStartSample*4 : a.SourceEndSample*4])), nil
	}
}
func TestMixerIntegerCoefficientAndFadeEndpoints(t *testing.T) {
	// Independently compare every allowed milli-decibel to a high-precision
	// floating reference. Q24 must differ by at most one integer tick.
	var maxQ float64
	for n := -60000; n <= 12000; n++ {
		got := gainCoefficient(n)
		want := math.Round(math.Pow(10, float64(n)/20000) * float64(pcmQ))
		dif := math.Abs(float64(got) - want)
		maxQ = max(maxQ, dif)
		if dif > 1 {
			t.Fatalf("gain %d: %d vs %.0f", n, got, want)
		}
	}
	t.Logf("all 72,001 millidecibel coefficients checked, maximum Q24 difference = %.0f", maxQ)
	a := mixInterval("lead", 1, 1, 5)
	a.PanPermille = 500
	a.FadeInSamples = 3
	a.FadeOutSamples = 2
	b := mixInterval("other", 2, 0, 3)
	b.PanPermille = -1000
	muted := mixInterval("never open", 0, 0, 7)
	muted.Muted = true
	muted.Stream = 251
	p := timeline2.Plan{SampleRate: 48000, Samples: 8, Audio: []timeline2.AudioInterval{muted, b, a}}
	open := toneSlices(map[string][]byte{"lead": constantPairs(6, 4000, -4000), "other": constantPairs(3, -1000, 1200)})
	var out bytes.Buffer
	z, e := MixPCM(context.Background(), p, open, &out)
	// Independent sample oracle below expresses actual stereo balance:
	// lead gain is left 0.5/right 1, other is left 1/right 0.
	want := pairs(0, 0, 0, 0, 0, -2000, 1000, -4000, 1000, -4000, 0, 0, 0, 0, 0, 0)
	if e != nil || !bytes.Equal(out.Bytes(), want) || z.PeakLeft != 1000 || z.PeakRight != 4000 || z.Contributions != 8 || z.PeakActive != 2 || z.Bytes != 32 || z.SHA256 != fmt.Sprintf("%x", sha256.Sum256(want)) {
		t.Fatalf("got %x want %x %+v %v", out.Bytes(), want, z, e)
	}
}
func TestMixerSameBytesAsLegacySpliceAndBlocks(t *testing.T) {
	a := mixInterval("a", 1, 37, 8200)
	b := mixInterval("b", 8201, 0, 5150)
	p := timeline2.Plan{SampleRate: 48000, Samples: 15440, Audio: []timeline2.AudioInterval{b, a}}
	data := map[string][]byte{"a": recoveryTone(9000, 997, 8000), "b": recoveryTone(5150, 1733, 8000)}
	var old, out bytes.Buffer
	ctx := context.Background()
	oe, e := SplicePCM(ctx, p, toneSlices(data), &old)
	if e != nil {
		t.Fatal(e)
	}
	ze, e := MixPCM(ctx, p, toneSlices(data), &out)
	if e != nil || !bytes.Equal(old.Bytes(), out.Bytes()) || ze.PCMEvidence != oe {
		t.Fatal("legacy unity output changed", e)
	}
	a.FadeInSamples = 1700
	a.FadeOutSamples = 1500
	a.GainMilliDB = -6000
	a.PanPermille = 400
	b.OutputStartSample = 3200
	b.OutputEndSample = 8350
	b.GainMilliDB = -3000
	b.PanPermille = -500
	b.FadeOutSamples = 55
	p.Audio = []timeline2.AudioInterval{a, b}
	out.Reset()
	z, e := MixPCM(ctx, p, toneSlices(data), &out)
	if e != nil {
		t.Fatal(e)
	}
	// Per-sample independent reference, not the streaming event scheduler.
	ref := make([]byte, p.Samples*4)
	for i := int64(0); i < p.Samples; i++ {
		var left, right float64
		for _, v := range p.Audio {
			at := i - v.OutputStartSample
			length := v.OutputEndSample - v.OutputStartSample
			if at < 0 || at >= length {
				continue
			}
			g := math.Pow(10, float64(v.GainMilliDB)/20000)
			if at < v.FadeInSamples {
				g *= float64(at) / float64(v.FadeInSamples-1)
			}
			if rem := length - at - 1; rem < v.FadeOutSamples {
				g *= float64(rem) / float64(v.FadeOutSamples-1)
			}
			x := data[v.AssetID][(v.SourceStartSample+at)*4:]
			left += float64(int16(binary.LittleEndian.Uint16(x))) * g * (1 - float64(max(0, v.PanPermille))/1000)
			right += float64(int16(binary.LittleEndian.Uint16(x[2:]))) * g * (1 - float64(max(0, -v.PanPermille))/1000)
		}
		binary.LittleEndian.PutUint16(ref[i*4:], uint16(int16(math.Round(left))))
		binary.LittleEndian.PutUint16(ref[i*4+2:], uint16(int16(math.Round(right))))
	}
	for i := 0; i < len(ref); i += 2 {
		got := int16(binary.LittleEndian.Uint16(out.Bytes()[i:]))
		want := int16(binary.LittleEndian.Uint16(ref[i:]))
		if math.Abs(float64(int(got)-int(want))) > 1 {
			t.Fatalf("sample %d differs: %d %d", i/2, got, want)
		}
	}
	old.Reset()
	z2, e := MixPCM(ctx, p, toneSlices(data), &old)
	if e != nil || z2 != z || !bytes.Equal(old.Bytes(), out.Bytes()) {
		t.Fatal("mix not deterministic", e)
	}
	if _, e = SplicePCM(ctx, p, toneSlices(data), io.Discard); e == nil {
		t.Fatal("legacy splice accepted simultaneous effects")
	}
}

type closeCount struct {
	io.Reader
	closed *int
}

func (c closeCount) Close() error { (*c.closed)++; return nil }
func TestMixerFailClosedClippingBoundsAndCancellation(t *testing.T) {
	a, b := mixInterval("a", 0, 0, 5), mixInterval("b", 2, 0, 5)
	p := timeline2.Plan{SampleRate: 48000, Samples: 10, Audio: []timeline2.AudioInterval{a, b}}
	var out bytes.Buffer
	z, e := MixPCM(context.Background(), p, toneSlices(map[string][]byte{"a": constantPairs(5, 25000, 100), "b": constantPairs(5, 15000, 100)}), &out)
	var clip *PCMClippingError
	if !errors.As(e, &clip) || clip.Sample != 2 || clip.Channel != "left" || clip.Value != 40000 || z.Bytes != 0 {
		t.Fatal("clipping accepted", clip, z, e)
	}
	for i := 0; i < MaxMixActive; i++ {
		p.Audio = append(p.Audio, a)
	}
	if _, e = AdmitMixPCM(p); e == nil {
		t.Fatal("active layer ceiling bypassed")
	}
	p.Audio = []timeline2.AudioInterval{a}
	p.Audio[0].FadeInSamples = 6
	if _, e = AdmitMixPCM(p); e == nil {
		t.Fatal("invalid envelope accepted")
	}
	p.Audio[0] = a
	for _, n := range []int{4, 6} {
		gone := 0
		_, e = MixPCM(context.Background(), p, func(context.Context, timeline2.AudioInterval) (io.ReadCloser, error) {
			return closeCount{bytes.NewReader(constantPairs(n, 1, 2)), &gone}, nil
		}, io.Discard)
		if e == nil || gone != 1 {
			t.Fatal("incorrect slice length accepted or resource leaked", n, e, gone)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	gone := 0
	_, e = MixPCM(ctx, p, func(context.Context, timeline2.AudioInterval) (io.ReadCloser, error) {
		cancel()
		return closeCount{bytes.NewReader(constantPairs(5, 1, 2)), &gone}, nil
	}, io.Discard)
	if !errors.Is(e, context.Canceled) || gone != 1 {
		t.Fatal("cancel lost", gone, e)
	}
}
func TestActualDecodedOverlappingPCMEditorMix(t *testing.T) {
	ff, fp := os.Getenv("CUT_TEST_FFMPEG"), os.Getenv("CUT_TEST_FFPROBE")
	if testing.Short() || ff == "" || fp == "" {
		t.Skip("explicit real local tools")
	}
	ctx := context.Background()
	dir := t.TempDir()
	spools := map[string]PCMSpool{}
	data := map[string][]byte{"a": constantPairs(6200, 9000, -7000), "b": constantPairs(6800, -2100, 3100)}
	for _, id := range []string{"a", "b"} {
		original := filepath.Join(dir, id+".mov")
		cmd := exec.Command(ff, "-v", "error", "-nostdin", "-f", "s16le", "-ar", "48000", "-ac", "2", "-channel_layout", "stereo", "-i", "pipe:0", "-c:a", "pcm_s16le", "-f", "mov", original)
		cmd.Stdin = bytes.NewReader(data[id])
		if b, e := cmd.CombinedOutput(); e != nil {
			t.Fatal(e, string(b))
		}
		h, i, e := digestOrdinary(ctx, original, 1<<20)
		if e != nil {
			t.Fatal(e)
		}
		asset := DirectAsset{Path: original, SHA256: h, Bytes: i.Size()}
		ad := timeline2.Audio{Stream: 0, Codec: "pcm_s16le", Channels: 2, SampleRate: 48000, StartOffset: timeline2.Time{Numerator: 0, Denominator: 1}, DurationSamples: int64(len(data[id]) / 4)}
		spool, e := SpoolSelectedPCM(ctx, DirectTools{ff, fp}, asset, ad, filepath.Join(dir, id+".raw"), 1<<20, int64(len(data[id])))
		if e != nil {
			t.Fatal(e)
		}
		spools[id] = spool
	}
	a, b := mixInterval("a", 0, 50, 5000), mixInterval("b", 2500, 33, 6200)
	a.GainMilliDB = 0
	a.PanPermille = 250
	a.FadeInSamples = 400
	a.FadeOutSamples = 300
	b.GainMilliDB = -3000
	b.PanPermille = -500
	b.FadeInSamples = 200
	b.FadeOutSamples = 400
	p := timeline2.Plan{SampleRate: 48000, Samples: 10001, Audio: []timeline2.AudioInterval{a, b}}
	var out, ref bytes.Buffer
	actual, e := MixPCM(ctx, p, func(c context.Context, v timeline2.AudioInterval) (io.ReadCloser, error) {
		return spools[v.AssetID].Slice(c, v)
	}, &out)
	if e != nil {
		t.Fatal(e)
	}
	expected, e := MixPCM(ctx, p, toneSlices(data), &ref)
	if e != nil || actual != expected || !bytes.Equal(out.Bytes(), ref.Bytes()) {
		t.Fatal("real decoded/edited PCM differs", e)
	}
	h := sha256.Sum256(out.Bytes())
	if actual.Samples != 10001 || actual.PeakActive != 2 || actual.SHA256 != hex.EncodeToString(h[:]) {
		t.Fatal(actual)
	}
	// Verify the source receipts remain unchanged and the final silent region
	// is present (not dropped while mixing overlapping originals).
	if !bytes.Equal(out.Bytes()[8700*4:], make([]byte, (10001-8700)*4)) {
		t.Fatal("output clock/silence differs")
	}
	t.Logf("actual verified two-source PCM: %d pairs, %d simultaneous layers, %d contributions, peak L/R %d/%d, SHA256 %s", actual.Samples, actual.PeakActive, actual.Contributions, actual.PeakLeft, actual.PeakRight, actual.SHA256)
}

// Generates bounded synthetic, constant PCM without preallocating media or
// writing a potentially large file. This exercises actual long clock handling.
type constantReader struct {
	left int64
	max  *int
}

func (r *constantReader) Read(p []byte) (int, error) {
	*r.max = max(*r.max, len(p))
	if r.left <= 0 {
		return 0, io.EOF
	}
	n := int(min(int64(len(p)), r.left))
	for i := range p[:n] {
		p[i] = byte(1 + i%2)
	}
	r.left -= int64(n)
	return n, nil
}
func (*constantReader) Close() error { return nil }
func TestMixBoundedMultiTrackMinuteAndHoursAdmission(t *testing.T) {
	if testing.Short() {
		t.Skip("long bounded mix proof")
	}
	n := int64(60 * 48000)
	p := timeline2.Plan{SampleRate: 48000, Samples: n, Audio: []timeline2.AudioInterval{}}
	for i := 0; i < 4; i++ {
		a := mixInterval(fmt.Sprint(i), 0, 0, n)
		a.GainMilliDB = -3000
		a.FadeInSamples = 48000
		a.FadeOutSamples = 48000
		p.Audio = append(p.Audio, a)
	}
	maxRead, opens := 0, 0
	ev, e := MixPCM(context.Background(), p, func(_ context.Context, a timeline2.AudioInterval) (io.ReadCloser, error) {
		opens++
		return &constantReader{(a.SourceEndSample - a.SourceStartSample) * 4, &maxRead}, nil
	}, io.Discard)
	if e != nil || ev.Samples != n || ev.Contributions != 4*n || ev.PeakActive != 4 || opens != 4 || maxRead != mixBlockSamples*4 {
		t.Fatalf("long mix %+v reads %d, opened %d: %v", ev, maxRead, opens, e)
	}
	t.Logf("one minute x four tracks: %d mixed sample pairs, %d input contributions, max read %d bytes; SHA256 %s", ev.Samples, ev.Contributions, maxRead, ev.SHA256)
	p.Samples = timeline2.MaxSamples
	for i := range p.Audio {
		p.Audio[i].SourceEndSample = p.Samples
		p.Audio[i].OutputEndSample = p.Samples
	}
	if a, e := AdmitMixPCM(p); e != nil || a.Contributions != MaxMixContributions || a.PeakActive != 4 {
		t.Fatal("4h plan admission boundary", a, e)
	}
	p.Audio = append(p.Audio, p.Audio[0])
	if _, e := AdmitMixPCM(p); e == nil {
		t.Fatal("admitted excessive four-hour contribution workload")
	}
}
