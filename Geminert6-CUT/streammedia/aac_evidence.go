package streammedia

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"github.com/geminert6-art/cut/timeline2"
	"io"
	"math"
)

func VerifyAACPacketClock(ctx context.Context, r io.Reader, samples int64, raw bool) error {
	if ctx == nil || r == nil || samples < 1 || samples > timeline2.MaxSamples+1002 {
		return audioFail("invalid packet expectation")
	}
	count := 1 + (samples+1023)/1024
	scan := bufio.NewScanner(r)
	scan.Buffer(make([]byte, 4096), 64<<10)
	var i int64
	for scan.Scan() {
		if e := ctx.Err(); e != nil {
			return e
		}
		if i >= count {
			return audioFail("additional AAC packet")
		}
		pts := i * 1024
		if !raw {
			pts -= 1024
		}
		dur := int64(1024)
		if i == count-1 && samples%1024 != 0 {
			dur = samples % 1024
		}
		want := fmt.Sprintf("packet|pts=%d|dts=%d|duration=%d", pts, pts, dur)
		if !raw && i == 0 {
			want += "|side_datum/skip_samples:side_data_type=Skip Samples|side_datum/skip_samples:skip_samples=1024|side_datum/skip_samples:discard_padding=0"
		}
		if scan.Text() != want {
			return audioFail("AAC packet PTS/duration/skip evidence differs")
		}
		i++
	}
	if e := scan.Err(); e != nil {
		return e
	}
	if i != count {
		return audioFail("AAC packet count differs")
	}
	return ctx.Err()
}

type AACDecodedEvidence struct {
	PresentedSamples, RawDecodedSamples, EditDecodedSamples, PrimingSamples, TerminalPaddingSamples int64
	SourcePCMSHA256, PresentedPCMSHA256, PaddingPCMSHA256                                           string
	Correlation, RMSRatio                                                                           [2]float64
}

func exactEOF(r io.Reader) error {
	var b [1]byte
	n, e := r.Read(b[:])
	if n != 0 || e != io.EOF {
		return audioFail("extra or incomplete decoded PCM")
	}
	return nil
}
func VerifyAACDecoded(ctx context.Context, source, normal, raw io.Reader, samples int64) (AACDecodedEvidence, error) {
	var out AACDecodedEvidence
	if ctx == nil || source == nil || normal == nil || raw == nil || samples < 1 || samples > timeline2.MaxSamples+1002 {
		return out, audioFail("invalid AAC decode proof")
	}
	pad := (1024 - samples%1024) % 1024
	normalPairs := samples + pad
	var priming [4096]byte
	if _, e := io.ReadFull(raw, priming[:]); e != nil {
		return out, audioFail("missing decoder priming")
	}
	srcHash, playHash, padHash := sha256.New(), sha256.New(), sha256.New()
	nBuf, rBuf, sBuf := make([]byte, 16384), make([]byte, 16384), make([]byte, 16384)
	var xx, yy, xy [2]int64
	for at := int64(0); at < normalPairs; {
		if e := ctx.Err(); e != nil {
			return out, e
		}
		pairs := min(normalPairs-at, int64(len(nBuf)/4))
		if at < samples && at+pairs > samples {
			pairs = samples - at
		}
		b := int(pairs * 4)
		n, r := nBuf[:b], rBuf[:b]
		if _, e := io.ReadFull(normal, n); e != nil {
			return out, audioFail("short edited decoder output")
		}
		if _, e := io.ReadFull(raw, r); e != nil || !bytes.Equal(n, r) {
			return out, audioFail("raw decoded PCM after exact priming differs from edited decode")
		}
		if at >= samples {
			_, _ = padHash.Write(n)
		} else {
			s := sBuf[:b]
			if _, e := io.ReadFull(source, s); e != nil {
				return out, audioFail("short reference PCM")
			}
			_, _ = srcHash.Write(s)
			_, _ = playHash.Write(n)
			var windowX, windowY [2]int64
			for z := 0; z < b; z += 4 {
				for ch := 0; ch < 2; ch++ {
					off := z + ch*2
					x := int64(int16(binary.LittleEndian.Uint16(s[off:])))
					y := int64(int16(binary.LittleEndian.Uint16(n[off:])))
					xx[ch] += x * x
					yy[ch] += y * y
					xy[ch] += x * y
					windowX[ch] += x * x
					windowY[ch] += y * y
				}
			}
			if pairs == 4096 {
				for ch := 0; ch < 2; ch++ {
					if windowX[ch] == 0 && windowY[ch] > pairs*256*256 {
						return out, audioFail("unexpected energy in long exact-silence window")
					}
					if windowX[ch] > pairs*256*256 && windowY[ch]*4 < windowX[ch] {
						return out, audioFail("energetic reference window missing")
					}
				}
			}
		}
		at += pairs
	}
	if e := exactEOF(raw); e != nil {
		return out, e
	}
	if e := exactEOF(normal); e != nil {
		return out, e
	}
	if e := exactEOF(source); e != nil {
		return out, e
	}
	out = AACDecodedEvidence{PresentedSamples: samples, RawDecodedSamples: normalPairs + 1024, EditDecodedSamples: normalPairs, PrimingSamples: 1024, TerminalPaddingSamples: pad, SourcePCMSHA256: hex.EncodeToString(srcHash.Sum(nil)), PresentedPCMSHA256: hex.EncodeToString(playHash.Sum(nil)), PaddingPCMSHA256: hex.EncodeToString(padHash.Sum(nil))}
	for ch := 0; ch < 2; ch++ {
		if xx[ch] < samples*16*16 {
			if yy[ch] > samples*128*128 {
				return AACDecodedEvidence{}, audioFail("unexpected decoded energy")
			}
			out.Correlation[ch] = 1
			out.RMSRatio[ch] = 1
			continue
		}
		if yy[ch] == 0 {
			return AACDecodedEvidence{}, audioFail("selected source audio missing")
		}
		out.Correlation[ch] = float64(xy[ch]) / math.Sqrt(float64(xx[ch])*float64(yy[ch]))
		out.RMSRatio[ch] = math.Sqrt(float64(yy[ch]) / float64(xx[ch]))
		if out.Correlation[ch] < .90 || out.RMSRatio[ch] < .70 || out.RMSRatio[ch] > 1.30 {
			return AACDecodedEvidence{}, audioFail("decoded audio fidelity gate differs from mixed reference")
		}
	}
	if e := ctx.Err(); e != nil {
		return AACDecodedEvidence{}, e
	}
	return out, nil
}
