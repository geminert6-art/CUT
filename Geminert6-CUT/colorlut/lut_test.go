package colorlut

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"math"
	"math/rand"
	"strings"
	"sync"
	"testing"
)

func cube(n int, node func(int, int, int) (float64, float64, float64)) []byte {
	var s strings.Builder
	fmt.Fprintf(&s, "TITLE \"local # look\" # outside\r\nLUT_3D_SIZE %d\n", n)
	for b := 0; b < n; b++ {
		for g := 0; g < n; g++ {
			for r := 0; r < n; r++ {
				a, c, d := node(r, g, b)
				fmt.Fprintf(&s, "%.9f %.9f %.9f\n", a, c, d)
			}
		}
	}
	return []byte(s.String())
}
func mustGrade(t *testing.T, l *LUT, amount int) *Grade {
	t.Helper()
	g, e := l.Grade(amount)
	if e != nil {
		t.Fatal(e)
	}
	return g
}
func mustParse(t *testing.T, format string, data []byte) *LUT {
	t.Helper()
	l, e := Parse(format, data)
	if e != nil {
		t.Fatal(e)
	}
	return l
}
func get(g *Grade, r, bg, b uint8) [3]byte { a, c, d := g.RGB8(r, bg, b); return [3]byte{a, c, d} }
func chk(t *testing.T, g *Grade, src, want [3]byte) {
	t.Helper()
	if got := get(g, src[0], src[1], src[2]); got != want {
		t.Fatalf("%v => %v; want %v", src, got, want)
	}
}

func TestCubeIdentityThenCrossChannelLook(t *testing.T) {
	identity := func(r, g, b int) (float64, float64, float64) { return float64(r) / 8, float64(g) / 8, float64(b) / 8 }
	l := mustParse(t, ".CUBE", append([]byte{0xef, 0xbb, 0xbf}, cube(9, identity)...))
	g := mustGrade(t, l, 1000)
	if i := l.Info(); i.Dimensions != 3 || i.Size != 9 || i.Title != "local # look" || i.Format != "cube" || len(i.SHA256) != 64 {
		t.Fatal(i)
	}
	// All single-byte codes for each channel and ten thousand joint triples.
	rnd := rand.New(rand.NewSource(11613))
	for k := 0; k < 10000; k++ {
		v := [3]byte{byte(k), byte(rnd.Intn(256)), byte(rnd.Intn(256))}
		chk(t, g, v, v)
	}
	data := cube(2, func(r, g, b int) (float64, float64, float64) { return float64(b), float64(1 - r), float64(g) })
	q := mustParse(t, "cube", data)
	sum := sha256.Sum256(data)
	if q.Info().SHA256 != fmt.Sprintf("%x", sum) {
		t.Fatal("wrong original digest")
	}
	for i := range data {
		data[i] = 0
	}
	for _, intensity := range []int{0, 1, 127, 500, 877, 999, 1000} {
		filter := mustGrade(t, q, intensity)
		for k := 0; k < 1000; k++ {
			r, g, b := byte(rnd.Intn(256)), byte(rnd.Intn(256)), byte(rnd.Intn(256))
			src := [3]byte{r, g, b}
			target := [3]byte{b, 255 - r, g}
			var want [3]byte
			for c := range want {
				want[c] = uint8((int(src[c])*(1000-intensity) + int(target[c])*intensity + 500) / 1000)
			}
			got := get(filter, r, g, b)
			for c := range want {
				if abs(int(got[c])-int(want[c])) > 1 {
					t.Fatalf("intensity %d: %v => %v want %v", intensity, src, got, want)
				}
			}
		}
	}
	for _, val := range []int{-1, 1001} {
		if _, e := q.Grade(val); e == nil {
			t.Fatal("invalid intensity")
		}
	}
}
func abs(x int) int {
	if x < 0 {
		return -x
	}
	return x
}
func TestActualTrilinearMixedTerm(t *testing.T) {
	// Trilinear interpolation exactly reproduces these multilinear terms;
	// nearest-node selection or tetrahedral interpolation would not.
	l := mustParse(t, "cube", cube(2, func(r, g, b int) (float64, float64, float64) {
		return float64(r * g), float64(b * g), float64(r * g * b)
	}))
	f := mustGrade(t, l, 1000)
	rnd := rand.New(rand.NewSource(63))
	for k := 0; k < 20000; k++ {
		r, g, b := rnd.Intn(256), rnd.Intn(256), rnd.Intn(256)
		want := [3]byte{uint8((r*g + 127) / 255), uint8((b*g + 127) / 255), uint8((r*g*b + (255*255)/2) / (255 * 255))}
		out := get(f, byte(r), byte(g), byte(b))
		for c := range want {
			if abs(int(out[c])-int(want[c])) > 1 {
				t.Fatalf("mixed term %v, want %v", out, want)
			}
		}
	}
}
func TestCube1DRangeAndOutOfGamut(t *testing.T) {
	raw := []byte("LUT_1D_SIZE 3\nDOMAIN_MIN 0 0.25 -1\nDOMAIN_MAX 1 .75 1\n1 0 -1\n.5 .5 0\n0 1 2\n")
	f := mustGrade(t, mustParse(t, "cube", raw), 1000)
	for i := 0; i < 256; i++ {
		v := float64(i) / 255
		green := math.Max(0, math.Min(1, (v-.25)/.5))
		blue := math.Min(1, v*2)
		want := [3]byte{byte(255 - i), byte(math.Round(green * 255)), byte(math.Round(blue * 255))}
		got := get(f, byte(i), byte(i), byte(i))
		for c := range want {
			if abs(int(got[c])-int(want[c])) > 1 {
				t.Fatalf("byte %d => %v want %v", i, got, want)
			}
		}
	}
	// Overshoot is NOT clipped to [0,1] before intensity is blended.
	l := mustParse(t, "cube", []byte("LUT_1D_SIZE 2\nLUT_1D_INPUT_RANGE 0 1\n-1 2 .5\n-1 2 .5\n"))
	chk(t, mustGrade(t, l, 500), [3]byte{255, 0, 128}, [3]byte{0, 255, 128})
	g := mustGrade(t, l, 0)
	data := []byte{8, 5, 4, 3}
	if g.ApplyRGB24(data) == nil || !bytes.Equal(data, []byte{8, 5, 4, 3}) {
		t.Fatal("partial RGB24 modified")
	}
	zero := Grade{}
	chk(t, &zero, [3]byte{1, 2, 3}, [3]byte{1, 2, 3})
	if _, e := new(LUT).Grade(500); e == nil {
		t.Fatal("zero LUT accepted")
	}
}
func threeDL(header bool, shaper string, footer bool) []byte {
	var b strings.Builder
	if header {
		b.WriteString("# local test\n3DMESH\nMesh 1 12\n")
	}
	b.WriteString(shaper + "\n")
	ns := []int{0, 2048, 4095}
	for r := 0; r < 3; r++ {
		for g := 0; g < 3; g++ {
			for z := 0; z < 3; z++ {
				fmt.Fprintf(&b, "%d %d %d\n", ns[z], 4095-ns[r], ns[g])
			}
		}
	}
	if footer {
		b.WriteString("LUT8\ngamma 1.0\n")
	}
	return []byte(b.String())
}
func Test3DLDeclaredAndExplicitPrecision(t *testing.T) {
	decl := threeDL(true, "0 512 1023", true)
	l := mustParse(t, ".3dl", decl)
	if i := l.Info(); i.Size != 3 || i.OutputBits != 12 || i.Format != "3dl" || i.Dimensions != 3 {
		t.Fatal(i)
	}
	flame := threeDL(false, "0 512 1023", false)
	if _, e := Parse("3dl", flame); e == nil {
		t.Fatal("ambiguous depth accepted")
	}
	k, e := Parse3DL(flame, 12)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = Parse3DL(decl, 10); e == nil {
		t.Fatal("mismatched header and caller")
	}
	a, c := mustGrade(t, l, 1000), mustGrade(t, k, 1000)
	rnd := rand.New(rand.NewSource(711))
	for i := 0; i < 2000; i++ {
		r, g, b := byte(rnd.Intn(256)), byte(rnd.Intn(256)), byte(rnd.Intn(256))
		want := [3]byte{b, 255 - r, g}
		for _, filter := range []*Grade{a, c} {
			chk(t, filter, [3]byte{r, g, b}, want)
		}
	}
	nonlinear := mustGrade(t, mustParse(t, "3dl", threeDL(true, "0 256 1023", false)), 1000)
	out := get(nonlinear, 128, 128, 128)
	if abs(int(out[0])-64) > 1 || abs(int(out[1])-191) > 1 || abs(int(out[2])-64) > 1 {
		t.Fatalf("nonlinear forward shaper => %v", out)
	}
}
func TestImmutableConcurrentFrameApplication(t *testing.T) {
	g := mustGrade(t, mustParse(t, "cube", cube(2, func(r, bg, b int) (float64, float64, float64) { return float64(1 - r), float64(b), float64(bg) })), 1000)
	const w, h = 127, 95
	src := make([]byte, w*h*3)
	rnd := rand.New(rand.NewSource(8))
	rnd.Read(src)
	var expected = make([]byte, len(src))
	for i := 0; i < len(src); i += 3 {
		expected[i] = 255 - src[i]
		expected[i+1] = src[i+2]
		expected[i+2] = src[i+1]
	}
	var wg sync.WaitGroup
	for k := 0; k < 8; k++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			p := bytes.Clone(src)
			if e := g.ApplyRGB24(p); e != nil || !bytes.Equal(p, expected) {
				t.Error("concurrent whole-frame mismatch", e)
			}
		}()
	}
	wg.Wait()
}
func TestMalformedRefusals(t *testing.T) {
	good := []byte("LUT_1D_SIZE 2\n0 0 0\n1 1 1\n")
	for _, p := range []string{
		"", "LUT_9D_SIZE 4", "LUT_3D_SIZE 66", "LUT_3D_SIZE -1", "LUT_1D_SIZE 65537",
		"LUT_1D_SIZE 2\nLUT_3D_SIZE 2", "LUT_1D_SIZE 2\n1 1 1", "LUT_1D_SIZE 2\n0 0 0\n1 1 1\n1 0 1",
		"LUT_1D_SIZE 2\n0 0 0\nDOMAIN_MIN 0 0 0\n1 1 1", "DOMAIN_MIN 0 2 0\n" + string(good),
		"DOMAIN_MIN 1 0 0\n" + string(good), "DOMAIN_MIN 0 0 0\nDOMAIN_MIN 0 0 0\n" + string(good),
		"TITLE name\n" + string(good), "TITLE \"a\" \"b\"\n" + string(good), "TITLE \"a\u202eb\"\n" + string(good),
		"LUT_1D_SIZE 2\nNaN 0 0\n1 1 1", "LUT_1D_SIZE 2\n0x1p0 0 0\n1 1 1",
		"LUT_1D_SIZE 2\n16.001 0 0\n1 1 1", "LUT_1D_SIZE 2\n. 0 0\n1 1 1",
		"LUT_3D_INPUT_RANGE 0 1\n" + string(good), "LUT_1D_SIZE 2\nLUT_3D_INPUT_RANGE 0 1\n0 0 0\n1 1 1",
		"LUT_1D_SIZE 2\nLUT_1D_INPUT_RANGE 0 1\nDOMAIN_MIN 0 0 0\n0 0 0\n1 1 1",
		"# x\x00\n" + string(good), "# \xff\n" + string(good), strings.Repeat("x", 4097), strings.Repeat("\n", 400001) + string(good),
	} {
		if _, e := Parse("cube", []byte(p)); e == nil {
			t.Fatalf("accepted malformed %.80q", p)
		}
	}
	if _, e := Parse("cube", make([]byte, MaxBytes+1)); e == nil {
		t.Fatal("oversize accepted")
	}
	if _, e := Parse("https://x/file.cube", good); e == nil {
		t.Fatal("accepted URL")
	}
	base := string(threeDL(true, "0 512 1023", true))
	for _, p := range []string{
		strings.Replace(base, "Mesh 1 12", "Mesh 2 12", 1), strings.Replace(base, "Mesh 1 12", "Mesh 1 17", 1),
		strings.Replace(base, "0 512 1023", "0 0 1023", 1), strings.Replace(base, "0 512 1023", "0 512 1000", 1),
		strings.Replace(base, "0 4095 0", "0 4096 0", 1), strings.Replace(base, "gamma 1.0", "gamma 2.2", 1),
		strings.Replace(base, "gamma 1.0", "", 1), strings.Replace(base, "LUT8", "unknown marker", 1),
		strings.Replace(base, "3DMESH", "", 1), strings.Replace(base, "Mesh 1 12", "", 1), base + "5 2 3\n",
	} {
		if _, e := Parse("3dl", []byte(p)); e == nil {
			t.Fatalf("accepted bad 3dl %.80s", p)
		}
	}
	if _, e := Parse3DL([]byte(base), 17); e == nil {
		t.Fatal("invalid caller bit depth")
	}
}
func TestLargest1DDomainDoesNotOverflow(t *testing.T) {
	// Opposite domains force a large interpolation numerator; int64
	// multiplication alone overflows for this valid declared range.
	var p strings.Builder
	p.WriteString("LUT_1D_SIZE 65536\nDOMAIN_MIN -16 -16 -16\nDOMAIN_MAX 16 16 16\n")
	for i := 0; i < 65536; i++ {
		fmt.Fprintf(&p, "%.7f %.7f %.7f\n", float64(i)/65535, float64(i)/65535, float64(i)/65535)
	}
	g := mustGrade(t, mustParse(t, "cube", []byte(p.String())), 1000)
	for i := 0; i < 256; i++ {
		y := byte(math.Round((16 + float64(i)/255) / 32 * 255))
		got := get(g, byte(i), byte(i), byte(i))
		if got[0] != got[1] || got[0] != got[2] || abs(int(got[0])-int(y)) > 1 {
			t.Fatalf("maximum-table input %d => %v, expected %d within rounding", i, got, y)
		}
	}
}
func FuzzParseLUT(f *testing.F) {
	f.Add("cube", []byte("LUT_1D_SIZE 2\n0 0 0\n1 1 1"))
	f.Add("3dl", threeDL(true, "0 512 1023", true))
	f.Add(".CUBE", []byte{0xee, 0xff})
	f.Fuzz(func(t *testing.T, format string, p []byte) {
		if len(p) > MaxBytes {
			return
		}
		l, e := Parse(format, p)
		if e != nil {
			return
		}
		g, e := l.Grade(387)
		if e != nil {
			t.Fatal(e)
		}
		_, _, _ = g.RGB8(16, 128, 254)
	})
}

func TestExactSourceAndInterpretationReceipt(t *testing.T) {
	d := threeDL(false, "0 512 1023", false)
	a, e := Parse3DL(d, 12)
	if e != nil {
		t.Fatal(e)
	}
	b, e := Parse3DL(d, 16)
	if e != nil {
		t.Fatal(e)
	}
	ai, bi := a.Info(), b.Info()
	if ai.SHA256 != bi.SHA256 || ai.TransformSHA256 == bi.TransformSHA256 || len(ai.TransformSHA256) != 64 {
		t.Fatal("source/interpretation digests not independently bound")
	}
	if a.Verify(ai.SHA256, ai.TransformSHA256) != nil || b.Verify(ai.SHA256, ai.TransformSHA256) == nil {
		t.Fatal("interpretation validation failed")
	}
	if a.Verify(strings.ToUpper(ai.SHA256), ai.TransformSHA256) == nil || a.Verify("", ai.TransformSHA256) == nil || (*LUT)(nil).Verify("", "") == nil {
		t.Fatal("invalid digest accepted")
	}
	if a.Info().InputMin != [3]float64{} || a.Info().InputMax != [3]float64{1, 1, 1} {
		t.Fatal("domain not recorded")
	}
	src := [3]byte{0, 255, 255}
	if get(mustGrade(t, a, 1000), src[0], src[1], src[2]) == get(mustGrade(t, b, 1000), src[0], src[1], src[2]) {
		t.Fatal("different declared precision did not change rendered grade")
	}
}
func Test65CubeUHDIdentityAndPermutation(t *testing.T) {
	if testing.Short() {
		t.Skip("maximum grid and UHD raster")
	}
	// Large production-shaped table with an exact independently computed
	// channel permutation. Process actual 3840x2160 RGB sequentially.
	d := cube(65, func(r, g, b int) (float64, float64, float64) {
		return float64(g) / 64, float64(64-b) / 64, float64(r) / 64
	})
	l := mustParse(t, "cube", d)
	f := mustGrade(t, l, 1000)
	const w, h = 3840, 2160
	p := make([]byte, w*3)
	want := make([]byte, w*3)
	sum := sha256.New()
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			r, g, b := byte(x*17+y*3), byte(x*7+y*37), byte(x^y)
			i := 3 * x
			p[i], p[i+1], p[i+2] = r, g, b
			want[i], want[i+1], want[i+2] = g, 255-b, r
		}
		if e := f.ApplyRGB24(p); e != nil {
			t.Fatal(e)
		}
		if !bytes.Equal(p, want) {
			t.Fatalf("UHD row %d differs", y)
		}
		sum.Write(p)
	}
	t.Logf("65^3 table %d actual nodes; %dx%d = %d pixels, exact permutation, RGB SHA %x", 65*65*65, w, h, w*h, sum.Sum(nil))
}
