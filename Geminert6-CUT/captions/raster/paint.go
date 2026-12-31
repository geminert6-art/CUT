package raster

import (
	"errors"
	"github.com/geminert6-art/cut/captions/stylev2"
	"github.com/geminert6-art/cut/timeline"
	"image"
	"image/draw"
	"math/big"
	"strings"
)

type pose struct{ opacity, x, y, scale int }

func key(k stylev2.Keyframe) pose { return pose{k.OpacityBps, k.OffsetXBps, k.OffsetYBps, k.ScaleBps} }
func tween(ks []stylev2.Keyframe, t *big.Rat) pose {
	if len(ks) == 0 {
		return pose{opacity: 10000, scale: 10000}
	}
	i := 0
	for i+1 < len(ks) && t.Cmp(ks[i+1].Offset.Rat()) >= 0 {
		i++
	}
	a := key(ks[i])
	if i == len(ks)-1 || ks[i].Easing == "hold" {
		return a
	}
	b := key(ks[i+1])
	p := new(big.Rat).Sub(t, ks[i].Offset.Rat())
	p.Quo(p, new(big.Rat).Sub(ks[i+1].Offset.Rat(), ks[i].Offset.Rat()))
	const one int64 = 1000000
	p.Mul(p, new(big.Rat).SetInt64(one))
	v := new(big.Int).Quo(p.Num(), p.Denom()).Int64()
	switch ks[i].Easing {
	case "ease-in":
		v = v * v / one
	case "ease-out":
		v = one - (one-v)*(one-v)/one
	case "ease-in-out":
		if v <= one/2 {
			v = 2 * v * v / one
		} else {
			v = one - 2*(one-v)*(one-v)/one
		}
	}
	lerp := func(x, y int) int {
		n := int64(y-x) * v
		if n >= 0 {
			return x + int((n+one/2)/one)
		}
		return x - int((-n+one/2)/one)
	}
	return pose{lerp(a.opacity, b.opacity), lerp(a.x, b.x), lerp(a.y, b.y), lerp(a.scale, b.scale)}
}
func anchor(p string, r image.Rectangle) (int, int) {
	x, y := r.Min.X+r.Dx()/2, r.Min.Y+r.Dy()/2
	if strings.HasSuffix(p, "left") {
		x = r.Min.X
	} else if strings.HasSuffix(p, "right") {
		x = r.Max.X
	}
	if strings.HasPrefix(p, "top") {
		y = r.Min.Y
	} else if strings.HasPrefix(p, "bottom") {
		y = r.Max.Y
	}
	return x, y
}
func sample(pos, src, dst int) (int, int, int) {
	v := int((int64(pos)*2+1)*int64(src)*128/int64(dst)) - 128
	v = min(max(v, 0), (src-1)*256)
	return v / 256, min(v/256+1, src-1), v % 256
}

// PaintFrame blends onto a full, origin-zero premultiplied RGBA editing frame.
// It returns the clipped tile bounds (which may contain transparent pixels), or
// empty outside the cue/viewport. Output never touches pixels outside the box.
func (l *Layer) PaintFrame(dst *image.RGBA, frame int64, rate timeline.Time) (image.Rectangle, error) {
	if l == nil || l.tile == nil || dst == nil || dst.Rect != image.Rect(0, 0, l.w, l.h) || dst.Stride < l.w*4 || dst.Stride > len(dst.Pix) || int64(dst.Stride)*int64(l.h-1)+int64(l.w*4) > int64(len(dst.Pix)) {
		return image.Rectangle{}, errors.New("raster: frame buffer does not match prepared canvas")
	}
	if frame < 0 || frame >= 3456000 || !rate.Valid() || rate.Numerator <= 0 || rate.Cmp(timeline.Time{Numerator: 240, Denominator: 1}) > 0 {
		return image.Rectangle{}, errors.New("raster: invalid frame or rate")
	}
	t := new(big.Rat).Quo(new(big.Rat).SetInt64(frame), rate.Rat())
	if t.Cmp(l.cue.Start.Rat()) < 0 || t.Cmp(l.cue.End.Rat()) >= 0 {
		return image.Rectangle{}, nil
	}
	p := tween(l.cue.Style.Animation.Keyframes, new(big.Rat).Sub(t, l.cue.Start.Rat()))
	if p.opacity == 0 {
		return image.Rectangle{}, nil
	}
	s := l.cue.Style.Position
	ax, ay := anchor(s.Anchor, l.logical)
	tx := coord(l.w, s.XBps+p.x) - coord(ax, p.scale)
	ty := coord(l.h, s.YBps+p.y) - coord(ay, p.scale)
	sw, sh := l.tile.Rect.Dx(), l.tile.Rect.Dy()
	dw, dh := max(1, coord(sw, p.scale)), max(1, coord(sh, p.scale))
	area := image.Rect(tx, ty, tx+dw, ty+dh).Intersect(dst.Rect)
	if area.Empty() {
		return image.Rectangle{}, nil
	}
	if p.scale == 10000 && p.opacity == 10000 {
		draw.Draw(dst, area, l.tile, area.Min.Sub(image.Pt(tx, ty)), draw.Over)
		return area, nil
	}
	for y := area.Min.Y; y < area.Max.Y; y++ {
		y0, y1, fy := sample(y-ty, sh, dh)
		for x := area.Min.X; x < area.Max.X; x++ {
			x0, x1, fx := sample(x-tx, sw, dw)
			idx := [4]int{4 * (y0*sw + x0), 4 * (y0*sw + x1), 4 * (y1*sw + x0), 4 * (y1*sw + x1)}
			same := l.tile.Pix[idx[0]+3] | l.tile.Pix[idx[1]+3] | l.tile.Pix[idx[2]+3] | l.tile.Pix[idx[3]+3]
			if same == 0 {
				continue
			}
			var src [4]int
			for k := 0; k < 4; k++ {
				a := int(l.tile.Pix[idx[0]+k])*(256-fx) + int(l.tile.Pix[idx[1]+k])*fx
				b := int(l.tile.Pix[idx[2]+k])*(256-fx) + int(l.tile.Pix[idx[3]+k])*fx
				src[k] = coord((a*(256-fy)+b*fy+32768)/65536, p.opacity)
			}
			j := dst.PixOffset(x, y)
			for k := 0; k < 4; k++ {
				dst.Pix[j+k] = byte(min(255, src[k]+round(int(dst.Pix[j+k])*(255-src[3]), 255)))
			}
		}
	}
	return area, nil
}
