package main

import (
	"context"
	"embed"
	"encoding/json"
	"errors"
	"net/http"

	"github.com/geminert6-art/cut/captions/raster"
	"github.com/geminert6-art/cut/captions/stylev2"
	"github.com/geminert6-art/cut/streammedia"
	"github.com/geminert6-art/cut/timeline"
	"github.com/geminert6-art/cut/timeline2"
)

// Same restricted static URL names as the other Rooms, but a distinct
// immutable embedded shell; no generic editor or file path loading.
//
//go:embed styledassets/index.html styledassets/trim.css styledassets/trim.js
var styledLinkedUI embed.FS

func styledLinkedStatic() (map[string]file, error) {
	v := map[string]file{}
	for n, m := range map[string]string{"index.html": "text/html; charset=utf-8", "trim.css": "text/css; charset=utf-8", "trim.js": "text/javascript; charset=utf-8"} {
		b, e := styledLinkedUI.ReadFile("styledassets/" + n)
		if e != nil {
			return nil, e
		}
		v["/"+n] = file{b, m}
	}
	v["/"] = v["/index.html"]
	return v, nil
}

// One styled cue to start: exact output-relative frame timing, fixed licensed
// face, three anchored positions, two fills, bounded size. This is not a
// generic caption/style importer, filter language or raw user path.
type styledLinkedCue struct {
	ID       string `json:"id,omitempty"`
	Text     string `json:"text"`
	First    int64  `json:"first"`
	End      int64  `json:"end"`
	Size     int    `json:"size"`
	Position string `json:"position"`
	Color    string `json:"color"`
}

func styledCueTrack(c styledLinkedCue, duration timeline2.Time) (stylev2.Track, []byte, error) {
	t := stylev2.Track{Version: 2, Cues: []stylev2.Cue{}}
	if c.ID == "" {
		b, e := t.CanonicalBytes(duration)
		return t, b, e
	}
	if !assetID.MatchString(c.ID) || c.First < 0 || c.End <= c.First || c.Size < 350 || c.Size > 800 || (c.Color != "white" && c.Color != "amber") {
		return t, nil, errors.New("exact cue range, size and fill required")
	}
	var y int
	var anchor string
	switch c.Position {
	case "top":
		y, anchor = 1500, "top-center"
	case "middle":
		y, anchor = 5000, "center"
	case "bottom":
		y, anchor = 8500, "bottom-center"
	default:
		return t, nil, errors.New("choose top, middle or bottom")
	}
	a, e := timeline2.PilotTime(c.First)
	if e != nil {
		return t, nil, e
	}
	b, e := timeline2.PilotTime(c.End)
	if e != nil {
		return t, nil, e
	}
	fill := "#ffffffff"
	if c.Color == "amber" {
		fill = "#ffdc80ff"
	}
	style := stylev2.Style{FontID: raster.DejaVuID, FontSizeBps: c.Size, LineHeightBps: 12000, TextColor: fill, Outline: stylev2.Outline{Enabled: true, WidthMilliEm: 55, Color: "#101010ff"}, Shadow: stylev2.Shadow{Enabled: true, OffsetYMilliEm: 50, BlurMilliEm: 60, Color: "#000000cc"}, Background: stylev2.Background{Enabled: true, Color: "#142030e0", PaddingXMilliEm: 250, PaddingYMilliEm: 150, RadiusMilliEm: 140}, Position: stylev2.Position{XBps: 5000, YBps: y, Anchor: anchor, Align: "center", MaxWidthBps: 9000, Direction: "auto"}, Animation: stylev2.Animation{Keyframes: []stylev2.Keyframe{}}}
	cue := stylev2.Cue{ID: c.ID, Start: a, End: b, Text: c.Text, Style: style}
	if e = raster.CheckCueInput(cue, 1280, 720); e != nil {
		return t, nil, e
	}
	t.Cues = []stylev2.Cue{cue}
	raw, e := t.CanonicalBytes(duration)
	if e != nil || len(raw) > 16<<10 {
		return t, nil, errors.New("bounded single qualified caption required")
	}
	return t, raw, nil
}
func styledCueOf(pin highCaptionPin) (styledLinkedCue, error) {
	c := styledLinkedCue{Size: 550, Position: "bottom", Color: "white"}
	t, e := stylev2.Decode(pin.TrackJSON, pin.Duration)
	if e != nil || len(t.Cues) > 1 || len(t.Cues) != pin.Cues || digestBytes(pin.TrackJSON) != pin.TrackSHA256 {
		return c, errors.New("outside single caption profile")
	}
	if len(t.Cues) == 0 {
		return c, nil
	}
	q := t.Cues[0]
	c.ID = q.ID
	c.Text = q.Text
	c.First, _ = timeline2.PilotOrdinal(q.Start)
	c.End, _ = timeline2.PilotOrdinal(q.End)
	c.Size = q.Style.FontSizeBps
	switch q.Style.Position.YBps {
	case 1500:
		c.Position = "top"
	case 5000:
		c.Position = "middle"
	case 8500:
		c.Position = "bottom"
	default:
		return c, errors.New("unsupported saved position")
	}
	if q.Style.TextColor == "#ffdc80ff" {
		c.Color = "amber"
	}
	_, raw, e := styledCueTrack(c, pin.Duration)
	if e != nil || digestBytes(raw) != pin.TrackSHA256 {
		return c, errors.New("unsupported saved caption style")
	}
	return c, nil
}

type styledLinkedEditor interface {
	effectsRoomLUTHost
	// Pin exact current original and exact immutable selected LUT during each
	// save operation; release only after protected publication or refusal.
	pinStyledLinked(context.Context, *highWorkspace, timeline2.Document, highCaptionSummary, *timeline2.LUTEdit) (func(), error)
}
type styledLinkedOptionalEditor interface {
	styledLinkedEditor
	pinOptionalStyledLinked(context.Context, *highWorkspace, timeline2.Document, highCaptionSummary, *timeline2.LUTEdit) (func(), error)
}

const (
	styledModeNeutral     = "neutral"
	styledModeStyled      = "styled"
	styledModeGradeOnly   = "grade-only-unqualified"
	styledModeCaptionOnly = "caption-only-unqualified"
)

type styledLinkedState struct {
	linkedRoomState
	GradeEnabled bool               `json:"gradeEnabled"`
	ExportMode   string             `json:"exportMode"`
	LUT          *timeline2.LUTEdit `json:"lut,omitempty"`
	Intensity    int                `json:"intensity"`
	Cue          styledLinkedCue    `json:"cue"`
	CaptionHash  string             `json:"captionHash"`
}

func (h *highWorkspace) styledLinkedStateLocked() (styledLinkedState, error) {
	s := styledLinkedState{linkedRoomState: linkedRoomState{trimState: trimState{Busy: h.highBusy()}, SampleRate: 48000, Channels: 2}, Intensity: 1000, Cue: styledLinkedCue{Size: 550, Position: "bottom", Color: "white"}}
	if !h.styledLinkedPilot || h.check() != nil {
		return s, errors.New("not active styled linked room")
	}
	ed, ok := h.nativeDirect.(styledLinkedEditor)
	if !ok {
		return s, errors.New("protected styled linked host unavailable")
	}
	if h.active == nil {
		return s, nil
	}
	p := h.active
	head, e := p.J.Head()
	if e != nil {
		return s, e
	}
	d, e := p.J.Document()
	if e != nil {
		return s, e
	}
	if len(d.Sources) == 0 {
		if !timeline2.PilotShape(d) || len(d.Tracks) != 0 {
			return s, errors.New("outside empty styled linked project")
		}
	} else if !timeline2.StyledLinkedOptionalShape(d) {
		return s, errors.New("outside optional styled linked shape")
	}
	cp, e := h.captureCaptions()
	if e != nil {
		return s, e
	}
	s.Cue, e = styledCueOf(cp)
	if e != nil {
		return s, e
	}
	s.Workspace = head.WorkspaceID
	s.Revision = head.RevisionID
	s.Caption = cp.CaptionRevisionID
	s.CaptionHash = cp.TrackSHA256
	s.Title = p.Meta.Title
	s.LUT, _, e = ed.selectedEffectsLUT(h)
	if e != nil {
		return s, e
	}
	if len(d.Sources) == 1 {
		src := d.Sources[0]
		rec := p.Records[src.AssetID]
		if !timeline2.PairedPilotSource(src) || rec == nil || !rec.available(src) || rec.Receipt.Normalized != nil || rec.Proxy != nil || rec.Receipt.Bytes < 1 || rec.Receipt.Bytes > streammedia.NativePairedSourceBytes || rec.Receipt.PCM == nil || rec.Receipt.PCM.Samples != src.Audio.DurationSamples || rec.Receipt.PCM.Bytes != src.Audio.DurationSamples*4 {
			return s, errors.New("protected paired source unavailable")
		}
		s.Source = rec.Receipt.Label
		s.Frames = src.Video.FrameCount
		s.End = s.Frames
		s.SourceSamples = src.Audio.DurationSamples
		s.Samples = s.SourceSamples
	}
	if len(d.Tracks) == 2 {
		s.Saved = true
		v := d.Tracks[0].Clips[0]
		s.In, _ = timeline2.PilotOrdinal(v.Start)
		s.End, _ = timeline2.PilotOrdinal(v.End)
		s.Samples = (s.End - s.In) * 1600
		if v.Video.LUT != nil {
			s.GradeEnabled = true
			s.Intensity = v.Video.LUT.IntensityPermille
			pin := *v.Video.LUT
			pin.IntensityPermille = 1000
			if s.LUT == nil || pin != *s.LUT {
				return s, errors.New("current grade selection differs")
			}
		}
		var expected string
		switch {
		case !s.GradeEnabled && s.Cue.ID == "":
			s.ExportMode, expected = styledModeNeutral, streammedia.WindowsPairedFixtureProfile
		case s.GradeEnabled && s.Cue.ID != "":
			s.ExportMode, expected = styledModeStyled, streammedia.WindowsPairedStyledFixtureProfile
		case s.GradeEnabled:
			s.ExportMode = styledModeGradeOnly
		default:
			s.ExportMode = styledModeCaptionOnly
		}
		if !s.Busy && expected != "" {
			profile, e := h.nativeDirect.profile(h, d, cp.Summary)
			s.CanExport = e == nil && profile == expected
		}
	} else if cp.Cues != 0 {
		return s, errors.New("caption without saved range")
	}
	return s, nil
}
func (h *highWorkspace) styledLinkedRespond(w http.ResponseWriter) {
	s, e := h.styledLinkedStateLocked()
	if e != nil {
		fail(w, 409, "Saved styled linked selection cannot be verified; nothing replaced.")
		return
	}
	jsonBody(w, 200, s)
}
func styledLinkedRequest(d timeline2.Document, a, b int64) (timeline2.PairedPilotTrim, error) {
	if !timeline2.StyledLinkedShape(d) {
		return timeline2.PairedPilotTrim{}, errors.New("linked shape differs")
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
func (h *highWorkspace) styledLinkedSaveLocked(w http.ResponseWriter, r *http.Request, path string, o map[string]json.RawMessage) {
	s, e := h.styledLinkedStateLocked()
	if e != nil {
		fail(w, 409, "Current styled linked scope unavailable")
		return
	}
	pin, e := str(o["captionRevisionId"])
	if e != nil || pin != s.Caption {
		fail(w, 409, "Exact saved caption revision required")
		return
	}
	if path == "/pilot/save-look-v2" || path == "/pilot/render-neutral-v2" {
		h.styledLinkedOptionalLocked(w, r, path, o, s)
		return
	}
	if path == "/pilot/render" {
		if !fields(o, "workspaceId", "revisionId", "captionRevisionId", "requestId") || !s.Saved || s.ExportMode != styledModeStyled || s.Cue.ID == "" || s.LUT == nil {
			fail(w, 409, "Save the linked trim, grade and visible caption first")
			return
		}
		h.startRender(w, r, o)
		return
	}
	if s.Busy || s.Frames < 1 || s.LUT == nil {
		fail(w, 409, "Idle verified source and selected 1D LUT required")
		return
	}
	ed, ok := h.nativeDirect.(styledLinkedEditor)
	if !ok {
		fail(w, 409, "Protected editor unavailable")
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
	ref, cube, e := ed.selectedEffectsLUT(h)
	if e != nil || ref == nil || *ref != *s.LUT {
		fail(w, 409, "Selected LUT receipt differs")
		return
	}
	if path == "/pilot/save" {
		if !fields(o, "workspaceId", "revisionId", "captionRevisionId", "in", "end", "intensity", "lutSourceSHA256", "lutTransformSHA256") {
			fail(w, 400, "Exact range and selected LUT receipt required")
			return
		}
		a, e1 := num(o["in"])
		b, e2 := num(o["end"])
		n, e3 := num(o["intensity"])
		sh, e4 := str(o["lutSourceSHA256"])
		th, e5 := str(o["lutTransformSHA256"])
		if e1 != nil || e2 != nil || e3 != nil || e4 != nil || e5 != nil || a < 0 || b <= a || b > s.Frames || n < 1 || n > 1000 || sh != ref.SourceSHA256 || th != ref.TransformSHA256 {
			fail(w, 400, "Invalid range, intensity or selected LUT identity")
			return
		}
		req, e := styledLinkedRequest(d, a, b)
		if e != nil {
			fail(w, 409, "Linked scope differs")
			return
		}
		v := timeline2.NeutralVideoEdit()
		selected := *ref
		selected.IntensityPermille = int(n)
		v.LUT = &selected
		next, e := timeline2.Parse(mustStyledDoc(d))
		if e != nil || timeline2.SetStyledLinkedTrim(req, v)(&next) != nil {
			fail(w, 409, "Linked range refused")
			return
		}
		// Captions are program-relative. Refuse shortening beyond the saved cue
		// instead of silently retiming, truncating or clearing it.
		if _, e = h.active.Captions.Summary(cp.RevisionID, next.Duration); e != nil {
			fail(w, 409, "Adjust or clear the saved caption before shortening the range")
			return
		}
		if cp.Cues > 0 && streammedia.AdmitWindowsProtectedPairedStyled(next, cube, cp.TrackJSON) != nil {
			fail(w, 409, "New range would exceed the qualified caption/grade scope")
			return
		}
		release, e := ed.pinStyledLinked(r.Context(), h, d, cp.Summary, &selected)
		if e != nil {
			fail(w, 409, "Protected original or LUT changed")
			return
		}
		defer release()
		if _, e = h.active.J.Apply(r.Context(), cp.RevisionID, timeline2.Command{Op: "paired-styled-trim-v1", PairedTrim: &req, Video: &v}); e != nil {
			fail(w, 409, "Linked save refused; reopen if needed")
			return
		}
		h.nativeDirect.close()
		h.styledLinkedRespond(w)
		return
	}
	if path != "/pilot/caption" || !s.Saved || !s.GradeEnabled {
		fail(w, 409, "Save linked range and grade before captions")
		return
	}
	operation, _ := str(o["op"])
	c := styledLinkedCue{Size: 550, Position: "bottom", Color: "white"}
	if operation == "save" && fields(o, "workspaceId", "revisionId", "captionRevisionId", "op", "text", "first", "end", "size", "position", "color") {
		var errs [6]error
		c.Text, errs[0] = str(o["text"])
		c.First, errs[1] = num(o["first"])
		c.End, errs[2] = num(o["end"])
		size, x := num(o["size"])
		errs[3] = x
		c.Size = int(size)
		c.Position, errs[4] = str(o["position"])
		c.Color, errs[5] = str(o["color"])
		for _, e := range errs {
			if e != nil {
				fail(w, 400, "Exact caption fields required")
				return
			}
		}
		if size < 350 || size > 800 || c.First < 0 || c.End > s.End-s.In || c.First >= c.End {
			fail(w, 400, "Cue must fit saved output frame range")
			return
		}
		c.ID = s.Cue.ID
		if c.ID == "" {
			c.ID, e = timeline.NewID()
			if e != nil {
				fail(w, 500, "Cue identity unavailable")
				return
			}
		}
	} else if operation != "clear" || !fields(o, "workspaceId", "revisionId", "captionRevisionId", "op") {
		fail(w, 400, "Exact save or clear caption request required")
		return
	}
	_, raw, e := styledCueTrack(c, d.Duration)
	if e != nil || (c.ID != "" && streammedia.AdmitWindowsProtectedPairedStyled(d, cube, raw) != nil) {
		fail(w, 400, "Caption outside qualified text, position, timing or grade scope")
		return
	}
	grade := d.Tracks[0].Clips[0].Video.LUT
	release, e := ed.pinStyledLinked(r.Context(), h, d, cp.Summary, grade)
	if e != nil {
		fail(w, 409, "Protected original or LUT changed")
		return
	}
	defer release()
	if _, e = h.active.Captions.Save(r.Context(), cp.RevisionID, cp.CaptionRevisionID, d.Duration, raw); e != nil {
		fail(w, 409, "Caption publication refused; refresh before retry")
		return
	}
	h.nativeDirect.close()
	h.styledLinkedRespond(w)
}
func mustStyledDoc(d timeline2.Document) []byte { b, _ := d.Bytes(); return b }
