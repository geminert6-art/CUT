package main

import (
	"bytes"
	"embed"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"

	"github.com/geminert6-art/cut/timeline"
	"github.com/geminert6-art/cut/timeline2"
)

//go:embed trimassets/index.html trimassets/trim.css trimassets/trim.js
var trimUI embed.FS

func trimStatic() (map[string]file, error) {
	v := map[string]file{}
	for n, m := range map[string]string{"index.html": "text/html; charset=utf-8", "trim.css": "text/css; charset=utf-8", "trim.js": "text/javascript; charset=utf-8"} {
		b, e := trimUI.ReadFile("trimassets/" + n)
		if e != nil {
			return nil, e
		}
		v["/"+n] = file{b, m}
	}
	v["/"] = v["/index.html"]
	return v, nil
}

type trimState struct {
	Workspace string `json:"workspaceId"`
	Revision  string `json:"revisionId"`
	Caption   string `json:"captionRevisionId"`
	Title     string `json:"title"`
	Source    string `json:"source"`
	Frames    int64  `json:"frames"`
	In        int64  `json:"in"`
	End       int64  `json:"end"`
	Saved     bool   `json:"saved"`
	CanExport bool   `json:"canExport"`
	Busy      bool   `json:"busy"`
}

func (h *highWorkspace) trimStateLocked() (trimState, error) {
	s := trimState{Busy: h.highBusy()}
	if e := h.check(); e != nil {
		return s, e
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
	if e != nil || !timeline2.PilotShape(d) {
		return s, errors.New("not a trim project")
	}
	c, e := p.Captions.Summary(head.RevisionID, d.Duration)
	if e != nil || c.Cues != 0 {
		return s, errors.New("not a silent trim scope")
	}
	s.Workspace, s.Revision, s.Caption, s.Title = head.WorkspaceID, head.RevisionID, c.CaptionRevisionID, p.Meta.Title
	if len(d.Sources) == 1 {
		src := d.Sources[0]
		rec := p.Records[src.AssetID]
		if rec == nil || !rec.available(src) || rec.Receipt.Normalized != nil || rec.Proxy != nil || rec.Receipt.Bytes < 1 || rec.Receipt.Bytes > 4<<20 {
			return s, errors.New("original not available")
		}
		s.Source, s.Frames = rec.Receipt.Label, src.Video.FrameCount
		s.End = s.Frames
	}
	if len(d.Tracks) == 1 {
		s.Saved = true
		cl := d.Tracks[0].Clips[0]
		s.In, _ = timeline2.PilotOrdinal(cl.Start)
		s.End, _ = timeline2.PilotOrdinal(cl.End)
		if !s.Busy && h.nativeDirect != nil {
			_, e = h.nativeDirect.profile(h, d, c)
			s.CanExport = e == nil
		}
	}
	return s, nil
}
func (h *highWorkspace) trimRespond(w http.ResponseWriter) {
	s, e := h.trimStateLocked()
	if e != nil {
		fail(w, 409, "This saved trim or original could not be verified. Nothing was replaced.")
		return
	}
	jsonBody(w, 200, s)
}

// The public desktop baseline has no generic review-token parser. This
// pilot-local equivalent accepts only the canonical 32-byte capability.
func validTrimExportToken(key string) bool {
	if len(key) != 43 {
		return false
	}
	b, err := base64.RawURLEncoding.DecodeString(key)
	return err == nil && len(b) == 32 && base64.RawURLEncoding.EncodeToString(b) == key
}
func (h *host) trimRequest(w http.ResponseWriter, r *http.Request) {
	x := h.High
	if x == nil || (!x.pilotLimited() && !x.linkedPilot && !x.styledLinkedPilot) {
		fail(w, 404, "Trim pilot unavailable")
		return
	}
	path := r.URL.Path
	if r.URL.RawQuery != "" || r.URL.RawPath != "" {
		fail(w, 400, "Unexpected trim parameters")
		return
	}
	if r.Method == "GET" || r.Method == "HEAD" {
		if strings.HasPrefix(path, "/high/exports/") && validTrimExportToken(strings.TrimPrefix(path, "/high/exports/")) {
			if x.nativeDirect == nil {
				fail(w, 404, "Export unavailable")
				return
			}
			x.nativeDirect.serve(x, w, r)
			return
		}
		if r.Method == "GET" {
			target := map[string]string{"/pilot/state": "state", "/pilot/projects": "projects", "/pilot/jobs": "jobs/current"}[path]
			if target != "" {
				x.request(w, trimRequestPath(r, target))
				return
			}
		}
		fail(w, 404, "Unknown trim resource")
		return
	}
	if r.Method != "POST" {
		fail(w, 404, "Unknown trim operation")
		return
	}
	if (x.effectsPilot || x.styledLinkedPilot) && path == "/pilot/lut" {
		for _, name := range []string{"Content-Type", "X-CUT-LUT-Format", "X-CUT-LUT-Bits", "X-CUT-Workspace", "X-CUT-Revision"} {
			if len(r.Header.Values(name)) != 1 {
				fail(w, 400, "One exact selected-LUT header required")
				return
			}
		}
		x.mu.Lock()
		defer x.mu.Unlock()
		// Mode-specific LUT capability; no generic host/path fallback.
		l, ok := x.nativeDirect.(effectsRoomLUTHost)
		if !ok || x.check() != nil {
			fail(w, 409, "Protected effects LUT import unavailable")
			return
		}
		l.importLUT(x, w, r)
		return
	}
	if strings.HasPrefix(path, "/pilot/chunk/") {
		if (x.linkedPilot || x.styledLinkedPilot) && (len(r.Header.Values("Content-Type")) != 1 || len(r.Header.Values("X-CUT-Offset")) != 1) {
			fail(w, 400, "One exact linked chunk header required")
			return
		}
		id := strings.TrimPrefix(path, "/pilot/chunk/")
		if !assetID.MatchString(id) {
			fail(w, 400, "Invalid upload")
			return
		}
		x.request(w, trimRequestPath(r, "import/chunk/"+id))
		return
	}
	target := map[string]string{"/pilot/open": "open", "/pilot/source": "import/start", "/pilot/upload": "import/finish", "/pilot/cancel-upload": "jobs/cancel-request", "/pilot/cancel-render": "render/cancel"}[path]
	if target != "" {
		x.request(w, trimRequestPath(r, target))
		return
	}
	switch path {
	case "/pilot/new", "/pilot/save", "/pilot/render", "/pilot/quit":
	case "/pilot/caption", "/pilot/save-look-v2", "/pilot/render-neutral-v2":
		if !x.styledLinkedPilot {
			fail(w, 404, "Unknown trim operation")
			return
		}
	default:
		fail(w, 404, "Unknown trim operation")
		return
	}
	o, e := highReadObjectBounded(w, r, 4096)
	if e != nil {
		fail(w, 400, "Bounded JSON required")
		return
	}
	if path == "/pilot/new" {
		if !fields(o, "workspaceId", "revisionId", "title") {
			fail(w, 400, "Expected title and current project")
			return
		}
		o["output"], _ = json.Marshal(timeline2.PilotOutput())
		o["duration"] = json.RawMessage(`{"numerator":1,"denominator":30}`)
		raw, e := json.Marshal(o)
		if e != nil {
			fail(w, 400, "Invalid project request")
			return
		}
		n := trimRequestPath(r, "new")
		n.Body = io.NopCloser(bytes.NewReader(raw))
		n.ContentLength = int64(len(raw))
		x.request(w, n)
		return
	}
	x.mu.Lock()
	defer x.mu.Unlock()
	if x.check() != nil || !x.pinned(o) {
		fail(w, 409, "Project changed; refresh before continuing")
		return
	}
	if path == "/pilot/quit" {
		if !fields(o, "workspaceId", "revisionId") {
			fail(w, 400, "Expected the current project only")
			return
		}
		if x.highBusy() || h.Stop == nil {
			fail(w, 409, "Cancel or finish the current job before quitting")
			return
		}
		x.closing = true
		h.mu.Lock()
		h.stopping = true
		h.mu.Unlock()
		jsonBody(w, 200, map[string]bool{"closed": true})
		h.Stop()
		return
	}
	if x.active == nil {
		fail(w, 409, "Open a trim project first")
		return
	}
	if x.styledLinkedPilot {
		x.styledLinkedSaveLocked(w, r, path, o)
		return
	}
	if x.linkedPilot {
		x.linkedSaveRenderLocked(w, r, path, o)
		return
	}
	if x.effectsPilot {
		x.effectsSaveRenderLocked(w, r, path, o)
		return
	}
	s, e := x.trimStateLocked()
	if e != nil {
		fail(w, 409, "Current project is outside this pilot")
		return
	}
	capId, e := str(o["captionRevisionId"])
	if e != nil || capId != s.Caption {
		fail(w, 409, "Saved scope changed")
		return
	}
	if path == "/pilot/render" {
		if !fields(o, "workspaceId", "revisionId", "captionRevisionId", "requestId") || !s.Saved || x.nativeDirect == nil {
			fail(w, 409, "Save an admitted trim before export")
			return
		}
		x.startRender(w, r, o)
		return
	}
	if !fields(o, "workspaceId", "revisionId", "captionRevisionId", "in", "end") || s.Busy || s.Frames == 0 {
		fail(w, 409, "An idle verified source and exact frame range are required")
		return
	}
	a, e1 := num(o["in"])
	b, e2 := num(o["end"])
	if e1 != nil || e2 != nil || a < 0 || a >= b || b > s.Frames {
		fail(w, 400, "In must precede the exclusive end, within this source")
		return
	}
	d, e := x.active.J.Document()
	if e != nil {
		fail(w, 409, "Reopen the saved project")
		return
	}
	var tr, cl string
	if len(d.Tracks) == 0 {
		tr, e = timeline.NewID()
		if e == nil {
			cl, e = timeline.NewID()
		}
	} else {
		tr, cl = d.Tracks[0].ID, d.Tracks[0].Clips[0].ID
	}
	start, _ := timeline2.PilotTime(a)
	end, _ := timeline2.PilotTime(b)
	if e == nil {
		_, e = x.active.J.Apply(r.Context(), s.Revision, timeline2.Command{Op: "pilot-trim-v1", TrackID: tr, ClipID: cl, Start: &start, End: &end})
	}
	if e != nil {
		fail(w, 409, "Trim save unconfirmed; reopen to verify")
		return
	}
	if x.nativeDirect != nil {
		x.nativeDirect.close()
	}
	x.trimRespond(w)
}
func trimRequestPath(r *http.Request, target string) *http.Request {
	n := r.Clone(r.Context())
	u := *r.URL
	u.Path = "/api/high/" + target
	n.URL = &u
	return n
}
