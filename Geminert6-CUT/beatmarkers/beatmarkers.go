// Package beatmarkers analyzes local, already-decoded PCM for discussion-worthy
// onset candidates. It does not identify music, access remote media, or imply
// that every onset is a musical beat.
package beatmarkers

import (
	"context"
	"encoding/binary"
	"errors"
	"io"
	"math/bits"
	"sort"
)

const (
	ModelID                 = "cut-onset-analytic-v1"
	SampleRate              = 48000
	MaxSamples        int64 = 4 * 60 * 60 * SampleRate
	WindowSamples           = 480
	ReadBlockSamples        = WindowSamples * 8
	DefaultMaxMarkers       = 20000
	MaxMarkers              = 100000
)

// Options uses zero for defaults. SensitivityPermille ranges from 100 (only
// strong attacks) to 1000 (more candidates); default 600.
// MinSeparationSamples is an exact sample-grid refractory interval, default
// 4800 (100 ms), allowed 2880..48000 (60..1000 ms).
type Options struct {
	SensitivityPermille  int   `json:"sensitivityPermille"`
	MinSeparationSamples int64 `json:"minSeparationSamples"`
	MaxMarkers           int   `json:"maxMarkers"`
}

func (o Options) normalized() (Options, error) {
	if o.SensitivityPermille == 0 {
		o.SensitivityPermille = 600
	}
	if o.MinSeparationSamples == 0 {
		o.MinSeparationSamples = 4800
	}
	if o.MaxMarkers == 0 {
		o.MaxMarkers = DefaultMaxMarkers
	}
	if o.SensitivityPermille < 100 || o.SensitivityPermille > 1000 || o.MinSeparationSamples < 2880 || o.MinSeparationSamples > 48000 || o.MaxMarkers < 1 || o.MaxMarkers > MaxMarkers {
		return Options{}, errors.New("beatmarkers: options outside admitted sensitivity, separation or count")
	}
	return o, nil
}

type Marker struct {
	Sample             int64 `json:"sample"`
	ConfidencePermille int   `json:"confidencePermille"`
}
type TempoEstimate struct {
	MilliBPM           int `json:"milliBpm"`
	ConfidencePermille int `json:"confidencePermille"`
	SupportIntervals   int `json:"supportIntervals"`
	TotalIntervals     int `json:"totalIntervals"`
}
type Result struct {
	Model   string   `json:"model"`
	Samples int64    `json:"samples"`
	Markers []Marker `json:"markers"`
	// Truncated means more qualified candidates existed after reaching the
	// marker budget. All requested samples have still been analyzed.
	Truncated bool `json:"truncated"`
	// Tempo is a conservative single-period estimate, not a beat grid.
	Tempo *TempoEstimate `json:"tempo,omitempty"`
}

func abs(v int64) int64 {
	if v < 0 {
		return -v
	}
	return v
}
func isqrt(v uint64) uint64 {
	if v == 0 {
		return 0
	}
	// Integer Newton iteration; stops at floor(sqrt(v)).
	x := uint64(1) << ((bits.Len64(v) + 1) / 2)
	for {
		y := (x + v/x) / 2
		if y >= x {
			return x
		}
		x = y
	}
}

type filter struct{ fast, slow, last int64 }

func (f *filter) process(x int64) ([3]int64, int64) {
	// Q8 states retain quiet DC and avoid first-order integer stagnation.
	f.fast += (x*256 - f.fast) / 8
	f.slow += (x*256 - f.slow) / 64
	y := [3]int64{f.slow / 256, (f.fast - f.slow) / 256, x - f.fast/256}
	s := abs(x - f.last)
	f.last = x
	return y, s
}

type window struct {
	count  int64
	sum    [3]uint64
	peak   int64
	peakAt int64
}

func (w *window) add(l, r [3]int64, slope, at int64) {
	for b := range w.sum {
		w.sum[b] += uint64(l[b]*l[b] + r[b]*r[b])
	}
	if slope > w.peak {
		w.peak = slope
		w.peakAt = at
	}
	w.count++
}

type detector struct {
	opts              Options
	channels          [2]filter
	win               window
	recent            [4][3]int64
	recentAt          int
	avg               [3]int64 // Q8 slowly moving amplitude
	prevPeak, avgPeak int64
	pending           *Marker
	result            Result
}

func (d *detector) append(m Marker) {
	if len(d.result.Markers) >= d.opts.MaxMarkers {
		d.result.Truncated = true
		return
	}
	d.result.Markers = append(d.result.Markers, m)
}
func (d *detector) addCandidate(at int64, confidence int) {
	m := Marker{Sample: at, ConfidencePermille: confidence}
	if d.pending == nil {
		d.pending = &m
		return
	}
	if at-d.pending.Sample < d.opts.MinSeparationSamples {
		// Do not let the trailing half of one broad attack continually move
		// its timestamp. Only a materially stronger nearby event wins.
		if confidence > d.pending.ConfidencePermille+80 {
			if n := len(d.result.Markers); n == 0 || at-d.result.Markers[n-1].Sample >= d.opts.MinSeparationSamples {
				*d.pending = m
			}
		}
		return
	}
	d.append(*d.pending)
	*d.pending = m
}
func (d *detector) finishWindow() {
	w := d.win
	if w.count == 0 {
		return
	}
	sens := int64(d.opts.SensitivityPermille)
	// Ratios are in per-mille units. Readily visible increases, not absolute
	// loudness, earn a candidate. The slow baselines keep steady noise muted.
	growth := int64(550) - sens*3/10 // 520..250
	floor := int64(40) - sens/50     // 38..20 PCM16 units
	var strength int64
	for b := range w.sum {
		// Normalize even the terminal partial window by the full window
		// size. A short steady-state tail cannot inflate RMS into an
		// attack; true abrupt tail transients still have the slope test.
		amp := int64(isqrt(w.sum[b] / uint64(2*WindowSamples)))
		avg := d.avg[b] / 256
		// Compare with the strongest of the preceding 40 ms of this band.
		// This avoids mistaking the phase-dependent RMS of a steady bass
		// signal for a fresh attack; a quiet gap still resets promptly.
		prior := int64(0)
		for _, v := range d.recent {
			prior = max(prior, v[b])
		}
		rise := amp - prior
		if amp >= max(2*floor, avg+max(floor/2, avg/4)) && rise >= max(floor, prior*growth/1000) && rise >= avg/6 {
			ratio := rise * 1000 / (prior + avg/2 + 2*floor)
			strength = max(strength, ratio)
		}
		d.recent[d.recentAt][b] = amp
		d.avg[b] += (amp*256 - d.avg[b]) / 24
	}
	// A very short transient may contribute little window RMS but emerges
	// as a peak of first difference. Require growth over both the previous
	// and running typical peak, plus an absolute threshold.
	avgPeak := d.avgPeak / 256
	if w.peak >= max(256, avgPeak*3) && w.peak-d.prevPeak >= max(128, d.prevPeak) && w.peak >= d.prevPeak+3*floor {
		ratio := (w.peak - d.prevPeak) * 1000 / (max(d.prevPeak, avgPeak) + 256)
		strength = max(strength, ratio)
	}
	d.recentAt = (d.recentAt + 1) % len(d.recent)
	d.prevPeak = w.peak
	d.avgPeak += (w.peak*256 - d.avgPeak) / 24
	if strength >= growth/2 {
		// This is an attack-strength indicator on a declared scale, not a
		// probability or a claim of exact synchronization confidence.
		confidence := int(min(int64(1000), 250+strength*3/5))
		d.addCandidate(w.peakAt, confidence)
	}
	d.win = window{}
}
func (d *detector) frame(l, r int64, at int64) {
	bl, sl := d.channels[0].process(l)
	br, sr := d.channels[1].process(r)
	if d.win.count == 0 {
		d.win.peakAt = at
	}
	d.win.add(bl, br, max(sl, sr), at)
	if d.win.count == WindowSamples {
		d.finishWindow()
	}
}

func boundedRead(ctx context.Context, r io.Reader, b []byte) (bool, error) {
	for len(b) > 0 {
		if e := ctx.Err(); e != nil {
			return false, e
		}
		n, e := r.Read(b)
		if n < 0 || n > len(b) {
			return false, errors.New("beatmarkers: invalid reader count")
		}
		b = b[n:]
		if e != nil {
			if e == io.EOF {
				if len(b) == 0 {
					return true, nil
				}
				return false, io.ErrUnexpectedEOF
			}
			return false, e
		}
		if n == 0 {
			return false, io.ErrNoProgress
		}
	}
	return false, nil
}

// Analyze accepts exactly samples interleaved little-endian signed 16-bit
// stereo sample pairs at 48 kHz. r must be a finite selected-source reader;
// success requires EOF immediately after the declared selection. Failure
// returns a zero result, never partial markers intended for committing. Time
// and memory are bounded by MaxSamples, the read block, and MaxMarkers. The
// marker timestamp is the actual strongest slope sample within the detected
// window (an approximate onset location; not the exact first acoustic onset).
func Analyze(ctx context.Context, r io.Reader, samples int64, opts Options) (Result, error) {
	if ctx == nil || r == nil || samples < 1 || samples > MaxSamples {
		return Result{}, errors.New("beatmarkers: bounded 48 kHz stereo selection required")
	}
	o, e := opts.normalized()
	if e != nil {
		return Result{}, e
	}
	d := detector{opts: o, result: Result{Model: ModelID, Samples: samples, Markers: make([]Marker, 0, min(o.MaxMarkers, 256))}}
	buf := make([]byte, ReadBlockSamples*4)
	eof := false
	for at := int64(0); at < samples; {
		n := min(samples-at, int64(ReadBlockSamples))
		b := buf[:4*n]
		eof, e = boundedRead(ctx, r, b)
		if e != nil {
			return Result{}, e
		}
		for i := int64(0); i < n; i++ {
			j := i * 4
			l := int64(int16(binary.LittleEndian.Uint16(b[j:])))
			rr := int64(int16(binary.LittleEndian.Uint16(b[j+2:])))
			d.frame(l, rr, at+i)
		}
		at += n
		if eof && at != samples {
			return Result{}, io.ErrUnexpectedEOF
		}
	}
	if e := ctx.Err(); e != nil {
		return Result{}, e
	}
	if !eof {
		var extra [1]byte
		n, e := r.Read(extra[:])
		if n != 0 {
			return Result{}, errors.New("beatmarkers: selected PCM contains unexpected trailing bytes")
		}
		if e != io.EOF {
			if e != nil {
				return Result{}, e
			}
			return Result{}, io.ErrNoProgress
		}
	}
	d.finishWindow()
	if d.pending != nil {
		d.append(*d.pending)
	}
	if !d.result.Truncated {
		d.result.Tempo = estimateTempo(d.result.Markers)
	}
	if e := ctx.Err(); e != nil {
		return Result{}, e
	}
	return d.result, nil
}

func estimateTempo(markers []Marker) *TempoEstimate {
	// Only a sustained sequence of adjacent periodic onset candidates earns
	// a tempo. No double/half-time assumption and no grid inferred for silence,
	// sparse events, rhythmic subdivisions, or materially variable intervals.
	if len(markers) < 7 {
		return nil
	}
	gaps := make([]int64, len(markers)-1)
	for i := range gaps {
		gaps[i] = markers[i+1].Sample - markers[i].Sample
	}
	sort.Slice(gaps, func(i, j int) bool { return gaps[i] < gaps[j] })
	p := gaps[len(gaps)/2]
	if p < 13091 || p > 57600 {
		return nil
	} // ~220..50 BPM
	tol := max(int64(WindowSamples), p/20)
	supported := 0
	var sum, delta int64
	for _, g := range gaps {
		if abs(g-p) <= tol {
			supported++
			sum += g
			delta += abs(g - p)
		}
	}
	if supported < 6 || supported*100 < len(gaps)*85 {
		return nil
	}
	// Require sustained evidence across both halves too; a later divergent
	// section is more useful as explicit manually adjusted markers than an
	// invented global BPM.
	mid := len(gaps) / 2
	a, b := 0, 0
	for i := 0; i < len(gaps); i++ {
		if abs(markers[i+1].Sample-markers[i].Sample-p) <= tol {
			if i < mid {
				a++
			} else {
				b++
			}
		}
	}
	if a*100 < mid*80 || b*100 < (len(gaps)-mid)*80 {
		return nil
	}
	// Re-estimate the average supported interval and round the resulting
	// BPM to thousandths. Mean error and supporting vote count both matter.
	milli := (int64(60*SampleRate*1000)*int64(supported) + sum/2) / sum
	quality := int64(supported*1000/len(gaps)) - delta*250/(int64(supported)*tol)
	if quality < 700 {
		return nil
	}
	return &TempoEstimate{MilliBPM: int(milli), ConfidencePermille: int(quality), SupportIntervals: supported, TotalIntervals: len(gaps)}
}
