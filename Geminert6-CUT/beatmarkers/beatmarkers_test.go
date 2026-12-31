package beatmarkers

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"reflect"
	"testing"
)

type stimulus struct {
	n, at     int64
	pulses    []int64
	next      int
	noise     int
	phase     uint32
	steady    bool
	anti      bool
	maxRead   int
	readLimit int
}

func (s *stimulus) Read(p []byte) (int, error) {
	s.maxRead = max(s.maxRead, len(p))
	if s.readLimit > 0 {
		p = p[:min(len(p), s.readLimit)]
	}
	// use complete frames except deliberate short readers below.
	if s.at == s.n {
		return 0, io.EOF
	}
	n := min(int64(len(p)/4), s.n-s.at)
	if n == 0 {
		return 0, io.ErrShortBuffer
	}
	for i := int64(0); i < n; i++ {
		at := s.at + i
		for s.next < len(s.pulses) && at > s.pulses[s.next]+65 {
			s.next++
		}
		s.phase ^= s.phase << 13
		s.phase ^= s.phase >> 17
		s.phase ^= s.phase << 5
		x := 0
		if s.noise > 0 {
			x = int(s.phase%uint32(2*s.noise+1)) - s.noise
		}
		if s.steady {
			// Continuous low/mid frequency test tones as background; no
			// composition, song, sample library, or recorded content.
			x += int(1800*math.Sin(2*math.Pi*89*float64(at)/SampleRate) + 900*math.Sin(2*math.Pi*377*float64(at)/SampleRate))
		}
		if s.next < len(s.pulses) && at >= s.pulses[s.next] {
			age := at - s.pulses[s.next]
			a := int(18000 * (66 - age) / 66)
			if age%2 != 0 {
				a = -a / 4
			}
			x += a
		}
		y := x
		if s.anti {
			y = -x
		}
		binary.LittleEndian.PutUint16(p[4*i:], uint16(int16(x)))
		binary.LittleEndian.PutUint16(p[4*i+2:], uint16(int16(y)))
	}
	s.at += n
	return int(n) * 4, nil
}
func regular(start, step int64, n int) []int64 {
	out := make([]int64, n)
	for i := range out {
		out[i] = start + int64(i)*step
	}
	return out
}
func run(t *testing.T, s *stimulus, o Options) Result {
	t.Helper()
	r, e := Analyze(context.Background(), s, s.n, o)
	if e != nil {
		t.Fatal(e)
	}
	if r.Samples != s.n || s.at != s.n || r.Model != ModelID || s.maxRead > ReadBlockSamples*4 {
		t.Fatal("inexact clock/read budget")
	}
	for i, m := range r.Markers {
		if m.Sample < 0 || m.Sample >= r.Samples || m.ConfidencePermille < 1 || m.ConfidencePermille > 1000 || i > 0 && m.Sample <= r.Markers[i-1].Sample {
			t.Fatal("invalid markers")
		}
	}
	return r
}
func nearPulses(t *testing.T, got []Marker, want []int64, tol int64) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("marker count %d != %d: %v", len(got), len(want), got)
	}
	for i, m := range got {
		if abs(m.Sample-want[i]) > tol {
			t.Errorf("marker %d at %d, target %d", i, m.Sample, want[i])
		}
	}
}
func TestSilenceNoTempo(t *testing.T) {
	r := run(t, &stimulus{n: SampleRate * 4, phase: 3}, Options{})
	if len(r.Markers) != 0 || r.Tempo != nil || r.Truncated {
		t.Fatalf("silence marked: %+v", r)
	}
}
func TestOppositePhaseExactClicks120(t *testing.T) {
	p := regular(13703, 24000, 20)
	r := run(t, &stimulus{n: p[len(p)-1] + SampleRate, pulses: p, anti: true, phase: 3}, Options{})
	nearPulses(t, r.Markers, p, 1)
	if r.Tempo == nil || abs(int64(r.Tempo.MilliBPM)-120000) > 10 || r.Tempo.SupportIntervals != 19 {
		t.Fatalf("tempo %+v", r.Tempo)
	}
	t.Logf("20 anti-phase impulses matched within one sample (tempo %.3f candidate BPM)", float64(r.Tempo.MilliBPM)/1000)
}
func TestNoiseBedAndLayeredTone(t *testing.T) {
	p := regular(48000+191, 32000, 14)
	no := run(t, &stimulus{n: p[len(p)-1] + SampleRate, noise: 650, steady: true, phase: 912345}, Options{})
	for _, m := range no.Markers {
		if m.Sample > SampleRate/10 {
			t.Fatalf("steady background false onset: %v", m)
		}
	}
	r := run(t, &stimulus{n: p[len(p)-1] + SampleRate, pulses: p, noise: 650, steady: true, phase: 912345}, Options{})
	good := []Marker{}
	for _, m := range r.Markers {
		if m.Sample > SampleRate/10 {
			good = append(good, m)
		}
	}
	nearPulses(t, good, p, 3)
	if r.Tempo == nil || abs(int64(r.Tempo.MilliBPM)-90000) > 10 {
		t.Fatalf("90 BPM layered tempo %+v, marks %v", r.Tempo, r.Markers)
	}
	t.Logf("14 attacks over continuous synthetic tone and seeded noise within three samples")
}
func TestVariableTempoNoInventedGrid(t *testing.T) {
	p := append(regular(12347, 32000, 12), regular(12347+32000*12, 20000, 12)...)
	r := run(t, &stimulus{n: p[len(p)-1] + SampleRate, pulses: p, phase: 1}, Options{})
	nearPulses(t, r.Markers, p, 1)
	if r.Tempo != nil {
		t.Fatalf("tempo change incorrectly labeled a single grid: %+v", r.Tempo)
	}
}
func TestBudgetAndSparseTempo(t *testing.T) {
	p := regular(24000, 24000, 15)
	r := run(t, &stimulus{n: 420000, pulses: p, phase: 1}, Options{MaxMarkers: 3})
	nearPulses(t, r.Markers, p[:3], 1)
	if !r.Truncated || r.Tempo != nil {
		t.Fatal("budget did not flag incomplete candidates")
	}
	r = run(t, &stimulus{n: 160000, pulses: p[:3], phase: 1}, Options{})
	nearPulses(t, r.Markers, p[:3], 1)
	if r.Tempo != nil || r.Truncated {
		t.Fatal("invented tempo from three clicks")
	}
}

type oddReader struct {
	r     *bytes.Reader
	max   int
	limit int
}

func (o *oddReader) Read(p []byte) (int, error) {
	o.max = max(o.max, len(p))
	return o.r.Read(p[:min(o.limit, len(p))])
}
func TestChunkInvarianceAndLastPartial(t *testing.T) {
	const n = 48000*2 + 137
	p := []int64{333, 24003, n - 2}
	s := &stimulus{n: n, pulses: p, phase: 1}
	raw, e := io.ReadAll(s)
	if e != nil {
		t.Fatal(e)
	}
	a, e := Analyze(context.Background(), bytes.NewReader(raw), n, Options{})
	if e != nil {
		t.Fatal(e)
	}
	b, e := Analyze(context.Background(), &oddReader{r: bytes.NewReader(raw), limit: 3}, n, Options{})
	if e != nil {
		t.Fatal(e)
	}
	if !reflect.DeepEqual(a, b) {
		t.Fatal("odd read boundary changed onset output")
	}
	nearPulses(t, a.Markers, p, 1)
}

type noProgress struct{}

func (noProgress) Read([]byte) (int, error) { return 0, nil }

type exactEOF struct{ data []byte }

func (r *exactEOF) Read(p []byte) (int, error) {
	n := copy(p, r.data)
	r.data = r.data[n:]
	if len(r.data) == 0 {
		return n, io.EOF
	}
	return n, nil
}
func TestMalformedInputAtomic(t *testing.T) {
	ctx := context.Background()
	for _, tc := range []struct {
		raw []byte
		n   int64
	}{{make([]byte, 3), 1}, {make([]byte, 5), 1}, {make([]byte, 4), 2}, {make([]byte, 8), 1}, {make([]byte, 4), MaxSamples + 1}, {make([]byte, 4), 0}} {
		if r, e := Analyze(ctx, bytes.NewReader(tc.raw), tc.n, Options{}); e == nil || !reflect.DeepEqual(r, Result{}) {
			t.Fatalf("bad length %d/%d", len(tc.raw), tc.n)
		}
	}
	for _, o := range []Options{{SensitivityPermille: 99}, {SensitivityPermille: 1001}, {MaxMarkers: MaxMarkers + 1}, {MinSeparationSamples: 1}, {MinSeparationSamples: 48001}} {
		if r, e := Analyze(ctx, bytes.NewReader(make([]byte, 4)), 1, o); e == nil || !reflect.DeepEqual(r, Result{}) {
			t.Fatalf("bad options %v", o)
		}
	}
	if r, e := Analyze(ctx, noProgress{}, 1, Options{}); e != io.ErrNoProgress || !reflect.DeepEqual(r, Result{}) {
		t.Fatal("no-progress reader")
	}
	c, cancel := context.WithCancel(ctx)
	cancel()
	if r, e := Analyze(c, bytes.NewReader(make([]byte, 4)), 1, Options{}); !errors.Is(e, context.Canceled) || !reflect.DeepEqual(r, Result{}) {
		t.Fatal("cancel returned partial result")
	}
	r, e := Analyze(ctx, &exactEOF{make([]byte, 4)}, 1, Options{})
	if e != nil || r.Samples != 1 || len(r.Markers) != 0 {
		t.Fatalf("valid exact-length EOF: %v %v", r, e)
	}
}
func TestOneMinuteWorkAndDigest(t *testing.T) {
	if testing.Short() {
		t.Skip("actual minute PCM")
	}
	const n = 60 * SampleRate
	p := regular(24001, 24000, 118)
	s := &stimulus{n: n, pulses: p, noise: 100, phase: 1234}
	r := run(t, s, Options{})
	actual := r.Markers
	if len(actual) > 0 && actual[0].Sample < SampleRate/10 {
		actual = actual[1:]
	}
	nearPulses(t, actual, p, 2)
	raw, e := json.Marshal(r)
	if e != nil {
		t.Fatal(e)
	}
	h := fmt.Sprintf("%x", sha256.Sum256(raw))
	if h != "f0cf9ce7643ff24a07df8a095b9793188b65d28a6cbf115a70e75a49ea018eda" {
		t.Fatalf("minute analysis fingerprint changed: %s", h)
	}
	t.Logf("%d actual stereo samples, max reader buffer %d bytes, %d markers, evidence SHA256 %s", s.at, s.maxRead, len(r.Markers), h)
}

// Quasi-four-hour source is generated on demand in a block; never allocates
// a four-hour slice or creates a fixture file.
type longImpulse struct {
	pos, end int64
	maxRead  int
}

func (s *longImpulse) Read(p []byte) (int, error) {
	s.maxRead = max(s.maxRead, len(p))
	n := min(s.end-s.pos, int64(len(p)/4))
	if n == 0 {
		return 0, io.EOF
	}
	p = p[:n*4]
	clear(p)
	first := s.pos + ((SampleRate - s.pos%SampleRate) % SampleRate)
	if first == 0 {
		first = SampleRate
	}
	for at := first; at < s.pos+n; at += SampleRate {
		j := (at - s.pos) * 4
		binary.LittleEndian.PutUint16(p[j:], uint16(24000))
		binary.LittleEndian.PutUint16(p[j+2:], uint16(24000))
	}
	s.pos += n
	return len(p), nil
}
func TestFourHourStreamingQualification(t *testing.T) {
	if os.Getenv("CUT_TEST_LONG_BEATS") != "1" {
		t.Skip("set CUT_TEST_LONG_BEATS=1 for real four-hour PCM streaming")
	}
	s := &longImpulse{end: MaxSamples}
	r, e := Analyze(context.Background(), s, MaxSamples, Options{})
	if e != nil {
		t.Fatal(e)
	}
	if s.pos != MaxSamples || r.Samples != MaxSamples || s.maxRead > ReadBlockSamples*4 || len(r.Markers) != 14399 || r.Truncated || r.Tempo == nil || r.Tempo.MilliBPM != 60000 {
		t.Fatalf("four-hour evidence mismatch: samples=%d/%d, markers=%d, read=%d, tempo=%v", s.pos, r.Samples, len(r.Markers), s.maxRead, r.Tempo)
	}
	for i, m := range r.Markers {
		if m.Sample != int64(i+1)*SampleRate {
			t.Fatalf("marker %d sample %d", i, m.Sample)
		}
	}
	t.Logf("four-hour actual input: %d stereo pairs, %d PCM bytes, %d markers exact and 60 BPM, max read %d bytes", r.Samples, r.Samples*4, len(r.Markers), s.maxRead)
}

func TestRefractoryOptionsAndMidreadCancel(t *testing.T) {
	p := []int64{1001, 1001 + 960, 1001 + 4800, 1001 + 24000}
	r := run(t, &stimulus{n: 48000, pulses: p, phase: 3}, Options{MinSeparationSamples: 4800})
	nearPulses(t, r.Markers, []int64{p[0], p[2], p[3]}, 1)
	ctx, cancel := context.WithCancel(context.Background())
	source := &cancelReader{r: &stimulus{n: 100000, phase: 1}, cancel: cancel, at: 3}
	res, e := Analyze(ctx, source, 100000, Options{})
	if !errors.Is(e, context.Canceled) || !reflect.DeepEqual(res, Result{}) || source.reads != 3 {
		t.Fatalf("mid-read cancellation result=%+v reads=%d error=%v", res, source.reads, e)
	}
}

type cancelReader struct {
	r         io.Reader
	cancel    context.CancelFunc
	at, reads int
}

func (s *cancelReader) Read(p []byte) (int, error) {
	s.reads++
	if s.reads == s.at {
		s.cancel()
	}
	return s.r.Read(p)
}
func BenchmarkMinutePCM(b *testing.B) {
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		s := &longImpulse{end: 60 * SampleRate}
		r, e := Analyze(context.Background(), s, s.end, Options{})
		if e != nil || len(r.Markers) != 59 {
			b.Fatalf("minute evidence %v count %d", e, len(r.Markers))
		}
	}
}
