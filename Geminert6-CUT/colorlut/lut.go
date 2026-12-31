// Package colorlut parses local color lookup tables for a bounded SDR RGB
// grading stage. It has no filesystem, process, or network dependencies.
package colorlut

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	// EvaluatorVersion binds interpolation, rounding, and format semantics.
	EvaluatorVersion = "cut-sdr-rgb-lut-v1"
	MaxBytes         = 16 << 20
	Max3DEdge        = 65
	Max1DEntries     = 65536
	MaxLineBytes     = 4096
	maxLines         = 400000
	one              = 1 << 20
)

// Info is metadata, copied out of an immutable parsed LUT. SHA256 identifies
// the exact original bytes, including comments and original line endings.
type Info struct {
	Format     string `json:"format"`
	Dimensions int    `json:"dimensions"`
	Size       int    `json:"size"` // entry count (1D) or cube edge (3D)
	Title      string `json:"title,omitempty"`
	SHA256     string `json:"sha256"`
	// TransformSHA256 also binds the interpretation and evaluator version.
	// Headerless 3DL source bytes alone do not encode their output bit depth.
	TransformSHA256 string     `json:"transformSha256"`
	InputMin        [3]float64 `json:"inputMin"`
	InputMax        [3]float64 `json:"inputMax"`
	// OutputBits is nonzero for integer 3DL files only.
	OutputBits int `json:"outputBits,omitempty"`
}

type rgb [3]int32
type LUT struct {
	info   Info
	lo, hi rgb
	// 3D data is held red-fastest for all formats.
	table []rgb
	// Optional 3DL forward shaper at uniform input positions.
	shaper []int32
}

func (l *LUT) Info() Info {
	if l == nil {
		return Info{}
	}
	i := l.info
	for c := 0; c < 3; c++ {
		i.InputMin[c] = float64(l.lo[c]) / one
		i.InputMax[c] = float64(l.hi[c]) / one
	}
	return i
}

// Verify checks a persisted source and transform receipt with canonical,
// lowercase SHA-256 hex. Both values are required; neither is an authorization.
func (l *LUT) Verify(sourceSHA256, transformSHA256 string) error {
	if l == nil || len(sourceSHA256) != 64 || len(transformSHA256) != 64 || sourceSHA256 != l.info.SHA256 || transformSHA256 != l.info.TransformSHA256 {
		return errors.New("LUT source or transform digest mismatch")
	}
	return nil
}

// Parse accepts only an explicit format name, not a path or URL. For a
// headerless .3dl the output precision must be supplied with Parse3DL.
func Parse(format string, raw []byte) (*LUT, error) {
	if len(format) > 5 {
		return nil, errors.New("LUT format must be cube or 3dl")
	}
	switch strings.ToLower(format) {
	case "cube", ".cube":
		return parse(raw, false, 0)
	case "3dl", ".3dl":
		return parse(raw, true, 0)
	default:
		return nil, errors.New("LUT format must be cube or 3dl")
	}
}

// Parse3DL permits headerless Flame tables only when the caller supplies the
// integer output bit depth (8..16). Zero requires a Lustre Mesh declaration.
// If both caller and file specify a depth, they must agree.
func Parse3DL(raw []byte, outputBits int) (*LUT, error) {
	if outputBits != 0 && (outputBits < 8 || outputBits > 16) {
		return nil, errors.New("3DL output bit depth must be 8 through 16")
	}
	return parse(raw, true, outputBits)
}

// Error messages never echo file bytes, names, titles, or paths.
func parse(raw []byte, is3dl bool, bits int) (*LUT, error) {
	if len(raw) == 0 || len(raw) > MaxBytes {
		return nil, errors.New("empty LUT or LUT exceeds 16 MiB")
	}
	p := parser{lut: &LUT{hi: rgb{one, one, one}}, bits: bits}
	if is3dl {
		p.lut.info.Format = "3dl"
	} else {
		p.lut.info.Format = "cube"
	}
	in := bytes.TrimPrefix(raw, []byte{0xef, 0xbb, 0xbf})
	for n := 1; len(in) > 0; n++ {
		if n > maxLines {
			return nil, errors.New("LUT exceeds line count limit")
		}
		k := bytes.IndexByte(in, '\n')
		var line []byte
		if k < 0 {
			line = in
			in = nil
		} else {
			line = in[:k]
			in = in[k+1:]
		}
		line = bytes.TrimSuffix(line, []byte{'\r'})
		if len(line) > MaxLineBytes || !utf8.Valid(line) {
			return nil, fmt.Errorf("LUT line %d: invalid text or line exceeds limit", n)
		}
		for _, v := range line {
			if v < 32 && v != '\t' || v == 127 {
				return nil, fmt.Errorf("LUT line %d: invalid control byte", n)
			}
		}
		s := strings.TrimSpace(string(line))
		if s == "" || s[0] == '#' {
			continue
		}
		s = stripComment(s)
		if s == "" {
			continue
		}
		var e error
		if is3dl {
			e = p.line3dl(s)
		} else {
			e = p.lineCube(s)
		}
		if e != nil {
			return nil, fmt.Errorf("LUT line %d: %w", n, e)
		}
	}
	if p.expected == 0 || p.rows != p.expected {
		return nil, fmt.Errorf("LUT data row count %d, expected %d", p.rows, p.expected)
	}
	if p.footer == 1 {
		return nil, errors.New("incomplete Lustre footer")
	}
	for k := 0; k < 3; k++ {
		if p.lut.lo[k] >= p.lut.hi[k] {
			return nil, errors.New("empty, reversed, or sub-precision LUT domain")
		}
	}
	sum := sha256.Sum256(raw)
	p.lut.info.SHA256 = hex.EncodeToString(sum[:])
	transform := sha256.Sum256([]byte(EvaluatorVersion + "\x00" + p.lut.info.Format + "\x00" + strconv.Itoa(p.lut.info.OutputBits) + "\x00" + p.lut.info.SHA256))
	p.lut.info.TransformSHA256 = hex.EncodeToString(transform[:])
	return p.lut, nil
}

func stripComment(s string) string {
	if !strings.Contains(s, "#") {
		return s
	}
	quoted := false
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '"':
			quoted = !quoted
		case '#':
			if !quoted {
				return strings.TrimSpace(s[:i])
			}
		}
	}
	return s
}

type parser struct {
	lut                                    *LUT
	expected, rows, bits, meshEdge, footer int
	size, min, max, title, marker, mesh    bool
}

func integer(s string, max int) (int, error) {
	if len(s) == 0 || len(s) > 10 {
		return 0, errors.New("invalid unsigned integer")
	}
	n := 0
	for i := range s {
		v := s[i]
		if v < '0' || v > '9' {
			return 0, errors.New("invalid unsigned integer")
		}
		digit := int(v - '0')
		if n > max/10 || n == max/10 && digit > max%10 {
			return 0, errors.New("integer exceeds format bound")
		}
		n = n*10 + digit
	}
	return n, nil
}
func qdecimal(s string) (int32, error) {
	if len(s) == 0 || len(s) > 64 {
		return 0, errors.New("invalid decimal")
	}
	for i := range s {
		c := s[i]
		if !(c >= '0' && c <= '9' || c == '.' || c == '+' || c == '-' || c == 'E' || c == 'e') {
			return 0, errors.New("invalid decimal")
		}
	}
	v, e := strconv.ParseFloat(s, 64)
	if e != nil || math.IsNaN(v) || math.IsInf(v, 0) || v < -16 || v > 16 {
		return 0, errors.New("decimal outside supported -16..16 range")
	}
	return int32(math.Round(v * one)), nil
}
func triple(f []string) (r rgb, e error) {
	if len(f) != 3 {
		return r, errors.New("expected exactly three RGB decimals")
	}
	for i := range r {
		r[i], e = qdecimal(f[i])
		if e != nil {
			return r, e
		}
	}
	return r, nil
}
func (p *parser) initTable(dim, edge int) error {
	if p.size {
		return errors.New("duplicate or combined LUT sizes not supported")
	}
	if edge < 2 || dim == 1 && edge > Max1DEntries || dim == 3 && edge > Max3DEdge {
		return errors.New("unsupported LUT dimension")
	}
	p.size = true
	p.lut.info.Dimensions = dim
	p.lut.info.Size = edge
	p.expected = edge
	if dim == 3 {
		p.expected = edge * edge * edge
	}
	// Grow only when real sample rows arrive. Small malformed inputs that
	// merely declare a maximal table cannot cause a large allocation.
	return nil
}
func (p *parser) lineCube(s string) error {
	f := strings.Fields(s)
	if len(f) == 0 {
		return nil
	}
	switch f[0] {
	case "TITLE":
		if p.rows != 0 || p.title {
			return errors.New("late or duplicate title")
		}
		val := strings.TrimSpace(strings.TrimPrefix(s, "TITLE"))
		if len(val) < 2 || len(val) > 258 || val[0] != '"' || val[len(val)-1] != '"' || strings.Contains(val[1:len(val)-1], "\"") {
			return errors.New("expected a single quoted title (256 bytes maximum)")
		}
		for _, r := range val[1 : len(val)-1] {
			if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) {
				return errors.New("invalid formatting character in title")
			}
		}
		p.title = true
		p.lut.info.Title = val[1 : len(val)-1]
		return nil
	case "LUT_1D_SIZE", "LUT_3D_SIZE":
		if len(f) != 2 || p.rows != 0 {
			return errors.New("invalid or late LUT size")
		}
		dim := 3
		limit := Max3DEdge
		if f[0] == "LUT_1D_SIZE" {
			dim = 1
			limit = Max1DEntries
		}
		edge, e := integer(f[1], limit)
		if e != nil {
			return e
		}
		return p.initTable(dim, edge)
	case "LUT_1D_INPUT_RANGE", "LUT_3D_INPUT_RANGE":
		dim := 3
		if f[0] == "LUT_1D_INPUT_RANGE" {
			dim = 1
		}
		if len(f) != 3 || !p.size || p.lut.info.Dimensions != dim || p.rows != 0 || p.min || p.max {
			return errors.New("invalid, contradictory or late LUT input range")
		}
		a, e := qdecimal(f[1])
		if e != nil {
			return e
		}
		b, e := qdecimal(f[2])
		if e != nil {
			return e
		}
		p.min, p.max = true, true
		p.lut.lo, p.lut.hi = rgb{a, a, a}, rgb{b, b, b}
		return nil
	case "DOMAIN_MIN", "DOMAIN_MAX":
		if p.rows != 0 {
			return errors.New("domain appears after data")
		}
		t, e := triple(f[1:])
		if e != nil {
			return e
		}
		if f[0] == "DOMAIN_MIN" {
			if p.min {
				return errors.New("duplicate domain minimum")
			}
			p.min = true
			p.lut.lo = t
		} else {
			if p.max {
				return errors.New("duplicate domain maximum")
			}
			p.max = true
			p.lut.hi = t
		}
		return nil
	default:
		if !p.size || p.rows >= p.expected {
			return errors.New("missing size, unknown header or excess LUT data")
		}
		r, e := triple(f)
		if e != nil {
			return e
		}
		p.lut.table = append(p.lut.table, r)
		p.rows++
		return nil
	}
}
