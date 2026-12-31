package streammedia

// Direct renderer's currently admitted integer CFR software grid. Keep this
// separate from hardware codec claims and the broader editorial clock.
func QualifiedDirectRate(fps int64) bool {
	switch fps {
	case 24, 25, 30, 48, 50, 60, 100, 120, 144, 240:
		return true
	}
	return false
}

// A/V edit-list grid must land exactly in both 48kHz and 240kHz movie
// timescales. 144 fps stays video-only until a fractional edit gate passes.
func QualifiedDirectAVRate(fps int64) bool {
	return QualifiedDirectRate(fps) && 48000%fps == 0 && 240000%fps == 0
}
