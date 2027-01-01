package timeline2

// StyledLinkedShape permits only a neutral linked pair and its one positive
// pinned LUT. This new journal profile is deliberately not the ordinary
// PairedPilotShape or generic editor API.
func StyledLinkedShape(d Document) bool {
	if len(d.Tracks) == 0 {
		return PairedPilotShape(d)
	}
	if len(d.Tracks) != 2 || len(d.Tracks[0].Clips) != 1 || d.Tracks[0].Clips[0].Video == nil || !styledLinkedVideo(*d.Tracks[0].Clips[0].Video) {
		return false
	}
	b, e := d.Bytes()
	if e != nil {
		return false
	}
	n, e := Parse(b)
	if e != nil {
		return false
	}
	v := NeutralVideoEdit()
	n.Tracks[0].Clips[0].Video = &v
	return PairedPilotShape(n)
}
func styledLinkedVideo(v VideoEdit) bool {
	l := v.LUT
	v.LUT = nil
	return v == NeutralVideoEdit() && l != nil && l.Valid() && l.Format == "cube" && l.IntensityPermille >= 1 && l.IntensityPermille <= 1000
}

// SetStyledLinkedTrim atomically changes both linked boundaries and grade,
// keeping stable IDs. All changes occur on a detached copy until validation.
func SetStyledLinkedTrim(p PairedPilotTrim, grade VideoEdit) Edit {
	return func(d *Document) error {
		if d == nil || !StyledLinkedShape(*d) || !styledLinkedVideo(grade) {
			return bad("exact styled linked shape and positive cube grade required")
		}
		b, e := d.Bytes()
		if e != nil {
			return e
		}
		n, e := Parse(b)
		if e != nil {
			return e
		}
		if len(n.Tracks) == 2 {
			v := NeutralVideoEdit()
			n.Tracks[0].Clips[0].Video = &v
		}
		if e = SetPairedPilotTrim(p)(&n); e != nil {
			return e
		}
		ref := *grade.LUT
		v := NeutralVideoEdit()
		v.LUT = &ref
		n.Tracks[0].Clips[0].Video = &v
		if !StyledLinkedShape(n) {
			return bad("styled linked edit out of bounds")
		}
		*d = n
		return nil
	}
}
