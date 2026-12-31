package streammedia

import (
	"bytes"
	"strings"
	"testing"

	"github.com/geminert6-art/cut/timeline"
	"github.com/geminert6-art/cut/timeline2"
)

func silentFixture(t *testing.T, rate, frames int64) timeline2.Document {
	t.Helper()
	fps := timeline2.Time{Numerator: rate, Denominator: 1}
	zero := timeline2.Time{Numerator: 0, Denominator: 1}
	one := timeline2.Time{Numerator: 1, Denominator: 1}
	dur, e := timeline.Frames(frames, fps)
	if e != nil {
		t.Fatal(e)
	}
	v := timeline2.Video{Stream: 0, Codec: "h264", Width: 1280, Height: 720, Rotation: 0, Color: "bt709", BitDepth: 8, PixelAspect: one, TimeBase: timeline2.Time{Numerator: 1, Denominator: 1000 * rate}, FirstPTSTicks: 0, DurationTicks: frames * 1000, FrameCount: frames, Timing: "cfr", FrameRate: &fps}
	still, e := timeline2.NewStillSource(recID(88), timeline2.Still{Format: "png", Width: 31, Height: 17, HasAlpha: true})
	if e != nil {
		t.Fatal(e)
	}
	edit := timeline2.NeutralVideoEdit()
	return timeline2.Document{SchemaMajor: 2, Profile: timeline2.Profile, Output: timeline2.Output{Width: v.Width, Height: v.Height, FrameRate: fps, SampleRate: 48000, Color: "bt709", BitDepth: 8}, Duration: dur, Sources: []timeline2.Source{{AssetID: recID(1), Video: &v}, {AssetID: recID(2), Audio: &timeline2.Audio{Stream: 0, Codec: "pcm_s16le", Channels: 2, SampleRate: 48000, StartOffset: zero, DurationSamples: 48000}}, still}, Tracks: []timeline2.Track{{ID: recID(12), Kind: "audio", Name: "Empty audio", Enabled: true, Clips: []timeline2.Clip{}}, {ID: recID(10), Kind: "video", Name: "Video", Enabled: true, Clips: []timeline2.Clip{{ID: recID(11), AssetID: recID(1), At: zero, Start: zero, End: dur, Speed: one, Enabled: true, Video: &edit}}}}, Transitions: []timeline2.Transition{}}
}
func silentOpts(maxFrames int64) DirectOptions {
	return DirectOptions{MaxAssetBytes: 8 << 30, MaxSpoolBytes: 128 << 20, MaxOutputBytes: 128 << 20, MaxFrames: maxFrames, MaxClips: 64, MaxDecodedFrames: 1200000}
}
func TestSilentDirectAdmissionDetachedSelectedSnapshot(t *testing.T) {
	d := silentFixture(t, 30, 6)
	original, e := d.Bytes()
	if e != nil {
		t.Fatal(e)
	}
	o := silentOpts(6)
	a, e := AdmitDirectVideo(d, o)
	if e != nil {
		t.Fatal(e)
	}
	if a.DecodeFrames != 54 || a.ReservedBytes != 256<<20 || len(a.SourceIDs) != 1 || a.SourceIDs[0] != recID(1) || len(a.Snapshot.Sources) != 1 || len(a.Snapshot.Tracks) != 1 || a.Plan.Frames != 6 || a.Snapshot.Tracks[0].ID != recID(10) {
		t.Fatal(a)
	}
	a.Snapshot.Sources[0].Video.Width = 2
	a.Snapshot.Tracks[0].Clips[0].Video.OpacityPermille = 0
	unchanged, e := d.Bytes()
	if e != nil || !bytes.Equal(original, unchanged) {
		t.Fatal("saved full document altered by render snapshot")
	}
	for _, mutate := range []func(*timeline2.Document){
		func(d *timeline2.Document) {
			d.Tracks[0].Clips = append(d.Tracks[0].Clips, timeline2.Clip{ID: recID(91), AssetID: recID(2), At: timeline2.Time{Numerator: 0, Denominator: 1}, Start: timeline2.Time{Numerator: 0, Denominator: 1}, End: timeline2.Time{Numerator: 1, Denominator: 5}, Speed: timeline2.Time{Numerator: 1, Denominator: 1}, Enabled: false, Audio: &timeline2.AudioEdit{RateMode: "none", FadeIn: timeline2.Time{Numerator: 0, Denominator: 1}, FadeOut: timeline2.Time{Numerator: 0, Denominator: 1}}})
		},
		func(d *timeline2.Document) { d.Tracks[1].Clips[0].Video.OpacityPermille = 0 },
		func(d *timeline2.Document) { d.Tracks[1].Clips[0].AssetID = recID(88) },
		func(d *timeline2.Document) { d.Tracks[1].Clips[0].Enabled = false },
	} {
		x := silentFixture(t, 30, 6)
		mutate(&x)
		if _, e := AdmitDirectVideo(x, o); e == nil {
			t.Fatal("nonempty hidden/audio/effected/still edit discarded")
		}
	}
}
func TestSilentDirectAdmissionRefusesHour240BeforeAnyExecution(t *testing.T) {
	d := silentFixture(t, 240, 3600*240)
	o := silentOpts(3600 * 240)
	if _, e := SilentDirectSnapshot(d); e != nil {
		t.Fatal("editing clock should be valid", e)
	}
	if _, e := AdmitDirectVideo(d, o); e == nil || !strings.Contains(e.Error(), "decode work") {
		t.Fatal("render budget inconsistent", e)
	}
	// Same exact 1h duration at 30 fps: 108000 timeline frames, 972000
	// required source/encoded/verification frames within 1.2M budget.
	d = silentFixture(t, 30, 3600*30)
	o = silentOpts(3600 * 30)
	a, e := AdmitDirectVideo(d, o)
	if e != nil || a.DecodeFrames != 972000 {
		t.Fatal("qualified arithmetic", a.DecodeFrames, e)
	}
	t.Log("exact 1h240 editable clock refused by pure render decode-work gate; 1h30 arithmetic admitted without pretending actual media was rendered")
}
