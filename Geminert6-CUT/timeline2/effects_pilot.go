package timeline2

// PilotEffectsShape preserves the exact single-original trim clock and
// geometry while admitting precisely the Effects Room's selected 1D grade,
// four crop margins, and optionally one linear position move (two keys).
// It checks the document, not the native LUT receipt or actual media.
func PilotEffectsShape(d Document) bool {
	if len(d.Tracks) == 0 {
		return PilotShape(d)
	}
	if len(d.Tracks) != 1 || d.Tracks[0].Name != "Effects" || len(d.Tracks[0].Clips) != 1 {
		return false
	}
	c := d.Tracks[0].Clips[0]
	v := c.Video
	if v == nil || v.Fit != "contain" || v.OpacityPermille != 1000 || v.Transform != nil || v.Color != nil || v.LUT == nil || v.LUT.Format != "cube" || v.LUT.IntensityPermille < 1 || !v.LUT.Valid() || v.validateStatic() != nil {
		return false
	}
	if v.Crop != nil {
		for _, n := range []int{v.Crop.LeftPPM, v.Crop.RightPPM, v.Crop.TopPPM, v.Crop.BottomPPM} {
			if n%1000 != 0 {
				return false
			}
		}
	}
	if v.Motion != nil {
		m := v.Motion.Keys
		n, ok := PilotOrdinal(d.Duration)
		last, e := PilotTime(n - 1)
		if !ok || n < 2 || e != nil || len(m) != 2 || m[0].At != (Time{Denominator: 1}) || m[1].At != last || m[0].Curve != "linear" || m[1].Curve != "hold" {
			return false
		}
		for _, k := range m {
			if k.ScalePermille != 1000 || k.OpacityPermille != 1000 || k.BrightnessOffsetPermille != 0 || k.OffsetXPPM%1000 != 0 || k.OffsetYPPM%1000 != 0 {
				return false
			}
		}
	}
	// Check the neutral structural equivalent without changing a saved edit.
	d.Tracks = append([]Track(nil), d.Tracks...)
	d.Tracks[0].Name = "Trim"
	d.Tracks[0].Clips = append([]Clip(nil), d.Tracks[0].Clips...)
	n := NeutralVideoEdit()
	d.Tracks[0].Clips[0].Video = &n
	return PilotShape(d)
}

// PreparePilotEffects is pure: one atomic revision stores the range,
// duration, clip/track identity and complete authored effect. The host must
// independently admit the currently selected protected LUT before Apply.
func PreparePilotEffects(d Document, track, clip string, start, end Time, video VideoEdit) (Document, error) {
	if !PilotEffectsShape(d) || len(d.Sources) != 1 || !uuid.MatchString(track) || !uuid.MatchString(clip) || track == clip || track == d.Sources[0].AssetID || clip == d.Sources[0].AssetID {
		return Document{}, bad("one exact effects-room source required")
	}
	a, ok := PilotOrdinal(start)
	b, ok2 := PilotOrdinal(end)
	if !ok || !ok2 || a >= b || b > d.Sources[0].Video.FrameCount {
		return Document{}, bad("exact effects in/exclusive end required")
	}
	if len(d.Tracks) > 0 && (d.Tracks[0].ID != track || d.Tracks[0].Clips[0].ID != clip) {
		return Document{}, bad("saved effects ids changed")
	}
	if video.Transform != nil || video.Color != nil || video.validateStatic() != nil {
		return Document{}, bad("unsupported effects room edit fields")
	}
	dur, _ := PilotTime(b - a)
	v := video.normalized()
	d.Duration = dur
	d.Tracks = []Track{{ID: track, Kind: "video", Name: "Effects", Enabled: true, Clips: []Clip{{ID: clip, AssetID: d.Sources[0].AssetID, At: Time{Denominator: 1}, Start: start, End: end, Speed: Time{Numerator: 1, Denominator: 1}, Enabled: true, Video: &v}}}}
	if !PilotEffectsShape(d) {
		return Document{}, bad("unsupported effects room edit")
	}
	if e := d.Validate(); e != nil {
		return Document{}, e
	}
	return d, nil
}
func setPilotEffects(track, clip string, start, end Time, v VideoEdit) Edit {
	return func(d *Document) error {
		n, e := PreparePilotEffects(*d, track, clip, start, end, v)
		if e == nil {
			*d = n
		}
		return e
	}
}
