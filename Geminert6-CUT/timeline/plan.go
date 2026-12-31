package timeline

import (
	"encoding/json"
	"fmt"
	"math/big"
	"reflect"
	"regexp"
	"sort"
)

type AudioSlice struct {
	AssetID           string `json:"assetId"`
	Stream            int    `json:"stream"`
	SourceStartSample int64  `json:"sourceStartSample"`
	SourceEndSample   int64  `json:"sourceEndSample"`
	OutputStartSample int64  `json:"outputStartSample"`
	OutputEndSample   int64  `json:"outputEndSample"`
	GainMilliDB       int    `json:"gainMilliDb"`
}
type Segment struct {
	ClipID            string      `json:"clipId"`
	AssetID           string      `json:"assetId"`
	VideoStream       int         `json:"videoStream"`
	SourceStart       Time        `json:"sourceStart"`
	SourceEnd         Time        `json:"sourceEnd"`
	SourceFirstFrame  int64       `json:"sourceFirstFrame"`
	SourceEndFrame    int64       `json:"sourceEndFrame"`
	OutputFirstFrame  int64       `json:"outputFirstFrame"`
	OutputEndFrame    int64       `json:"outputEndFrame"`
	OutputFirstSample int64       `json:"outputFirstSample"`
	OutputEndSample   int64       `json:"outputEndSample"`
	Rotation          int         `json:"rotation"`
	OriginalAudio     *AudioSlice `json:"originalAudio,omitempty"`
}
type Plan struct {
	FrameRate  Time        `json:"frameRate"`
	Width      int         `json:"width"`
	Height     int         `json:"height"`
	SampleRate int         `json:"sampleRate"`
	Frames     int64       `json:"frames"`
	Samples    int64       `json:"samples"`
	Segments   []Segment   `json:"segments"`
	Voiceover  *AudioSlice `json:"voiceover,omitempty"`
}

func (p Plan) Bytes() []byte {
	b, e := json.MarshalIndent(p, "", "  ")
	if e != nil {
		panic(e)
	}
	return b
}
func sampleAtFrame(n int64, fps Time) int64 {
	t := new(big.Rat).Quo(makeRate(n).Rat(), fps.Rat())
	s, _ := rounded(new(big.Rat).Mul(t, makeRate(SampleRate).Rat()))
	return s
}
func integer(t *big.Rat) int64 { return new(big.Int).Quo(t.Num(), t.Denom()).Int64() }
func ticks(t Time) int64       { return integer(new(big.Rat).Mul(t.Rat(), makeRate(SampleRate).Rat())) }

func originalAudio(c Clip, s Source, outStart, outEnd int64) *AudioSlice {
	if c.Muted || s.Audio == nil {
		return nil
	}
	a := s.Audio
	rate := makeRate(SampleRate).Rat()
	offset := a.StartOffset.Rat()
	first := max(int64(0), ceil(new(big.Rat).Mul(new(big.Rat).Sub(c.Start.Rat(), offset), rate)))
	end := min(ticks(a.Duration), ceil(new(big.Rat).Mul(new(big.Rat).Sub(c.End.Rat(), offset), rate)))
	if end <= first {
		return nil
	}
	at := new(big.Rat).Mul(new(big.Rat).Sub(offset, c.Start.Rat()), rate)
	at.Add(at, makeRate(first).Rat())
	delay, e := rounded(at)
	if e != nil {
		return nil
	}
	dest := outStart + delay
	end = min(end, first+max(int64(0), outEnd-dest))
	if end <= first {
		return nil
	}
	return &AudioSlice{c.AssetID, a.Stream, first, end, dest, dest + end - first, c.GainMilliDB}
}

func (d Document) Plan() (Plan, error) {
	if e := d.Validate(); e != nil {
		return Plan{}, e
	}
	if len(d.Clips) == 0 {
		return Plan{}, bad("cannot export empty timeline")
	}
	p := Plan{FrameRate: d.FrameRate, Width: d.Width, Height: d.Height, SampleRate: d.SampleRate, Segments: make([]Segment, 0, len(d.Clips))}
	byID := map[string]Source{}
	for _, s := range d.Sources {
		byID[s.AssetID] = s
	}
	total := new(big.Rat)
	for _, c := range d.Clips {
		src := byID[c.AssetID]
		a, b := src.Video.sourceRange(c.Start, c.End)
		total.Add(total, new(big.Rat).Sub(c.End.Rat(), c.Start.Rat()))
		end, e := rounded(new(big.Rat).Mul(total, d.FrameRate.Rat()))
		if e != nil {
			return Plan{}, e
		}
		endSample := sampleAtFrame(end, d.FrameRate)
		p.Segments = append(p.Segments, Segment{ClipID: c.ID, AssetID: c.AssetID, VideoStream: src.Video.Stream, SourceStart: c.Start, SourceEnd: c.End, SourceFirstFrame: a, SourceEndFrame: b, OutputFirstFrame: p.Frames, OutputEndFrame: end, OutputFirstSample: p.Samples, OutputEndSample: endSample, Rotation: src.Video.Rotation, OriginalAudio: originalAudio(c, src, p.Samples, endSample)})
		p.Frames, p.Samples = end, endSample
	}
	if v := d.Voiceover; v != nil && !v.Muted {
		a := byID[v.AssetID].Audio
		first, end, at := ticks(v.Start), ticks(v.End), ticks(v.At)
		p.Voiceover = &AudioSlice{v.AssetID, a.Stream, first, end, at, at + end - first, v.GainMilliDB}
	}
	return p, nil
}

// SourceFrameAt chooses the latest presentation sample at/before the output
// tick, then clamps it to the eligible half-open source interval. This may
// duplicate a source frame, but never reveals a discarded frame or reads an
// unselected track. The output frame grid is stable across the whole timeline.
// Caller supplies a source from the validated document and its generated plan.
func SourceFrameAt(s Segment, v Video, outputFrame int64, fps Time) (int64, error) {
	if e := v.validate(); e != nil {
		return 0, e
	}
	if !rate(fps) || !nonneg(s.SourceStart) || !duration(s.SourceEnd) || s.SourceStart.Cmp(s.SourceEnd) >= 0 || s.SourceEnd.Cmp(v.Duration) > 0 || s.VideoStream != v.Stream || s.OutputFirstFrame < 0 || s.OutputEndFrame > MaxDurationSeconds*120 || s.OutputEndFrame <= s.OutputFirstFrame || outputFrame < s.OutputFirstFrame || outputFrame >= s.OutputEndFrame {
		return 0, bad("frame outside selected segment")
	}
	first, end := v.sourceRange(s.SourceStart, s.SourceEnd)
	if first >= end || first != s.SourceFirstFrame || end != s.SourceEndFrame {
		return 0, bad("inconsistent selected source range")
	}
	r := new(big.Rat).Add(s.SourceStart.Rat(), new(big.Rat).Quo(makeRate(outputFrame-s.OutputFirstFrame).Rat(), fps.Rat()))
	var i int64
	if v.Timing == "cfr" {
		i = integer(new(big.Rat).Mul(r, v.FrameRate.Rat()))
	} else {
		i = int64(sort.Search(len(v.PTS), func(i int) bool { return v.PTS[i].Rat().Cmp(r) > 0 })) - 1
	}
	return max(first, min(i, end-1)), nil
}

// Export admission requires a fresh host decoder/encoder probe. A manifest
// mediaType string, extension, or the mere existence of a codec is NOT proof.
type AssetProbe struct {
	AssetID         string
	Sha256          string
	DecoderVerified bool
	Video           *Video
	Audio           *Audio
}
type HostProfile struct{ H264AACMP4, SDR720or1080, ExactFrameAndSample, PhysicallyCuts, Orientation, PCMOverlay, GainMute bool }

var digest = regexp.MustCompile(`^[0-9a-f]{64}$`)

func (d Document) RequireExport(expected map[string]string, probes []AssetProbe, h HostProfile) (Plan, error) {
	p, e := d.Plan()
	if e != nil {
		return p, e
	}
	if !h.H264AACMP4 || !h.SDR720or1080 || !h.ExactFrameAndSample || !h.PhysicallyCuts {
		return Plan{}, bad("host has not qualified this output encoding profile")
	}
	used := map[string]bool{}
	for _, s := range p.Segments {
		used[s.AssetID] = true
		if s.Rotation != 0 && !h.Orientation {
			return Plan{}, bad("host cannot render rotation")
		}
		if s.OriginalAudio == nil || s.OriginalAudio.GainMilliDB != 0 {
			if !h.GainMute {
				return Plan{}, bad("host cannot render gain/mute/silence")
			}
		}
	}
	if p.Voiceover != nil {
		used[p.Voiceover.AssetID] = true
		if !h.PCMOverlay || (p.Voiceover.GainMilliDB != 0 && !h.GainMute) {
			return Plan{}, bad("host cannot render voiceover")
		}
	}
	byID := map[string]AssetProbe{}
	for _, q := range probes {
		if !uuid.MatchString(q.AssetID) || byID[q.AssetID].AssetID != "" {
			return Plan{}, bad("ambiguous decoder probe")
		}
		byID[q.AssetID] = q
	}
	for _, s := range d.Sources {
		if !used[s.AssetID] {
			continue
		}
		q := byID[s.AssetID]
		if !digest.MatchString(expected[s.AssetID]) || q.Sha256 != expected[s.AssetID] || !q.DecoderVerified || !reflect.DeepEqual(q.Video, s.Video) || !reflect.DeepEqual(q.Audio, s.Audio) {
			return Plan{}, bad("selected original missing, digest mismatch, or decoder profile changed")
		}
	}
	return p, nil
}

// Evidence is supplied by an independent decoder of the temporary output.
// Merely probing MP4 edit lists is insufficient: decode stored media samples
// and confirm no cut-away frame, extra track or hidden preroll is present.
type OutputEvidence struct {
	VideoCodec, AudioCodec, Container                       string
	VideoTracks, AudioTracks, OtherTracks                   int
	Width, Height, Rotation, SampleRate                     int
	FrameRate                                               Time
	Frames, PresentedAudioSamples                           int64
	CompleteDecode, NoHiddenSourceSamples, OrientationBaked bool
}

func (p Plan) CheckOutput(q OutputEvidence) error {
	if q.VideoCodec != "h264" || q.AudioCodec != "aac" || q.Container != "mp4" || q.VideoTracks != 1 || q.AudioTracks != 1 || q.OtherTracks != 0 || q.Width != p.Width || q.Height != p.Height || q.FrameRate != p.FrameRate || q.SampleRate != p.SampleRate || q.Frames != p.Frames || q.Rotation != 0 || !q.CompleteDecode || !q.NoHiddenSourceSamples || !q.OrientationBaked {
		return bad("render verification failed: output profile or complete decoded samples")
	}
	// MP4 AAC encoder padding may produce up to one frame of surplus/shortfall
	// after the independently reported priming/padding treatment.
	if q.PresentedAudioSamples < max(0, p.Samples-1024) || q.PresentedAudioSamples > p.Samples+1024 {
		return fmt.Errorf("audio presentation count differs from expected %d", p.Samples)
	}
	return nil
}
