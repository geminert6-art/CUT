package stillmedia

import (
	"bytes"
	"compress/zlib"
	"context"
	"encoding/base64"
	"encoding/binary"
	"fmt"
	"hash/crc32"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"runtime"
	"sync"
	"testing"
)

func pngChunk(k string, p []byte) []byte {
	b := make([]byte, 12+len(p))
	binary.BigEndian.PutUint32(b[:4], uint32(len(p)))
	copy(b[4:8], k)
	copy(b[8:], p)
	binary.BigEndian.PutUint32(b[8+len(p):], crc32.ChecksumIEEE(b[4:8+len(p)]))
	return b
}
func pngHead(w, h int, depth, typ, interlace byte) []byte {
	p := make([]byte, 13)
	binary.BigEndian.PutUint32(p[:4], uint32(w))
	binary.BigEndian.PutUint32(p[4:8], uint32(h))
	p[8], p[9], p[12] = depth, typ, interlace
	return pngChunk("IHDR", p)
}
func deflate(t *testing.T, data []byte) []byte {
	t.Helper()
	var b bytes.Buffer
	z := zlib.NewWriter(&b)
	if _, e := z.Write(data); e != nil {
		t.Fatal(e)
	}
	if e := z.Close(); e != nil {
		t.Fatal(e)
	}
	return b.Bytes()
}
func manualPNG(t *testing.T, w, h int, depth, typ, interlace byte, ancillary [][]byte, rows []byte) []byte {
	t.Helper()
	a := append([]byte(nil), pngSignature[:]...)
	a = append(a, pngHead(w, h, depth, typ, interlace)...)
	for _, v := range ancillary {
		a = append(a, v...)
	}
	z := deflate(t, rows)
	// Real fragmented IDAT verifies a single compressed stream crossing
	// chunk boundaries, including an empty chunk between payloads.
	half := len(z) / 2
	a = append(a, pngChunk("IDAT", z[:half])...)
	a = append(a, pngChunk("IDAT", nil)...)
	a = append(a, pngChunk("IDAT", z[half:])...)
	return append(a, pngChunk("IEND", nil)...)
}
func encodedPNG(t *testing.T, im image.Image) []byte {
	t.Helper()
	var b bytes.Buffer
	if e := png.Encode(&b, im); e != nil {
		t.Fatal(e)
	}
	return b.Bytes()
}
func jpgFixture(t *testing.T, im image.Image) []byte {
	t.Helper()
	var b bytes.Buffer
	if e := jpeg.Encode(&b, im, &jpeg.Options{Quality: 98}); e != nil {
		t.Fatal(e)
	}
	return b.Bytes()
}
func checkActual(t *testing.T, im *Image, raw, want []byte, w, h int, format string, alpha bool) {
	t.Helper()
	info := im.Info()
	if info.Width != w || info.Height != h || info.Bytes != int64(len(raw)) || info.Format != format || info.Interpretation != Interpretation || info.HasAlpha != alpha || info.SHA256 != digest(raw) || info.RGBASHA256 != digest(want) || !bytes.Equal(im.PixelsRGBA(), want) {
		t.Fatalf("image receipt/pixels mismatch %+v", info)
	}
	if im.Verify(info.SHA256, info.RGBASHA256) != nil || im.Verify(info.RGBASHA256, info.SHA256) == nil {
		t.Fatal("receipt verification differs")
	}
	dst := make([]byte, len(want))
	if im.CopyRGBA(dst) != nil || !bytes.Equal(dst, want) {
		t.Fatal("copy pixels")
	}
	for _, pt := range [][2]int{{-1, 0}, {w, 0}, {0, h}, {0, -1}} {
		if _, _, _, _, ok := im.RGBA8(pt[0], pt[1]); ok {
			t.Fatal("out-of-bounds pixel accepted")
		}
	}
	if im.CopyRGBA(dst[:len(dst)-1]) == nil {
		t.Fatal("wrong-length copy accepted")
	}
}

func TestExactStraightRGBAIncludingHiddenColors(t *testing.T) {
	w, h := 3, 2
	want := []byte{202, 111, 44, 0, 99, 213, 7, 128, 4, 9, 255, 1, 22, 33, 44, 255, 240, 190, 80, 254, 1, 2, 3, 17}
	rows := append([]byte{0}, want[:12]...)
	rows = append(rows, 0)
	rows = append(rows, want[12:]...)
	raw := manualPNG(t, w, h, 8, 6, 0, nil, rows)
	im, e := Decode(raw)
	if e != nil {
		t.Fatal(e)
	}
	checkActual(t, im, raw, want, w, h, "png", true)
	r, g, b, a, ok := im.RGBA8(0, 0)
	if !ok || r != 202 || g != 111 || b != 44 || a != 0 {
		t.Fatal("hidden transparent RGB was erased")
	}
	p, ok := im.Pixel(1, 0)
	if !ok || p != (color.NRGBA{R: 99, G: 213, B: 7, A: 128}) {
		t.Fatal("premultiplication corrupted sticker")
	}
	digestBefore := im.Info().SHA256
	for i := range raw {
		raw[i] = 0
	}
	dst := im.PixelsRGBA()
	dst[0] ^= 255
	if im.Info().SHA256 != digestBefore || !bytes.Equal(im.PixelsRGBA(), want) {
		t.Fatal("mutable alias into decoded image")
	}
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for k := 0; k < 1000; k++ {
				p, ok := im.Pixel(1, 0)
				if !ok || p.A != 128 || p.G != 213 {
					t.Error("concurrent immutable pixel mismatch")
					return
				}
			}
		}()
	}
	wg.Wait()
	t.Logf("actual fragmented encoded RGBA PNG, all %d straight channel bytes exact including A=0/1/128; decoded SHA %s", len(want), im.Info().RGBASHA256)
}

func TestPaletteGrayAndTransparency(t *testing.T) {
	palette := []byte{20, 40, 60, 15, 255, 77, 188, 92, 9}
	// 2-bit indexes 0,1,2 packed into one row.
	data := manualPNG(t, 3, 1, 2, 3, 0, [][]byte{pngChunk("PLTE", palette), pngChunk("tRNS", []byte{0, 128, 255})}, []byte{0, 0x18})
	want := []byte{20, 40, 60, 0, 15, 255, 77, 128, 188, 92, 9, 255}
	im, e := Decode(data)
	if e != nil {
		t.Fatal(e)
	}
	checkActual(t, im, data, want, 3, 1, "png", true)
	// Low-bit grayscale samples expand deterministically. A transparency key
	// must preserve the decoded nonzero gray beneath alpha=0.
	gray := manualPNG(t, 4, 1, 2, 0, 0, [][]byte{pngChunk("tRNS", []byte{0, 2})}, []byte{0, 0x1b})
	want = []byte{0, 0, 0, 255, 85, 85, 85, 255, 170, 170, 170, 0, 255, 255, 255, 255}
	im, e = Decode(gray)
	if e != nil {
		t.Fatal(e)
	}
	checkActual(t, im, gray, want, 4, 1, "png", true)
	rgb := manualPNG(t, 2, 1, 8, 2, 0, [][]byte{pngChunk("tRNS", []byte{0, 10, 0, 200, 0, 25})}, []byte{0, 10, 200, 25, 20, 201, 26})
	want = []byte{10, 200, 25, 0, 20, 201, 26, 255}
	im, e = Decode(rgb)
	if e != nil {
		t.Fatal(e)
	}
	checkActual(t, im, rgb, want, 2, 1, "png", true)
	grayAlpha := manualPNG(t, 2, 1, 8, 4, 0, nil, []byte{0, 180, 0, 200, 10})
	want = []byte{180, 180, 180, 0, 200, 200, 200, 10}
	im, e = Decode(grayAlpha)
	if e != nil {
		t.Fatal(e)
	}
	checkActual(t, im, grayAlpha, want, 2, 1, "png", true)
	// Go's stock decoder intentionally tolerates this invalid 4th palette
	// index. Our admission must refuse rather than invent opaque black.
	bad := manualPNG(t, 1, 1, 2, 3, 0, [][]byte{pngChunk("PLTE", palette)}, []byte{0, 0xc0})
	if standard, e := png.Decode(bytes.NewReader(bad)); e != nil || standard == nil {
		t.Log("standard decoder now already rejects invalid palette index")
	}
	if im, e := Decode(bad); e == nil || im != nil {
		t.Fatal("out-of-range indexed color silently accepted")
	}
}
func TestAdam7ExactInterlacedPNG(t *testing.T) {
	w, h := 11, 9
	var rows []byte
	want := make([]byte, w*h*4)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			i := (y*w + x) * 4
			want[i], want[i+1], want[i+2], want[i+3] = byte(x*19), byte(y*27), byte(x+y*5), byte((x*37+y*15)%256)
		}
	}
	for _, p := range [][4]int{{0, 0, 8, 8}, {4, 0, 8, 8}, {0, 4, 4, 8}, {2, 0, 4, 4}, {0, 2, 2, 4}, {1, 0, 2, 2}, {0, 1, 1, 2}} {
		for y := p[1]; y < h; y += p[3] {
			if p[0] >= w {
				continue
			}
			rows = append(rows, 0)
			for x := p[0]; x < w; x += p[2] {
				i := (y*w + x) * 4
				rows = append(rows, want[i:i+4]...)
			}
		}
	}
	data := manualPNG(t, w, h, 8, 6, 1, nil, rows)
	im, e := Decode(data)
	if e != nil {
		t.Fatal(e)
	}
	checkActual(t, im, data, want, w, h, "png", true)
}

func jpegSegment(marker byte, p []byte) []byte {
	b := make([]byte, len(p)+4)
	b[0], b[1] = 0xff, marker
	binary.BigEndian.PutUint16(b[2:4], uint16(len(p)+2))
	copy(b[4:], p)
	return b
}
func exifOrientationPayload() []byte {
	// Big endian TIFF, one IFD entry orientation=6 (normally rotate 90°).
	return []byte{'M', 'M', 0, 42, 0, 0, 0, 8, 0, 1, 1, 0x12, 0, 3, 0, 0, 0, 1, 0, 6, 0, 0, 0, 0, 0, 0}
}
func TestOpaqueJPEGAndManualOrientation(t *testing.T) {
	w, h := 96, 64
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	left, right := color.NRGBA{R: 74, G: 136, B: 201, A: 255}, color.NRGBA{R: 193, G: 52, B: 91, A: 255}
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			v := left
			if x >= w/2 {
				v = right
			}
			img.SetNRGBA(x, y, v)
		}
	}
	raw := jpgFixture(t, img)
	im, e := Decode(raw)
	if e != nil {
		t.Fatal(e)
	}
	info := im.Info()
	if info.Format != "jpeg" || info.Width != w || info.Height != h || info.HasAlpha || info.SHA256 != digest(raw) {
		t.Fatal(info)
	}
	for _, pt := range []struct {
		x, y int
		want color.NRGBA
	}{{10, 10, left}, {32, 42, left}, {75, 12, right}, {85, 53, right}} {
		p, ok := im.Pixel(pt.x, pt.y)
		if !ok || p.A != 255 {
			t.Fatal("opaque JPEG alpha differs")
		}
		for _, v := range [][2]uint8{{p.R, pt.want.R}, {p.G, pt.want.G}, {p.B, pt.want.B}} {
			if absByte(v[0], v[1]) > 4 {
				t.Fatal("JPEG color exceeds fixture tolerance", p, pt.want)
			}
		}
	}
	for _, x := range []int{0, 15, 31, 63, 95} {
		for y := 0; y < h; y++ {
			if p, ok := im.Pixel(x, y); !ok || p.A != 255 {
				t.Fatal("JPEG unexpectedly transparent")
			}
		}
	}
	orient := jpegSegment(0xe1, append([]byte("Exif\x00\x00"), exifOrientationPayload()...))
	tagged := append([]byte(nil), raw[:2]...)
	tagged = append(tagged, orient...)
	tagged = append(tagged, raw[2:]...)
	other, e := Decode(tagged)
	if e != nil {
		t.Fatal(e)
	}
	if other.Width() != w || other.Height() != h || other.Info().RGBASHA256 != info.RGBASHA256 || other.Info().SHA256 == info.SHA256 {
		t.Fatal("EXIF silently changed coded image orientation")
	}
	pngRaw := manualPNG(t, 2, 1, 8, 6, 0, [][]byte{pngChunk("eXIf", exifOrientationPayload())}, []byte{0, 1, 2, 3, 4, 5, 6, 7, 8})
	still, e := Decode(pngRaw)
	if e != nil {
		t.Fatal(e)
	}
	if still.Width() != 2 || still.Height() != 1 || !bytes.Equal(still.PixelsRGBA(), []byte{1, 2, 3, 4, 5, 6, 7, 8}) {
		t.Fatal("PNG EXIF unexpectedly transformed")
	}
	t.Logf("actual opaque local %dx%d JPEG and EXIF orientation ignored without changing decoded SHA %s", w, h, info.RGBASHA256)
}
func absByte(a, b uint8) int {
	if a > b {
		return int(a - b)
	}
	return int(b - a)
}

func TestProgressiveJPEGOriginalSynthetic(t *testing.T) {
	// Original 13x9 synthetic RGB ramp (60+8*x,40+12*y,90+4*x), generated
	// with a progressive JPEG encoder for this test. No external asset.
	const fixture = "/9j/4AAQSkZJRgABAQAAAQABAAD/2wBDAAMCAgICAgMCAgIDAwMDBAYEBAQEBAgGBgUGCQgKCgkICQkKDA8MCgsOCwkJDRENDg8QEBEQCgwSExIQEw8QEBD/2wBDAQMDAwQDBAgEBAgQCwkLEBAQEBAQEBAQEBAQEBAQEBAQEBAQEBAQEBAQEBAQEBAQEBAQEBAQEBAQEBAQEBAQEBD/wgARCAAJAA0DASIAAhEBAxEB/8QAFgABAQEAAAAAAAAAAAAAAAAABQQG/8QAFAEBAAAAAAAAAAAAAAAAAAAAA//aAAwDAQACEAMQAAABw7lziJ//xAAZEAADAAMAAAAAAAAAAAAAAAAAAwUCITH/2gAIAQEAAQUCTPFz9JMOf//EABcRAAMBAAAAAAAAAAAAAAAAAAADBRH/2gAIAQMBAT8Bl0W4f//EABcRAAMBAAAAAAAAAAAAAAAAAAACAwT/2gAIAQIBAT8BTbQ//8QAFhABAQEAAAAAAAAAAAAAAAAAMQAQ/9oACAEBAAY/AiN//8QAFhABAQEAAAAAAAAAAAAAAAAAEDFB/9oACAEBAAE/IZE8n//aAAwDAQACAAMAAAAQr//EABYRAAMAAAAAAAAAAAAAAAAAAAARIf/aAAgBAwEBPxBHT//EABURAQEAAAAAAAAAAAAAAAAAAABR/9oACAECAQE/EL3/xAAZEAABBQAAAAAAAAAAAAAAAAAAECExwfH/2gAIAQEAAT8QcpMFCI//2Q=="
	b, e := base64.StdEncoding.DecodeString(fixture)
	if e != nil {
		t.Fatal(e)
	}
	im, e := Decode(b)
	if e != nil {
		t.Fatal(e)
	}
	if im.Width() != 13 || im.Height() != 9 || im.Info().HasAlpha {
		t.Fatal(im.Info())
	}
	p, ok := im.Pixel(6, 4)
	if !ok || absByte(p.R, 108) > 12 || absByte(p.G, 88) > 12 || absByte(p.B, 114) > 12 || p.A != 255 {
		t.Fatal("progressive synthetic image pixel differs", p)
	}
}

func TestMalformedAndUnsupportedStillRefusals(t *testing.T) {
	img := image.NewNRGBA(image.Rect(0, 0, 2, 1))
	img.SetNRGBA(0, 0, color.NRGBA{R: 87, G: 16, B: 76, A: 100})
	good := encodedPNG(t, img)
	jpg := jpgFixture(t, image.NewGray(image.Rect(0, 0, 8, 8)))
	reject := func(data []byte) {
		t.Helper()
		if im, e := Decode(data); e == nil || im != nil {
			t.Fatalf("malformed still accepted: %d bytes", len(data))
		}
	}
	reject(nil)
	reject([]byte("GIF89a not PNG"))
	reject(make([]byte, MaxBytes+1))
	reject(good[:len(good)-1])
	reject(jpg[:len(jpg)-1])
	reject(append(bytes.Clone(good), 0))
	reject(append(bytes.Clone(jpg), 0))
	reject(append(bytes.Clone(jpg), jpg...))
	broken := bytes.Clone(good)
	broken[30] ^= 1
	reject(broken)
	prefix := func(ch []byte) []byte { return append(append(bytes.Clone(good[:33]), ch...), good[33:]...) }
	reject(prefix(pngChunk("acTL", []byte{0, 0, 0, 1, 0, 0, 0, 0})))
	reject(prefix(pngChunk("fcTL", make([]byte, 26))))
	reject(prefix(pngChunk("fdAT", []byte{0, 0, 0, 0, 1})))
	reject(prefix(pngChunk("iCCP", []byte{'x', 0, 0, 1})))
	reject(prefix(pngChunk("gAMA", []byte{0, 0, 0, 1})))
	reject(prefix(pngChunk("cICP", []byte{9, 16, 0, 1})))
	reject(prefix(pngChunk("ABCD", nil)))
	// Wrong bit depth, valid CRC but excessive geometry, or a large square
	// beyond either supported UHD orientation must fail before allocation.
	for _, caseData := range [][]byte{
		pngHead(1, 1, 16, 6, 0), pngHead(3841, 2160, 8, 6, 0), pngHead(2880, 2880, 8, 6, 0), pngHead(0, 1, 8, 6, 0), pngHead(1, 1, 8, 5, 0),
	} {
		reject(append(append(bytes.Clone(pngSignature[:]), caseData...), good[33:]...))
	}
	reject(manualPNG(t, 1, 1, 8, 6, 0, nil, []byte{0, 1, 2, 3, 4, 5}))
	reject(manualPNG(t, 1, 1, 8, 6, 0, nil, []byte{0, 1, 2, 3}))
	z := deflate(t, []byte{0, 1, 2, 3, 4})
	z = append(z, deflate(t, []byte{0})...)
	trailing := append(bytes.Clone(pngSignature[:]), pngHead(1, 1, 8, 6, 0)...)
	trailing = append(trailing, pngChunk("IDAT", z)...)
	trailing = append(trailing, pngChunk("IEND", nil)...)
	reject(trailing)
	reject(append(append(bytes.Clone(jpg[:2]), jpegSegment(0xe2, []byte("MPF\x00"))...), jpg[2:]...))
	reject(append(append(bytes.Clone(jpg[:2]), jpegSegment(0xe2, []byte("ICC_PROFILE\x00"))...), jpg[2:]...))
	sof := bytes.Index(jpg, []byte{0xff, 0xc0})
	if sof < 0 {
		t.Fatal("fixture SOF missing")
	}
	for _, change := range []func([]byte){func(p []byte) { p[sof+4] = 12 }, func(p []byte) { binary.BigEndian.PutUint16(p[sof+7:sof+9], 3841) }, func(p []byte) { p[sof+9] = 4 }, func(p []byte) { p[sof+11] = 0x44 }} {
		bad := bytes.Clone(jpg)
		change(bad)
		reject(bad)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if x, e := DecodeContext(ctx, good); e != context.Canceled || x != nil {
		t.Fatal("cancellation ignored", e)
	}
}
func TestOversizeHeaderRefusesBeforeRasterAllocation(t *testing.T) {
	b := append(bytes.Clone(pngSignature[:]), pngHead(65535, 65535, 8, 6, 0)...)
	b = append(b, pngChunk("IEND", nil)...)
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	for i := 0; i < 8; i++ {
		if x, e := Decode(b); e == nil || x != nil {
			t.Fatal("oversize admitted")
		}
	}
	runtime.ReadMemStats(&after)
	if d := after.TotalAlloc - before.TotalAlloc; d > 1<<20 {
		t.Fatalf("oversize tiny header allocated %d bytes", d)
	} else {
		t.Logf("8 oversized headers rejected with %d total allocated bytes", d)
	}
}
func TestUHDStillExactBothOrientations(t *testing.T) {
	if testing.Short() {
		t.Skip("actual max raster")
	}
	for _, wh := range [][2]int{{3840, 2160}, {2160, 3840}} {
		w, h := wh[0], wh[1]
		t.Run(fmt.Sprintf("%dx%d", w, h), func(t *testing.T) {
			src := image.NewNRGBA(image.Rect(0, 0, w, h))
			for y := 0; y < h; y++ {
				for x := 0; x < w; x++ {
					i := src.PixOffset(x, y)
					src.Pix[i], src.Pix[i+1], src.Pix[i+2], src.Pix[i+3] = byte(x/13), byte(y/12), byte((x+y)/16), byte((x/31+y/23)%256)
				}
			}
			raw := encodedPNG(t, src)
			im, e := Decode(raw)
			if e != nil {
				t.Fatal(e)
			}
			if im.Info().RGBASHA256 != digest(src.Pix) || im.Width() != w || im.Height() != h || !im.Info().HasAlpha {
				t.Fatal("max alpha raster differs")
			}
			copyOut := im.PixelsRGBA()
			if !bytes.Equal(copyOut, src.Pix) {
				t.Fatal("max raster byte equality failed")
			}
			t.Logf("actual %dx%d, %d exact straight RGBA pixels, %d encoded bytes, SHA %s", w, h, w*h, len(raw), im.Info().RGBASHA256)
		})
	}
}

func TestCompatibleExplicitSRGBMetadata(t *testing.T) {
	c := make([]byte, 32)
	for i, v := range []uint32{31270, 32900, 64000, 33000, 30000, 60000, 15000, 6000} {
		binary.BigEndian.PutUint32(c[4*i:4*i+4], v)
	}
	g := make([]byte, 4)
	binary.BigEndian.PutUint32(g, 45455)
	rows := []byte{0, 19, 72, 188, 128}
	raw := manualPNG(t, 1, 1, 8, 6, 0, [][]byte{pngChunk("sRGB", []byte{0}), pngChunk("gAMA", g), pngChunk("cHRM", c), pngChunk("cICP", []byte{1, 13, 0, 1})}, rows)
	im, e := Decode(raw)
	if e != nil {
		t.Fatal(e)
	}
	checkActual(t, im, raw, rows[1:], 1, 1, "png", true)
	c[3] ^= 1
	raw = manualPNG(t, 1, 1, 8, 6, 0, [][]byte{pngChunk("cHRM", c)}, rows)
	if x, e := Decode(raw); e == nil || x != nil {
		t.Fatal("incompatible known color chromaticities silently accepted")
	}
}
func FuzzSelectedStill(f *testing.F) {
	img := image.NewNRGBA(image.Rect(0, 0, 2, 2))
	img.SetNRGBA(0, 0, color.NRGBA{R: 213, G: 84, B: 8, A: 19})
	var b bytes.Buffer
	if e := png.Encode(&b, img); e != nil {
		f.Fatal(e)
	}
	f.Add(bytes.Clone(b.Bytes()))
	b.Reset()
	if e := jpeg.Encode(&b, img, &jpeg.Options{Quality: 80}); e != nil {
		f.Fatal(e)
	}
	f.Add(bytes.Clone(b.Bytes()))
	f.Add([]byte{137, 'P', 'N', 'G', 13, 10, 26, 10})
	f.Add([]byte{255, 216, 255, 217})
	f.Fuzz(func(t *testing.T, raw []byte) {
		if len(raw) > 1<<20 {
			return
		}
		im, e := Decode(raw)
		if e != nil {
			return
		}
		info := im.Info()
		if !dimensions(info.Width, info.Height) || info.SHA256 != digest(raw) || len(im.pix) != info.Width*info.Height*4 || info.RGBASHA256 != digest(im.pix) {
			t.Fatal("accepted invalid raster receipt")
		}
	})
}
