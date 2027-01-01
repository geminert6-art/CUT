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

// StyledLinkedOptionalShape is the versioned same-editor union of the exact
// neutral linked pair and the existing positive single-cube linked pair. It
// grants no additional geometry or audio editing. The v1 predicate stays
// strict so earlier positive-grade commands cannot silently drop a look.
func StyledLinkedOptionalShape(d Document) bool {
	return PairedPilotShape(d) || StyledLinkedShape(d)
}

// SetOptionalStyledLinkedTrim is an explicit v2 command. A neutral edit has
// no LUT pointer; absence is intentional and cannot be inferred from an
// unknown/missing request field. The authenticated host separately requires
// an empty caption revision before removing grade or rendering neutral.
func SetOptionalStyledLinkedTrim(p PairedPilotTrim, look VideoEdit) Edit {
	return func(d *Document) error {
		if d == nil || !StyledLinkedOptionalShape(*d) || (look != NeutralVideoEdit() && !styledLinkedVideo(look)) {
			return bad("exact optional linked trim and neutral or positive cube grade required")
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
		v := NeutralVideoEdit()
		if look.LUT != nil {
			ref := *look.LUT
			v.LUT = &ref
		}
		n.Tracks[0].Clips[0].Video = &v
		if !StyledLinkedOptionalShape(n) {
			return bad("optional linked trim out of bounds")
		}
		*d = n
		return nil
	}
}
