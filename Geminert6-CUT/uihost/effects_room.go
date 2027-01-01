package main

import (
	"embed"
	"encoding/json"
	"errors"
	"net/http"

	"github.com/geminert6-art/cut/streammedia"
	"github.com/geminert6-art/cut/timeline"
	"github.com/geminert6-art/cut/timeline2"
)

// A different embedded shell returned only from the explicit Effects Room
// constructor. The reused static URL names are an immutable allowlist, not
// cross-mode access to the ordinary editor or a local filesystem.
//
//go:embed effectsassets/index.html effectsassets/trim.css effectsassets/trim.js
var effectsRoomUI embed.FS

func effectsRoomStatic() (map[string]file, error) {
	v := map[string]file{}
	for n, m := range map[string]string{"index.html": "text/html; charset=utf-8", "trim.css": "text/css; charset=utf-8", "trim.js": "text/javascript; charset=utf-8"} {
		b, e := effectsRoomUI.ReadFile("effectsassets/" + n)
		if e != nil {
			return nil, e
		}
		v["/"+n] = file{b, m}
	}
	v["/"] = v["/index.html"]
	return v, nil
}

// The actual protected Windows effects host implements this extra capability.
// A portable browser-test harness may explicitly implement it in tests;
// no ordinary launch path or generic native host satisfies it.
type effectsRoomLUTHost interface {
	nativeHighLUTHost
	selectedEffectsLUT(*highWorkspace) (*timeline2.LUTEdit, []byte, error)
}
type effectsLook struct {
	Intensity int `json:"intensity"`
	Left      int `json:"left"`
	Right     int `json:"right"`
	Top       int `json:"top"`
	Bottom    int `json:"bottom"`
	X0        int `json:"x0"`
	Y0        int `json:"y0"`
	X1        int `json:"x1"`
	Y1        int `json:"y1"`
}

func (e effectsLook) edit(ref timeline2.LUTEdit, frames int64) (timeline2.VideoEdit, error) {
	v := timeline2.NeutralVideoEdit()
	if e.Intensity < 1 || e.Intensity > 1000 {
		return v, errors.New("LUT intensity must be 0.1 to 100 percent")
	}
	for _, n := range []int{e.Left, e.Right, e.Top, e.Bottom} {
		if n < 0 || n > 999 {
			return v, errors.New("crop margins must be 0 to 99.9 percent")
		}
	}
	if e.Left+e.Right >= 1000 || e.Top+e.Bottom >= 1000 {
		return v, errors.New("opposite crop margins must total less than 100 percent")
	}
	for _, n := range []int{e.X0, e.Y0, e.X1, e.Y1} {
		if n < -1000 || n > 1000 {
			return v, errors.New("position offsets must be within ±100 percent of the canvas")
		}
	}
	ref.IntensityPermille = e.Intensity
	v.LUT = &ref
	if e.Left+e.Right+e.Top+e.Bottom != 0 {
		v.Crop = &timeline2.CropEdit{LeftPPM: e.Left * 1000, RightPPM: e.Right * 1000, TopPPM: e.Top * 1000, BottomPPM: e.Bottom * 1000}
	}
	if e.X0 != 0 || e.Y0 != 0 || e.X1 != 0 || e.Y1 != 0 {
		if frames < 2 {
			return v, errors.New("position keys require at least two displayed frames")
		}
		start, end := timeline2.NeutralMotionPose(), timeline2.NeutralMotionPose()
		start.OffsetXPPM = e.X0 * 1000
		start.OffsetYPPM = e.Y0 * 1000
		end.OffsetXPPM = e.X1 * 1000
		end.OffsetYPPM = e.Y1 * 1000
		last, er := timeline2.PilotTime(frames - 1)
		if er != nil {
			return v, er
		}
		v.Motion = &timeline2.MotionTrack{Keys: []timeline2.MotionKey{{At: timeline2.Time{Denominator: 1}, Curve: "linear", MotionPose: start}, {At: last, Curve: "hold", MotionPose: end}}}
	}
	return v, nil
}
func lookOf(v *timeline2.VideoEdit) effectsLook {
	s := effectsLook{Intensity: 1000}
	if v == nil {
		return s
	}
	if v.LUT != nil {
		s.Intensity = v.LUT.IntensityPermille
	}
	if c := v.Crop; c != nil {
		s.Left = c.LeftPPM / 1000
		s.Right = c.RightPPM / 1000
		s.Top = c.TopPPM / 1000
		s.Bottom = c.BottomPPM / 1000
	}
	if m := v.Motion; m != nil && len(m.Keys) == 2 {
		s.X0 = m.Keys[0].OffsetXPPM / 1000
		s.Y0 = m.Keys[0].OffsetYPPM / 1000
		s.X1 = m.Keys[1].OffsetXPPM / 1000
		s.Y1 = m.Keys[1].OffsetYPPM / 1000
	}
	return s
}

type effectsRoomState struct {
	trimState
	LUT  *timeline2.LUTEdit `json:"lut,omitempty"` // current imported immutable choice, intensity 1000
	Look effectsLook        `json:"look"`
}

func (h *highWorkspace) effectsStateLocked() (effectsRoomState, error) {
	s := effectsRoomState{trimState: trimState{Busy: h.highBusy()}, Look: effectsLook{Intensity: 1000}}
	if !h.effectsPilot || h.check() != nil {
		return s, errors.New("not an active effects room")
	}
	if h.active == nil {
		return s, nil
	}
	p := h.active
	head, e := p.J.Head()
	if e != nil {
		return s, e
	}
	d, e := timeline2.Parse(head.Timeline)
	if e != nil || !timeline2.PilotEffectsShape(d) {
		return s, errors.New("outside effects room document shape")
	}
	c, e := p.Captions.Summary(head.RevisionID, d.Duration)
	if e != nil || c.Cues != 0 {
		return s, errors.New("outside empty-caption scope")
	}
	s.Workspace = head.WorkspaceID
	s.Revision = head.RevisionID
	s.Caption = c.CaptionRevisionID
	s.Title = p.Meta.Title
	if len(d.Sources) == 1 {
		src := d.Sources[0]
		rec := p.Records[src.AssetID]
		if rec == nil || !rec.available(src) || rec.Receipt.Normalized != nil || rec.Proxy != nil || rec.Receipt.Bytes < 1 || rec.Receipt.Bytes > 4<<20 {
			return s, errors.New("protected original unavailable")
		}
		s.Source = rec.Receipt.Label
		s.Frames = src.Video.FrameCount
		s.End = s.Frames
	}
	l, ok := h.nativeDirect.(effectsRoomLUTHost)
	if !ok {
		return s, errors.New("protected LUT capability unavailable")
	}
	s.LUT, _, e = l.selectedEffectsLUT(h)
	if e != nil {
		return s, e
	}
	if len(d.Tracks) == 1 {
		cl := d.Tracks[0].Clips[0]
		s.Saved = true
		s.In, _ = timeline2.PilotOrdinal(cl.Start)
		s.End, _ = timeline2.PilotOrdinal(cl.End)
		s.Look = lookOf(cl.Video)
		if s.LUT == nil {
			return s, errors.New("saved selected LUT receipt missing")
		}
		saved := *cl.Video.LUT
		saved.IntensityPermille = 1000
		if saved != *s.LUT {
			return s, errors.New("saved selected LUT receipt differs")
		}
		if !s.Busy && h.nativeDirect != nil {
			_, e = h.nativeDirect.profile(h, d, c)
			s.CanExport = e == nil
		}
	}
	return s, nil
}
func (h *highWorkspace) effectsRespond(w http.ResponseWriter) {
	s, e := h.effectsStateLocked()
	if e != nil {
		fail(w, 409, "Saved effects/selected original or LUT receipt could not be verified. Nothing was replaced.")
		return
	}
	jsonBody(w, 200, s)
}
func (h *highWorkspace) effectsSaveRenderLocked(w http.ResponseWriter, r *http.Request, path string, o map[string]json.RawMessage) {
	s, e := h.effectsStateLocked()
	if e != nil {
		fail(w, 409, "Current effects project unavailable")
		return
	}
	caption, e := str(o["captionRevisionId"])
	if e != nil || caption != s.Caption {
		fail(w, 409, "Saved caption scope changed")
		return
	}
	if path == "/pilot/render" {
		if !fields(o, "workspaceId", "revisionId", "captionRevisionId", "requestId") || !s.Saved || h.nativeDirect == nil {
			fail(w, 409, "Save a verified effects revision before export")
			return
		}
		h.startRender(w, r, o)
		return
	}
	if path != "/pilot/save" || !fields(o, "workspaceId", "revisionId", "captionRevisionId", "in", "end", "lutSourceSha256", "lutTransformSha256", "look") || s.Busy || s.Frames < 1 || s.LUT == nil {
		fail(w, 409, "An idle verified source, selected LUT and exact range are required")
		return
	}
	a, e1 := num(o["in"])
	b, e2 := num(o["end"])
	source, e3 := str(o["lutSourceSha256"])
	transform, e4 := str(o["lutTransformSha256"])
	var look effectsLook
	if e1 != nil || e2 != nil || e3 != nil || e4 != nil || a < 0 || a >= b || b > s.Frames || source != s.LUT.SourceSHA256 || transform != s.LUT.TransformSHA256 || strictStruct(o["look"], &look) != nil {
		fail(w, 400, "Invalid exact range, LUT pin or effect settings")
		return
	}
	// Require all nine explicit integer properties (including intentional
	// zero values); strictStruct also rejects unknown and non-integer data.
	obj, e := object(o["look"])
	if e != nil || !fields(obj, "intensity", "left", "right", "top", "bottom", "x0", "y0", "x1", "y1") {
		fail(w, 400, "Exact effect settings required")
		return
	}
	for _, raw := range obj {
		if _, e := num(raw); e != nil {
			fail(w, 400, "Each effect setting must be a canonical integer")
			return
		}
	}
	v, e := look.edit(*s.LUT, b-a)
	if e != nil {
		fail(w, 400, e.Error())
		return
	}
	d, e := h.active.J.Document()
	if e != nil {
		fail(w, 409, "Open the saved effects project again")
		return
	}
	var tr, cl string
	if len(d.Tracks) == 0 {
		tr, e = timeline.NewID()
		if e == nil {
			cl, e = timeline.NewID()
		}
	} else {
		tr = d.Tracks[0].ID
		cl = d.Tracks[0].Clips[0].ID
	}
	if e != nil {
		fail(w, 409, "Could not allocate private effects clip")
		return
	}
	start, _ := timeline2.PilotTime(a)
	end, _ := timeline2.PilotTime(b)
	next, e := timeline2.PreparePilotEffects(d, tr, cl, start, end, v)
	if e != nil {
		fail(w, 400, "Unsupported effects frame geometry or motion")
		return
	}
	l, ok := h.nativeDirect.(effectsRoomLUTHost)
	if !ok {
		fail(w, 409, "Effects LUT storage unavailable")
		return
	}
	pin, cube, e := l.selectedEffectsLUT(h)
	if e != nil || pin == nil || *pin != *s.LUT || streammedia.AdmitWindowsProtectedEffects(next, cube) != nil {
		fail(w, 409, "Selected LUT changed or edit outside qualified native scope")
		return
	}
	if _, e = h.active.J.Apply(r.Context(), s.Revision, timeline2.Command{Op: "pilot-effects-v1", TrackID: tr, ClipID: cl, Start: &start, End: &end, Video: &v}); e != nil {
		fail(w, 409, "Effects save unconfirmed; review saved scope")
		return
	}
	h.nativeDirect.close()
	h.effectsRespond(w)
}
