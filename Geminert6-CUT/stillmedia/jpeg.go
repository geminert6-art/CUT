package stillmedia

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
)

func jpegFail(s string) error { return errors.New("still media JPEG: " + s) }

// inspectJPEG follows segment lengths and entropy marker stuffing. An EOI
// byte sequence embedded in EXIF or a stuffed entropy stream is not an end
// marker. This proves one complete primary raster, with no appended image,
// trailing payload, unsupported frame type or multipicture APP2 index.
func inspectJPEG(ctx context.Context, b []byte) (int, int, error) {
	if len(b) < 4 || b[0] != 0xff || b[1] != 0xd8 {
		return 0, 0, jpegFail("invalid signature")
	}
	pos, segments, scans := 2, 0, 0
	var w, h int
	sof := false
	for pos < len(b) {
		if e := ctx.Err(); e != nil {
			return 0, 0, e
		}
		segments++
		if segments > maxSegments || b[pos] != 0xff {
			return 0, 0, jpegFail("invalid/excessive segment framing")
		}
		for pos < len(b) && b[pos] == 0xff {
			pos++
		}
		if pos >= len(b) {
			return 0, 0, jpegFail("truncated marker")
		}
		marker := b[pos]
		pos++
		if marker == 0xd9 {
			if !sof || scans < 1 || pos != len(b) {
				return 0, 0, jpegFail("missing frame or trailing/multiple image content")
			}
			return w, h, nil
		}
		if len(b)-pos < 2 {
			return 0, 0, jpegFail("missing segment length")
		}
		size := int(binary.BigEndian.Uint16(b[pos : pos+2]))
		if size < 2 || size > len(b)-pos {
			return 0, 0, jpegFail("truncated segment")
		}
		payload := b[pos+2 : pos+size]
		pos += size
		switch marker {
		case 0xc0, 0xc1, 0xc2:
			if sof || len(payload) < 6 || payload[0] != 8 {
				return 0, 0, jpegFail("only one 8-bit sequential/progressive frame supported")
			}
			h, w = int(binary.BigEndian.Uint16(payload[1:3])), int(binary.BigEndian.Uint16(payload[3:5]))
			if !dimensions(w, h) {
				return 0, 0, jpegFail("image exceeds UHD bounds")
			}
			components := int(payload[5])
			if (components != 1 && components != 3) || len(payload) != 6+3*components {
				return 0, 0, jpegFail("only grayscale or three-channel JPEG supported")
			}
			seen := [256]bool{}
			samplingTotal := 0
			for i := 0; i < components; i++ {
				at := 6 + 3*i
				id := payload[at]
				hv := payload[at+1]
				sx, sy := int(hv>>4), int(hv&15)
				if seen[id] || sx < 1 || sx > 2 || sy < 1 || sy > 2 || (components == 1 && (sx != 1 || sy != 1)) {
					return 0, 0, jpegFail("unsupported JPEG sampling")
				}
				seen[id] = true
				samplingTotal += sx * sy
			}
			if samplingTotal > 6 {
				return 0, 0, jpegFail("JPEG sampling exceeds raster allocation bound")
			}
			sof = true
		case 0xda:
			if !sof || len(payload) < 6 {
				return 0, 0, jpegFail("scan without a frame")
			}
			scans++
			if scans > 256 {
				return 0, 0, jpegFail("excessive progressive scans")
			}
			// Search only for actual non-stuffed entropy markers. Restart
			// markers are in-band and do not terminate the scan.
			found := false
			for pos < len(b) {
				if e := ctx.Err(); e != nil {
					return 0, 0, e
				}
				next := bytes.IndexByte(b[pos:], 0xff)
				if next < 0 {
					break
				}
				pos += next
				start := pos
				for pos < len(b) && b[pos] == 0xff {
					pos++
				}
				if pos >= len(b) {
					break
				}
				c := b[pos]
				if c == 0 || c >= 0xd0 && c <= 0xd7 {
					pos++
					continue
				}
				pos = start
				found = true
				break
			}
			if !found {
				return 0, 0, jpegFail("truncated entropy data")
			}
		case 0xdb, 0xc4, 0xdd, 0xfe:
			// Quantization, Huffman, restart interval, ordinary comments.
			// The standard decoder independently validates coding tables.
		case 0xe2:
			if bytes.HasPrefix(payload, []byte("MPF\x00")) {
				return 0, 0, jpegFail("multipicture JPEG unsupported")
			}
			if bytes.HasPrefix(payload, []byte("ICC_PROFILE\x00")) {
				return 0, 0, jpegFail("embedded ICC transform unsupported; provide sRGB")
			}
		case 0xee:
			if bytes.HasPrefix(payload, []byte("Adobe")) && (len(payload) < 12 || payload[11] > 1) {
				return 0, 0, jpegFail("unsupported Adobe color transform")
			}
		default:
			if marker < 0xe0 || marker > 0xef {
				return 0, 0, jpegFail("unsupported frame/marker coding")
			}
		}
	}
	return 0, 0, jpegFail("missing EOI")
}
