package main

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/geminert6-art/cut/streammedia"
	"github.com/geminert6-art/cut/timeline2"
)

func optionalStyledLinkedRequest(d timeline2.Document, a, b int64) (timeline2.PairedPilotTrim, error) {
	if !timeline2.StyledLinkedOptionalShape(d) {
		return timeline2.PairedPilotTrim{}, errors.New("optional linked shape differs")
	}
	raw, e := d.Bytes()
	if e != nil {
		return timeline2.PairedPilotTrim{}, e
	}
	n, e := timeline2.Parse(raw)
	if e != nil {
		return timeline2.PairedPilotTrim{}, e
	}
	if len(n.Tracks) == 2 {
		v := timeline2.NeutralVideoEdit()
		n.Tracks[0].Clips[0].Video = &v
	}
	return linkedRequest(n, a, b)
}

// Deliberate versioned route: the v1 graded/captioned save and render remain
// exact. A neutral render is explicit, not the fallback for a failed effect.
// The unqualified partial combinations cannot render, and disabling a grade
// while a visible cue is saved requires clearing that cue explicitly first.
func (h *highWorkspace) styledLinkedOptionalLocked(w http.ResponseWriter, r *http.Request, path string, o map[string]json.RawMessage, s styledLinkedState) {
	if !h.styledLinkedPilot {
		fail(w, 404, "Unknown styled linked operation")
		return
	}
	ed, ok := h.nativeDirect.(styledLinkedOptionalEditor)
	if !ok {
		fail(w, 409, "Protected optional editor unavailable")
		return
	}
	if path == "/pilot/render-neutral-v2" {
		if !fields(o, "workspaceId", "revisionId", "captionRevisionId", "requestId") || !s.Saved || s.ExportMode != styledModeNeutral || s.GradeEnabled || s.Cue.ID != "" {
			fail(w, 409, "Neutral export requires an explicitly saved linked trim without grade or caption")
			return
		}
		h.startRender(w, r, o)
		return
	}
	if path != "/pilot/save-look-v2" || s.Busy || s.Frames < 1 {
		fail(w, 409, "Idle verified source and exact linked range required")
		return
	}
	var useGrade bool
	switch string(o["gradeEnabled"]) {
	case "true":
		useGrade = true
	case "false":
	default:
		fail(w, 400, "Explicit grade on/off required")
		return
	}
	if (useGrade && !fields(o, "workspaceId", "revisionId", "captionRevisionId", "in", "end", "gradeEnabled", "intensity", "lutSourceSHA256", "lutTransformSHA256")) || (!useGrade && !fields(o, "workspaceId", "revisionId", "captionRevisionId", "in", "end", "gradeEnabled")) {
		fail(w, 400, "Exact selected grade or explicit neutral fields required")
		return
	}
	a, e1 := num(o["in"])
	b, e2 := num(o["end"])
	if e1 != nil || e2 != nil || a < 0 || b <= a || b > s.Frames {
		fail(w, 400, "Invalid exact linked frame range")
		return
	}
	d, e := h.active.J.Document()
	if e != nil {
		fail(w, 409, "Saved project unavailable")
		return
	}
	cp, e := h.captureCaptions()
	if e != nil || cp.CaptionRevisionID != s.Caption {
		fail(w, 409, "Caption scope changed")
		return
	}
	if !useGrade && cp.Cues != 0 {
		fail(w, 409, "Clear the caption explicitly before disabling grade; caption-only export is not qualified")
		return
	}
	v := timeline2.NeutralVideoEdit()
	var cube []byte
	if useGrade {
		ref, raw, e := ed.selectedEffectsLUT(h)
		n, e1 := num(o["intensity"])
		sh, e2 := str(o["lutSourceSHA256"])
		th, e3 := str(o["lutTransformSHA256"])
		if e != nil || ref == nil || s.LUT == nil || *ref != *s.LUT || e1 != nil || e2 != nil || e3 != nil || n < 1 || n > 1000 || sh != ref.SourceSHA256 || th != ref.TransformSHA256 {
			fail(w, 400, "Exact immutable selected 1D grade and intensity required")
			return
		}
		selected := *ref
		selected.IntensityPermille = int(n)
		v.LUT, cube = &selected, raw
	}
	req, e := optionalStyledLinkedRequest(d, a, b)
	if e != nil {
		fail(w, 409, "Linked scope differs")
		return
	}
	next, e := timeline2.Parse(mustStyledDoc(d))
	if e != nil || timeline2.SetOptionalStyledLinkedTrim(req, v)(&next) != nil {
		fail(w, 409, "Optional linked trim refused")
		return
	}
	if _, e = h.active.Captions.Summary(cp.RevisionID, next.Duration); e != nil {
		fail(w, 409, "Adjust or clear the saved caption before shortening the range")
		return
	}
	if useGrade && cp.Cues > 0 && streammedia.AdmitWindowsProtectedPairedStyled(next, cube, cp.TrackJSON) != nil {
		fail(w, 409, "New range would exceed the qualified caption/grade scope")
		return
	}
	if !useGrade {
		if _, e = streammedia.AdmitProtectedPairedDocument(next); e != nil {
			fail(w, 409, "Neutral linked interval outside the protected profile")
			return
		}
	}
	release, e := ed.pinOptionalStyledLinked(r.Context(), h, d, cp.Summary, v.LUT)
	if e != nil {
		fail(w, 409, "Protected original or selected grade changed")
		return
	}
	defer release()
	if _, e = h.active.J.Apply(r.Context(), cp.RevisionID, timeline2.Command{Op: "paired-styled-trim-v2", PairedTrim: &req, Video: &v}); e != nil {
		fail(w, 409, "Linked save refused; reopen for review")
		return
	}
	h.nativeDirect.close()
	h.styledLinkedRespond(w)
}
