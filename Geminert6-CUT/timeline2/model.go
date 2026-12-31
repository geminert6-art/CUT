package timeline2

import (
	"fmt"
	"github.com/geminert6-art/cut/timeline"
	"math/big"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

type Time = timeline.Time

const Profile = "cut.high.2"
const MaxDocument = 8 << 20
const MaxDurationSeconds int64 = 14400
const MaxFrames int64 = MaxDurationSeconds * 240
const MaxSamples int64 = MaxDurationSeconds * 48000
const SampleRate = 48000
const MaxSources = 256
const MaxTracks = 32
const MaxClips = 4096
const maxSafe int64 = 9007199254740991

var uuid = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[1-8][0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)
var zero = Time{Numerator: 0, Denominator: 1}
var one = Time{Numerator: 1, Denominator: 1}

func sec(x int64) Time    { return Time{Numerator: x, Denominator: 1} }
func bad(s string) error  { return fmt.Errorf("cut.timeline.2: %s", s) }
func nonneg(t Time) bool  { return t.Valid() && t.Numerator >= 0 }
func pos(t Time) bool     { return t.Valid() && t.Numerator > 0 }
func bounded(t Time) bool { return nonneg(t) && t.Cmp(sec(MaxDurationSeconds)) <= 0 }
func rate(t Time) bool    { return pos(t) && t.Cmp(one) >= 0 && t.Cmp(sec(240)) <= 0 }
func speed(t Time) bool {
	return pos(t) && t.Cmp(Time{Numerator: 1, Denominator: 8}) >= 0 && t.Cmp(sec(8)) <= 0
}
func rational(r *big.Rat) (Time, error) {
	if !r.Num().IsInt64() || !r.Denom().IsInt64() {
		return Time{}, bad("rational overflow")
	}
	return timeline.NewTime(r.Num().Int64(), r.Denom().Int64())
}
func round(r *big.Rat) (int64, error) {
	if r.Sign() < 0 {
		return 0, bad("negative clock")
	}
	q, rem := new(big.Int), new(big.Int)
	q.QuoRem(r.Num(), r.Denom(), rem)
	if rem.Lsh(rem, 1).Cmp(r.Denom()) >= 0 {
		q.Add(q, big.NewInt(1))
	}
	if !q.IsInt64() {
		return 0, bad("clock overflow")
	}
	return q.Int64(), nil
}
func floor(r *big.Rat) (int64, error) {
	if r.Sign() < 0 {
		return 0, bad("negative clock")
	}
	q := new(big.Int).Quo(r.Num(), r.Denom())
	if !q.IsInt64() {
		return 0, bad("clock overflow")
	}
	return q.Int64(), nil
}
func ceil(r *big.Rat) (int64, error) {
	if r.Sign() < 0 {
		return 0, bad("negative clock")
	}
	q, rem := new(big.Int), new(big.Int)
	q.QuoRem(r.Num(), r.Denom(), rem)
	if rem.Sign() > 0 {
		q.Add(q, big.NewInt(1))
	}
	if !q.IsInt64() {
		return 0, bad("clock overflow")
	}
	return q.Int64(), nil
}
func mul(t Time, r Time) *big.Rat           { return new(big.Rat).Mul(t.Rat(), r.Rat()) }
func frame(t Time, fps Time) (int64, error) { return round(mul(t, fps)) }
func sampleAtFrame(n int64, fps Time) (int64, error) {
	r := new(big.Rat).Quo(sec(n).Rat(), fps.Rat())
	return round(r.Mul(r, sec(SampleRate).Rat()))
}
func sample(t Time) (int64, error) { return round(mul(t, sec(SampleRate))) }
func onGrid(t, base Time) bool {
	return t.Valid() && pos(base) && new(big.Rat).Quo(t.Rat(), base.Rat()).IsInt()
}
func sampleGrid(t Time) bool { return t.Valid() && mul(t, sec(SampleRate)).IsInt() }
func validLabel(s string) bool {
	if !utf8.ValidString(s) || len(s) < 1 || len(s) > 256 || strings.TrimSpace(s) == "" {
		return false
	}
	for _, r := range s {
		if unicode.IsControl(r) || (r >= 0x202a && r <= 0x202e) || (r >= 0x2066 && r <= 0x2069) {
			return false
		}
	}
	return true
}
func gain(n int) bool { return n >= -60000 && n <= 12000 }

type Output struct {
	Width      int    `json:"width"`
	Height     int    `json:"height"`
	FrameRate  Time   `json:"frameRate"`
	SampleRate int    `json:"sampleRate"`
	Color      string `json:"color"`
	BitDepth   int    `json:"bitDepth"`
}
type IndexRef struct {
	Format     string `json:"format"`
	AssetID    string `json:"assetId"`
	SHA256     string `json:"sha256"`
	Bytes      int64  `json:"bytes"`
	FrameCount int64  `json:"frameCount"`
}
type Video struct {
	Stream        int       `json:"stream"`
	Codec         string    `json:"codec"`
	Width         int       `json:"width"`
	Height        int       `json:"height"`
	Rotation      int       `json:"rotation"`
	Color         string    `json:"color"`
	BitDepth      int       `json:"bitDepth"`
	PixelAspect   Time      `json:"pixelAspect"`
	TimeBase      Time      `json:"timeBase"`
	FirstPTSTicks int64     `json:"firstPtsTicks"`
	DurationTicks int64     `json:"durationTicks"`
	FrameCount    int64     `json:"frameCount"`
	Timing        string    `json:"timing"`
	FrameRate     *Time     `json:"frameRate,omitempty"`
	PTSIndex      *IndexRef `json:"ptsIndex,omitempty"`
}
type Audio struct {
	Stream          int    `json:"stream"`
	Codec           string `json:"codec"`
	Channels        int    `json:"channels"`
	SampleRate      int    `json:"sampleRate"`
	StartOffset     Time   `json:"startOffset"`
	DurationSamples int64  `json:"durationSamples"`
}
type Source struct {
	AssetID string `json:"assetId"`
	Video   *Video `json:"video,omitempty"`
	Audio   *Audio `json:"audio,omitempty"`
	Still   *Still `json:"still,omitempty"`
}
type VideoEdit struct {
	Fit             string         `json:"fit"`
	OpacityPermille int            `json:"opacityPermille"`
	Crop            *CropEdit      `json:"crop,omitempty"`
	Transform       *TransformEdit `json:"transform,omitempty"`
	Color           *ColorEdit     `json:"color,omitempty"`
	Motion          *MotionTrack   `json:"motion,omitempty"`
	LUT             *LUTEdit       `json:"lut,omitempty"`
}
type AudioEdit struct {
	Muted       bool         `json:"muted"`
	GainMilliDB int          `json:"gainMilliDb"`
	PanPermille int          `json:"panPermille"`
	FadeIn      Time         `json:"fadeIn"`
	FadeOut     Time         `json:"fadeOut"`
	RateMode    string       `json:"rateMode"`
	Spatial     *SpatialEdit `json:"spatial,omitempty"`
}
type Clip struct {
	ID        string     `json:"id"`
	AssetID   string     `json:"assetId"`
	At        Time       `json:"at"`
	Start     Time       `json:"start"`
	End       Time       `json:"end"`
	Speed     Time       `json:"speed"`
	Ramp      *SpeedRamp `json:"ramp,omitempty"`
	Enabled   bool       `json:"enabled"`
	LinkGroup string     `json:"linkGroup,omitempty"`
	Video     *VideoEdit `json:"video,omitempty"`
	Audio     *AudioEdit `json:"audio,omitempty"`
}
type Track struct {
	ID      string `json:"id"`
	Kind    string `json:"kind"`
	Name    string `json:"name"`
	Enabled bool   `json:"enabled"`
	Locked  bool   `json:"locked"`
	Clips   []Clip `json:"clips"`
}
type Transition struct {
	ID         string `json:"id"`
	TrackID    string `json:"trackId"`
	FromClipID string `json:"fromClipId"`
	ToClipID   string `json:"toClipId"`
	Kind       string `json:"kind"`
	Duration   Time   `json:"duration"`
}
type Document struct {
	SchemaMajor int          `json:"schemaMajor"`
	Profile     string       `json:"profile"`
	Output      Output       `json:"output"`
	Duration    Time         `json:"duration"`
	Sources     []Source     `json:"sources"`
	Tracks      []Track      `json:"tracks"`
	Transitions []Transition `json:"transitions"`
}

func outputGeometry(w, h int) bool {
	return (w == 1280 && h == 720) || (w == 720 && h == 1280) || (w == 1920 && h == 1080) || (w == 1080 && h == 1920) || (w == 3840 && h == 2160) || (w == 2160 && h == 3840)
}
func outputRate(t Time) bool {
	if !rate(t) {
		return false
	}
	if t.Denominator == 1 {
		switch t.Numerator {
		case 24, 25, 30, 48, 50, 60, 100, 120, 144, 240:
			return true
		}
	}
	if t.Denominator == 1001 {
		switch t.Numerator {
		case 24000, 30000, 60000, 120000, 240000:
			return true
		}
	}
	return false
}
func stream(n int) bool { return n >= 0 && n <= 255 }
func (v Video) duration() (Time, error) {
	if !pos(v.TimeBase) || v.DurationTicks < 1 || v.DurationTicks > maxSafe {
		return Time{}, bad("source clock")
	}
	return rational(mul(sec(v.DurationTicks), v.TimeBase))
}
func (v Video) validate() error {
	if !stream(v.Stream) || v.Codec != "h264" || v.Width < 2 || v.Height < 2 || v.Width > 3840 || v.Height > 3840 || v.Width%2 != 0 || v.Height%2 != 0 || v.Width*v.Height > 3840*2160 || v.Color != "bt709" || v.BitDepth != 8 || v.PixelAspect != one {
		return bad("unsupported selected source geometry/codec/color")
	}
	if v.Rotation != 0 && v.Rotation != 90 && v.Rotation != 180 && v.Rotation != 270 {
		return bad("source orientation")
	}
	if v.FirstPTSTicks < -maxSafe || v.FirstPTSTicks > maxSafe || v.DurationTicks < 1 || v.DurationTicks > maxSafe || v.FirstPTSTicks > maxSafe-v.DurationTicks || !pos(v.TimeBase) || v.TimeBase.Cmp(one) > 0 || v.FrameCount < 1 || v.FrameCount > MaxFrames {
		return bad("source clock bounds")
	}
	if v.Timing != "cfr" || v.PTSIndex != nil || v.FrameRate == nil || !rate(*v.FrameRate) {
		return bad("initial V2 supports CFR only; verified PTS index adapter not installed")
	}
	d, e := v.duration()
	if e != nil || !bounded(d) || !pos(d) || v.DurationTicks%v.FrameCount != 0 || mul(d, *v.FrameRate).Cmp(sec(v.FrameCount).Rat()) != 0 {
		return bad("source constant-rate clock proof mismatch")
	}
	return nil
}
func (a Audio) validate() error {
	if !stream(a.Stream) || (a.Codec != "aac" && a.Codec != "pcm_s16le") || (a.Channels != 1 && a.Channels != 2) || a.SampleRate != SampleRate || a.DurationSamples < 1 || a.DurationSamples > MaxSamples || !sampleGrid(a.StartOffset) || a.StartOffset.Cmp(sec(-MaxDurationSeconds)) < 0 || a.StartOffset.Cmp(sec(MaxDurationSeconds)) > 0 {
		return bad("unsupported selected audio or clock")
	}
	return nil
}
func (c Clip) destEnd() (Time, error) {
	if !bounded(c.At) || !bounded(c.Start) || !bounded(c.End) || c.Start.Cmp(c.End) >= 0 || !speed(c.Speed) {
		return Time{}, bad("clip time/speed")
	}
	r := new(big.Rat).Sub(c.End.Rat(), c.Start.Rat())
	r.Quo(r, c.Speed.Rat())
	r.Add(r, c.At.Rat())
	return rational(r)
}
func sourceRange(v Video, c Clip) (int64, int64, error) {
	d, e := v.duration()
	if e != nil || c.End.Cmp(d) > 0 || !onGrid(c.Start, v.TimeBase) || !onGrid(c.End, v.TimeBase) {
		return 0, 0, bad("trim outside source clock")
	}
	a, e := ceil(mul(c.Start, *v.FrameRate))
	if v.Codec == "still" {
		a, e = floor(mul(c.Start, *v.FrameRate))
	}
	if e != nil {
		return 0, 0, e
	}
	b, e := ceil(mul(c.End, *v.FrameRate))
	if e != nil || a >= b || b > v.FrameCount {
		return 0, 0, bad("trim contains no eligible source frame")
	}
	return a, b, nil
}
