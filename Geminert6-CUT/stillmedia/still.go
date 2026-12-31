// Package stillmedia decodes selected, bounded local PNG/JPEG raster bytes.
// It has no filesystem, network, process, or metadata-orientation access.
package stillmedia

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"io"
)

const (
	MaxBytes       = 32 << 20
	MaxWidth       = 3840
	MaxShortEdge   = 2160
	MaxPixels      = MaxWidth * MaxShortEdge
	Interpretation = "srgb-rgba8-straight-coded-orientation-v1"
	maxSegments    = 65536
)

type Info struct {
	Format         string `json:"format"`
	Width          int    `json:"width"`
	Height         int    `json:"height"`
	Bytes          int64  `json:"bytes"`
	SHA256         string `json:"sha256"`
	RGBASHA256     string `json:"rgbaSha256"`
	HasAlpha       bool   `json:"hasAlpha"` // any actual pixel alpha < 255
	Interpretation string `json:"interpretation"`
}

// Image is immutable after decoding and safe for concurrent reads. It owns
// one tightly packed, unassociated RGBA8 raster, NOT image.Image.RGBA's
// premultiplied convention. Input bytes and metadata are not retained.
type Image struct {
	info Info
	pix  []byte
}

func (im *Image) Info() Info {
	if im == nil {
		return Info{}
	}
	return im.info
}
func (im *Image) Width() int {
	if im == nil {
		return 0
	}
	return im.info.Width
}
func (im *Image) Height() int {
	if im == nil {
		return 0
	}
	return im.info.Height
}
func (im *Image) Verify(sourceSHA, rgbaSHA string) error {
	if im == nil || len(sourceSHA) != 64 || len(rgbaSHA) != 64 || sourceSHA != im.info.SHA256 || rgbaSHA != im.info.RGBASHA256 {
		return errors.New("still media: source or decoded raster digest differs")
	}
	return nil
}
func (im *Image) RGBA8(x, y int) (r, g, b, a uint8, ok bool) {
	if im == nil || x < 0 || y < 0 || x >= im.info.Width || y >= im.info.Height {
		return 0, 0, 0, 0, false
	}
	i := (y*im.info.Width + x) * 4
	return im.pix[i], im.pix[i+1], im.pix[i+2], im.pix[i+3], true
}
func (im *Image) Pixel(x, y int) (color.NRGBA, bool) {
	r, g, b, a, ok := im.RGBA8(x, y)
	return color.NRGBA{R: r, G: g, B: b, A: a}, ok
}
func (im *Image) CopyRGBA(dst []byte) error {
	if im == nil || len(dst) != len(im.pix) || len(im.pix) == 0 {
		return errors.New("still media: exact raster buffer required")
	}
	copy(dst, im.pix)
	return nil
}
func (im *Image) PixelsRGBA() []byte {
	if im == nil {
		return nil
	}
	return bytes.Clone(im.pix)
}

func digest(p []byte) string { x := sha256.Sum256(p); return hex.EncodeToString(x[:]) }
func dimensions(w, h int) bool {
	return w > 0 && h > 0 && ((w <= MaxWidth && h <= MaxShortEdge) || (h <= MaxWidth && w <= MaxShortEdge)) && int64(w)*int64(h) <= MaxPixels
}

type contextReader struct {
	ctx context.Context
	r   *bytes.Reader
}

func (r contextReader) Read(p []byte) (int, error) {
	if e := r.ctx.Err(); e != nil {
		return 0, e
	}
	return r.r.Read(p)
}

func Decode(raw []byte) (*Image, error) { return DecodeContext(context.Background(), raw) }

// DecodeContext admits the actual encoded structure before requesting raster
// allocations. The caller keeps its input byte slice unchanged during the
// call. No reference to the caller's buffer is retained afterwards.
func DecodeContext(ctx context.Context, raw []byte) (*Image, error) {
	if ctx == nil {
		return nil, errors.New("still media: context required")
	}
	if e := ctx.Err(); e != nil {
		return nil, e
	}
	if len(raw) < 4 || len(raw) > MaxBytes {
		return nil, errors.New("still media: encoded input must be 4 bytes to 32 MiB")
	}
	var fmtName string
	var w, h, paletteLimit int
	var e error
	var config func(io.Reader) (image.Config, error)
	var decode func(io.Reader) (image.Image, error)
	switch {
	case bytes.HasPrefix(raw, pngSignature[:]):
		fmtName = "png"
		w, h, e = inspectPNG(ctx, raw, &paletteLimit)
		config, decode = png.DecodeConfig, png.Decode
	case raw[0] == 0xff && raw[1] == 0xd8:
		fmtName = "jpeg"
		w, h, e = inspectJPEG(ctx, raw)
		config, decode = jpeg.DecodeConfig, jpeg.Decode
	default:
		return nil, errors.New("still media: unsupported file magic; PNG or JPEG required")
	}
	if e != nil {
		return nil, e
	}
	if !dimensions(w, h) {
		return nil, errors.New("still media: image exceeds bounded UHD geometry")
	}
	cfg, e := config(contextReader{ctx, bytes.NewReader(raw)})
	if e != nil || cfg.Width != w || cfg.Height != h {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, errors.New("still media: decoded image configuration differs")
	}
	src, e := decode(contextReader{ctx, bytes.NewReader(raw)})
	if e != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, errors.New("still media: image decode failed")
	}
	if src.Bounds() != image.Rect(0, 0, w, h) {
		return nil, errors.New("still media: actual decoded raster differs")
	}
	if paletteLimit > 0 {
		// Go's PNG decoder may silently expand a malformed out-of-range
		// palette index to black. Refuse that instead of fabricating a color.
		p, ok := src.(*image.Paletted)
		if !ok || len(p.Palette) != paletteLimit {
			return nil, errors.New("still media: decoded palette exceeds its declared table")
		}
	}
	out := &Image{info: Info{Format: fmtName, Width: w, Height: h, Bytes: int64(len(raw)), SHA256: digest(raw), Interpretation: Interpretation}, pix: make([]byte, w*h*4)}
	has, e := straightPixels(ctx, src, out.pix, w, h)
	if e != nil {
		return nil, e
	}
	out.info.HasAlpha = has
	out.info.RGBASHA256 = digest(out.pix)
	if e = ctx.Err(); e != nil {
		return nil, e
	}
	return out, nil
}

// Preserve straight channels exactly, even underneath alpha=0. Never read a
// premultiplied RGB value and pretend its inaccessible color is recoverable.
func straightPixels(ctx context.Context, src image.Image, dst []byte, w, h int) (bool, error) {
	var transparent bool
	switch p := src.(type) {
	case *image.NRGBA:
		for y := 0; y < h; y++ {
			if e := ctx.Err(); e != nil {
				return false, e
			}
			from := p.PixOffset(0, y)
			row := dst[y*w*4 : (y+1)*w*4]
			copy(row, p.Pix[from:from+len(row)])
			for x := 3; x < len(row); x += 4 {
				if row[x] != 255 {
					transparent = true
				}
			}
		}
		return transparent, nil
	case *image.Paletted:
		var palette [256]color.NRGBA
		if len(p.Palette) < 1 || len(p.Palette) > 256 {
			return false, errors.New("still media: unsupported palette size")
		}
		for i, c := range p.Palette {
			switch v := c.(type) {
			case color.NRGBA:
				palette[i] = v
			case color.RGBA:
				if v.A != 255 {
					return false, errors.New("still media: premultiplied alpha cannot preserve straight channels")
				}
				palette[i] = color.NRGBA(v)
			default:
				r, g, b, a := c.RGBA()
				if a != 65535 {
					return false, errors.New("still media: unsupported palette alpha representation")
				}
				palette[i] = color.NRGBA{R: uint8(r >> 8), G: uint8(g >> 8), B: uint8(b >> 8), A: 255}
			}
		}
		for y := 0; y < h; y++ {
			if e := ctx.Err(); e != nil {
				return false, e
			}
			for x := 0; x < w; x++ {
				idx := int(p.ColorIndexAt(x, y))
				if idx >= len(p.Palette) {
					return false, errors.New("still media: palette index outside table")
				}
				v := palette[idx]
				i := (y*w + x) * 4
				dst[i], dst[i+1], dst[i+2], dst[i+3] = v.R, v.G, v.B, v.A
				if v.A != 255 {
					transparent = true
				}
			}
		}
		return transparent, nil
	case *image.RGBA:
		for y := 0; y < h; y++ {
			if e := ctx.Err(); e != nil {
				return false, e
			}
			from := p.PixOffset(0, y)
			row := dst[y*w*4 : (y+1)*w*4]
			part := p.Pix[from : from+len(row)]
			for x := 3; x < len(part); x += 4 {
				if part[x] != 255 {
					return false, errors.New("still media: unsupported premultiplied alpha")
				}
			}
			copy(row, part)
		}
		return false, nil
	case *image.Gray:
		for y := 0; y < h; y++ {
			if e := ctx.Err(); e != nil {
				return false, e
			}
			for x := 0; x < w; x++ {
				v := p.GrayAt(x, y).Y
				i := (y*w + x) * 4
				dst[i], dst[i+1], dst[i+2], dst[i+3] = v, v, v, 255
			}
		}
		return false, nil
	case *image.YCbCr:
		for y := 0; y < h; y++ {
			if e := ctx.Err(); e != nil {
				return false, e
			}
			for x := 0; x < w; x++ {
				v := p.YCbCrAt(x, y)
				r, g, b := color.YCbCrToRGB(v.Y, v.Cb, v.Cr)
				i := (y*w + x) * 4
				dst[i], dst[i+1], dst[i+2], dst[i+3] = r, g, b, 255
			}
		}
		return false, nil
	default:
		return false, errors.New("still media: unsupported decoded pixel representation")
	}
}
