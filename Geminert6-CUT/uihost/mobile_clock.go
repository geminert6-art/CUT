package main

import (
	"reflect"

	"github.com/geminert6-art/cut/timeline"
)

// sameQualifiedSource is ONLY called with sourceProbe/audioProbe's fully
// decoded receipt, not an untrusted metadata assertion. Mobile's shared Go
// broker records canonical CFR presentation ticks (1/30) instead of the
// literal container timescale. For its qualified 720p30 profile, a literal
// exact subdivision of one presentation tick and canonical 1/30 describe
// the same half-open frame grid. Every other metadata field stays exact.
//
// It returns no mutated declaration and never changes actual original
// bytes. In particular, variable cadence, shifted audio, geometry,
// duration, stream/codec/rotation, and arbitrary other clocks are NOT
// interchangeable. The portable journal remains the original declaration.
func sameQualifiedSource(actual, declared timeline.Source) bool {
	if reflect.DeepEqual(actual, declared) {
		return true
	}
	a, d := actual.Video, declared.Video
	zero := timeline.Time{Numerator: 0, Denominator: 1}
	one := timeline.Time{Numerator: 1, Denominator: 1}
	canonical := timeline.Time{Numerator: 1, Denominator: 30}
	rate := timeline.Time{Numerator: 30, Denominator: 1}
	if a == nil || d == nil || d.TimeBase != canonical || a.TimeBase == canonical ||
		a.Stream != 0 || a.Codec != "h264" || a.Width != 1280 || a.Height != 720 ||
		a.Rotation != 0 || a.Color != "bt709" || a.BitDepth != 8 || a.PixelAspect != one ||
		a.Timing != "cfr" || a.FrameRate == nil || *a.FrameRate != rate ||
		a.FirstPTS != zero || len(a.PTS) != 0 || !exactFrame(a.Duration) ||
		a.Duration.Numerator < 1 || a.Duration.Cmp(timeline.Time{Numerator: 120, Denominator: 1}) > 0 {
		return false
	}
	// sourceProbe also proves every decoded best-effort frame PTS equals
	// index*step, exact duration, progressive frames and one packet per frame.
	tb := a.TimeBase
	if !tb.Valid() || tb.Numerator < 1 || tb.Numerator > 1000000 || tb.Denominator%(tb.Numerator*30) != 0 {
		return false
	}
	if au := actual.Audio; au != nil && (au.Stream != 1 || au.Codec != "aac" || au.SampleRate != 48000 ||
		(au.Channels != 1 && au.Channels != 2) || au.StartOffset != zero || au.Duration.Cmp(timeline.Time{Numerator: 45008, Denominator: 375}) > 0) {
		return false
	}

	// The only equivalence is that single video clock. Copy before comparing.
	video := *a
	video.TimeBase = canonical
	actual.Video = &video
	return reflect.DeepEqual(actual, declared)
}
