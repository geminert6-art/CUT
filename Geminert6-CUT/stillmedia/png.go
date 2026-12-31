package stillmedia

import (
	"bytes"
	"compress/zlib"
	"context"
	"encoding/binary"
	"errors"
	"hash/crc32"
	"io"
)

var pngSignature = [8]byte{137, 'P', 'N', 'G', 13, 10, 26, 10}

func pngFail(message string) error { return errors.New("still media PNG: " + message) }

func inspectPNG(ctx context.Context, b []byte, paletteLimit *int) (int, int, error) {
	if len(b) < 8 || !bytes.Equal(b[:8], pngSignature[:]) {
		return 0, 0, pngFail("invalid signature")
	}
	pos, count := 8, 0
	var w, h, depth, typ, paletteEntries, interlace int
	var parts [][]byte
	var header, palette, transparent, idat, afterIDAT bool
	var srgb, gamma, chroma, cicp bool
	var payloadBytes int64
	for pos < len(b) {
		if e := ctx.Err(); e != nil {
			return 0, 0, e
		}
		count++
		if count > maxSegments || len(b)-pos < 12 {
			return 0, 0, pngFail("incomplete or excessive chunks")
		}
		n64 := int64(binary.BigEndian.Uint32(b[pos : pos+4]))
		if n64 > int64(len(b)-pos-12) {
			return 0, 0, pngFail("truncated chunk")
		}
		n := int(n64)
		start, end := pos+8, pos+8+n
		kind := b[pos+4 : start]
		payload := b[start:end]
		for _, x := range kind {
			if !(x >= 'A' && x <= 'Z' || x >= 'a' && x <= 'z') {
				return 0, 0, pngFail("invalid chunk type")
			}
		}
		if kind[2] < 'A' || kind[2] > 'Z' {
			return 0, 0, pngFail("invalid reserved chunk bit")
		}
		if crc32.ChecksumIEEE(b[pos+4:end]) != binary.BigEndian.Uint32(b[end:end+4]) {
			return 0, 0, pngFail("chunk CRC mismatch")
		}
		name := string(kind)
		pos = end + 4
		if !header && name != "IHDR" {
			return 0, 0, pngFail("IHDR must be first")
		}
		if idat && name != "IDAT" {
			afterIDAT = true
		}
		switch name {
		case "IHDR":
			if header || n != 13 {
				return 0, 0, pngFail("invalid duplicate/size IHDR")
			}
			ww, hh := binary.BigEndian.Uint32(payload[:4]), binary.BigEndian.Uint32(payload[4:8])
			if ww > MaxWidth || hh > MaxWidth {
				return 0, 0, pngFail("image dimensions exceed UHD bounds")
			}
			w, h = int(ww), int(hh)
			if !dimensions(w, h) {
				return 0, 0, pngFail("image dimensions exceed UHD bounds")
			}
			depth, typ, interlace = int(payload[8]), int(payload[9]), int(payload[12])
			valid := false
			switch typ {
			case 0:
				valid = depth == 1 || depth == 2 || depth == 4 || depth == 8
			case 2, 4, 6:
				valid = depth == 8
			case 3:
				valid = depth == 1 || depth == 2 || depth == 4 || depth == 8
			}
			if !valid || payload[10] != 0 || payload[11] != 0 || payload[12] > 1 {
				return 0, 0, pngFail("unsupported bit depth, color type or encoding")
			}
			header = true
		case "PLTE":
			if palette || idat || transparent || n < 3 || n > 768 || n%3 != 0 || typ == 0 || typ == 4 {
				return 0, 0, pngFail("invalid palette")
			}
			paletteEntries = n / 3
			if typ == 3 && paletteEntries > 1<<depth {
				return 0, 0, pngFail("palette exceeds index depth")
			}
			palette = true
		case "tRNS":
			if transparent || idat {
				return 0, 0, pngFail("invalid repeated or late transparency")
			}
			switch typ {
			case 0:
				if n != 2 || binary.BigEndian.Uint16(payload) > uint16((1<<depth)-1) {
					return 0, 0, pngFail("invalid grayscale transparency key")
				}
			case 2:
				if n != 6 {
					return 0, 0, pngFail("invalid RGB transparency key")
				}
				for i := 0; i < 6; i += 2 {
					if binary.BigEndian.Uint16(payload[i:i+2]) > 255 {
						return 0, 0, pngFail("invalid RGB key depth")
					}
				}
			case 3:
				if !palette || n < 1 || n > paletteEntries {
					return 0, 0, pngFail("invalid palette alpha")
				}
			default:
				return 0, 0, pngFail("unexpected transparency chunk on alpha image")
			}
			transparent = true
		case "IDAT":
			if !header || afterIDAT || typ == 3 && !palette {
				return 0, 0, pngFail("invalid image data ordering")
			}
			idat = true
			payloadBytes += n64
			if n > 0 {
				parts = append(parts, payload)
			}
		case "IEND":
			if n != 0 || !idat || payloadBytes < 1 || pos != len(b) {
				return 0, 0, pngFail("missing image data or trailing content")
			}
			if e := checkPNGData(ctx, parts, payloadBytes, w, h, depth, typ, interlace); e != nil {
				return 0, 0, e
			}
			if typ == 3 && paletteLimit != nil {
				*paletteLimit = paletteEntries
			}
			return w, h, nil
		case "acTL", "fcTL", "fdAT":
			return 0, 0, pngFail("animated PNG is not supported")
		case "iCCP", "mDCv", "cLLi":
			return 0, 0, pngFail("embedded ICC/HDR color transform is unsupported; provide sRGB")
		case "sRGB":
			if srgb || idat || palette || n != 1 || payload[0] > 3 {
				return 0, 0, pngFail("invalid sRGB tag")
			}
			srgb = true
		case "gAMA":
			if gamma || idat || palette || n != 4 || binary.BigEndian.Uint32(payload) != 45455 {
				return 0, 0, pngFail("unsupported or invalid gamma; provide sRGB")
			}
			gamma = true
		case "cHRM":
			if chroma || idat || palette || n != 32 {
				return 0, 0, pngFail("invalid chromaticities")
			}
			want := [8]uint32{31270, 32900, 64000, 33000, 30000, 60000, 15000, 6000}
			for i, v := range want {
				if binary.BigEndian.Uint32(payload[4*i:4*i+4]) != v {
					return 0, 0, pngFail("non-sRGB chromaticities unsupported")
				}
			}
			chroma = true
		case "cICP":
			if cicp || idat || palette || !bytes.Equal(payload, []byte{1, 13, 0, 1}) {
				return 0, 0, pngFail("non-sRGB CICP format unsupported")
			}
			cicp = true
		default:
			// Ancillary metadata (including EXIF, text and timestamps) is
			// not interpreted or retained. Unknown critical chunks cannot
			// be silently skipped.
			if kind[0] >= 'A' && kind[0] <= 'Z' {
				return 0, 0, pngFail("unknown critical chunk")
			}
		}
	}
	return 0, 0, pngFail("missing IEND")
}

// IDAT is one zlib stream regardless of its PNG chunk boundaries. This
// bounded streaming pass independently proves the exact decompressed length
// and the zlib end/checksum, before the pixel decoder allocates a raster.
// ReadByte avoids deflate reading ahead into a trailing hidden payload.
type pngDataReader struct {
	ctx          context.Context
	parts        [][]byte
	part, offset int
	seen         int64
}

func (r *pngDataReader) Read(p []byte) (int, error) {
	if e := r.ctx.Err(); e != nil {
		return 0, e
	}
	if len(p) == 0 {
		return 0, nil
	}
	for r.part < len(r.parts) && r.offset == len(r.parts[r.part]) {
		r.part++
		r.offset = 0
	}
	if r.part >= len(r.parts) {
		return 0, io.EOF
	}
	n := copy(p, r.parts[r.part][r.offset:])
	r.offset += n
	r.seen += int64(n)
	return n, nil
}
func (r *pngDataReader) ReadByte() (byte, error) {
	if e := r.ctx.Err(); e != nil {
		return 0, e
	}
	for r.part < len(r.parts) && r.offset == len(r.parts[r.part]) {
		r.part++
		r.offset = 0
	}
	if r.part >= len(r.parts) {
		return 0, io.EOF
	}
	b := r.parts[r.part][r.offset]
	r.offset++
	r.seen++
	return b, nil
}

type boundedPNGInflate struct {
	ctx context.Context
	r   io.Reader
}

func (r boundedPNGInflate) Read(p []byte) (int, error) {
	if e := r.ctx.Err(); e != nil {
		return 0, e
	}
	return r.r.Read(p)
}
func checkPNGData(ctx context.Context, parts [][]byte, encoded int64, w, h, depth, typ, interlace int) error {
	channels := 1
	switch typ {
	case 2:
		channels = 3
	case 4:
		channels = 2
	case 6:
		channels = 4
	}
	passBytes := func(pw, ph int) int64 {
		if pw < 1 || ph < 1 {
			return 0
		}
		return int64(1+(pw*depth*channels+7)/8) * int64(ph)
	}
	expected := passBytes(w, h)
	if interlace == 1 {
		expected = 0
		// The seven Adam7 starts and strides are defined by the format,
		// not the supplied pixel decoder.
		for _, p := range [][4]int{{0, 0, 8, 8}, {4, 0, 8, 8}, {0, 4, 4, 8}, {2, 0, 4, 4}, {0, 2, 2, 4}, {1, 0, 2, 2}, {0, 1, 1, 2}} {
			pw, ph := 0, 0
			if w > p[0] {
				pw = (w - p[0] + p[2] - 1) / p[2]
			}
			if h > p[1] {
				ph = (h - p[1] + p[3] - 1) / p[3]
			}
			expected += passBytes(pw, ph)
		}
	}
	if expected < 1 || expected > 4*MaxPixels+8*MaxWidth {
		return pngFail("decompressed raster exceeds bound")
	}
	src := &pngDataReader{ctx: ctx, parts: parts}
	z, e := zlib.NewReader(src)
	if e != nil {
		return pngFail("invalid zlib stream")
	}
	defer z.Close()
	n, e := io.CopyN(io.Discard, boundedPNGInflate{ctx, z}, expected)
	if e != nil || n != expected {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return pngFail("invalid decompressed raster length")
	}
	var extra [1]byte
	n2, e := z.Read(extra[:])
	if n2 != 0 || e != io.EOF || src.seen != encoded {
		return pngFail("trailing or incomplete zlib stream")
	}
	if e = z.Close(); e != nil {
		return pngFail("zlib checksum failed")
	}
	return ctx.Err()
}
