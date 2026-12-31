package stylev2

import (
	"encoding/json"
	"errors"
	"math/big"
	"strings"

	"github.com/geminert6-art/cut/captions"
	"github.com/geminert6-art/cut/timeline"
)

// Units are integer milliseconds in these text-only formats. All conversions
// are rational; no float or frame-index approximation enters saved projects.
func milliseconds(t timeline.Time, policy string) (int64, bool, error) {
	if !t.Valid() || t.Numerator < 0 {
		return 0, false, errors.New("invalid timestamp")
	}
	x := new(big.Rat).Mul(t.Rat(), big.NewRat(1000, 1))
	q, r := new(big.Int), new(big.Int)
	q.QuoRem(x.Num(), x.Denom(), r)
	lossy := r.Sign() != 0
	switch policy {
	case "exact":
		if lossy {
			return 0, false, errors.New("sub-millisecond cue: export lossless JSON or explicitly select nearest-ms")
		}
	case "nearest-ms":
		if new(big.Int).Lsh(r, 1).Cmp(x.Denom()) >= 0 {
			q.Add(q, big.NewInt(1))
		}
	case "ceil":
		if lossy {
			q.Add(q, big.NewInt(1))
		}
	default:
		return 0, false, errors.New("unknown timing policy")
	}
	if !q.IsInt64() {
		return 0, false, errors.New("timestamp overflow")
	}
	return q.Int64(), lossy, nil
}

// ImportPlain applies a single explicitly supplied full base style. Unsupported
// markup/regions are rejected. Stable new IDs are assigned after parsing; the
// original sidecar and previous styled revision are never changed by parsing.
func ImportPlain(data []byte, format string, base json.RawMessage, d timeline.Time) ([]byte, error) {
	if !d.Valid() || d.Numerator < 0 || d.Cmp(timeline.Time{Numerator: 14400, Denominator: 1}) > 0 {
		return nil, errors.New("invalid sidecar timeline")
	}
	endMS, _, e := milliseconds(d, "ceil")
	if e != nil {
		return nil, e
	}
	raw, e := captions.ParseHighPlainSidecar(data, format, endMS)
	if e != nil {
		return nil, e
	}
	// Decode the complete style strictly even if the file has no cues.
	dummy := map[string]any{"id": "10000000-0000-4000-8000-000000000001", "start": timeline.Time{Numerator: 0, Denominator: 1}, "end": timeline.Time{Numerator: 14400, Denominator: 1}, "text": "Style", "style": base}
	b, e := json.Marshal(dummy)
	if e != nil {
		return nil, e
	}
	c, e := readSingle(b, timeline.Time{Numerator: 14400, Denominator: 1})
	if e != nil {
		return nil, e
	}
	out := Track{Version: 2, Cues: []Cue{}}
	for _, q := range raw.Cues {
		id, e := timeline.NewID()
		if e != nil {
			return nil, e
		}
		start, e := timeline.NewTime(q.StartMS, 1000)
		if e != nil {
			return nil, e
		}
		end, e := timeline.NewTime(q.EndMS, 1000)
		if e != nil {
			return nil, e
		}
		out.Cues = append(out.Cues, Cue{ID: id, Start: start, End: end, Text: q.Text, Style: c.Style})
	}
	return out.CanonicalBytes(d)
}

type PlainExport struct {
	Format            string `json:"format"`
	Text              string `json:"text"`
	Timing            string `json:"timing"`
	RoundedBoundaries int    `json:"roundedBoundaries"`
	StylesIncluded    bool   `json:"stylesIncluded"` // always false for plain sidecars
}

// ExportPlain never mutates the source. Caller must obtain explicit consent
// for loss of style/IDs and a separate choice to quantize exact boundaries.
func ExportPlain(t Track, format, policy string, allowPlain bool, d timeline.Time) (PlainExport, error) {
	if !allowPlain || (policy != "exact" && policy != "nearest-ms") {
		return PlainExport{}, errors.New("explicit text-only export and timing policy required")
	}
	if e := t.Validate(d); e != nil {
		return PlainExport{}, e
	}
	end, _, e := milliseconds(d, "ceil")
	if e != nil {
		return PlainExport{}, e
	}
	raw := captions.Empty()
	rounded := 0
	for _, c := range t.Cues {
		start, r1, e := milliseconds(c.Start, policy)
		if e != nil {
			return PlainExport{}, e
		}
		stop, r2, e := milliseconds(c.End, policy)
		if e != nil {
			return PlainExport{}, e
		}
		if stop <= start {
			return PlainExport{}, errors.New("millisecond rounding would erase a cue; use lossless JSON")
		}
		if format == "srt" && strings.Contains(c.Text, `{\`) {
			return PlainExport{}, errors.New("SRT cannot preserve this text as plain; use WebVTT")
		}
		if r1 {
			rounded++
		}
		if r2 {
			rounded++
		}
		raw.Cues = append(raw.Cues, captions.Cue{StartMS: start, EndMS: stop, Text: c.Text})
	}
	b, e := raw.HighPlainSidecar(format, end)
	if e != nil {
		return PlainExport{}, e
	}
	return PlainExport{format, string(b), policy, rounded, false}, nil
}
