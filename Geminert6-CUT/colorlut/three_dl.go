package colorlut

import (
	"errors"
	"strconv"
	"strings"
)

func (p *parser) line3dl(s string) error {
	f := strings.Fields(s)
	if len(f) == 0 {
		return nil
	}
	switch f[0] {
	case "3DMESH":
		if p.marker || p.size || p.mesh || len(f) != 1 {
			return errors.New("invalid or late Lustre 3DMESH declaration")
		}
		p.marker = true
		return nil
	case "Mesh":
		if !p.marker || p.size || p.mesh || len(f) != 3 {
			return errors.New("Mesh requires a single preceding 3DMESH marker")
		}
		power, e := integer(f[1], 6)
		if e != nil {
			return e
		}
		b, e := integer(f[2], 16)
		if e != nil || b < 8 {
			return errors.New("unsupported Mesh output bit depth")
		}
		if p.bits != 0 && p.bits != b {
			return errors.New("caller and Mesh output bit depth disagree")
		}
		p.mesh = true
		p.bits = b
		p.meshEdge = (1 << power) + 1
		return nil
	case "LUT8":
		if !p.marker || p.rows == 0 || p.rows != p.expected || p.footer != 0 || len(f) != 1 {
			return errors.New("invalid Lustre footer")
		}
		p.footer = 1
		return nil
	case "gamma":
		if p.footer != 1 || len(f) != 2 {
			return errors.New("unexpected Lustre gamma")
		}
		if len(f[1]) > 64 {
			return errors.New("invalid gamma decimal")
		}
		for _, c := range f[1] {
			if !(c >= '0' && c <= '9' || c == '+' || c == '-' || c == '.' || c == 'e' || c == 'E') {
				return errors.New("invalid gamma decimal")
			}
		}
		g, e := strconv.ParseFloat(f[1], 64)
		if e != nil || g != 1 {
			return errors.New("only unit footer gamma supported")
		}
		p.footer = 2
		return nil
	}
	if !p.size {
		if p.marker && !p.mesh {
			return errors.New("missing Lustre Mesh declaration")
		}
		if p.bits == 0 {
			return errors.New("headerless Flame 3DL requires explicit output bit depth")
		}
		n := len(f)
		if p.mesh && n != p.meshEdge {
			return errors.New("shaper size disagrees with Mesh")
		}
		if e := p.initTable(3, n); e != nil {
			return e
		}
		vals := make([]int, n)
		for i, t := range f {
			v, e := integer(t, 65535)
			if e != nil {
				return e
			}
			if i > 0 && v <= vals[i-1] {
				return errors.New("3DL shaper must increase")
			}
			vals[i] = v
		}
		maxcode := vals[n-1]
		if vals[0] != 0 || maxcode < 255 || (maxcode&(maxcode+1)) != 0 {
			return errors.New("3DL shaper must span a full integer code range of 8..16 bits")
		}
		// Treat two common encodings of a neutral, uniformly spaced shaper
		// as neutral rather than introducing a spurious quantization cast.
		neutralRounded, neutralStep := true, true
		for i, v := range vals {
			q := (i*maxcode + (n-1)/2) / (n - 1)
			if v != q {
				neutralRounded = false
			}
			step := (maxcode + 1) / (n - 1)
			if (maxcode+1)%(n-1) != 0 || v != min(i*step, maxcode) {
				neutralStep = false
			}
		}
		if !neutralRounded && !neutralStep {
			p.lut.shaper = make([]int32, n)
			for i, v := range vals {
				p.lut.shaper[i] = int32((int64(v)*one + int64(maxcode/2)) / int64(maxcode))
			}
		}
		p.lut.info.OutputBits = p.bits
		return nil
	}
	if p.rows >= p.expected || len(f) != 3 || p.footer != 0 {
		return errors.New("expected exactly one RGB integer triplet per 3DL node")
	}
	maxcode := (1 << p.bits) - 1
	var t rgb
	for i, v := range f {
		n, e := integer(v, maxcode)
		if e != nil {
			return e
		}
		t[i] = int32((int64(n)*one + int64(maxcode/2)) / int64(maxcode))
	}
	p.lut.table = append(p.lut.table, t)
	p.rows++
	if p.rows == p.expected {
		// Convert serialized blue-fast order to our internal red-fast order
		// using a symmetric in-place swap, with no second table allocated.
		n := p.lut.info.Size
		for b := 0; b < n; b++ {
			for g := 0; g < n; g++ {
				for r := 0; r < b; r++ {
					a := r + n*(g+n*b)
					z := b + n*(g+n*r)
					p.lut.table[a], p.lut.table[z] = p.lut.table[z], p.lut.table[a]
				}
			}
		}
	}
	return nil
}
