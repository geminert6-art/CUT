package timeline2

// Strict journal-only linked trim transaction for the separate paired fixture
// host. Both clips and duration move in a single durable revision.
type PairedPilotTrim struct {
	AssetID           string `json:"assetId"`
	VideoTrackID      string `json:"videoTrackId"`
	AudioTrackID      string `json:"audioTrackId"`
	VideoClipID       string `json:"videoClipId"`
	AudioClipID       string `json:"audioClipId"`
	GroupID           string `json:"groupId"`
	FirstFrame        int64  `json:"firstFrame"`
	EndFrameExclusive int64  `json:"endFrameExclusive"`
}

func (p PairedPilotTrim) Validate() error {
	seen := map[string]bool{}
	for _, id := range []string{p.AssetID, p.VideoTrackID, p.AudioTrackID, p.VideoClipID, p.AudioClipID, p.GroupID} {
		if !uuid.MatchString(id) || seen[id] {
			return bad("distinct paired trim identities required")
		}
		seen[id] = true
	}
	if p.FirstFrame < 0 || p.EndFrameExclusive <= p.FirstFrame || p.EndFrameExclusive > PilotSourceFrames {
		return bad("invalid paired trim interval")
	}
	return nil
}

// A source descriptor is not a verification receipt; only a host with
// authenticated, independently proven media may publish a paired source.
func PairedPilotSource(s Source) bool {
	return uuid.MatchString(s.AssetID) && s.Still == nil && PilotVideo(s.Video) && s.Video.TimeBase == (Time{Numerator: 1, Denominator: 30000}) && s.Video.DurationTicks == s.Video.FrameCount*1000 && s.Audio != nil && s.Audio.Stream == 1 && s.Audio.Codec == "aac" && s.Audio.Channels == 2 && s.Audio.SampleRate == SampleRate && s.Audio.StartOffset == zero && s.Audio.DurationSamples == s.Video.FrameCount*1600
}

// PairedPilotShape is a read-only exact linked-room document contract.
// The original/receipt and actual media are independently qualified by host.
func PairedPilotShape(d Document) bool { return pairedPilotShape(d) }
func pairedPilotShape(d Document) bool {
	if d.Validate() != nil || d.Output != PilotOutput() || len(d.Transitions) != 0 || len(d.Sources) != 1 || !PairedPilotSource(d.Sources[0]) {
		return false
	}
	if len(d.Tracks) == 0 {
		return d.Duration == (Time{Numerator: 1, Denominator: 30})
	}
	if len(d.Tracks) != 2 {
		return false
	}
	v, a := d.Tracks[0], d.Tracks[1]
	if v.Kind != "video" || a.Kind != "audio" || v.Name != "Linked video" || a.Name != "Linked audio" || !v.Enabled || !a.Enabled || v.Locked || a.Locked || len(v.Clips) != 1 || len(a.Clips) != 1 {
		return false
	}
	vc, ac := v.Clips[0], a.Clips[0]
	first, f := PilotOrdinal(vc.Start)
	end, e := PilotOrdinal(vc.End)
	n, dur := PilotOrdinal(d.Duration)
	s := PairedPilotTrim{d.Sources[0].AssetID, v.ID, a.ID, vc.ID, ac.ID, vc.LinkGroup, first, end}
	return f && e && dur && n == end-first && end <= d.Sources[0].Video.FrameCount && s.Validate() == nil && vc.AssetID == s.AssetID && ac.AssetID == s.AssetID && vc.Enabled && ac.Enabled && ac.LinkGroup == vc.LinkGroup && vc.At == zero && ac.At == zero && vc.Start == ac.Start && vc.End == ac.End && vc.Speed == one && ac.Speed == one && vc.Ramp == nil && ac.Ramp == nil && vc.Audio == nil && ac.Video == nil && vc.Video != nil && *vc.Video == NeutralVideoEdit() && ac.Audio != nil && *ac.Audio == (AudioEdit{RateMode: "none", FadeIn: zero, FadeOut: zero})
}
func SetPairedPilotTrim(p PairedPilotTrim) Edit {
	return func(d *Document) error {
		if d == nil || p.Validate() != nil || !pairedPilotShape(*d) || d.Sources[0].AssetID != p.AssetID || p.EndFrameExclusive > d.Sources[0].Video.FrameCount {
			return bad("one verified paired source and exact trim required")
		}
		if len(d.Tracks) == 2 {
			v, a := d.Tracks[0], d.Tracks[1]
			if v.ID != p.VideoTrackID || a.ID != p.AudioTrackID || v.Clips[0].ID != p.VideoClipID || a.Clips[0].ID != p.AudioClipID || v.Clips[0].LinkGroup != p.GroupID {
				return bad("saved pair identities differ")
			}
		}
		start, _ := PilotTime(p.FirstFrame)
		end, _ := PilotTime(p.EndFrameExclusive)
		duration, _ := PilotTime(p.EndFrameExclusive - p.FirstFrame)
		ve := NeutralVideoEdit()
		vc := Clip{ID: p.VideoClipID, AssetID: p.AssetID, At: zero, Start: start, End: end, Speed: one, Enabled: true, LinkGroup: p.GroupID, Video: &ve}
		ac := Clip{ID: p.AudioClipID, AssetID: p.AssetID, At: zero, Start: start, End: end, Speed: one, Enabled: true, LinkGroup: p.GroupID, Audio: &AudioEdit{RateMode: "none", FadeIn: zero, FadeOut: zero}}
		next := *d
		next.Duration = duration
		next.Tracks = []Track{{ID: p.VideoTrackID, Kind: "video", Name: "Linked video", Enabled: true, Clips: []Clip{vc}}, {ID: p.AudioTrackID, Kind: "audio", Name: "Linked audio", Enabled: true, Clips: []Clip{ac}}}
		if !pairedPilotShape(next) {
			return bad("paired trim would not preserve exact linked state")
		}
		*d = next
		return nil
	}
}
