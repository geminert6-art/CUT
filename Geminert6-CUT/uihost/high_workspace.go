package main

// Experimental high-profile project collection, deliberately separate from R0.
import (
	"context"
	"encoding/json"
	"errors"
	"github.com/geminert6-art/cut/streammedia"
	"github.com/geminert6-art/cut/timeline"
	"github.com/geminert6-art/cut/timeline2"
	"io"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
)

const highMarker = "CUT high-profile private collection v2\n"

type highMeta struct {
	ID        string `json:"workspaceId"`
	ProjectID string `json:"projectId"`
	Title     string `json:"title"`
}
type highProject struct {
	Meta             highMeta
	Dir              string
	J                *timeline2.Journal
	Records          map[string]*highRecord
	Captions         *highCaptionJournal
	captionAdmission highCaptionAdmission
	native           nativeHighProject
}
type highWorkspace struct {
	mu                sync.Mutex
	root              string
	identity          os.FileInfo
	native            nativeHighCollection
	styledLinkedPilot bool                 // separately marked styled linked room only
	linkedPilot       bool                 // explicit separate private audio-preserving Linked Edit Room
	effectsPilot      bool                 // separate private 720p30 Effects Room
	trimPilot         bool                 // shipping candidate; set only by the separate opt-in Windows x64 constructor
	nativeDirect      nativeHighDirectHost // internal qualification or isolated Windows x64 trim app
	active            *highProject
	closing           bool
	previewCancel     context.CancelFunc
	tools             mediaTools
	importJob         *highImport
	importRequests    map[string]*highImport
	renderJob         *highRender
	renderRequests    map[string]*highRender
	exported          *highExport
	wg                sync.WaitGroup
}
type highState struct {
	RenderProfile       string              `json:"renderProfile,omitempty"`
	CaptionRenderReason string              `json:"captionRenderReason,omitempty"`
	WorkspaceID         string              `json:"workspaceId"`
	RevisionID          string              `json:"revisionId"`
	ProjectTitle        string              `json:"projectTitle"`
	Head                *timeline2.Head     `json:"head,omitempty"`
	Document            *timeline2.Document `json:"document,omitempty"`
	SourceViews         []highSourceView    `json:"sourceViews"`
	Plan                *timeline2.Plan     `json:"plan,omitempty"`
	Caption             *highCaptionSummary `json:"caption,omitempty"`
	Capabilities        map[string]bool     `json:"capabilities"`
}

func newHighWorkspace(path string, t mediaTools) (*highWorkspace, error) {
	if runtime.GOOS != "linux" {
		return nil, errors.New("Development high-profile host is not native qualified")
	}
	if !filepath.IsAbs(path) || filepath.Clean(path) != path {
		return nil, errors.New("Private collection path required")
	}
	if e := os.Mkdir(path, 0700); e == nil {
		if e = writeNew(filepath.Join(path, "FORMAT"), []byte(highMarker)); e != nil {
			return nil, e
		}
		if e = os.Mkdir(filepath.Join(path, "projects"), 0700); e != nil {
			return nil, e
		}
		if e = syncDir(path); e != nil {
			return nil, e
		}
		if e = syncDir(filepath.Dir(path)); e != nil {
			return nil, e
		}
	} else if !os.IsExist(e) {
		return nil, e
	}
	if e := ordinaryDir(path); e != nil {
		return nil, e
	}
	if e := ordinaryDir(filepath.Join(path, "projects")); e != nil {
		return nil, e
	}
	b, e := readFileBounded(filepath.Join(path, "FORMAT"), 128)
	if e != nil || string(b) != highMarker {
		return nil, errors.New("High-profile collection marker differs")
	}
	i, e := os.Lstat(path)
	if e != nil {
		return nil, e
	}
	return &highWorkspace{root: path, identity: i, tools: t, importRequests: map[string]*highImport{}, renderRequests: map[string]*highRender{}}, nil
}
func (h *highWorkspace) check() error {
	if h.closing {
		return errors.New("Collection closing")
	}
	if h.native != nil {
		if e := h.native.Check(); e != nil {
			return e
		}
		if h.active != nil && h.active.native != nil {
			return h.active.native.Check()
		}
		return nil
	}
	i, e := os.Lstat(h.root)
	if e != nil || !i.IsDir() || i.Mode()&os.ModeSymlink != 0 || !os.SameFile(i, h.identity) || i.Mode().Perm()&0077 != 0 {
		return errors.New("Collection identity changed")
	}
	return ordinaryDir(filepath.Join(h.root, "projects"))
}
func (h *highWorkspace) close() {
	h.mu.Lock()
	h.closing = true
	if h.previewCancel != nil {
		h.previewCancel()
	}
	if j := h.importJob; j.busy() {
		if j.State == "uploading" {
			h.finishImport(j, "cancelled", "")
		} else {
			j.Cancel()
		}
	}
	if j := h.renderJob; j.busy() {
		j.Cancel()
	}
	h.mu.Unlock()
	h.wg.Wait()
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.nativeDirect != nil {
		h.nativeDirect.close()
	}
	h.retire(h.exported)
	h.exported = nil
	if h.active != nil {
		h.active.close()
		h.active = nil
	}
	if h.native != nil {
		h.native.Close()
	}
}
func (h *highWorkspace) readMeta(id string) (highMeta, string, error) {
	var m highMeta
	if !assetID.MatchString(id) {
		return m, "", errors.New("Invalid ID")
	}
	if e := h.check(); e != nil {
		return m, "", e
	}
	dir := filepath.Join(h.root, "projects", id)
	var b []byte
	var e error
	if h.native != nil {
		p, err := h.native.Project(id)
		if err != nil {
			return m, "", err
		}
		b, e = p.ReadMeta()
	} else {
		if e = ordinaryDir(dir); e != nil {
			return m, "", e
		}
		b, e = readFileBounded(filepath.Join(dir, "project.json"), maxReceipt)
	}
	if e != nil {
		return m, "", e
	}
	if e = strictStruct(b, &m); e != nil || m.ID != id || !assetID.MatchString(m.ProjectID) || label(m.Title) != m.Title {
		return highMeta{}, "", errors.New("Project receipt differs")
	}
	if h.native == nil {
		if e = ordinaryDir(filepath.Join(dir, "assets")); e != nil {
			return highMeta{}, "", e
		}
	}
	return m, dir, nil
}
func (h *highWorkspace) projectIDs() ([]string, error) {
	if e := h.check(); e != nil {
		return nil, e
	}
	if h.native != nil {
		return h.native.ProjectIDs(maxProjects)
	}
	entries, e := os.ReadDir(filepath.Join(h.root, "projects"))
	if e != nil {
		return nil, e
	}
	if len(entries) > maxProjects {
		return nil, errors.New("Project limit exceeded")
	}
	out := []string{}
	for _, v := range entries {
		if v.IsDir() && assetID.MatchString(v.Name()) {
			out = append(out, v.Name())
		}
	}
	return out, nil
}
func (h *highWorkspace) list() ([]highMeta, error) {
	ids, e := h.projectIDs()
	if e != nil {
		return nil, e
	}
	out := []highMeta{}
	for _, id := range ids {
		m, _, err := h.readMeta(id)
		if err == nil {
			out = append(out, m)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}
func (h *highWorkspace) load(ctx context.Context, id string) (*highProject, error) {
	m, dir, e := h.readMeta(id)
	if e != nil {
		return nil, e
	}
	var native nativeHighProject
	if h.native != nil {
		native, e = h.native.Project(id)
		if e != nil {
			return nil, e
		}
	}
	j, e := timeline2.OpenJournal(ctx, filepath.Join(dir, "journal"))
	if e != nil {
		return nil, e
	}
	head, e := j.Head()
	if e != nil || head.WorkspaceID != m.ID || head.ProjectID != m.ProjectID || ctx.Err() != nil {
		j.Close()
		return nil, errors.New("Invalid saved project identity")
	}
	d, e := j.Document()
	if e != nil {
		j.Close()
		return nil, e
	}
	records := map[string]*highRecord{}
	for _, src := range d.Sources {
		if ctx.Err() != nil {
			j.Close()
			return nil, ctx.Err()
		}
		var rec *highRecord
		var x error
		if native != nil {
			rec, x = native.LoadRecord(ctx, src)
		} else {
			rec, x = loadHighRecord(ctx, filepath.Join(dir, "assets", src.AssetID), src)
		}
		if x == nil {
			records[src.AssetID] = rec
		}
	}
	if ctx.Err() != nil {
		j.Close()
		return nil, ctx.Err()
	}
	p := &highProject{Meta: m, Dir: dir, J: j, Records: records, native: native}
	if e = p.openCaptions(ctx, head, d); e != nil {
		p.close()
		return nil, e
	}
	return p, nil
}
func (h *highWorkspace) activate(p *highProject) {
	old := h.active
	// A pilot download ticket is valid only within its uninterrupted open
	// project scope. Switching away retires its read pins, not saved media.
	// Styled Linked Room also retires tickets on an explicit same-ID reopen.
	_, effectHost := h.nativeDirect.(nativeHighLUTHost)
	_, pairedHost := h.nativeDirect.(nativeHighPairedHost)
	if (h.trimPilot || h.effectsPilot || h.styledLinkedPilot || effectHost || pairedHost) && h.nativeDirect != nil && old != nil && (old.Meta.ID != p.Meta.ID || h.styledLinkedPilot) {
		h.nativeDirect.close()
	}
	h.active = p
	if old != nil {
		old.close()
	}
}
func (h *highWorkspace) current() (highState, error) {
	caps := map[string]bool{"newProject": true, "openProject": true, "edit": false, "undo": false, "redo": false, "import": false, "render": false, "preview": false, "styledCaptions": false, "captionEditing": false, "captionSidecar": false, "captionBurnIn": false}
	s := highState{Capabilities: caps}
	if e := h.check(); e != nil {
		return s, e
	}
	if h.active == nil {
		return s, nil
	}
	head, e := h.active.J.Head()
	if e != nil {
		return s, e
	}
	d, e := timeline2.Parse(head.Timeline)
	if e != nil {
		return s, e
	}
	p, e := d.Plan()
	if e != nil {
		return s, e
	}
	for _, src := range d.Sources {
		if a := h.active.Records[src.AssetID]; a != nil && a.proxyView(src) != nil {
			caps["preview"] = true
		}
	}
	cs, e := h.active.Captions.Summary(head.RevisionID, d.Duration)
	if e != nil {
		return s, e
	}
	caps["captionEditing"] = !h.highBusy()
	caps["captionSidecar"] = true
	caps["styledCaptions"] = true
	captionWhy := ""
	if p.FrameRate.Denominator == 1 && p.Frames > p.FrameRate.Numerator*highDirectSeconds {
		captionWhy = "This development host currently admits direct exports up to 15 minutes; the longer editable timeline remains saved."
	}
	renderProfile := ""
	caps["edit"] = !h.highBusy()
	caps["render"] = false
	if h.native == nil && !h.highBusy() && p.Frames > 0 && p.FrameRate.Denominator == 1 && streammedia.QualifiedDirectRate(p.FrameRate.Numerator) && p.Frames <= p.FrameRate.Numerator*highDirectSeconds && h.tools.FFmpeg != "" && h.tools.FFprobe != "" {
		ready := true
		for _, src := range d.Sources {
			if !h.active.Records[src.AssetID].available(src) {
				ready = false
			}
		}
		if ready {
			pin, x := h.captureCaptions()
			if x == nil {
				styled, _, x := highStyledSpec(pin, p)
				if x != nil {
					captionWhy = x.Error()
				} else {
					composite := needsComposite(d)
					if hasAudioClips(d) {
						av := h.renderOpts(h.active, d)
						av.StyledCaptions = styled
						if composite {
							av.DirectOptions = h.compositeOpts(h.active, d, styled)
						}
						_, x = streammedia.AdmitDirectAV(d, av)
					} else if composite {
						_, x = streammedia.AdmitConfiguredComposite(d, h.compositeOpts(h.active, d, styled))
					} else {
						_, x = d.DirectVisualCutPlan()
					}
					if x == nil {
						caps["render"] = true
						renderProfile = "direct"
						if composite {
							renderProfile = "static-composite"
						}
						caps["captionBurnIn"] = cs.Cues > 0
					} else if captionWhy == "" {
						captionWhy = x.Error()
					}
				}
			}
		}
	}
	if h.native != nil && h.nativeDirect != nil && !h.highBusy() {
		if prof, x := h.nativeDirect.profile(h, d, cs); x == nil {
			caps["render"] = true
			renderProfile = prof
		} else if captionWhy == "" {
			if _, ok := h.nativeDirect.(nativeHighPairedHost); ok {
				captionWhy = "Internal paired pilot: one neutral, linked, 720p30 H.264 + stereo AAC trim from one verified original; no effects or captions."
			} else if _, ok := h.nativeDirect.(nativeHighLUTHost); ok {
				captionWhy = "Internal effects pilot: one protected 720p30 silent trim and pinned 1D .cube, with optional crop/position keys. Unsupported edits or missing receipts are refused."
			} else {
				captionWhy = "Windows pilot: one neutral silent 720p30 clip, up to 120 frames, from one verified original. No effects or captions."
			}
		}
	}
	paired, pairedHost := h.nativeDirect.(nativeHighPairedHost)
	if pairedHost {
		caps["edit"] = false
		caps["pairedTrim"] = !h.highBusy() && cs.Cues == 0 && len(d.Sources) == 1 && timeline2.PairedPilotSource(d.Sources[0]) && h.active.Records[d.Sources[0].AssetID].available(d.Sources[0])
	}
	caps["staticVideoEditing"] = !pairedHost && !h.highBusy()
	_, effectLUT := h.nativeDirect.(nativeHighLUTHost)
	caps["lutEditing"] = (h.native == nil || effectLUT) && !h.highBusy()
	caps["beatMarkers"] = h.native == nil && !h.highBusy() && h.tools.FFmpeg != "" && h.tools.FFprobe != ""
	caps["programPreview"] = h.native == nil && !h.highBusy() && h.tools.FFmpeg != "" && h.tools.FFprobe != "" && p.Frames > 0
	caps["audioMixEditing"] = !pairedHost && !h.highBusy()
	caps["import"] = !h.highBusy() && h.tools.FFmpeg != "" && h.tools.FFprobe != ""
	if pairedHost {
		caps["import"] = caps["import"] && paired.pairedImportAllowed(h, "paired-av", 1)
	}
	caps["newProject"] = !h.highBusy()
	caps["openProject"] = !h.highBusy()
	caps["undo"] = head.CanUndo && !h.highBusy()
	caps["redo"] = head.CanRedo && !h.highBusy()
	// Media history can shrink the project. Never advertise a step that
	// would truncate a saved cue, even if the video journal alone allows it.
	if cs.Cues > 0 {
		for _, op := range []string{"undo", "redo"} {
			if !caps[op] {
				continue
			}
			target, x := h.active.J.HistoryDuration(context.Background(), head.RevisionID, op == "redo")
			if x == nil {
				_, x = h.active.Captions.Summary(head.RevisionID, target)
			}
			caps[op] = x == nil
		}
	}
	return highState{WorkspaceID: head.WorkspaceID, RevisionID: head.RevisionID, ProjectTitle: h.active.Meta.Title, Head: &head, Caption: &cs, CaptionRenderReason: captionWhy, RenderProfile: renderProfile, Document: &d, Plan: &p, SourceViews: h.active.views(d), Capabilities: caps}, nil
}
func (h *highWorkspace) pinned(o map[string]json.RawMessage) bool {
	ws, e := str(o["workspaceId"])
	if e != nil {
		return false
	}
	rev, e := str(o["revisionId"])
	if e != nil {
		return false
	}
	if h.active == nil {
		return ws == "" && rev == ""
	}
	head, e := h.active.J.Head()
	return e == nil && ws == head.WorkspaceID && rev == head.RevisionID
}
func highReadObject(w http.ResponseWriter, r *http.Request) (map[string]json.RawMessage, error) {
	return highReadObjectBounded(w, r, timeline2.MaxCommand+4096)
}
func highReadObjectBounded(w http.ResponseWriter, r *http.Request, limit int64) (map[string]json.RawMessage, error) {
	if len(r.Header.Values("Content-Type")) != 1 {
		return nil, errors.New("one JSON content type required")
	}
	k, p, e := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if e != nil || k != "application/json" || (len(p) > 0 && (len(p) != 1 || !strings.EqualFold(p["charset"], "utf-8"))) {
		return nil, errors.New("JSON required")
	}
	r.Body = http.MaxBytesReader(w, r.Body, limit)
	defer r.Body.Close()
	b, e := io.ReadAll(r.Body)
	if e != nil {
		return nil, e
	}
	return object(b)
}
func (h *highWorkspace) respond(w http.ResponseWriter) {
	if h.styledLinkedPilot {
		h.styledLinkedRespond(w)
		return
	}
	if h.linkedPilot {
		h.linkedRespond(w)
		return
	}
	if h.effectsPilot {
		h.effectsRespond(w)
		return
	}
	if h.trimPilot {
		h.trimRespond(w)
		return
	}
	s, e := h.current()
	if e != nil {
		fail(w, 409, "Saved workspace needs reopening")
		return
	}
	jsonBody(w, 200, s)
}
func (h *highWorkspace) request(w http.ResponseWriter, r *http.Request) {
	if _, ok := h.nativeDirect.(nativeHighPairedHost); ok && (r.URL.RawQuery != "" || r.URL.RawPath != "") {
		fail(w, 400, "Only the exact paired qualification route is accepted")
		return
	}

	// Native storage alone is not a renderer, LUT-file or preview capability.
	// The dedicated trim host routes only its admitted operations here.
	if h.native != nil {
		switch r.URL.Path {
		case "/api/high/render/start", "/api/high/render/cancel":
			if h.nativeDirect == nil {
				fail(w, 409, "Native media operation has not passed qualification")
				return
			}
		case "/api/high/lut/import":
			if _, ok := h.nativeDirect.(nativeHighLUTHost); !ok {
				fail(w, 409, "Native media operation has not passed qualification")
				return
			}
		case "/api/high/beat-markers", "/api/high/program-frame":
			fail(w, 409, "Native media operation has not passed qualification")
			return
		}
	}
	if r.URL.Path == "/api/high/beat-markers" {
		h.beatMarkers(w, r)
		return
	}
	if r.URL.Path == "/api/high/program-frame" {
		h.programFrame(w, r)
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if e := h.check(); e != nil {
		fail(w, 409, "High-profile collection unavailable")
		return
	}
	path := r.URL.Path
	if r.Method == "GET" {
		switch path {
		case "/api/high/jobs/current":
			var v *highImportView
			if j := h.importJob; j != nil && h.active != nil && j.Workspace == h.active.Meta.ID {
				q := j.view()
				v = &q
			}
			var render *highRenderView
			var receipt *highExportView
			if j := h.renderJob; j != nil && h.active != nil && j.Workspace == h.active.Meta.ID {
				q := j.view()
				render = &q
			}
			if h.exported != nil && h.active != nil && h.exported.view.WorkspaceID == h.active.Meta.ID {
				q := h.exported.view
				receipt = &q
			}
			if h.nativeDirect != nil {
				receipt = h.nativeDirect.current(h)
				if render != nil && render.Receipt != nil && (receipt == nil || receipt.DownloadURL != render.Receipt.DownloadURL) {
					render.Receipt = nil
				}
			}
			jsonBody(w, 200, map[string]any{"import": v, "render": render, "export": receipt})
			return
		case "/api/high/captions":
			h.getCaptions(w)
			return
		case "/api/high/state":
			h.respond(w)
			return
		case "/api/high/projects":
			v, e := h.list()
			if e != nil {
				fail(w, 409, "Project list unavailable")
				return
			}
			id := ""
			if h.active != nil {
				id = h.active.Meta.ID
			}
			jsonBody(w, 200, map[string]any{"projects": v, "activeWorkspaceId": id})
			return
		default:
			fail(w, 404, "Unknown high-profile route")
			return
		}
	}
	if r.Method != "POST" {
		fail(w, 404, "Unknown operation")
		return
	}
	if path == "/api/high/lut/import" {
		if h.native != nil {
			if n, ok := h.nativeDirect.(nativeHighLUTHost); ok {
				n.importLUT(h, w, r)
			} else {
				fail(w, 409, "Native LUT import is disabled")
			}
			return
		}
		h.importLUT(w, r)
		return
	}
	if strings.HasPrefix(path, "/api/high/import/chunk/") {
		h.chunkImport(w, r, strings.TrimPrefix(path, "/api/high/import/chunk/"))
		return
	}
	if strings.HasPrefix(path, "/api/high/captions/") {
		limit := int64(timeline2.MaxCommand + 4096)
		if path == "/api/high/captions/import" {
			limit = highCaptionRequest
		}
		o, e := highReadObjectBounded(w, r, limit)
		if e != nil {
			fail(w, 400, "Invalid bounded caption command")
			return
		}
		h.captionOperation(w, r, o)
		return
	}
	o, e := highReadObject(w, r)
	if e != nil {
		fail(w, 400, "Invalid bounded JSON command")
		return
	}
	_, pairedHost := h.nativeDirect.(nativeHighPairedHost)
	if (h.pilotLimited() || pairedHost) && (path == "/api/high/import/start" || path == "/api/high/import/finish" || path == "/api/high/jobs/cancel-request") && (h.active == nil || !h.pinned(o)) {
		fail(w, 409, "Current protected trim scope required")
		return
	}
	switch path {
	case "/api/high/render/start":
		h.startRender(w, r, o)
		return
	case "/api/high/render/cancel":
		h.cancelRender(w, o)
		return
	case "/api/high/import/start":
		h.startImport(w, r, o)
		return
	case "/api/high/import/finish":
		h.beginVerifyImport(w, r, o)
		return
	case "/api/high/jobs/cancel-request":
		h.cancelImport(w, o)
		return
	}
	if h.highBusy() {
		fail(w, 409, "Local source job running")
		return
	}
	if path == "/api/high/reopen" {
		if !fields(o, "workspaceId") || h.active == nil {
			fail(w, 400, "Exact active workspace required")
			return
		}
		id, e := str(o["workspaceId"])
		if e != nil || id != h.active.Meta.ID {
			fail(w, 409, "Workspace differs")
			return
		}
		p, e := h.load(r.Context(), id)
		if e != nil {
			fail(w, 409, "Saved workspace requires review")
			return
		}
		h.activate(p)
		h.respond(w)
		return
	}
	if !h.pinned(o) {
		fail(w, 409, "Workspace revision changed; refresh and review")
		return
	}
	switch path {
	case "/api/high/new":
		if !fields(o, "workspaceId", "revisionId", "title", "output", "duration") {
			fail(w, 400, "Invalid new project")
			return
		}
		name, e := str(o["title"])
		if e != nil {
			fail(w, 400, "Invalid title")
			return
		}
		var f timeline2.Output
		var duration timeline2.Time
		if strictStruct(o["output"], &f) != nil || strictStruct(o["duration"], &duration) != nil {
			fail(w, 400, "Invalid profile")
			return
		}
		d := timeline2.Document{SchemaMajor: 2, Profile: timeline2.Profile, Output: f, Duration: duration, Sources: []timeline2.Source{}, Tracks: []timeline2.Track{}, Transitions: []timeline2.Transition{}}
		if e = d.Validate(); e != nil {
			fail(w, 400, "Unqualified editorial profile")
			return
		}
		count := 0
		if h.native != nil {
			ids, err := h.native.ProjectIDs(maxProjects)
			if err != nil {
				fail(w, 409, "Project limit")
				return
			}
			count = len(ids)
		} else {
			entries, err := os.ReadDir(filepath.Join(h.root, "projects"))
			if err != nil {
				fail(w, 409, "Project limit")
				return
			}
			count = len(entries)
		}
		if count >= maxProjects {
			fail(w, 409, "Project limit")
			return
		}
		id, e := timeline.NewID()
		if e != nil {
			fail(w, 500, "Project ID unavailable")
			return
		}
		pid, e := timeline.NewID()
		if e != nil {
			fail(w, 500, "Project ID unavailable")
			return
		}
		m := highMeta{ID: id, ProjectID: pid, Title: label(name)}
		dir := filepath.Join(h.root, "projects", id)
		b, _ := json.Marshal(m)
		var native nativeHighProject
		if h.native != nil {
			native, e = h.native.CreateProject(id, b)
			if e != nil {
				fail(w, 409, "Native private project creation failed; retained for review")
				return
			}
		} else {
			if e = os.Mkdir(dir, 0700); e != nil {
				fail(w, 409, "Private project creation failed")
				return
			}
			if e = os.Mkdir(filepath.Join(dir, "assets"), 0700); e != nil {
				fail(w, 409, "Private project creation failed")
				return
			}
			if e = writeNew(filepath.Join(dir, "project.json"), b); e != nil {
				fail(w, 409, "Private project creation failed")
				return
			}
		}
		j, e := timeline2.InitJournal(r.Context(), filepath.Join(dir, "journal"), pid, id, d)
		if e != nil {
			fail(w, 409, "Journal creation uncertain; retained for review")
			return
		}
		if native != nil {
			e = native.Check()
		} else if e = syncDir(dir); e == nil {
			e = syncDir(filepath.Dir(dir))
		}
		if e != nil || r.Context().Err() != nil {
			j.Close()
			fail(w, 409, "Created project retained; reopen to review")
			return
		}
		p := &highProject{Meta: m, Dir: dir, J: j, Records: map[string]*highRecord{}, native: native}
		head, err := j.Head()
		if err == nil {
			err = p.openCaptions(r.Context(), head, d)
		}
		if err != nil {
			p.close()
			fail(w, 409, "Saved project or caption companion creation unconfirmed; reopen to review")
			return
		}
		h.activate(p)
		h.respond(w)
	case "/api/high/open":
		if !fields(o, "workspaceId", "revisionId", "targetWorkspaceId") {
			fail(w, 400, "Invalid open")
			return
		}
		id, e := str(o["targetWorkspaceId"])
		if e != nil {
			fail(w, 400, "Invalid workspace")
			return
		}
		p, e := h.load(r.Context(), id)
		if e != nil {
			fail(w, 409, "Saved workspace unavailable")
			return
		}
		h.activate(p)
		h.respond(w)
	case "/api/high/paired/trim":
		if n, ok := h.nativeDirect.(nativeHighPairedHost); ok {
			n.pairedTrim(h, w, r, o)
		} else {
			fail(w, 409, "Paired qualification host unavailable")
		}
	case "/api/high/edit":
		if _, ok := h.nativeDirect.(nativeHighPairedHost); ok {
			fail(w, 409, "Only the typed linked trim is admitted by this fixture")
			return
		}
		if h.active == nil || !fields(o, "workspaceId", "revisionId", "command") {
			fail(w, 400, "Invalid edit")
			return
		}
		c, e := timeline2.ParseCommand(o["command"])
		if e != nil || c.Op == "pilot-trim-v1" || c.Op == "pilot-effects-v1" || c.Op == "paired-pilot-trim-v1" || c.Op == "paired-styled-trim-v1" || c.Op == "paired-styled-trim-v2" || c.Op == "add-source" {
			fail(w, 400, "Unsupported command; source receipts require verified import")
			return
		}
		if n, ok := h.nativeDirect.(nativeHighLUTHost); ok {
			if n.validateLUTEdit(h, c) != nil {
				fail(w, 409, "Selected protected LUT receipt unavailable; edit unchanged")
				return
			}
		}
		rev, _ := str(o["revisionId"])
		if c.Op == "set-duration" {
			if _, err := h.active.Captions.Summary(rev, *c.Duration); err != nil {
				fail(w, 409, "Captions extend beyond the requested duration or their history changed; no edit applied")
				return
			}
		}
		if _, e = h.active.J.Apply(r.Context(), rev, c); e != nil {
			fail(w, 409, "Edit refused; saved workspace unchanged or needs reopening")
			return
		}
		h.respond(w)
	case "/api/high/undo", "/api/high/redo":
		if h.active == nil || !fields(o, "workspaceId", "revisionId") {
			fail(w, 400, "Invalid history request")
			return
		}
		rev, _ := str(o["revisionId"])
		target, err := h.active.J.HistoryDuration(r.Context(), rev, path == "/api/high/redo")
		if err == nil {
			_, err = h.active.Captions.Summary(rev, target)
		}
		if err != nil {
			fail(w, 409, "This timeline history step is unavailable or would truncate saved captions")
			return
		}
		if path == "/api/high/undo" {
			_, e = h.active.J.Undo(r.Context(), rev)
		} else {
			_, e = h.active.J.Redo(r.Context(), rev)
		}
		if e != nil {
			fail(w, 409, "History operation refused")
			return
		}
		h.respond(w)
	default:
		fail(w, 404, "Unknown high-profile operation")
	}
}

func (h *highWorkspace) busy() bool {
	if h == nil {
		return false
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.highBusy()
}

func (h *highWorkspace) pilotLimited() bool { return h.trimPilot || h.effectsPilot }
