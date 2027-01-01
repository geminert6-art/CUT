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

// Separate private room's immutable resources. No ordinary editor, filesystem
// path, preview media or user data is embedded in the static shell.
//
//go:embed linkedassets/index.html linkedassets/trim.css linkedassets/trim.js
var linkedRoomUI embed.FS

func linkedRoomStatic() (map[string]file, error) {
	v := map[string]file{}
	for n, m := range map[string]string{"index.html": "text/html; charset=utf-8", "trim.css": "text/css; charset=utf-8", "trim.js": "text/javascript; charset=utf-8"} {
		b, e := linkedRoomUI.ReadFile("linkedassets/" + n)
		if e != nil {
			return nil, e
		}
		v["/"+n] = file{b, m}
	}
	v["/"] = v["/index.html"]
	return v, nil
}

type linkedRoomState struct {
	trimState
	SourceSamples int64 `json:"sourceSamples"`
	Samples       int64 `json:"samples"` // exact stereo sample pairs in saved/default range
	SampleRate    int   `json:"sampleRate"`
	Channels      int   `json:"channels"`
}

// No independent audio/video edits or silent fallback. This room may only
// describe an empty source selection or the strict paired-pilot document.
func (h *highWorkspace) linkedStateLocked() (linkedRoomState, error) {
	s := linkedRoomState{trimState: trimState{Busy: h.highBusy()}, SampleRate: 48000, Channels: 2}
	if !h.linkedPilot || h.check() != nil {
		return s, errors.New("not an active linked room")
	}
	if _, ok := h.nativeDirect.(nativeHighPairedHost); !ok {
		return s, errors.New("protected linked host required")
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
	if e != nil {
		return s, e
	}
	if len(d.Sources) == 0 {
		if !timeline2.PilotShape(d) || len(d.Tracks) != 0 {
			return s, errors.New("outside empty linked document")
		}
	} else if !timeline2.PairedPilotShape(d) {
		return s, errors.New("outside exact paired trim document")
	}
	cp, e := p.Captions.Summary(head.RevisionID, d.Duration)
	if e != nil || cp.Cues != 0 {
		return s, errors.New("linked caption scope unavailable")
	}
	s.Workspace = head.WorkspaceID
	s.Revision = head.RevisionID
	s.Caption = cp.CaptionRevisionID
	s.Title = p.Meta.Title
	if len(d.Sources) == 1 {
		src := d.Sources[0]
		rec := p.Records[src.AssetID]
		if !timeline2.PairedPilotSource(src) || rec == nil || !rec.available(src) || rec.Receipt.Normalized != nil || rec.Proxy != nil || rec.Receipt.Bytes < 1 || rec.Receipt.Bytes > streammedia.NativePairedSourceBytes || rec.Receipt.PCM == nil || rec.Receipt.PCM.Samples != src.Audio.DurationSamples || rec.Receipt.PCM.Bytes != src.Audio.DurationSamples*4 {
			return s, errors.New("protected paired source or PCM receipt unavailable")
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
		if !s.Busy && h.nativeDirect != nil {
			profile, e := h.nativeDirect.profile(h, d, cp)
			s.CanExport = e == nil && profile == streammedia.WindowsPairedFixtureProfile
		}
	}
	return s, nil
}
func (h *highWorkspace) linkedRespond(w http.ResponseWriter) {
	s, e := h.linkedStateLocked()
	if e != nil {
		fail(w, 409, "Saved linked selection or picture/stereo receipt could not be verified. Nothing was replaced.")
		return
	}
	jsonBody(w, 200, s)
}

// Generate and recover all five stable track/clip/link identities in the
// private host. The browser supplies only the exact chosen frame endpoints.
// Existing paired host validates source identity/PCM receipt and journals
// one typed paired command under the current workspace/revision gate.
func linkedRequest(d timeline2.Document, a, b int64) (timeline2.PairedPilotTrim, error) {
	var p timeline2.PairedPilotTrim
	if !timeline2.PairedPilotShape(d) || len(d.Sources) != 1 || a < 0 || a >= b || b > d.Sources[0].Video.FrameCount {
		return p, errors.New("exact linked frame range required")
	}
	p.AssetID = d.Sources[0].AssetID
	p.FirstFrame = a
	p.EndFrameExclusive = b
	if len(d.Tracks) == 2 {
		v, au := d.Tracks[0], d.Tracks[1]
		p.VideoTrackID = v.ID
		p.AudioTrackID = au.ID
		p.VideoClipID = v.Clips[0].ID
		p.AudioClipID = au.Clips[0].ID
		p.GroupID = v.Clips[0].LinkGroup
	} else {
		for _, id := range []*string{&p.VideoTrackID, &p.AudioTrackID, &p.VideoClipID, &p.AudioClipID, &p.GroupID} {
			n, e := timeline.NewID()
			if e != nil {
				return p, e
			}
			*id = n
		}
	}
	if e := p.Validate(); e != nil {
		return p, e
	}
	return p, nil
}
func (h *highWorkspace) linkedSaveRenderLocked(w http.ResponseWriter, r *http.Request, path string, o map[string]json.RawMessage) {
	s, e := h.linkedStateLocked()
	if e != nil {
		fail(w, 409, "Current linked project unavailable")
		return
	}
	caption, e := str(o["captionRevisionId"])
	if e != nil || caption != s.Caption {
		fail(w, 409, "Saved caption scope changed")
		return
	}
	if path == "/pilot/render" {
		if !fields(o, "workspaceId", "revisionId", "captionRevisionId", "requestId") || !s.Saved || h.nativeDirect == nil {
			fail(w, 409, "Save a verified linked trim before export")
			return
		}
		h.startRender(w, r, o)
		return
	}
	if path != "/pilot/save" || !fields(o, "workspaceId", "revisionId", "captionRevisionId", "in", "end") || s.Busy || s.Frames < 1 {
		fail(w, 409, "An idle exact paired source and frame range are required")
		return
	}
	a, e1 := num(o["in"])
	b, e2 := num(o["end"])
	if e1 != nil || e2 != nil || a < 0 || a >= b || b > s.Frames {
		fail(w, 400, "In must precede the exclusive end, within the linked source")
		return
	}
	d, e := h.active.J.Document()
	if e != nil {
		fail(w, 409, "Reopen the saved linked project")
		return
	}
	p, e := linkedRequest(d, a, b)
	if e != nil {
		fail(w, 409, "Saved pair identity or range differs")
		return
	}
	m, ok := h.nativeDirect.(nativeHighPairedHost)
	if !ok {
		fail(w, 409, "Protected linked editor unavailable")
		return
	}
	// Construct exactly the existing typed paired-host contract while the
	// same workspace lock and explicit current caption pin are held.
	raw, e := json.Marshal(p)
	if e != nil {
		fail(w, 409, "Linked edit unavailable")
		return
	}
	m.pairedTrim(h, w, r, map[string]json.RawMessage{"workspaceId": o["workspaceId"], "revisionId": o["revisionId"], "trim": raw})
}
