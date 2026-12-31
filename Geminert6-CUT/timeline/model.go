package timeline

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"math/big"
	"regexp"
	"sort"
	"strconv"
	"unicode/utf8"
)

const MaxDocument = 8 << 20
const MaxSources = 256
const MaxClips = 4096
const MaxExplicitPTS = 25000
const SampleRate = 48000
const Profile = "cut.baseline.1"

var uuid = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[1-8][0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)
var codec = regexp.MustCompile(`^[a-z0-9_]{1,24}$`)

// PTS are relative to this selected video's FirstPTS. CFR is allowed only
// after a decoder probe proves the grid; VFR carries actual presentation PTS.
type Video struct {
	Stream      int    `json:"stream"`
	Codec       string `json:"codec"`
	Width       int    `json:"width"`
	Height      int    `json:"height"`
	Rotation    int    `json:"rotation"`
	Color       string `json:"color"`
	BitDepth    int    `json:"bitDepth"`
	PixelAspect Time   `json:"pixelAspect"`
	TimeBase    Time   `json:"timeBase"`
	FirstPTS    Time   `json:"firstPts"`
	Duration    Time   `json:"duration"`
	Timing      string `json:"timing"`
	FrameRate   *Time  `json:"frameRate,omitempty"`
	PTS         []Time `json:"pts,omitempty"`
}

// Audio offset is relative to the selected video origin (zero for audio-only
// sources). Source sample rate is 48 kHz in this reference profile; other
// rates need an explicitly qualified adapter, not a mislabeled probe.
type Audio struct {
	Stream      int    `json:"stream"`
	Codec       string `json:"codec"`
	Channels    int    `json:"channels"`
	SampleRate  int    `json:"sampleRate"`
	StartOffset Time   `json:"startOffset"`
	Duration    Time   `json:"duration"`
}
type Source struct {
	AssetID string `json:"assetId"`
	Video   *Video `json:"video,omitempty"`
	Audio   *Audio `json:"audio,omitempty"`
}
type Clip struct {
	ID          string `json:"id"`
	AssetID     string `json:"assetId"`
	Start       Time   `json:"start"`
	End         Time   `json:"end"`
	Muted       bool   `json:"muted"`
	GainMilliDB int    `json:"gainMilliDb"`
}
type Voiceover struct {
	AssetID     string `json:"assetId"`
	Start       Time   `json:"start"`
	End         Time   `json:"end"`
	At          Time   `json:"at"`
	Muted       bool   `json:"muted"`
	GainMilliDB int    `json:"gainMilliDb"`
}
type Document struct {
	SchemaMajor int        `json:"schemaMajor"`
	Profile     string     `json:"profile"`
	FrameRate   Time       `json:"frameRate"`
	Width       int        `json:"width"`
	Height      int        `json:"height"`
	SampleRate  int        `json:"sampleRate"`
	Sources     []Source   `json:"sources"`
	Clips       []Clip     `json:"clips"`
	Voiceover   *Voiceover `json:"voiceover,omitempty"`
}

func bad(s string) error  { return fmt.Errorf("cut.timeline: %s", s) }
func rate(t Time) bool    { return t.Valid() && t.Cmp(Time{1, 1}) >= 0 && t.Cmp(Time{120, 1}) <= 0 }
func goodGain(n int) bool { return n >= -60000 && n <= 12000 }
func stream(n int) bool   { return n >= 0 && n < 256 }
func geometry(w, h int) bool {
	return w >= 2 && h >= 2 && w <= 4096 && h <= 4096 && w%2 == 0 && h%2 == 0
}
func makeRate(n int64) Time { return Time{n, 1} }

func (v *Video) validate() error {
	if !stream(v.Stream) || !codec.MatchString(v.Codec) || !geometry(v.Width, v.Height) || v.BitDepth != 8 || v.Color != "bt709" || v.PixelAspect != (Time{1, 1}) {
		return bad("unsupported selected video format")
	}
	if v.Rotation != 0 && v.Rotation != 90 && v.Rotation != 180 && v.Rotation != 270 {
		return bad("rotation is not a right angle")
	}
	if !duration(v.Duration) || !v.FirstPTS.Valid() || v.FirstPTS.Cmp(Time{-MaxDurationSeconds, 1}) < 0 || v.FirstPTS.Cmp(Time{MaxDurationSeconds, 1}) > 0 || !nonneg(v.TimeBase) || v.TimeBase.Numerator == 0 || v.TimeBase.Cmp(Time{1, 1}) > 0 {
		return bad("video presentation bounds")
	}
	ticksPerSecond := new(big.Rat).Inv(v.TimeBase.Rat())
	if !new(big.Rat).Mul(v.FirstPTS.Rat(), ticksPerSecond).IsInt() || !new(big.Rat).Mul(v.Duration.Rat(), ticksPerSecond).IsInt() {
		return bad("source duration or first PTS not on source tick grid")
	}
	switch v.Timing {
	case "cfr":
		if len(v.PTS) != 0 || v.FrameRate == nil || !rate(*v.FrameRate) || !exactTicks(v.Duration, *v.FrameRate) || !new(big.Rat).Quo(ticksPerSecond, v.FrameRate.Rat()).IsInt() {
			return bad("invalid constant presentation grid")
		}
	case "vfr":
		if v.FrameRate != nil || len(v.PTS) < 1 || len(v.PTS) > MaxExplicitPTS || v.PTS[0] != (Time{0, 1}) {
			return bad("invalid explicit presentation timestamps")
		}
		for i, t := range v.PTS {
			if !nonneg(t) || t.Cmp(v.Duration) >= 0 || !new(big.Rat).Mul(t.Rat(), ticksPerSecond).IsInt() || (i > 0 && v.PTS[i-1].Cmp(t) >= 0) {
				return bad("unordered, duplicate or off-grid PTS")
			}
		}
	default:
		return bad("unknown video timing model")
	}
	return nil
}
func (a *Audio) validate() error {
	if !stream(a.Stream) || !codec.MatchString(a.Codec) || (a.Channels != 1 && a.Channels != 2) || a.SampleRate != SampleRate || !duration(a.Duration) || !a.StartOffset.Valid() || a.StartOffset.Cmp(Time{-MaxDurationSeconds, 1}) < 0 || a.StartOffset.Cmp(Time{MaxDurationSeconds, 1}) > 0 || !exactTicks(a.StartOffset, makeRate(SampleRate)) || !exactTicks(a.Duration, makeRate(SampleRate)) {
		return bad("unsupported selected audio format or time")
	}
	return nil
}
func (v *Video) sourceRange(start, end Time) (int64, int64) {
	if v.Timing == "cfr" {
		return ceil(new(big.Rat).Mul(start.Rat(), v.FrameRate.Rat())), ceil(new(big.Rat).Mul(end.Rat(), v.FrameRate.Rat()))
	}
	return int64(sort.Search(len(v.PTS), func(i int) bool { return v.PTS[i].Cmp(start) >= 0 })), int64(sort.Search(len(v.PTS), func(i int) bool { return v.PTS[i].Cmp(end) >= 0 }))
}

func (d Document) Validate() error {
	if d.SchemaMajor != 1 || d.Profile != Profile || d.SampleRate != SampleRate || (d.FrameRate != (Time{30, 1}) && d.FrameRate != (Time{30000, 1001})) || !((d.Width == 1280 && d.Height == 720) || (d.Width == 1920 && d.Height == 1080)) {
		return bad("unsupported project profile")
	}
	if d.Sources == nil || d.Clips == nil || len(d.Sources) > MaxSources || len(d.Clips) > MaxClips {
		return bad("source or clip limit")
	}
	sources := map[string]Source{}
	totalPTS := 0
	for _, s := range d.Sources {
		if !uuid.MatchString(s.AssetID) || (s.Video == nil && s.Audio == nil) {
			return bad("source identifier or empty source")
		}
		if _, ok := sources[s.AssetID]; ok {
			return bad("duplicate asset")
		}
		if s.Video != nil {
			if e := s.Video.validate(); e != nil {
				return e
			}
			totalPTS += len(s.Video.PTS)
			if totalPTS > MaxExplicitPTS {
				return bad("document presentation timestamp cap")
			}
		}
		if s.Audio != nil {
			if e := s.Audio.validate(); e != nil {
				return e
			}
			if s.Video != nil && s.Video.Stream == s.Audio.Stream {
				return bad("selected track IDs collide")
			}
			if s.Video == nil && s.Audio.StartOffset != (Time{0, 1}) {
				return bad("audio-only source must have normalized origin")
			}
		}
		sources[s.AssetID] = s
	}
	seen := map[string]bool{}
	sum := new(big.Rat)
	lastFrame := int64(0)
	for _, c := range d.Clips {
		s, ok := sources[c.AssetID]
		if !ok || s.Video == nil || !uuid.MatchString(c.ID) || seen[c.ID] || !nonneg(c.Start) || !duration(c.End) || c.Start.Cmp(c.End) >= 0 || c.End.Cmp(s.Video.Duration) > 0 || !goodGain(c.GainMilliDB) {
			return bad("invalid clip identity, source interval or gain")
		}
		inv := new(big.Rat).Inv(s.Video.TimeBase.Rat())
		if !new(big.Rat).Mul(c.Start.Rat(), inv).IsInt() || !new(big.Rat).Mul(c.End.Rat(), inv).IsInt() {
			return bad("clip interval is off source timestamp grid")
		}
		seen[c.ID] = true
		start, end := s.Video.sourceRange(c.Start, c.End)
		if end <= start {
			return bad("clip contains no selected source presentation frame")
		}
		sum.Add(sum, new(big.Rat).Sub(c.End.Rat(), c.Start.Rat()))
		if sum.Cmp(makeRate(MaxDurationSeconds).Rat()) > 0 {
			return bad("timeline too long")
		}
		if _, e := ratTime(sum); e != nil {
			return bad("cumulative time outside portable rational bounds")
		}
		next, e := rounded(new(big.Rat).Mul(sum, d.FrameRate.Rat()))
		if e != nil || next <= lastFrame {
			return bad("clip collapses to zero output frames")
		}
		lastFrame = next
	}
	if d.Voiceover != nil {
		v := d.Voiceover
		s, ok := sources[v.AssetID]
		if !ok || s.Video != nil || s.Audio == nil || s.Audio.Codec != "pcm_s16le" || !nonneg(v.Start) || !duration(v.End) || !nonneg(v.At) || v.Start.Cmp(v.End) >= 0 || v.End.Cmp(s.Audio.Duration) > 0 || !goodGain(v.GainMilliDB) || !exactTicks(v.Start, makeRate(SampleRate)) || !exactTicks(v.End, makeRate(SampleRate)) || !exactTicks(v.At, makeRate(SampleRate)) {
			return bad("invalid optional PCM voiceover")
		}
		dest := new(big.Rat).Add(v.At.Rat(), new(big.Rat).Sub(v.End.Rat(), v.Start.Rat()))
		if dest.Cmp(sum) > 0 {
			return bad("voiceover extends beyond timeline")
		}
		actualSamples, _ := rounded(new(big.Rat).Mul(new(big.Rat).Quo(makeRate(lastFrame).Rat(), d.FrameRate.Rat()), makeRate(SampleRate).Rat()))
		if new(big.Rat).Mul(dest, makeRate(SampleRate).Rat()).Cmp(makeRate(actualSamples).Rat()) > 0 {
			return bad("voiceover extends beyond snapped output audio")
		}
	}
	return nil
}

// Strict generic JSON parsing matches the package's bounded integer/shape
// model; duplicate keys, case aliases, explicit nulls, unrecognized required
// features, quietly defaulted clip fields and malformed numbers are rejected.
func parseObject(b []byte, limit int) (map[string]any, error) {
	if len(b) > limit || !utf8.Valid(b) {
		return nil, bad("document size or UTF-8")
	}
	d := json.NewDecoder(bytes.NewReader(b))
	d.UseNumber()
	count := 0
	nodeLimit := 120000
	if limit > MaxDocument {
		nodeLimit += 32
	}
	var node func(int) (any, error)
	node = func(depth int) (any, error) {
		if depth > 32 || count >= nodeLimit {
			return nil, bad("JSON complexity")
		}
		count++
		t, e := d.Token()
		if e != nil {
			return nil, e
		}
		switch x := t.(type) {
		case json.Delim:
			if x == '{' {
				o := map[string]any{}
				for d.More() {
					k, e := d.Token()
					if e != nil {
						return nil, e
					}
					s, ok := k.(string)
					if !ok || len(s) > 256 {
						return nil, bad("JSON key")
					}
					if _, ok = o[s]; ok {
						return nil, bad("duplicate JSON key")
					}
					o[s], e = node(depth + 1)
					if e != nil {
						return nil, e
					}
				}
				t, e = d.Token()
				if e != nil || t != json.Delim('}') {
					return nil, bad("expected object end")
				}
				return o, nil
			}
			if x == '[' {
				a := []any{}
				for d.More() {
					v, e := node(depth + 1)
					if e != nil {
						return nil, e
					}
					a = append(a, v)
				}
				t, e = d.Token()
				if e != nil || t != json.Delim(']') {
					return nil, bad("expected array end")
				}
				return a, nil
			}
			return nil, bad("JSON delimiter")
		case json.Number:
			n, e := x.Int64()
			if e != nil || n > maxInt || n < -maxInt || strconv.FormatInt(n, 10) != x.String() {
				return nil, bad("expected bounded exact integer")
			}
			return n, nil
		case string:
			if len(x) > 1<<20 {
				return nil, bad("string bound")
			}
			return x, nil
		case bool, nil:
			return x, nil
		default:
			return nil, bad("invalid JSON value")
		}
	}
	v, e := node(0)
	if e != nil {
		return nil, e
	}
	if _, e = d.Token(); e != io.EOF {
		return nil, bad("trailing JSON")
	}
	o, ok := v.(map[string]any)
	if !ok {
		return nil, bad("object required")
	}
	return o, nil
}
func canonical(v any) []byte {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		panic(err)
	}
	return bytes.TrimSuffix(b.Bytes(), []byte{'\n'})
}
func (d Document) Bytes() ([]byte, error) {
	if e := d.Validate(); e != nil {
		return nil, e
	}
	raw, e := json.Marshal(d)
	if e != nil {
		return nil, e
	}
	o, e := parseObject(raw, MaxDocument)
	if e != nil {
		return nil, e
	}
	return canonical(o), nil
}
func Parse(b []byte) (Document, error) {
	var d Document
	o, e := parseObject(b, MaxDocument)
	if e != nil {
		return d, e
	}
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	if e = dec.Decode(&d); e != nil {
		return Document{}, e
	}
	out, e := d.Bytes()
	if e != nil {
		return Document{}, e
	}
	if !bytes.Equal(out, canonical(o)) {
		return Document{}, bad("missing, noncanonical or unrecognized document members")
	}
	return d, nil
}
func (d Document) clone() (Document, error) {
	b, e := d.Bytes()
	if e != nil {
		return Document{}, e
	}
	return Parse(b)
}
