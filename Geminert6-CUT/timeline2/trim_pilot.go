package timeline2

import "github.com/geminert6-art/cut/timeline"

// The source-only Windows pilot has a dedicated collection. Its small
// journal command replaces trim, clip and export duration as one revision.
const PilotSourceFrames int64 = 120

func PilotOutput() Output {
	return Output{Width: 1280, Height: 720, FrameRate: Time{Numerator: 30, Denominator: 1}, SampleRate: 48000, Color: "bt709", BitDepth: 8}
}
func PilotVideo(v *Video) bool {
	one := Time{Numerator: 1, Denominator: 1}
	rate := PilotOutput().FrameRate
	return v != nil && v.Stream == 0 && v.Codec == "h264" && v.Width == 1280 && v.Height == 720 && v.Rotation == 0 && v.Color == "bt709" && v.BitDepth == 8 && v.PixelAspect == one && v.Timing == "cfr" && v.FirstPTSTicks == 0 && v.PTSIndex == nil && v.FrameRate != nil && *v.FrameRate == rate && v.FrameCount >= 1 && v.FrameCount <= PilotSourceFrames
}
func PilotTime(frame int64) (Time, error) {
	if frame < 0 || frame > PilotSourceFrames {
		return Time{}, bad("trim frame outside source limit")
	}
	return timeline.NewTime(frame, 30)
}
func PilotOrdinal(t Time) (int64, bool) {
	if !t.Valid() || t.Numerator < 0 || t.Denominator > 30 || t.Numerator > 120 || (t.Numerator*30)%t.Denominator != 0 {
		return 0, false
	}
	n := t.Numerator * 30 / t.Denominator
	return n, n <= PilotSourceFrames
}
func PilotShape(d Document) bool {
	if d.Output != PilotOutput() || len(d.Transitions) != 0 || len(d.Sources) > 1 || len(d.Tracks) > 1 {
		return false
	}
	if len(d.Sources) == 1 {
		s := d.Sources[0]
		if s.Audio != nil || s.Still != nil || !PilotVideo(s.Video) {
			return false
		}
	}
	if len(d.Tracks) == 0 {
		return d.Duration == (Time{Numerator: 1, Denominator: 30})
	}
	if len(d.Sources) != 1 {
		return false
	}
	t := d.Tracks[0]
	if t.Kind != "video" || t.Name != "Trim" || !t.Enabled || t.Locked || len(t.Clips) != 1 {
		return false
	}
	c := t.Clips[0]
	zero := Time{Numerator: 0, Denominator: 1}
	one := Time{Numerator: 1, Denominator: 1}
	neutral := NeutralVideoEdit()
	a, ok := PilotOrdinal(c.Start)
	b, ok2 := PilotOrdinal(c.End)
	n, ok3 := PilotOrdinal(d.Duration)
	return ok && ok2 && ok3 && a < b && b <= d.Sources[0].Video.FrameCount && n == b-a && c.AssetID == d.Sources[0].AssetID && c.At == zero && c.Speed == one && c.Ramp == nil && c.Enabled && c.LinkGroup == "" && c.Audio == nil && c.Video != nil && *c.Video == neutral
}
func setPilotTrim(track, clip string, start, end Time) Edit {
	return func(d *Document) error {
		if !PilotShape(*d) || len(d.Sources) != 1 || !uuid.MatchString(track) || !uuid.MatchString(clip) || track == clip || track == d.Sources[0].AssetID || clip == d.Sources[0].AssetID {
			return bad("one verified neutral 720p30 trim project required")
		}
		a, ok := PilotOrdinal(start)
		b, ok2 := PilotOrdinal(end)
		if !ok || !ok2 || a >= b || b > d.Sources[0].Video.FrameCount {
			return bad("exact in / exclusive end frames required")
		}
		if len(d.Tracks) > 0 && (d.Tracks[0].ID != track || d.Tracks[0].Clips[0].ID != clip) {
			return bad("saved trim identity differs")
		}
		dur, _ := PilotTime(b - a)
		neutral := NeutralVideoEdit()
		d.Duration = dur
		d.Tracks = []Track{{ID: track, Kind: "video", Name: "Trim", Enabled: true, Clips: []Clip{{ID: clip, AssetID: d.Sources[0].AssetID, At: Time{Numerator: 0, Denominator: 1}, Start: start, End: end, Speed: Time{Numerator: 1, Denominator: 1}, Enabled: true, Video: &neutral}}}}
		return nil
	}
}
