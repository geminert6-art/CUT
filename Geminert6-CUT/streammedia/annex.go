package streammedia

// Bounded recovery implementation of the Annex B segment invariant:
// each cut has a distinct leading AUD, matching SPS/PPS, an independent
// IDR start, and exactly one access unit per selected frame. It streams
// slices as bytes, retaining only the tiny parameter sets.
import (
	"bytes"
	"io"
)

type annexProfile struct{ sps, pps []byte }
type annexGuard struct {
	w                        io.Writer
	p                        *annexProfile
	expected                 int64
	zeros                    int
	started                  bool
	nalType                  byte
	nalBytes                 int64
	param                    []byte
	auds                     int64
	hasSlice, sawSPS, sawPPS bool
}

func (g *annexGuard) byteIn(b byte) error {
	if !g.started {
		return directFail("Annex B leading bytes are invalid")
	}
	if g.nalBytes == 0 {
		if b&0x80 != 0 {
			return directFail("invalid NAL header")
		}
		g.nalType = b & 31
		if g.auds == 0 && g.nalType != 9 {
			return directFail("missing leading access-unit delimiter")
		}
		switch g.nalType {
		case 1, 5, 6, 7, 8, 9, 10, 11, 12:
		default:
			return directFail("unqualified NAL kind")
		}
		if g.nalType == 7 || g.nalType == 8 {
			g.param = g.param[:0]
		}
	}
	g.nalBytes++
	if g.nalType == 7 || g.nalType == 8 {
		if len(g.param) >= 64<<10 {
			return directFail("parameter set too large")
		}
		g.param = append(g.param, b)
	}
	return nil
}
func (g *annexGuard) endNAL() error {
	if g.nalBytes < 2 {
		return directFail("empty or incomplete Annex B NAL")
	}
	switch g.nalType {
	case 7, 8:
		var ref *[]byte
		if g.nalType == 7 {
			ref = &g.p.sps
			g.sawSPS = true
		} else {
			ref = &g.p.pps
			g.sawPPS = true
		}
		if *ref == nil {
			*ref = append([]byte(nil), g.param...)
		} else if !bytes.Equal(*ref, g.param) {
			return directFail("inconsistent encoded parameter sets")
		}
	case 9:
		if g.auds > 0 && !g.hasSlice {
			return directFail("empty access unit")
		}
		g.auds++
		g.hasSlice = false
		if g.auds > g.expected {
			return directFail("extra access unit")
		}
	case 1, 5:
		if g.auds == 0 || !g.sawSPS || !g.sawPPS {
			return directFail("encoded slice without admitted access unit")
		}
		if g.auds == 1 && g.nalType != 5 {
			return directFail("segment does not begin with an IDR")
		}
		g.hasSlice = true
	}
	g.nalBytes = 0
	g.nalType = 0
	g.param = g.param[:0]
	return nil
}
func (g *annexGuard) Write(p []byte) (int, error) {
	if g.w == nil || g.p == nil || g.expected < 1 {
		return 0, directFail("missing Annex B admission")
	}
	for _, b := range p {
		if b == 0 {
			// A long zero run cannot be needed in valid escaped RBSP. Keep at
			// most a bounded pending suffix so corrupt media cannot inflate work.
			if g.zeros >= 64<<10 {
				return 0, directFail("excess Annex B zero padding")
			}
			g.zeros++
			continue
		}
		if b == 1 && g.zeros >= 2 {
			if g.started {
				if e := g.endNAL(); e != nil {
					return 0, e
				}
			}
			g.started = true
			g.zeros = 0
			continue
		}
		if !g.started {
			return 0, directFail("missing leading Annex B start code")
		}
		for g.zeros > 0 {
			if e := g.byteIn(0); e != nil {
				return 0, e
			}
			g.zeros--
		}
		if e := g.byteIn(b); e != nil {
			return 0, e
		}
	}
	n, e := g.w.Write(p)
	if e == nil && n != len(p) {
		e = io.ErrShortWrite
	}
	return n, e
}
func (g *annexGuard) finish() error {
	if !g.started {
		return directFail("empty Annex B segment")
	}
	// Any pending trailing zeros are byte-stream padding, not a parameter set.
	if e := g.endNAL(); e != nil {
		return e
	}
	if g.auds != g.expected || !g.hasSlice || !g.sawSPS || !g.sawPPS {
		return directFail("segment access-unit proof differs")
	}
	return nil
}
