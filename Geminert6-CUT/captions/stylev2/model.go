package stylev2

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/geminert6-art/cut/timeline"
	"io"
	"math/big"
	"reflect"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

const MaxDocument = 8 << 20
const MaxCues = 8000
const maxJSONNodes = 500000

var cueID = regexp.MustCompile(`^[a-f0-9]{8}-[a-f0-9]{4}-[1-8][a-f0-9]{3}-[89ab][a-f0-9]{3}-[a-f0-9]{12}$`)
var fontID = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,63}$`)
var rgba = regexp.MustCompile(`^#[a-f0-9]{8}$`)
var sha = regexp.MustCompile(`^[a-f0-9]{64}$`)

type Outline struct {
	Enabled      bool   `json:"enabled"`
	WidthMilliEm int    `json:"widthMilliEm"`
	Color        string `json:"color"`
}
type Shadow struct {
	Enabled        bool   `json:"enabled"`
	OffsetXMilliEm int    `json:"offsetXMilliEm"`
	OffsetYMilliEm int    `json:"offsetYMilliEm"`
	BlurMilliEm    int    `json:"blurMilliEm"`
	Color          string `json:"color"`
}
type Background struct {
	Enabled         bool   `json:"enabled"`
	Color           string `json:"color"`
	PaddingXMilliEm int    `json:"paddingXMilliEm"`
	PaddingYMilliEm int    `json:"paddingYMilliEm"`
	RadiusMilliEm   int    `json:"radiusMilliEm"`
}
type Position struct {
	XBps        int    `json:"xBps"`
	YBps        int    `json:"yBps"`
	Anchor      string `json:"anchor"`
	Align       string `json:"align"`
	MaxWidthBps int    `json:"maxWidthBps"`
	Direction   string `json:"direction"`
}
type Keyframe struct {
	Offset     timeline.Time `json:"offset"`
	OpacityBps int           `json:"opacityBps"`
	OffsetXBps int           `json:"offsetXBps"`
	OffsetYBps int           `json:"offsetYBps"`
	ScaleBps   int           `json:"scaleBps"`
	Easing     string        `json:"easing"`
}
type Animation struct {
	Keyframes []Keyframe `json:"keyframes"`
}
type Style struct {
	FontID        string     `json:"fontId"`
	FontSizeBps   int        `json:"fontSizeBps"`
	LineHeightBps int        `json:"lineHeightBps"`
	TextColor     string     `json:"textColor"`
	Outline       Outline    `json:"outline"`
	Shadow        Shadow     `json:"shadow"`
	Background    Background `json:"background"`
	Position      Position   `json:"position"`
	Animation     Animation  `json:"animation"`
}
type Cue struct {
	ID    string        `json:"id"`
	Start timeline.Time `json:"start"`
	End   timeline.Time `json:"end"`
	Text  string        `json:"text"`
	Style Style         `json:"style"`
}
type Track struct {
	Version int   `json:"version"`
	Cues    []Cue `json:"cues"`
}
type FontReceipt struct {
	SHA256    string
	License   string
	Qualified bool
}

func (t Track) RequireQualifiedFonts(fonts map[string]FontReceipt) error {
	for _, c := range t.Cues {
		f, ok := fonts[c.Style.FontID]
		if !ok || !f.Qualified || !sha.MatchString(f.SHA256) || strings.TrimSpace(f.License) == "" {
			return errors.New("caption style: exact qualified font face unavailable")
		}
	}
	return nil
}
func one(x string, choices ...string) bool {
	for _, c := range choices {
		if x == c {
			return true
		}
	}
	return false
}
func bound(x, lo, hi int) bool { return x >= lo && x <= hi }
func validText(s string) bool {
	if !utf8.ValidString(s) || len(s) > 1000 || strings.TrimSpace(s) == "" || strings.ContainsRune(s, '\r') || strings.ContainsRune(s, '�') {
		return false
	}
	lines := strings.Split(s, "\n")
	if len(lines) > 6 {
		return false
	}
	for _, r := range s {
		if unicode.IsControl(r) && r != '\n' && r != '\t' {
			return false
		}
	}
	return true
}
func (s Style) Validate(span timeline.Time) error {
	if !span.Valid() || span.Numerator <= 0 || !fontID.MatchString(s.FontID) || !bound(s.FontSizeBps, 80, 1800) || !bound(s.LineHeightBps, 8000, 20000) || !rgba.MatchString(s.TextColor) {
		return errors.New("caption style: invalid face, size, line height or fill")
	}
	if !bound(s.Outline.WidthMilliEm, 0, 300) || !rgba.MatchString(s.Outline.Color) {
		return errors.New("caption style: invalid outline")
	}
	if !bound(s.Shadow.OffsetXMilliEm, -1000, 1000) || !bound(s.Shadow.OffsetYMilliEm, -1000, 1000) || !bound(s.Shadow.BlurMilliEm, 0, 1000) || !rgba.MatchString(s.Shadow.Color) {
		return errors.New("caption style: invalid shadow")
	}
	if !rgba.MatchString(s.Background.Color) || !bound(s.Background.PaddingXMilliEm, 0, 1500) || !bound(s.Background.PaddingYMilliEm, 0, 1500) || !bound(s.Background.RadiusMilliEm, 0, 1000) {
		return errors.New("caption style: invalid background")
	}
	p := s.Position
	if !bound(p.XBps, 0, 10000) || !bound(p.YBps, 0, 10000) || !bound(p.MaxWidthBps, 1000, 10000) || !one(p.Anchor, "top-left", "top-center", "top-right", "center-left", "center", "center-right", "bottom-left", "bottom-center", "bottom-right") || !one(p.Align, "left", "center", "right") || !one(p.Direction, "auto", "ltr", "rtl") {
		return errors.New("caption style: invalid position")
	}
	k := s.Animation.Keyframes
	if k == nil || len(k) > 32 {
		return errors.New("caption style: invalid keyframe list")
	}
	for i, v := range k {
		if !v.Offset.Valid() || v.Offset.Numerator < 0 || v.Offset.Cmp(span) > 0 || (i == 0 && v.Offset.Numerator != 0) || (i > 0 && v.Offset.Cmp(k[i-1].Offset) <= 0) || !bound(v.OpacityBps, 0, 10000) || !bound(v.OffsetXBps, -10000, 10000) || !bound(v.OffsetYBps, -10000, 10000) || !bound(v.ScaleBps, 1000, 30000) || !one(v.Easing, "linear", "hold", "ease-in", "ease-out", "ease-in-out") {
			return errors.New("caption style: invalid keyframe")
		}
	}
	return nil
}
func (t Track) validateShape(duration timeline.Time) error {
	if t.Version != 2 || t.Cues == nil || len(t.Cues) > MaxCues || !duration.Valid() || duration.Numerator < 0 || duration.Cmp(timeline.Time{Numerator: 14400, Denominator: 1}) > 0 {
		return errors.New("caption style: invalid track or duration")
	}
	seen := map[string]bool{}
	nodes := 3
	end := timeline.Time{Numerator: 0, Denominator: 1}
	for i, c := range t.Cues {
		if !cueID.MatchString(c.ID) || seen[c.ID] || !c.Start.Valid() || !c.End.Valid() || c.Start.Cmp(end) < 0 || c.End.Cmp(c.Start) <= 0 || c.End.Cmp(duration) > 0 || !validText(c.Text) {
			return fmt.Errorf("caption style: invalid cue %d", i+1)
		}
		seen[c.ID] = true
		span, e := timeline.Minus(c.End, c.Start)
		if e != nil {
			return e
		}
		nodes += 39 + 9*len(c.Style.Animation.Keyframes)
		if nodes > maxJSONNodes {
			return errors.New("caption style: document complexity limit")
		}
		if e = c.Style.Validate(span); e != nil {
			return e
		}
		end = c.End
	}
	return nil
}
func (t Track) Validate(duration timeline.Time) error { _, e := t.CanonicalBytes(duration); return e }
func (t Track) CanonicalBytes(duration timeline.Time) ([]byte, error) {
	if e := t.validateShape(duration); e != nil {
		return nil, e
	}
	b, e := json.Marshal(t)
	if e != nil {
		return nil, e
	}
	if len(b) > MaxDocument {
		return nil, errors.New("caption style: document limit")
	}
	if _, e = strictTree(b); e != nil {
		return nil, e
	}
	return b, nil
}
func strictTree(b []byte) (any, error) {
	if len(b) > MaxDocument || !utf8.Valid(b) {
		return nil, errors.New("caption style: invalid JSON bytes")
	}
	d := json.NewDecoder(bytes.NewReader(b))
	d.UseNumber()
	nodes := 0
	var visit func(int) (any, error)
	visit = func(depth int) (any, error) {
		nodes++
		if nodes > maxJSONNodes || depth > 32 {
			return nil, errors.New("caption style: JSON structure limit")
		}
		v, e := d.Token()
		if e != nil {
			return nil, e
		}
		if token, ok := v.(json.Delim); ok {
			switch token {
			case '{':
				m := map[string]any{}
				for d.More() {
					k, e := d.Token()
					if e != nil {
						return nil, e
					}
					key, ok := k.(string)
					if !ok || strings.ContainsRune(key, '�') {
						return nil, errors.New("caption style: invalid JSON key")
					}
					if _, exists := m[key]; exists {
						return nil, errors.New("caption style: duplicate JSON key")
					}
					n, e := visit(depth + 1)
					if e != nil {
						return nil, e
					}
					m[key] = n
				}
				end, e := d.Token()
				if e != nil || end != json.Delim('}') {
					return nil, errors.New("caption style: object closing token")
				}
				return m, nil
			case '[':
				a := []any{}
				for d.More() {
					n, e := visit(depth + 1)
					if e != nil {
						return nil, e
					}
					a = append(a, n)
				}
				end, e := d.Token()
				if e != nil || end != json.Delim(']') {
					return nil, errors.New("caption style: array closing token")
				}
				return a, nil
			default:
				return nil, errors.New("caption style: JSON delimiter")
			}
		}
		if s, ok := v.(string); ok && strings.ContainsRune(s, '�') {
			return nil, errors.New("caption style: invalid Unicode scalar")
		}
		return v, nil
	}
	out, e := visit(0)
	if e != nil {
		return nil, e
	}
	if _, e = d.Token(); e != io.EOF {
		return nil, errors.New("caption style: trailing content")
	}
	return out, nil
}
func Decode(b []byte, duration timeline.Time) (Track, error) {
	raw, e := strictTree(b)
	if e != nil {
		return Track{}, e
	}
	var t Track
	d := json.NewDecoder(bytes.NewReader(b))
	d.DisallowUnknownFields()
	if e = d.Decode(&t); e != nil {
		return Track{}, e
	}
	canonical, e := t.CanonicalBytes(duration)
	if e != nil {
		return Track{}, e
	}
	clean, e := strictTree(canonical)
	if e != nil || !reflect.DeepEqual(raw, clean) {
		return Track{}, errors.New("caption style: unknown, missing or noncanonical field")
	}
	return t, nil
}
func (c Cue) FrameRange(rate timeline.Time, total int64) (int64, int64, error) {
	if !c.Start.Valid() || !c.End.Valid() || c.Start.Numerator < 0 || c.End.Cmp(c.Start) <= 0 || !rate.Valid() || rate.Numerator <= 0 || rate.Cmp(timeline.Time{Numerator: 240, Denominator: 1}) > 0 || total < 0 || total > 3456000 {
		return 0, 0, errors.New("caption style: invalid frame range")
	}
	ceil := func(t timeline.Time) (int64, error) {
		r := new(big.Rat).Mul(t.Rat(), rate.Rat())
		q, m := new(big.Int), new(big.Int)
		q.QuoRem(r.Num(), r.Denom(), m)
		if m.Sign() > 0 {
			q.Add(q, big.NewInt(1))
		}
		if !q.IsInt64() {
			return 0, errors.New("caption style: frame overflow")
		}
		v := q.Int64()
		if v > total {
			v = total
		}
		return v, nil
	}
	a, e := ceil(c.Start)
	if e != nil {
		return 0, 0, e
	}
	b, e := ceil(c.End)
	return a, b, e
}
