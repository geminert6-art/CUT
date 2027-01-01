package timeline2

// ValidateAVSources validates the narrow, separately qualified embedded
// video/audio derivative profile as one pair. The trusted host is responsible
// for proving that both actually derive from one original/SHA receipt. This
// model checks exact catalog roles and clocks without accessing filesystem.
func ValidateAVSources(sources []Source) error {
	if len(sources) != 2 {
		return bad("embedded A/V operation requires exactly video then audio sources")
	}
	v, a := sources[0], sources[1]
	if !uuid.MatchString(v.AssetID) || !uuid.MatchString(a.AssetID) || v.AssetID == a.AssetID || v.Video == nil || v.Audio != nil || v.Still != nil || a.Audio == nil || a.Video != nil || a.Still != nil {
		return bad("embedded A/V source roles or identities differ")
	}
	video, audio := *v.Video, *a.Audio
	if e := video.validate(); e != nil {
		return e
	}
	if e := audio.validate(); e != nil {
		return e
	}
	if video.Stream != 0 || video.FirstPTSTicks != 0 || video.Rotation != 0 || video.TimeBase.Numerator != 1 || video.TimeBase.Denominator > 1<<30 ||
		video.FrameRate == nil || video.FrameRate.Denominator != 1 || !outputRate(*video.FrameRate) || SampleRate%video.FrameRate.Numerator != 0 ||
		audio.Stream != 0 || audio.Codec != "pcm_s16le" || audio.Channels != 2 || audio.StartOffset != zero {
		return bad("embedded A/V derivatives must be qualified zero-origin integer-CFR video and stereo PCM")
	}
	t, e := video.duration()
	if e != nil || !sampleGrid(t) {
		return bad("embedded video duration is not exact on sample grid")
	}
	n, e := sample(t)
	if e != nil || n != audio.DurationSamples {
		return bad("embedded paired source durations differ")
	}
	return nil
}

func cloneAVSources(sources []Source) []Source {
	if len(sources) != 2 {
		return nil
	}
	v, a := sources[0], sources[1]
	if v.Video != nil {
		n := *v.Video
		if n.FrameRate != nil {
			rate := *n.FrameRate
			n.FrameRate = &rate
		}
		v.Video = &n
	}
	if a.Audio != nil {
		n := *a.Audio
		a.Audio = &n
	}
	return []Source{v, a}
}

// AddAVSources adds the video and audio catalog entries in a single edit.
// Neither entry is committed if either conflicts or fails validation.
func AddAVSources(sources []Source) Edit {
	pair := cloneAVSources(sources)
	return func(d *Document) error {
		if d == nil {
			return bad("missing document")
		}
		if e := ValidateAVSources(pair); e != nil {
			return e
		}
		if len(d.Sources) > MaxSources-2 {
			return bad("paired source catalog capacity")
		}
		for _, s := range d.Sources {
			if s.AssetID == pair[0].AssetID || s.AssetID == pair[1].AssetID {
				return bad("paired source identity already exists")
			}
		}
		next := *d
		next.Sources = append(append([]Source{}, d.Sources...), cloneAVSources(pair)...)
		if e := next.Validate(); e != nil {
			return e
		}
		*d = next
		return nil
	}
}

// AVPairInsert places both clips with identical shared source trim and
// timeline start. The host must separately authorize their common lineage.
// They start synchronized and independently editable (no unsupported
// LinkGroup is set). Speed, video correction and audio effects can be edited
// independently by subsequent ordinary commands.
type AVPairInsert struct {
	VideoTrackID string `json:"videoTrackId"`
	AudioTrackID string `json:"audioTrackId"`
	VideoClipID  string `json:"videoClipId"`
	AudioClipID  string `json:"audioClipId"`
	VideoAssetID string `json:"videoAssetId"`
	AudioAssetID string `json:"audioAssetId"`
	At           Time   `json:"at"`
	Start        Time   `json:"start"`
	End          Time   `json:"end"`
}

func (p AVPairInsert) Validate() error {
	ids := []string{p.VideoTrackID, p.AudioTrackID, p.VideoClipID, p.AudioClipID, p.VideoAssetID, p.AudioAssetID}
	seen := map[string]bool{}
	for _, id := range ids {
		if !uuid.MatchString(id) || seen[id] {
			return bad("paired insertion distinct clip, track and source identities required")
		}
		seen[id] = true
	}
	if !bounded(p.At) || !bounded(p.Start) || !bounded(p.End) || p.Start.Cmp(p.End) >= 0 || !sampleGrid(p.At) || !sampleGrid(p.Start) || !sampleGrid(p.End) {
		return bad("paired insertion must use exact nonempty source/sample bounds")
	}
	return nil
}

func InsertAVPair(p AVPairInsert) Edit {
	return func(d *Document) error {
		if d == nil {
			return bad("missing document")
		}
		if e := p.Validate(); e != nil {
			return e
		}
		if !outputRate(d.Output.FrameRate) || !bounded(d.Duration) {
			return bad("invalid paired output profile")
		}
		vt, e := findTrack(d, p.VideoTrackID)
		if e != nil {
			return e
		}
		at, e := findTrack(d, p.AudioTrackID)
		if e != nil {
			return e
		}
		if d.Tracks[vt].Kind != "video" || d.Tracks[at].Kind != "audio" || d.Tracks[vt].Locked || d.Tracks[at].Locked || !d.Tracks[vt].Enabled || !d.Tracks[at].Enabled {
			return bad("paired insertion requires enabled unlocked video and audio tracks")
		}
		pair := make([]Source, 2)
		found := 0
		for _, s := range d.Sources {
			if s.AssetID == p.VideoAssetID {
				pair[0] = s
				found++
			}
			if s.AssetID == p.AudioAssetID {
				pair[1] = s
				found++
			}
		}
		if found != 2 {
			return bad("paired insertion source missing")
		}
		if e = ValidateAVSources(pair); e != nil {
			return e
		}
		for _, t := range d.Tracks {
			for _, c := range t.Clips {
				if c.ID == p.VideoClipID || c.ID == p.AudioClipID {
					return bad("paired clip identity already exists")
				}
			}
		}
		v := pair[0].Video
		sourceDuration, e := v.duration()
		if e != nil || p.End.Cmp(sourceDuration) > 0 || !mul(p.Start, *v.FrameRate).IsInt() || !mul(p.End, *v.FrameRate).IsInt() || !onGrid(p.Start, v.TimeBase) || !onGrid(p.End, v.TimeBase) {
			return bad("paired source trim requires exact video frame and audio sample boundaries")
		}
		vc := Clip{ID: p.VideoClipID, AssetID: p.VideoAssetID, At: p.At, Start: p.Start, End: p.End, Speed: one, Enabled: true}
		ve := NeutralVideoEdit()
		vc.Video = &ve
		ac := Clip{ID: p.AudioClipID, AssetID: p.AudioAssetID, At: p.At, Start: p.Start, End: p.End, Speed: one, Enabled: true, Audio: &AudioEdit{RateMode: "none", FadeIn: zero, FadeOut: zero}}
		end, e := vc.destEnd()
		if e != nil || end.Cmp(d.Duration) > 0 || !sampleGrid(end) || !mul(p.At, d.Output.FrameRate).IsInt() || !mul(end, d.Output.FrameRate).IsInt() {
			return bad("paired placement requires exact output frame and audio sample boundaries")
		}
		next := *d
		next.Tracks = append([]Track{}, d.Tracks...)
		next.Tracks[vt].Clips = append(append([]Clip{}, d.Tracks[vt].Clips...), vc)
		next.Tracks[at].Clips = append(append([]Clip{}, d.Tracks[at].Clips...), ac)
		sortClips(&next.Tracks[vt])
		sortClips(&next.Tracks[at])
		// Full plan validation catches collisions on either lane before
		// mutating the caller's source document, even for a direct Edit call.
		if _, e = next.Plan(); e != nil {
			return e
		}
		*d = next
		return nil
	}
}
