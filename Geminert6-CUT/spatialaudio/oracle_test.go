package spatialaudio

import (
	"math"
	"testing"
)

// Independent continuous double-precision oracle, with no shared coefficients,
// pose, rounding, or delay-lookup code. A smooth 2-tone calibration pulse and
// a grid of poses expose wrong sign, distance, fractional timing and coloration.
func TestPhysicalCueOracle(t *testing.T) {
	const n = 2048
	in := make([]int16, n)
	for i := range in {
		// Slow ramp gives the signal starting samples a defined quiet history.
		env := math.Min(1, float64(i)/128)
		in[i] = int16(math.Round(env * (13000*math.Sin(2*math.Pi*430*float64(i)/48000) + 2900*math.Cos(2*math.Pi*1270*float64(i)/48000))))
	}
	maxDiff := 0
	checks := 0
	for _, a := range []int{-179500, -137125, -90000, -72125, -30000, -125, 0, 45000, 89777, 125721, 180000} {
		for _, e := range []int{-90000, -45678, -1250, 0, 23789, 90000} {
			for _, dist := range []int{1000, 2111, 12000} {
				out := mono(t, in, fixed(a, e, dist))
				az, el := float64(a)*math.Pi/180000, float64(e)*math.Pi/180000
				side, fr, u := math.Sin(az)*math.Cos(el), math.Cos(az)*math.Cos(el), math.Sin(el)
				for ear, tw := range []float64{-side, side} {
					nr, far := math.Max(tw, 0), math.Max(-tw, 0)
					delay := 32 * far
					lo := int(math.Floor(delay))
					f := delay - float64(lo)
					g := (1/math.Sqrt2 + 0.24*nr - 0.35*far) * 1000 / float64(dist)
					shade := 0.125*math.Max(-fr, 0) + 0.10*math.Max(-u, 0) + 0.035*math.Max(u, 0) + 0.25*far
					s := func(j int) float64 {
						if j < 0 {
							return 0
						}
						return float64(in[j])
					}
					for i := 0; i < n; i += 3 {
						now := (1-f)*s(i-lo) + f*s(i-lo-1)
						prev := (1-f)*s(i-lo-1) + f*s(i-lo-2)
						want := int(math.Round(g * ((1-shade)*now + shade*prev)))
						d := int(out[2*i+ear]) - want
						if d < 0 {
							d = -d
						}
						maxDiff = max(maxDiff, d)
						checks++
						if d > 3 {
							t.Fatalf("oracle delta %d at %d (%d/%d/%d), ear %d, expected %d, got %d", d, i, a, e, dist, ear, want, out[2*i+ear])
						}
					}
				}
			}
		}
	}
	t.Logf("%d independent PCM comparisons across 198 poses; max deviation %d int16 units", checks, maxDiff)
}
func TestFourHourBoundarySeekAndExactTail(t *testing.T) {
	keys := []Keyframe{{0, Position{-91000, -18000, 4000}}, {MaxSamples - 2, Position{90000, 0, 1000}}}
	hist := make([]int16, HistorySamples)
	hist[len(hist)-32] = 16000
	r, e := NewAt(MaxSamples, keys, MaxSamples-2, hist)
	if e != nil {
		t.Fatal(e)
	}
	two := make([]int16, 4)
	if e = r.ProcessMono(two, []int16{0, 16000}); e != nil {
		t.Fatal(e)
	}
	if two[0] != 4285 || two[2] != 1428 || two[1] != 0 || two[3] != 15154 {
		t.Fatalf("boundary seek output %v", two)
	}
	if e = r.Finish(); e != nil {
		t.Fatal(e)
	}
	sentinel := []int16{43, 37}
	if e = r.ProcessMono(sentinel, []int16{0}); e == nil || sentinel[0] != 43 || sentinel[1] != 37 {
		t.Fatal("tail leaked beyond selected duration")
	}
}
