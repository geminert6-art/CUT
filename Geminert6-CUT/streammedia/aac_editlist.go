package streammedia

import (
	"encoding/binary"
	"github.com/geminert6-art/cut/timeline2"
	"io"
)

type mpBox struct {
	typ        string
	start, end int64
}

func mpRead(r io.ReaderAt, at int64, n int) ([]byte, error) {
	b := make([]byte, n)
	if _, e := r.ReadAt(b, at); e != nil {
		return nil, e
	}
	return b, nil
}
func mpChildren(r io.ReaderAt, lo, hi int64) ([]mpBox, error) {
	var out []mpBox
	for lo < hi {
		if hi-lo < 8 || len(out) >= 4096 {
			return nil, audioFail("unexpected MP4 box bounds")
		}
		b, e := mpRead(r, lo, 8)
		if e != nil {
			return nil, e
		}
		size := int64(binary.BigEndian.Uint32(b))
		head := int64(8)
		if size == 1 {
			if hi-lo < 16 {
				return nil, audioFail("short extended box")
			}
			x, e := mpRead(r, lo+8, 8)
			if e != nil {
				return nil, e
			}
			n := binary.BigEndian.Uint64(x)
			if n > uint64(hi-lo) {
				return nil, audioFail("extended box exceeds container")
			}
			size = int64(n)
			head = 16
		}
		if size < head || size > hi-lo {
			return nil, audioFail("invalid regular MP4 box size")
		}
		out = append(out, mpBox{string(b[4:8]), lo + head, lo + size})
		lo += size
	}
	return out, nil
}
func mpOne(boxes []mpBox, typ string) (mpBox, error) {
	var found mpBox
	for _, b := range boxes {
		if b.typ == typ {
			if found.typ != "" {
				return mpBox{}, audioFail("ambiguous MP4 box")
			}
			found = b
		}
	}
	if found.typ == "" {
		return mpBox{}, audioFail("required MP4 box absent")
	}
	return found, nil
}
func mpInside(r io.ReaderAt, b mpBox, typ string) (mpBox, error) {
	xs, e := mpChildren(r, b.start, b.end)
	if e != nil {
		return mpBox{}, e
	}
	return mpOne(xs, typ)
}
func mpTimeScale(r io.ReaderAt, b mpBox) (uint32, error) {
	if b.end-b.start < 16 {
		return 0, audioFail("short MP4 clock")
	}
	v, e := mpRead(r, b.start, 1)
	if e != nil {
		return 0, e
	}
	off := int64(12)
	if v[0] == 1 {
		off = 20
	} else if v[0] != 0 {
		return 0, audioFail("unsupported MP4 clock")
	}
	if b.end-b.start < off+4 {
		return 0, audioFail("short MP4 clock")
	}
	x, e := mpRead(r, b.start+off, 4)
	if e != nil {
		return 0, e
	}
	return binary.BigEndian.Uint32(x), nil
}
func mpEdit(r io.ReaderAt, b mpBox) (uint64, int64, error) {
	if b.end-b.start < 20 {
		return 0, 0, audioFail("short edit list")
	}
	h, e := mpRead(r, b.start, 8)
	if e != nil {
		return 0, 0, e
	}
	if binary.BigEndian.Uint32(h[4:]) != 1 || h[1] != 0 || h[2] != 0 || h[3] != 0 {
		return 0, 0, audioFail("exact profile requires one edit")
	}
	var dur uint64
	var start int64
	var tail []byte
	switch h[0] {
	case 0:
		if b.end-b.start != 20 {
			return 0, 0, audioFail("v0 edit length")
		}
		x, e := mpRead(r, b.start+8, 12)
		if e != nil {
			return 0, 0, e
		}
		dur = uint64(binary.BigEndian.Uint32(x))
		start = int64(int32(binary.BigEndian.Uint32(x[4:])))
		tail = x[8:]
	case 1:
		if b.end-b.start != 28 {
			return 0, 0, audioFail("v1 edit length")
		}
		x, e := mpRead(r, b.start+8, 20)
		if e != nil {
			return 0, 0, e
		}
		dur = binary.BigEndian.Uint64(x)
		start = int64(binary.BigEndian.Uint64(x[8:]))
		tail = x[16:]
	default:
		return 0, 0, audioFail("unsupported edit list version")
	}
	if binary.BigEndian.Uint16(tail) != 1 || binary.BigEndian.Uint16(tail[2:]) != 0 {
		return 0, 0, audioFail("non-unit edit rate")
	}
	return dur, start, nil
}

type AACEditEvidence struct{ MovieTicks, PresentedSamples, PrimingSamples, TerminalPaddingSamples int64 }

func VerifyAACEditList(r io.ReaderAt, size, samples int64) (AACEditEvidence, error) {
	if r == nil || size < 16 || samples < 1 || samples > timeline2.MaxSamples+1002 {
		return AACEditEvidence{}, audioFail("invalid AAC edit expectation")
	}
	tops, e := mpChildren(r, 0, size)
	if e != nil {
		return AACEditEvidence{}, e
	}
	for _, b := range tops {
		if b.typ == "moof" {
			return AACEditEvidence{}, audioFail("fragmented AAC not qualified")
		}
	}
	moov, e := mpOne(tops, "moov")
	if e != nil {
		return AACEditEvidence{}, e
	}
	xs, e := mpChildren(r, moov.start, moov.end)
	if e != nil {
		return AACEditEvidence{}, e
	}
	mv, e := mpOne(xs, "mvhd")
	if e != nil {
		return AACEditEvidence{}, e
	}
	scale, e := mpTimeScale(r, mv)
	if e != nil || scale != 240000 {
		return AACEditEvidence{}, audioFail("movie clock mismatch")
	}
	video, audio := 0, 0
	for _, tr := range xs {
		if tr.typ != "trak" {
			continue
		}
		mdia, e := mpInside(r, tr, "mdia")
		if e != nil {
			return AACEditEvidence{}, e
		}
		hdlr, e := mpInside(r, mdia, "hdlr")
		if e != nil || hdlr.end-hdlr.start < 12 {
			return AACEditEvidence{}, audioFail("track handler absent")
		}
		handler, e := mpRead(r, hdlr.start+8, 4)
		if e != nil {
			return AACEditEvidence{}, e
		}
		edts, e := mpInside(r, tr, "edts")
		if e != nil {
			return AACEditEvidence{}, e
		}
		elst, e := mpInside(r, edts, "elst")
		if e != nil {
			return AACEditEvidence{}, e
		}
		d, start, e := mpEdit(r, elst)
		if e != nil || d != uint64(samples)*5 {
			return AACEditEvidence{}, audioFail("edit duration differs from exact timeline")
		}
		switch string(handler) {
		case "vide":
			video++
			if start != 0 {
				return AACEditEvidence{}, audioFail("video edit offset differs")
			}
		case "soun":
			audio++
			md, e := mpInside(r, mdia, "mdhd")
			if e != nil {
				return AACEditEvidence{}, e
			}
			s, e := mpTimeScale(r, md)
			if e != nil || s != 48000 || start != 1024 {
				return AACEditEvidence{}, audioFail("AAC priming/media clock mismatch")
			}
		default:
			return AACEditEvidence{}, audioFail("unexpected A/V track")
		}
	}
	if video != 1 || audio != 1 {
		return AACEditEvidence{}, audioFail("expected exactly video and audio")
	}
	pad := (1024 - samples%1024) % 1024
	return AACEditEvidence{samples * 5, samples, 1024, pad}, nil
}
