package colorlut

import (
	"errors"
	"math/bits"
)

const fracOne = 1 << 16

type axis struct {
	i int
	f uint32
}

// Grade is an immutable, concurrent-safe evaluator for a single LUT at an
// intensity in thousandths. Construct one per clip setting, not per pixel.
type Grade struct {
	lut    *LUT
	amount int
	xy     [3][256]axis
	curve  [3][256]uint8 // the 1D result for every input byte, including mix.
}

// Grade prepares a deterministic trilinear RGB (or per-channel linear 1D)
// evaluator. Its input and output are full-range SDR RGB code values.
func (l *LUT) Grade(intensityPermille int) (*Grade, error) {
	if l == nil || l.info.Size < 2 || len(l.table) == 0 {
		return nil, errors.New("a parsed LUT is required")
	}
	if intensityPermille < 0 || intensityPermille > 1000 {
		return nil, errors.New("LUT intensity must be 0..1000")
	}
	gr := &Grade{lut: l, amount: intensityPermille}
	if intensityPermille == 0 {
		return gr, nil
	}
	for c := 0; c < 3; c++ {
		for x := 0; x < 256; x++ {
			num := int64(x)*one - int64(l.lo[c])*255
			den := (int64(l.hi[c]) - int64(l.lo[c])) * 255
			a := coord(num, den, l.info.Size)
			if len(l.shaper) != 0 {
				v := lerp(l.shaper[a.i], l.shaper[a.i+1], a.f)
				a = coord(int64(v), one, l.info.Size)
			}
			gr.xy[c][x] = a
			if l.info.Dimensions == 1 {
				grade := lerp(l.table[a.i][c], l.table[a.i+1][c], a.f)
				gr.curve[c][x] = gr.blend(uint8(x), grade)
			}
		}
	}
	return gr, nil
}
func coord(num, den int64, edge int) axis {
	if num <= 0 {
		return axis{}
	}
	if num >= den {
		return axis{edge - 2, fracOne}
	}
	// num and den can be ~8.6 billion (bounded +/-16 input domain);
	// a 65536-entry 1D ramp still cannot overflow this widened product.
	hi, lo := bits.Mul64(uint64(num), uint64(edge-1)*fracOne)
	lo, carry := bits.Add64(lo, uint64(den/2), 0)
	hi += carry
	q, _ := bits.Div64(hi, lo, uint64(den))
	if q >= uint64(edge-1)*fracOne {
		return axis{edge - 2, fracOne}
	}
	return axis{int(q >> 16), uint32(q & (fracOne - 1))}
}
func lerp(a, b int32, f uint32) int32 {
	return a + int32((int64(b-a)*int64(f)+(fracOne/2))>>16)
}
func (g *Grade) blend(src uint8, graded int32) uint8 {
	const den int64 = 1000 * one
	sum := int64(src)*int64(1000-g.amount)*one + int64(graded)*int64(g.amount)*255
	if sum <= 0 {
		return 0
	}
	if sum >= 255*den {
		return 255
	}
	return uint8((sum + den/2) / den)
}

// RGB8 maps a single pixel. A zero-value Grade is a transparent grade.
func (g *Grade) RGB8(r, bg, b uint8) (uint8, uint8, uint8) {
	if g == nil || g.amount == 0 {
		return r, bg, b
	}
	if g.lut.info.Dimensions == 1 {
		return g.curve[0][r], g.curve[1][bg], g.curve[2][b]
	}
	ar, ag, ab := g.xy[0][r], g.xy[1][bg], g.xy[2][b]
	n := g.lut.info.Size
	z := n * n
	i := ar.i + n*ag.i + z*ab.i
	t := g.lut.table
	a000, a100, a010, a110 := t[i], t[i+1], t[i+n], t[i+n+1]
	a001, a101, a011, a111 := t[i+z], t[i+z+1], t[i+z+n], t[i+z+n+1]
	var o rgb
	for k := 0; k < 3; k++ {
		low := lerp(lerp(a000[k], a100[k], ar.f), lerp(a010[k], a110[k], ar.f), ag.f)
		high := lerp(lerp(a001[k], a101[k], ar.f), lerp(a011[k], a111[k], ar.f), ag.f)
		o[k] = lerp(low, high, ab.f)
	}
	return g.blend(r, o[0]), g.blend(bg, o[1]), g.blend(b, o[2])
}

// ApplyRGB24 grades interleaved, tightly packed RGB triplets in place. A
// malformed buffer is rejected before any change. It never owns the buffer.
// Pass a row/slice to bound work or retain padding outside the slice.
func (g *Grade) ApplyRGB24(p []byte) error {
	if g == nil {
		return errors.New("nil grade")
	}
	if len(p)%3 != 0 {
		return errors.New("RGB24 needs complete triplets")
	}
	if g.amount == 0 {
		return nil
	}
	for i := 0; i < len(p); i += 3 {
		p[i], p[i+1], p[i+2] = g.RGB8(p[i], p[i+1], p[i+2])
	}
	return nil
}
