package timeline2

import "testing"

// Exercise the paired source and insertion functions directly. The Android QA
// broker owns source authorization; there is no new general command route.
func pairPilotFixture() (Document, []Source, AVPairInsert) {
	rate := sec(30)
	d := Document{SchemaMajor: 2, Profile: Profile,
		Output:   Output{Width: 1280, Height: 720, FrameRate: rate, SampleRate: 48000, Color: "bt709", BitDepth: 8},
		Duration: Time{Numerator: 4, Denominator: 3}, Sources: []Source{},
		Tracks: []Track{
			{ID: recID(911), Kind: "video", Name: "Video", Enabled: true, Clips: []Clip{}},
			{ID: recID(912), Kind: "audio", Name: "Audio", Enabled: true, Clips: []Clip{}},
		}, Transitions: []Transition{}}
	v := Video{Codec: "h264", Width: 1280, Height: 720, Color: "bt709", BitDepth: 8, PixelAspect: one,
		TimeBase: Time{Numerator: 1, Denominator: 30}, FrameRate: &rate, DurationTicks: 96, FrameCount: 96, Timing: "cfr"}
	a := Audio{Codec: "pcm_s16le", Channels: 2, SampleRate: 48000, StartOffset: zero, DurationSamples: 153600}
	s := []Source{{AssetID: recID(913), Video: &v}, {AssetID: recID(914), Audio: &a}}
	insert := AVPairInsert{VideoTrackID: d.Tracks[0].ID, AudioTrackID: d.Tracks[1].ID,
		VideoClipID: recID(915), AudioClipID: recID(916), VideoAssetID: s[0].AssetID, AudioAssetID: s[1].AssetID,
		At: zero, Start: Time{Numerator: 4, Denominator: 15}, End: Time{Numerator: 8, Denominator: 5}}
	return d, s, insert
}

func TestAVPairPilotExactTrim(t *testing.T) {
	d, s, insert := pairPilotFixture()
	if err := AddAVSources(s)(&d); err != nil {
		t.Fatal(err)
	}
	// Once accepted the catalog must not alias the caller's mutable parameters.
	s[0].Video.FrameRate.Numerator = 60
	s[1].Audio.DurationSamples = 1
	if err := InsertAVPair(insert)(&d); err != nil {
		t.Fatal(err)
	}
	plan, err := d.Plan()
	if err != nil {
		t.Fatal(err)
	}
	if len(d.Tracks[0].Clips) != 1 || len(d.Tracks[1].Clips) != 1 ||
		len(plan.Visuals) != 1 || len(plan.Audio) != 1 {
		t.Fatal("partial placement")
	}
	v, a := plan.Visuals[0], plan.Audio[0]
	if v.SourceFirstFrame != 8 || v.SourceEndFrame != 48 || v.OutputFirstFrame != 0 || v.OutputEndFrame != 40 ||
		a.SourceStartSample != 12800 || a.SourceEndSample != 76800 || a.OutputStartSample != 0 || a.OutputEndSample != 64000 {
		t.Fatalf("video [%d,%d) => [%d,%d); audio [%d,%d) => [%d,%d)", v.SourceFirstFrame, v.SourceEndFrame, v.OutputFirstFrame, v.OutputEndFrame,
			a.SourceStartSample, a.SourceEndSample, a.OutputStartSample, a.OutputEndSample)
	}
}

func TestAVPairPilotRefusedOperationsAreAtomic(t *testing.T) {
	d, s, insert := pairPilotFixture()
	before, err := d.Digest()
	if err != nil {
		t.Fatal(err)
	}
	refuse := func(edit Edit) {
		t.Helper()
		if err := edit(&d); err == nil {
			t.Fatal("invalid operation accepted")
		}
		after, err := d.Digest()
		if err != nil || before != after {
			t.Fatalf("refusal changed the timeline: %v", err)
		}
	}
	s[1].Audio.DurationSamples--
	refuse(AddAVSources(s))
	s[1].Audio.DurationSamples++
	if err := AddAVSources(s)(&d); err != nil {
		t.Fatal(err)
	}
	before, err = d.Digest()
	if err != nil {
		t.Fatal(err)
	}
	refuse(AddAVSources(s))
	for _, m := range []func(*AVPairInsert){
		func(p *AVPairInsert) { p.Start = Time{Numerator: 1, Denominator: 48000} },
		func(p *AVPairInsert) { p.AudioTrackID = p.VideoTrackID },
		func(p *AVPairInsert) { p.AudioAssetID = p.VideoAssetID },
		func(p *AVPairInsert) { p.End = sec(4) },
		func(p *AVPairInsert) { p.At = Time{Numerator: 1, Denominator: 48000} },
	} {
		p := insert
		m(&p)
		refuse(InsertAVPair(p))
	}
	// If only the audio lane collides, the video clip must not be added.
	d.Tracks[1].Clips = []Clip{{ID: recID(917), AssetID: insert.AudioAssetID, At: zero, Start: zero, End: Time{Numerator: 1, Denominator: 30}, Speed: one, Enabled: true,
		Audio: &AudioEdit{RateMode: "none", FadeIn: zero, FadeOut: zero}}}
	before, err = d.Digest()
	if err != nil {
		t.Fatal(err)
	}
	refuse(InsertAVPair(insert))
}
