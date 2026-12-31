package raster

import (
	"context"
	"encoding/hex"
	"errors"
	"github.com/geminert6-art/cut/captions/stylev2"
	"image"
)

// rgbaOver takes a straight source color and coverage and composites onto premultiplied dst.
func rgbaOver(dst []uint8, c [4]byte, coverage int) {
	a := round(int(c[3])*coverage, 255)
	for k := 0; k < 3; k++ {
		dst[k] = byte(round(int(c[k])*a+int(dst[k])*(255-a), 255))
	}
	dst[3] = byte(a + round(int(dst[3])*(255-a), 255))
}
func rgba(s string) (out [4]byte) { // already validated canonical hex
	b, _ := hex.DecodeString(s[1:])
	copy(out[:], b)
	return
}
func plane(dst *image.RGBA, mask []byte, c [4]byte) {
	for i, a := range mask {
		if a != 0 {
			rgbaOver(dst.Pix[4*i:4*i+4], c, int(a))
		}
	}
}

// Two-pass chamfer distance gives antialiased strokes up to the qualified 8px.
func stroke(p []byte, w, h, r int) []byte {
	d := make([]uint16, len(p))
	const inf = 32760
	for i, a := range p {
		d[i] = inf
		if a > 0 {
			d[i] = uint16(255 - a)
		}
	}
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			i := y*w + x
			if x > 0 {
				d[i] = min(d[i], d[i-1]+255)
			}
			if y > 0 {
				d[i] = min(d[i], d[i-w]+255)
				if x > 0 {
					d[i] = min(d[i], d[i-w-1]+361)
				}
				if x+1 < w {
					d[i] = min(d[i], d[i-w+1]+361)
				}
			}
		}
	}
	for y := h - 1; y >= 0; y-- {
		for x := w - 1; x >= 0; x-- {
			i := y*w + x
			if x+1 < w {
				d[i] = min(d[i], d[i+1]+255)
			}
			if y+1 < h {
				d[i] = min(d[i], d[i+w]+255)
				if x > 0 {
					d[i] = min(d[i], d[i+w-1]+361)
				}
				if x+1 < w {
					d[i] = min(d[i], d[i+w+1]+361)
				}
			}
		}
	}
	out := make([]byte, len(p))
	for i, v := range d {
		out[i] = byte(min(255, max(0, (r+1)*255-int(v))))
	}
	return out
}

// The blur is an explicitly defined separable box with transparent padding.
func soft(p []byte, w, h, r int) []byte {
	if r == 0 {
		return p
	}
	a, b := make([]byte, len(p)), make([]byte, len(p))
	n := 2*r + 1
	for y := 0; y < h; y++ {
		sum := 0
		for x := -r; x < w; x++ {
			if x+r < w {
				sum += int(p[y*w+x+r])
			}
			if x-r-1 >= 0 {
				sum -= int(p[y*w+x-r-1])
			}
			if x >= 0 {
				a[y*w+x] = byte(round(sum, n))
			}
		}
	}
	for x := 0; x < w; x++ {
		sum := 0
		for y := -r; y < h; y++ {
			if y+r < h {
				sum += int(a[(y+r)*w+x])
			}
			if y-r-1 >= 0 {
				sum -= int(a[(y-r-1)*w+x])
			}
			if y >= 0 {
				b[y*w+x] = byte(round(sum, n))
			}
		}
	}
	return b
}
func panel(dst *image.RGBA, rect image.Rectangle, r int, c [4]byte) {
	r = min(r, min(rect.Dx()/2, rect.Dy()/2))
	for y := rect.Min.Y; y < rect.Max.Y; y++ {
		for x := rect.Min.X; x < rect.Max.X; x++ {
			cov := 255
			if r > 0 {
				dx := max(max(rect.Min.X+r-x-1, x-(rect.Max.X-r)), 0)
				dy := max(max(rect.Min.Y+r-y-1, y-(rect.Max.Y-r)), 0)
				if dx > 0 && dy > 0 {
					count := 0
					for _, u := range []int{1, 3} {
						for _, v := range []int{1, 3} {
							xx, yy := 4*dx+u, 4*dy+v
							if xx*xx+yy*yy <= 16*r*r {
								count++
							}
						}
					}
					cov = round(count*255, 4)
				}
			}
			if cov != 0 {
				p := dst.PixOffset(x, y)
				rgbaOver(dst.Pix[p:p+4], c, cov)
			}
		}
	}
}
func compose(ctx context.Context, lines []line, s stylev2.Style, sz int) (*image.RGBA, image.Rectangle, error) {
	lh := max(1, coord(sz, s.LineHeightBps))
	top, bottom := lines[0].top, lines[0].bottom
	w := 0
	for i, l := range lines {
		top = min(top, i*lh+l.top)
		bottom = max(bottom, i*lh+l.bottom)
		w = max(w, l.width)
	}
	box := image.Rect(0, 0, w, bottom-top)
	ext := box
	bg := box
	dx, dy, blur, ol := 0, 0, 0, 0
	if s.Outline.Enabled {
		ol = em(sz, s.Outline.WidthMilliEm)
		ext = ext.Union(box.Inset(-ol))
	}
	if s.Shadow.Enabled {
		dx = em(sz, s.Shadow.OffsetXMilliEm)
		dy = em(sz, s.Shadow.OffsetYMilliEm)
		blur = em(sz, s.Shadow.BlurMilliEm)
		ext = ext.Union(box.Inset(-blur).Add(image.Pt(dx, dy)))
	}
	if s.Background.Enabled {
		padding := image.Pt(em(sz, s.Background.PaddingXMilliEm), em(sz, s.Background.PaddingYMilliEm))
		bg = image.Rectangle{Min: box.Min.Sub(padding), Max: box.Max.Add(padding)}
		ext = ext.Union(bg)
	}
	tw, th := ext.Dx(), ext.Dy()
	if tw < 1 || th < 1 || tw*th > maxTile {
		return nil, box, errors.New("raster: caption tile exceeds pixel budget")
	}
	ill := image.NewRGBA(image.Rect(0, 0, tw, th))
	logical := box.Sub(ext.Min)
	ink := make([]byte, tw*th)
	for i, l := range lines {
		x := 0
		switch s.Position.Align {
		case "right":
			x = w - l.width
		case "center":
			x = (w - l.width) / 2
		}
		x += logical.Min.X
		y0 := logical.Min.Y + i*lh + l.top - top
		for y := 0; y < l.bottom-l.top; y++ {
			for j, v := range l.pix[y*l.width : (y+1)*l.width] {
				k := (y0+y)*tw + x + j
				ink[k] = max(ink[k], v)
			}
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, box, err
	}
	if s.Background.Enabled {
		panel(ill, bg.Sub(ext.Min), em(sz, s.Background.RadiusMilliEm), rgba(s.Background.Color))
	}
	if s.Shadow.Enabled {
		mask := make([]byte, len(ink))
		for y := 0; y < th; y++ {
			for x, a := range ink[y*tw : (y+1)*tw] {
				xx, yy := x+dx, y+dy
				if a != 0 && xx >= 0 && xx < tw && yy >= 0 && yy < th {
					mask[yy*tw+xx] = a
				}
			}
		}
		plane(ill, soft(mask, tw, th, blur), rgba(s.Shadow.Color))
	}
	if err := ctx.Err(); err != nil {
		return nil, box, err
	}
	if ol > 0 {
		plane(ill, stroke(ink, tw, th, ol), rgba(s.Outline.Color))
	}
	plane(ill, ink, rgba(s.TextColor))
	if err := ctx.Err(); err != nil {
		return nil, box, err
	}
	return ill, logical, nil
}
