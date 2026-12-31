package spatialaudio

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"math"
	"reflect"
	"testing"
)

func fixed(a, e, d int) []Keyframe { return []Keyframe{{0, Position{a, e, d}}} }
func mono(t *testing.T, src []int16, keys []Keyframe) []int16 {
	t.Helper()
	r, e := New(int64(len(src)), keys)
	if e != nil {
		t.Fatal(e)
	}
	out := make([]int16, 2*len(src))
	if e = r.ProcessMono(out, src); e != nil {
		t.Fatal(e)
	}
	if e = r.Finish(); e != nil {
		t.Fatal(e)
	}
	return out
}
func closeInt(a, b, tolerance int) bool { return a >= b-tolerance && a <= b+tolerance }

func TestImpulseDirectionGainDelay(t *testing.T) {
	in := make([]int16, 96)
	in[0] = 16000
	front := mono(t, in, fixed(0, 0, 1000))
	if !closeInt(int(front[0]), 11314, 1) || front[0] != front[1] {
		t.Fatalf("front %v", front[:2])
	}
	right := mono(t, in, fixed(90000, 0, 1000))
	left := mono(t, in, fixed(-90000, 0, 1000))
	// This prediction uses the public signal model rather than internal
	// coefficients or feeding the implementation's output back as a reference.
	for i := range in {
		if right[2*i] != left[2*i+1] || right[2*i+1] != left[2*i] {
			t.Fatalf("mirror at %d", i)
		}
		l, rr := int(right[2*i]), int(right[2*i+1])
		if i == 0 {
			if !closeInt(rr, 15154, 2) || l != 0 {
				t.Fatalf("near: %d %d", l, rr)
			}
			continue
		}
		if i == 32 {
			if !closeInt(l, 4285, 2) || rr != 0 {
				t.Fatalf("far1: %d %d", l, rr)
			}
			continue
		}
		if i == 33 {
			if !closeInt(l, 1428, 2) || rr != 0 {
				t.Fatalf("far2: %d %d", l, rr)
			}
			continue
		}
		if l != 0 || rr != 0 {
			t.Fatalf("spurious output at sample %d", i)
		}
	}
	nearRight := mono(t, in, fixed(15000, 0, 1000))
	if nearRight[16] == 0 || nearRight[18] == 0 || nearRight[20] == 0 || nearRight[14] != 0 {
		t.Fatal("fractional far-ear delay / filtering not visible at 15 degrees")
	}
	t.Logf("right-side impulse peak R@0=%d; L@32=%d, L@33=%d; front L=R=%d", right[1], right[64], right[66], front[0])
}

func TestDistanceAndDirectionTimbre(t *testing.T) {
	in := make([]int16, 1000)
	for i := range in {
		in[i] = 10000
		if i%2 == 1 {
			in[i] = -in[i]
		}
	}
	nearby := mono(t, in, fixed(43111, 23000, 1000))
	far := mono(t, in, fixed(43111, 23000, 4000))
	for i := range far {
		if !closeInt(int(nearby[i]), 4*int(far[i]), 3) {
			t.Fatalf("inverse distance at %d", i)
		}
	}
	last := func(a, el int) int { return int(mono(t, in, fixed(a, el, 1000))[1800]) }
	f, above, below, rear := last(0, 0), last(0, 90000), last(0, -90000), last(180000, 0)
	if !(f > above && above > below && below > rear && rear > 0) {
		t.Fatalf("directional tonal cues: %v", []int{f, above, below, rear})
	}
}

func motion() []Keyframe {
	return []Keyframe{
		{0, Position{-90000, 0, 1000}}, {103, Position{-10000, -38000, 1725}}, {461, Position{55000, 35000, 1100}},
		{665, Position{90000, 0, 2357}}, {907, Position{164000, 17000, 1000}},
	}
}
func stimulus(n int) []int16 {
	a := make([]int16, n)
	s := uint32(17)
	for i := range a {
		s ^= s << 13
		s ^= s >> 17
		s ^= s << 5
		a[i] = int16(s >> 16)
	}
	return a
}
func TestSeekAndBlockInvariance(t *testing.T) {
	src := stimulus(2048)
	keys := motion()
	want := mono(t, src, keys)
	for _, start := range []int{0, 1, 31, 32, 33, 34, 35, 102, 103, 104, 401, 460, 461, 664, 665, 906, 907, 2047, 2048} {
		prior := src[max(0, start-HistorySamples):start]
		r, e := NewAt(int64(len(src)), keys, int64(start), prior)
		if e != nil {
			t.Fatal(e)
		}
		out := make([]int16, 2*(len(src)-start))
		at := start
		for at < len(src) {
			next := min(at+(at*5)%49+1, len(src))
			if e := r.ProcessMono(out[2*(at-start):2*(next-start)], src[at:next]); e != nil {
				t.Fatal(e)
			}
			at = next
		}
		if !reflect.DeepEqual(out, want[start*2:]) || r.Consumed() != int64(len(src)) || r.Finish() != nil {
			t.Fatalf("seek/chunk mismatch %d", start)
		}
	}
	// Caller can't mutate already-compiled automation or inject a bad pose.
	r, e := New(int64(len(src)), keys)
	if e != nil {
		t.Fatal(e)
	}
	keys[0].Position.DistanceMM = 99999999
	out := make([]int16, 2*len(src))
	if r.ProcessMono(out, src) != nil || !reflect.DeepEqual(out, want) {
		t.Fatal("borrowed mutable keys")
	}
}

func TestStereoFoldAndClock(t *testing.T) {
	in := stimulus(4100)
	n := len(in) / 2
	src := make([]int16, n)
	pcm := make([]byte, 4*n)
	for i := range src {
		src[i] = int16((int32(in[2*i]) + int32(in[2*i+1])) / 2)
		binary.LittleEndian.PutUint16(pcm[4*i:], uint16(in[2*i]))
		binary.LittleEndian.PutUint16(pcm[4*i+2:], uint16(in[2*i+1]))
	}
	want := mono(t, src, motion())
	r, e := New(int64(n), motion())
	if e != nil {
		t.Fatal(e)
	}
	cursor := 0
	for cursor < n {
		next := min(n, cursor+29)
		if e := r.ProcessStereoLE(pcm[4*cursor : 4*next]); e != nil {
			t.Fatal(e)
		}
		cursor = next
	}
	for i, v := range want {
		if int16(binary.LittleEndian.Uint16(pcm[i*2:])) != v {
			t.Fatalf("stereo fold mismatch %d", i)
		}
	}
	if r.Finish() != nil {
		t.Fatal("clock incomplete")
	}
	r, e = New(2, fixed(0, 0, 1000))
	if e != nil {
		t.Fatal(e)
	}
	invalid := []byte{1, 2, 3, 4, 5}
	copyBefore := append([]byte(nil), invalid...)
	if r.ProcessStereoLE(invalid) == nil || !bytes.Equal(invalid, copyBefore) || r.Consumed() != 0 {
		t.Fatal("invalid block not atomic")
	}
	if r.ProcessMono([]int16{7, 8, 9}, []int16{1}) == nil || r.Consumed() != 0 || r.Finish() == nil {
		t.Fatal("invalid clock")
	}
	if r.ProcessStereoLE(make([]byte, 12)) == nil || r.Consumed() != 0 {
		t.Fatal("overrun")
	}
	anti := []byte{0x20, 0x4e, 0xe0, 0xb1, 0x20, 0x4e, 0xe0, 0xb1}
	if r.ProcessStereoLE(anti) != nil || !bytes.Equal(anti, make([]byte, 8)) || r.Finish() != nil {
		t.Fatal("anti-phase fold or exact sample count")
	}
}

func TestAutomationSymmetryAndHeadroom(t *testing.T) {
	src := make([]int16, 4096)
	for i := range src {
		if (i/43)%2 == 0 {
			src[i] = -32768
		} else {
			src[i] = 32767
		}
	}
	keys := motion()
	out := mono(t, src, keys)
	for i := range keys {
		keys[i].Position.AzimuthMilliDeg = -keys[i].Position.AzimuthMilliDeg
	}
	mirror := mono(t, src, keys)
	peak := 0
	for i := range src {
		if out[2*i] != mirror[2*i+1] || out[2*i+1] != mirror[2*i] {
			t.Fatalf("mirror at %d", i)
		}
		for _, v := range out[2*i : 2*i+2] {
			x := int(v)
			if x < 0 {
				x = -x
			}
			peak = max(peak, x)
			if x > 31036 {
				t.Fatalf("headroom at %d: %d", i, x)
			}
		}
	}
	if peak < 20000 {
		t.Fatalf("unexpected attenuation %d", peak)
	}
}
func TestZeroAllocProcessingAndValidation(t *testing.T) {
	r, e := New(MaxSamples, fixed(90000, 13000, 1400))
	if e != nil {
		t.Fatal(e)
	}
	b := make([]byte, 4*512)
	if a := testing.AllocsPerRun(100, func() {
		if e := r.ProcessStereoLE(b); e != nil {
			panic(e)
		}
	}); a != 0 {
		t.Fatalf("allocations per block: %v", a)
	}
	if r.Consumed() != 101*512 {
		t.Fatal("clock does not track true processed samples")
	}
	for _, p := range []Position{{-180001, 0, 1000}, {180001, 0, 1000}, {0, 90001, 1000}, {0, -90001, 1000}, {0, 0, 999}, {0, 0, 100001}} {
		if p.Validate() == nil {
			t.Fatalf("bad pose %v", p)
		}
	}
	for _, keys := range [][]Keyframe{nil, make([]Keyframe, MaxKeys+1), {{1, Front()}}, {{0, Front()}, {2, Front()}, {2, Front()}}, {{0, Front()}, {3, Front()}, {2, Front()}}, {{0, Front()}, {10, Front()}}} {
		if _, e = New(10, keys); e == nil {
			t.Fatalf("bad keys admitted %v", keys)
		}
	}
	for _, n := range []int64{0, -1, MaxSamples + 1, math.MaxInt64} {
		if _, e = New(n, fixed(0, 0, 1000)); e == nil {
			t.Fatalf("bad length %d", n)
		}
	}
	for _, tc := range []struct {
		at  int64
		pre int
	}{{5, 0}, {5, 4}, {5, 6}, {50, 30}, {-1, 0}, {101, 34}} {
		if _, e = NewAt(100, fixed(0, 0, 1000), tc.at, make([]int16, tc.pre)); e == nil {
			t.Fatal("bad preroll admitted")
		}
	}
	var zero Renderer
	if zero.ProcessMono(nil, nil) == nil || zero.Finish() == nil {
		t.Fatal("uninitialized renderer")
	}
}
func TestOneMinuteSyntheticSweep(t *testing.T) {
	if testing.Short() {
		t.Skip("actual one-minute deterministic sample render")
	}
	const n = 48000 * 60
	keys := []Keyframe{{0, Position{-90000, 0, 1000}}, {n / 3, Position{0, 55000, 1250}}, {n * 2 / 3, Position{90000, 0, 1000}}, {n - 1, Position{-179000, -40000, 12000}}}
	r, e := New(n, keys)
	if e != nil {
		t.Fatal(e)
	}
	const pairs = 997
	pcm := make([]byte, 4*pairs)
	h := sha256.New()
	var phase uint32
	for at := 0; at < n; {
		stop := min(n, at+pairs)
		b := pcm[:(stop-at)*4]
		// Synthetic fixed 440 Hz triangle probe, not recorded music.
		for i := 0; i < len(b); i += 4 {
			phase = (phase + 440) % 48000
			v := int32(phase)
			if v > 24000 {
				v = 48000 - v
			}
			v = v - 12000
			binary.LittleEndian.PutUint16(b[i:], uint16(int16(v)))
			binary.LittleEndian.PutUint16(b[i+2:], uint16(int16(v)))
		}
		if e = r.ProcessStereoLE(b); e != nil {
			t.Fatal(e)
		}
		h.Write(b)
		at = stop
	}
	if e = r.Finish(); e != nil {
		t.Fatal(e)
	}
	got := fmt.Sprintf("%x", h.Sum(nil))
	const golden = "ad8144672b57f634bdae7196570307adfad04cad028391818cc1f0020df20a8c"
	if got != golden {
		t.Fatalf("synthetic one-minute render changed: %s", got)
	}
	t.Logf("%d stereo pairs, one 3988-byte work block, SHA256 %s", r.Consumed(), got)
}
