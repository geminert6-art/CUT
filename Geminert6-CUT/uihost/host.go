// Authenticated local development editor, not a network service. Browser
// operations are restricted to explicit local file selection and semantic IDs.
package main

import (
	"bytes"
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"mime/multipart"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/geminert6-art/cut/ingest"
	"github.com/geminert6-art/cut/timeline"
)

const maxRequest = 16384
const maxStatic = 4 << 20
const maxStaticTotal = 16 << 20

var staticName = regexp.MustCompile("^[A-Za-z0-9/_\\.-]+$")

type file struct {
	Data []byte
	MIME string
}
type sourceView struct {
	AssetID    string `json:"assetId"`
	Kind       string `json:"kind"`
	Title      string `json:"title"`
	PreviewURL string `json:"previewUrl"`
	URL        string `json:"url"`
	Available  bool   `json:"available"`
	Prepared   bool   `json:"prepared"`
	Reason     string `json:"reason,omitempty"`
}
type state struct {
	Snapshot        timeline.Snapshot `json:"snapshot"`
	Document        timeline.Document `json:"document"`
	Plan            *timeline.Plan    `json:"plan"`
	Sources         []sourceView      `json:"sources"`
	Media           []sourceView      `json:"media"`
	ProjectTitle    string            `json:"projectTitle"`
	WorkspaceID     string            `json:"workspaceId"`
	Imported        bool              `json:"imported"`
	CaptionRevision string            `json:"captionRevision"`
	CaptionCount    int               `json:"captionCount"`
	Capabilities    map[string]bool   `json:"capabilities"`
	CanUndo         bool              `json:"canUndo"`
	CanRedo         bool              `json:"canRedo"`
}
type exportResult struct {
	RevisionID      string `json:"revisionId"`
	DownloadURL     string `json:"downloadUrl"`
	Bytes           int64  `json:"bytes"`
	SHA256          string `json:"sha256"`
	Frames          int64  `json:"frames"`
	Samples         int64  `json:"samples"`
	CaptionRevision string `json:"captionRevision,omitempty"`
	CaptionMode     string `json:"captionMode,omitempty"`
}
type exportValue struct {
	token  string
	media  *verifiedOutput
	result exportResult
}
type host struct {
	trimOnly                                        bool // only set by a separate native x64 entry; never by a request
	High                                            *highWorkspace
	mu                                              sync.Mutex
	Store                                           *store
	Project                                         *project
	Tools                                           mediaTools
	address, origin, bootstrap, session, cookieName string
	static                                          map[string]file
	importing, exporting, packaging                 bool
	exported                                        *exportValue
	packageExported                                 *packageValue
	companionExported                               *companionValue
	companionBusy                                   bool
	Visuals                                         *visualCache
	Stop                                            func()
	visualJobs                                      int
	stopping                                        bool
}

func equal(a, b string) bool {
	return len(a) == len(b) && subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1
}

func loadStatic(root string) (map[string]file, error) {
	a, e := filepath.Abs(root)
	if e != nil {
		return nil, e
	}
	r, e := os.Lstat(a)
	if e != nil || !r.IsDir() || r.Mode()&os.ModeSymlink != 0 {
		return nil, errors.New("ordinary UI directory required")
	}
	all := map[string]file{}
	total, visited := 0, 0
	e = filepath.WalkDir(a, func(path string, d os.DirEntry, e error) error {
		if e != nil {
			return e
		}
		if path == a {
			return nil
		}
		visited++
		if visited > 256 {
			return errors.New("UI local source entry limit")
		}
		rel, e := filepath.Rel(a, path)
		if e != nil {
			return e
		}
		rel = filepath.ToSlash(rel)
		if !staticName.MatchString(rel) || len(rel) > 180 || strings.HasPrefix(d.Name(), ".") || d.Type()&os.ModeSymlink != 0 {
			return errors.New("unsupported UI source member")
		}
		if d.IsDir() {
			return nil
		}
		m, ok := map[string]string{".html": "text/html; charset=utf-8", ".css": "text/css; charset=utf-8", ".js": "text/javascript; charset=utf-8", ".mjs": "text/javascript; charset=utf-8", ".svg": "image/svg+xml", ".png": "image/png", ".webp": "image/webp", ".jpg": "image/jpeg", ".jpeg": "image/jpeg", ".woff2": "font/woff2", ".ico": "image/x-icon"}[strings.ToLower(filepath.Ext(rel))]
		if !ok {
			return nil
		}
		b, e := readFileBounded(path, maxStatic)
		if e != nil {
			return e
		}
		total += len(b)
		if total > maxStaticTotal || len(all) >= 64 {
			return errors.New("UI static asset cap")
		}
		all["/"+rel] = file{b, m}
		return nil
	})
	if e != nil {
		return nil, e
	}
	if _, ok := all["/index.html"]; !ok {
		return nil, errors.New("missing UI index")
	}
	all["/"] = all["/index.html"]
	return all, nil
}
func newHost(s *store, p *project, t mediaTools, address string, static map[string]file) (*host, error) {
	boot, e := token()
	if e != nil {
		return nil, e
	}
	sess, e := token()
	if e != nil {
		return nil, e
	}
	cookie, e := token()
	if e != nil {
		return nil, e
	}
	return &host{Store: s, Project: p, Tools: t, address: address, origin: "http://" + address, bootstrap: boot, session: sess, cookieName: "cut_session_" + cookie[:12], static: static, Visuals: newVisualCache()}, nil
}
func (h *host) current() (state, error) {
	p := h.Project
	s := p.J.Head()
	d, e := timeline.Parse(s.Timeline)
	if e != nil {
		return state{}, e
	}
	var plan *timeline.Plan
	if len(d.Clips) > 0 {
		v, e := d.Plan()
		if e != nil {
			return state{}, e
		}
		plan = &v
	}
	views := []sourceView{}
	available := map[string]bool{}
	for _, src := range d.Sources {
		a := p.Records[src.AssetID]
		kind := "video"
		if src.Video == nil {
			kind = "audio"
		}
		if !a.matches(src) {
			title, why := "Missing source", "Verified local original unavailable"
			if a != nil {
				title = a.Receipt.Label
			}
			for _, x := range p.ImportedAssets {
				if x.ID == src.AssetID {
					title = label(x.Label)
					if x.Storage == "missing" {
						why = "Original bytes omitted by editable package"
					} else {
						why = "Original retained in package; local direct decoder profile not qualified"
					}
					break
				}
			}
			views = append(views, sourceView{AssetID: src.AssetID, Kind: kind, Title: title, Reason: why})
			continue
		}
		available[src.AssetID] = true
		u := "/media/" + src.AssetID
		views = append(views, sourceView{AssetID: src.AssetID, Kind: kind, Title: a.Receipt.Label, PreviewURL: u, URL: u, Available: true, Prepared: a.Receipt.Preserved != nil})
	}
	mediaReady := h.Tools.FFmpeg != "" && h.Tools.FFprobe != ""
	renderReady := mediaReady && d.FrameRate == (timeline.Time{Numerator: 30, Denominator: 1}) && d.Width == 1280 && d.Height == 720
	for _, c := range d.Clips {
		if !available[c.AssetID] {
			renderReady = false
		}
	}
	if plan != nil && plan.Voiceover != nil && !available[plan.Voiceover.AssetID] {
		renderReady = false
	}
	caps := map[string]bool{"audioImport": mediaReady && !p.Meta.Imported, "voiceover": mediaReady, "preview": mediaReady, "edit": true, "undo": true, "redo": true, "import": mediaReady && !p.Meta.Imported, "normalizeImport": mediaReady && !p.Meta.Imported, "render": renderReady, "newProject": true, "insert": true, "remove": true, "planExport": plan != nil, "packageImport": true, "packageExport": true, "visuals": mediaReady && h.Visuals != nil, "quit": h.Stop != nil}
	cs, e := p.captionState()
	if e != nil {
		return state{}, e
	}
	_, hpStatic := h.static["/highprofile/editor.html"]
	caps["highEditor"] = h.High != nil && hpStatic
	caps["captions"] = true
	caps["captionCompanion"] = true
	caps["captionMux"] = h.Tools.MovText
	return state{Snapshot: s, Document: d, Plan: plan, Sources: views, Media: views, ProjectTitle: p.Meta.Title, WorkspaceID: p.Meta.slot(), Imported: p.Meta.Imported, CaptionRevision: cs.Revision, CaptionCount: len(cs.Track.Cues), Capabilities: caps, CanUndo: p.Undo > 0, CanRedo: p.Redo > 0}, nil

}
func headers(w http.ResponseWriter) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("X-Frame-Options", "DENY")
	w.Header().Set("Cross-Origin-Resource-Policy", "same-origin")
	w.Header().Set("Permissions-Policy", "camera=(), microphone=(), geolocation=()")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data: blob:; media-src 'self' blob:; font-src 'self'; connect-src 'self'; object-src 'none'; frame-src 'none'; frame-ancestors 'none'; base-uri 'none'; form-action 'self';")
}
func jsonBody(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
func fail(w http.ResponseWriter, status int, msg string) {
	jsonBody(w, status, map[string]string{"error": msg})
}
func safeError(e error) string {
	if e == nil {
		return ""
	}
	if errors.Is(e, timeline.ErrDurabilityUnconfirmed) {
		return "Commit is published but disk durability is unconfirmed; refresh and review."
	}
	if errors.Is(e, context.Canceled) || errors.Is(e, context.DeadlineExceeded) {
		return "Local operation cancelled or timed out; previous saved work remains."
	}
	s := e.Error()
	if strings.HasPrefix(s, "cut.timeline: ") || strings.HasPrefix(s, "media: ") || strings.HasPrefix(s, "package: ") {
		return s
	}
	return "The local operation failed. No original media was replaced."
}

const trimSessionHeader = "X-CUT-Trim-Session"

func (h *host) authenticated(r *http.Request) bool {
	if h.trimOnly {
		// Cookies are host-scoped, not port-scoped. A sibling local service
		// must never receive this capability as ambient browser credentials.
		v := r.Header.Values(trimSessionHeader)
		h.mu.Lock()
		defer h.mu.Unlock()
		return !h.stopping && len(v) == 1 && equal(v[0], h.session)
	}
	c, e := r.Cookie(h.cookieName)
	return e == nil && equal(c.Value, h.session)
}
func (h *host) close() {
	if h.High != nil {
		h.High.close()
	}
	h.mu.Lock()
	v := h.exported
	h.exported = nil
	pkg := h.packageExported
	h.packageExported = nil
	h.mu.Unlock()
	if pkg != nil {
		pkg.close()
	}
	if v != nil {
		v.media.close()
	}
	if h.Store != nil {
		h.Store.close()
	}
}
func (h *host) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	headers(w)
	if r.Host != h.address || r.URL.IsAbs() || r.URL.Host != "" || r.TLS != nil {
		fail(w, 403, "Wrong local host")
		return
	}
	remote, _, e := net.SplitHostPort(r.RemoteAddr)
	if e != nil || remote != "127.0.0.1" {
		fail(w, 403, "Loopback clients only")
		return
	}
	if h.trimOnly {
		origins := r.Header.Values("Origin")
		site := r.Header.Get("Sec-Fetch-Site")
		if len(origins) > 1 || len(origins) == 1 && origins[0] != h.origin || (site != "" && site != "same-origin" && site != "none") {
			fail(w, 403, "Non-local trim origin refused")
			return
		}
	}
	if r.URL.Path == "/" && r.Method == "GET" && r.URL.RawQuery != "" {
		q, e := url.ParseQuery(r.URL.RawQuery)
		v, present := q["open"]
		if e != nil || !present || len(q) != 1 || len(v) != 1 {
			fail(w, 400, "Invalid local bootstrap")
			return
		}
		h.mu.Lock()
		ok := h.bootstrap != "" && equal(v[0], h.bootstrap)
		if ok {
			h.bootstrap = ""
		}
		h.mu.Unlock()
		if !ok {
			fail(w, 401, "Invalid or consumed local bootstrap")
			return
		}
		if h.trimOnly {
			// One-use bootstrap delivers the independent capability through
			// a fragment (never part of the next HTTP request). Our public
			// static shell removes it and uses origin-keyed sessionStorage.
			w.Header().Set("Location", "/#cut-session="+h.session)
		} else {
			http.SetCookie(w, &http.Cookie{Name: h.cookieName, Value: h.session, HttpOnly: true, SameSite: http.SameSiteStrictMode, Path: "/"})
			w.Header().Set("Location", "/")
		}
		w.WriteHeader(303)
		return
	}
	read := r.Method == "GET" || r.Method == "HEAD"
	download := read && (r.URL.Path == "/api/document" || r.URL.Path == "/api/plan")
	captionRead := read && (r.URL.Path == "/api/captions" || r.URL.Path == "/api/captions/export")
	if r.URL.RawQuery != "" && !download && !captionRead {
		fail(w, 400, "Unexpected query")
		return
	}
	if h.trimOnly && (r.Method == "GET" || r.Method == "HEAD") && r.URL.RawQuery == "" && r.URL.RawPath == "" {
		// No data, credentials, or state is embedded in these four static
		// resources. All project/job/media endpoints still require the header.
		switch r.URL.Path {
		case "/", "/index.html", "/trim.js", "/trim.css":
			if f, ok := h.static[r.URL.Path]; ok {
				w.Header().Set("Content-Type", f.MIME)
				http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(f.Data))
				return
			}
		}
	}
	if !h.authenticated(r) {
		fail(w, 401, "Open CUT from its one-use local launch link")
		return
	}
	if r.Method == "POST" && (len(r.Header.Values("Origin")) != 1 || r.Header.Get("Origin") != h.origin) {
		fail(w, 403, "Cross-origin write refused")
		return
	}
	if o := r.Header.Get("Origin"); o != "" && o != h.origin {
		fail(w, 403, "Cross-origin request refused")
		return
	}
	if r.Header.Get("Sec-Fetch-Site") == "cross-site" {
		fail(w, 403, "Cross-site request refused")
		return
	}
	h.mu.Lock()
	stopping := h.stopping
	h.mu.Unlock()
	if stopping && r.Method == "POST" {
		fail(w, 409, "CUT is closing")
		return
	}
	if h.trimOnly {
		h.trimRequest(w, r)
		return
	}
	switch {
	case read && strings.HasPrefix(r.URL.Path, "/high/media/"):
		if h.High == nil {
			fail(w, 404, "High-profile development editor unavailable")
			return
		}
		h.High.serveProxy(w, r)
	case read && strings.HasPrefix(r.URL.Path, "/high/exports/"):
		if h.High == nil {
			fail(w, 404, "High-profile development editor unavailable")
			return
		}
		h.High.serveExport(w, r)
	case strings.HasPrefix(r.URL.Path, "/api/high/"):
		if h.High == nil {
			fail(w, 404, "High-profile development editor unavailable")
			return
		}
		h.High.request(w, r)
	case r.Method == "GET" && r.URL.Path == "/api/state":
		h.mu.Lock()
		s, e := h.current()
		h.mu.Unlock()
		if e != nil {
			fail(w, 500, safeError(e))
			return
		}
		jsonBody(w, 200, s)
	case r.Method == "GET" && r.URL.Path == "/api/projects":
		h.mu.Lock()
		list, e := h.Store.list(h.Project)
		id := h.Project.Meta.ID
		slot := h.Project.Meta.slot()
		h.mu.Unlock()
		if e != nil {
			fail(w, 500, safeError(e))
			return
		}
		jsonBody(w, 200, map[string]any{"projects": list, "activeProjectId": id, "activeWorkspaceId": slot})
	case r.Method == "POST" && (r.URL.Path == "/api/new" || r.URL.Path == "/api/open"):
		h.switchProject(w, r)
	case r.Method == "POST" && r.URL.Path == "/api/edit":
		h.edit(w, r)
	case read && r.URL.Path == "/api/captions":
		h.captionGet(w, r)
	case r.Method == "POST" && r.URL.Path == "/api/captions/edit":
		h.captionEdit(w, r)
	case r.Method == "POST" && r.URL.Path == "/api/captions/import":
		h.importCaption(w, r)
	case read && r.URL.Path == "/api/captions/export":
		h.exportCaption(w, r)
	case r.Method == "POST" && r.URL.Path == "/api/captions/companion/export":
		h.exportCompanion(w, r)
	case r.Method == "POST" && r.URL.Path == "/api/captions/companion/import":
		h.importCompanion(w, r)
	case read && strings.HasPrefix(r.URL.Path, "/companions/"):
		h.serveCompanion(w, r)
	case r.Method == "POST" && (r.URL.Path == "/api/import" || r.URL.Path == "/api/audio/import"):
		h.importMedia(w, r)
	case download:
		snap, ok := h.downloadSnapshot(w, r)
		if !ok {
			return
		}
		b, name := []byte(snap.Timeline), "timeline.json"
		if r.URL.Path == "/api/plan" {
			d, e := timeline.Parse(snap.Timeline)
			if e != nil {
				fail(w, 500, safeError(e))
				return
			}
			p, e := d.Plan()
			if e != nil {
				fail(w, 400, safeError(e))
				return
			}
			b, name = p.Bytes(), "edit-plan.json"
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.Header().Set("Content-Disposition", "attachment; filename="+name)
		http.ServeContent(w, r, name, time.Time{}, bytes.NewReader(b))
	case r.Method == "POST" && r.URL.Path == "/api/export":
		h.export(w, r)
	case r.Method == "POST" && r.URL.Path == "/api/package/preview":
		h.previewPackage(w, r)
	case r.Method == "POST" && r.URL.Path == "/api/package/export":
		h.exportPackage(w, r)
	case r.Method == "POST" && r.URL.Path == "/api/package/import":
		h.importEditablePackage(w, r)
	case read && strings.HasPrefix(r.URL.Path, "/packages/"):
		h.servePackage(w, r)
	case r.Method == "POST" && r.URL.Path == "/api/quit":
		h.quit(w, r)
	case read && (strings.HasPrefix(r.URL.Path, "/api/visuals/") || strings.HasPrefix(r.URL.Path, "/media/") && strings.HasSuffix(r.URL.Path, "/sprite")):
		h.serveVisual(w, r)
	case read && strings.HasPrefix(r.URL.Path, "/media/"):
		h.servePreview(w, r)
	case read && strings.HasPrefix(r.URL.Path, "/exports/"):
		h.serveExport(w, r)
	case read:
		f, ok := h.static[r.URL.Path]
		if !ok {
			fail(w, 404, "Unknown local route")
			return
		}
		w.Header().Set("Content-Type", f.MIME)
		http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(f.Data))
	default:
		fail(w, 404, "Unknown or unsupported operation")
	}
}
func (h *host) downloadSnapshot(w http.ResponseWriter, r *http.Request) (timeline.Snapshot, bool) {
	rev, ok := strings.CutPrefix(r.URL.RawQuery, "revisionId=")
	if !ok || !assetID.MatchString(rev) {
		fail(w, 400, "An exact visible revision ID is required")
		return timeline.Snapshot{}, false
	}
	h.mu.Lock()
	s := h.Project.J.Head()
	current := s.RevisionID == rev
	h.mu.Unlock()
	if !current {
		fail(w, 409, "Revision changed; refresh and review before downloading")
		return timeline.Snapshot{}, false
	}
	return s, true
}
func (h *host) servePreview(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimPrefix(r.URL.Path, "/media/")
	if !assetID.MatchString(id) {
		fail(w, 404, "Asset preview unavailable")
		return
	}
	h.mu.Lock()
	p := h.Project
	d, e := p.document()
	a := p.Records[id]
	ok := false
	if e == nil {
		for _, s := range d.Sources {
			if s.AssetID == id && a.matches(s) {
				ok = true
				break
			}
		}
	}
	if !ok {
		h.mu.Unlock()
		fail(w, 404, "Asset preview unavailable")
		return
	}
	f, i, e := a.verifiedOpen(true)
	h.mu.Unlock()
	if e != nil {
		fail(w, 404, "Asset preview unavailable; reload and verify original")
		return
	}
	defer f.Close()
	name, mime := previewName(a.Receipt.Source), "video/mp4"
	if a.Receipt.Source.Video == nil {
		mime = "audio/wav"
	}
	w.Header().Set("Content-Type", mime)
	http.ServeContent(w, r, name, i.ModTime(), f)
}
func (h *host) serveExport(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimPrefix(r.URL.Path, "/exports/")
	h.mu.Lock()
	v := h.exported
	if v == nil || !equal(id, v.token) {
		h.mu.Unlock()
		fail(w, 404, "Export unavailable")
		return
	}
	f, i, e := openOrdinary(v.media.Path, maxExportBytes)
	if e != nil || !os.SameFile(i, v.media.Info) || i.Size() != v.media.Size || !i.ModTime().Equal(v.media.Info.ModTime()) {
		if f != nil {
			f.Close()
		}
		h.mu.Unlock()
		fail(w, 404, "Export unavailable")
		return
	}
	h.mu.Unlock()
	defer f.Close()
	w.Header().Set("Content-Type", "video/mp4")
	w.Header().Set("Content-Disposition", "attachment; filename=CUT-export.mp4")
	http.ServeContent(w, r, "CUT-export.mp4", i.ModTime(), f)
}

// Strict operation-specific JSON; exact integer rationals; duplicate/null and
// unknown fields are rejected instead of silently defaulting destructive edits.
func object(raw []byte) (map[string]json.RawMessage, error) {
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	t, e := d.Token()
	if e != nil || t != json.Delim('{') {
		return nil, errors.New("object required")
	}
	o := map[string]json.RawMessage{}
	for d.More() {
		k, e := d.Token()
		s, ok := k.(string)
		if e != nil || !ok || len(s) > 40 {
			return nil, errors.New("invalid key")
		}
		if _, ok = o[s]; ok {
			return nil, errors.New("duplicate key")
		}
		var x json.RawMessage
		if e = d.Decode(&x); e != nil {
			return nil, e
		}
		o[s] = x
	}
	t, e = d.Token()
	if e != nil || t != json.Delim('}') {
		return nil, errors.New("invalid object")
	}
	if _, e = d.Token(); e != io.EOF {
		return nil, errors.New("trailing JSON")
	}
	return o, nil
}
func readObject(w http.ResponseWriter, r *http.Request) (map[string]json.RawMessage, error) {
	if len(r.Header.Values("Content-Type")) != 1 {
		return nil, errors.New("one JSON content type required")
	}
	kind, params, e := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if e != nil || kind != "application/json" || (len(params) > 0 && (len(params) != 1 || !strings.EqualFold(params["charset"], "utf-8"))) {
		return nil, errors.New("application/json required")
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxRequest)
	defer r.Body.Close()
	b, e := io.ReadAll(r.Body)
	if e != nil {
		return nil, e
	}
	return object(b)
}
func fields(o map[string]json.RawMessage, want ...string) bool {
	if len(o) != len(want) {
		return false
	}
	for _, k := range want {
		if _, ok := o[k]; !ok {
			return false
		}
	}
	return true
}
func str(raw json.RawMessage) (string, error) {
	var v string
	if len(raw) == 0 || raw[0] != '"' || json.Unmarshal(raw, &v) != nil {
		return "", errors.New("string required")
	}
	return v, nil
}
func num(raw json.RawMessage) (int64, error) {
	s := string(raw)
	n, e := strconv.ParseInt(s, 10, 64)
	if e != nil || strconv.FormatInt(n, 10) != s || n > 9007199254740991 || n < -9007199254740991 {
		return 0, errors.New("integer required")
	}
	return n, nil
}
func boolean(raw json.RawMessage) (bool, error) {
	switch string(raw) {
	case "true":
		return true, nil
	case "false":
		return false, nil
	default:
		return false, errors.New("Boolean required")
	}
}
func moment(raw json.RawMessage) (timeline.Time, error) {
	o, e := object(raw)
	if e != nil || !fields(o, "numerator", "denominator") {
		return timeline.Time{}, errors.New("exact time required")
	}
	n, e := num(o["numerator"])
	if e != nil {
		return timeline.Time{}, e
	}
	d, e := num(o["denominator"])
	if e != nil {
		return timeline.Time{}, e
	}
	t := timeline.Time{Numerator: n, Denominator: d}
	if !t.Valid() {
		return timeline.Time{}, errors.New("reduced rational required")
	}
	return t, nil
}
func revision(o map[string]json.RawMessage) (string, error) {
	v, e := str(o["revisionId"])
	if e != nil || !assetID.MatchString(v) {
		return "", errors.New("exact revision required")
	}
	return v, nil
}

type editFn func(*timeline.Document) error

func parseEdit(o map[string]json.RawMessage, p *project) (string, editFn, error) {
	action, e := str(o["action"])
	if e != nil {
		return "", nil, e
	}
	if action == "undo" || action == "redo" {
		if !fields(o, "revisionId", "action") {
			return "", nil, errors.New("unexpected edit fields")
		}
		return action, nil, nil
	}
	if action == "voiceover" || action == "clear-voiceover" {
		return parseVoiceover(o, p, action)
	}
	if action == "insert" {
		if !fields(o, "revisionId", "action", "assetId", "index") {
			return "", nil, errors.New("invalid insert fields")
		}
		id, e := str(o["assetId"])
		if e != nil || !assetID.MatchString(id) {
			return "", nil, errors.New("invalid asset")
		}
		index, e := num(o["index"])
		if e != nil || index < 0 || index >= timeline.MaxClips {
			return "", nil, errors.New("invalid insert index")
		}
		return action, func(d *timeline.Document) error {
			if index > int64(len(d.Clips)) {
				return mediaError("insert position outside timeline")
			}
			var src *timeline.Source
			for i := range d.Sources {
				if d.Sources[i].AssetID == id {
					src = &d.Sources[i]
					break
				}
			}
			if src == nil || src.Video == nil || !p.Records[id].matches(*src) {
				return mediaError("selected source unavailable")
			}
			clipID, e := timeline.NewID()
			if e != nil {
				return e
			}
			if e = d.Append(timeline.Clip{ID: clipID, AssetID: id, Start: timeline.Time{Numerator: 0, Denominator: 1}, End: src.Video.Duration}); e != nil {
				return e
			}
			return d.Reorder(clipID, int(index))
		}, nil
	}
	id, e := str(o["clipId"])
	if e != nil || !assetID.MatchString(id) {
		return "", nil, errors.New("invalid clip")
	}
	switch action {
	case "trim":
		if !fields(o, "revisionId", "action", "clipId", "start", "end") {
			return "", nil, errors.New("invalid trim fields")
		}
		a, e := moment(o["start"])
		if e != nil {
			return "", nil, e
		}
		b, e := moment(o["end"])
		if e != nil {
			return "", nil, e
		}
		return action, func(d *timeline.Document) error {
			if !exactFrame(a) || !exactFrame(b) {
				return mediaError("local editor trims on exact 30 fps source frames")
			}
			return d.Trim(id, a, b)
		}, nil
	case "split":
		if !fields(o, "revisionId", "action", "clipId", "at") {
			return "", nil, errors.New("invalid split fields")
		}
		a, e := moment(o["at"])
		if e != nil {
			return "", nil, e
		}
		return action, func(d *timeline.Document) error {
			if !exactFrame(a) {
				return mediaError("local editor splits on exact source frames")
			}
			n, e := timeline.NewID()
			if e != nil {
				return e
			}
			return d.Split(id, a, n)
		}, nil
	case "reorder":
		if !fields(o, "revisionId", "action", "clipId", "index") {
			return "", nil, errors.New("invalid reorder fields")
		}
		n, e := num(o["index"])
		if e != nil || n < 0 || n >= timeline.MaxClips {
			return "", nil, errors.New("invalid index")
		}
		return action, func(d *timeline.Document) error { return d.Reorder(id, int(n)) }, nil
	case "audio":
		if !fields(o, "revisionId", "action", "clipId", "muted", "gainMilliDb") {
			return "", nil, errors.New("invalid audio fields")
		}
		m, e := boolean(o["muted"])
		if e != nil {
			return "", nil, e
		}
		g, e := num(o["gainMilliDb"])
		if e != nil || g < -60000 || g > 12000 {
			return "", nil, errors.New("invalid gain")
		}
		return action, func(d *timeline.Document) error { return d.Audio(id, m, int(g)) }, nil
	case "remove":
		if !fields(o, "revisionId", "action", "clipId") {
			return "", nil, errors.New("invalid remove fields")
		}
		return action, func(d *timeline.Document) error { return d.Remove(id) }, nil
	}
	return "", nil, errors.New("unsupported operation")
}
func (h *host) edit(w http.ResponseWriter, r *http.Request) {
	o, e := readObject(w, r)
	if e != nil {
		fail(w, 400, "Invalid bounded JSON request")
		return
	}
	rev, e := revision(o)
	if e != nil {
		fail(w, 400, e.Error())
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.stopping {
		fail(w, 409, "CUT is closing")
		return
	}
	if h.packaging || h.companionBusy {
		fail(w, 409, "Wait for editable package or companion creation")
		return
	}
	p := h.Project
	old := p.J.Head()
	if old.RevisionID != rev {
		fail(w, 409, "Revision changed; refresh state")
		return
	}
	action, f, e := parseEdit(o, p)
	if e != nil {
		fail(w, 400, e.Error())
		return
	}
	switch action {
	case "undo":
		if p.Undo == 0 {
			fail(w, 409, "Nothing to undo")
			return
		}
		target, x := p.timelineHistoryTarget("undo")
		if x == nil {
			x = p.validateCaptionTimeline(target)
		}
		if x != nil {
			fail(w, 400, safeError(x))
			return
		}
		e = p.J.Undo()
	case "redo":
		if p.Redo == 0 {
			fail(w, 409, "Nothing to redo")
			return
		}
		target, x := p.timelineHistoryTarget("redo")
		if x == nil {
			x = p.validateCaptionTimeline(target)
		}
		if x != nil {
			fail(w, 400, safeError(x))
			return
		}
		e = p.J.Redo()
	default:
		e = p.J.Apply(func(d *timeline.Document) error {
			if e := f(d); e != nil {
				return e
			}
			return p.validateCaptionTimeline(*d)
		})
	}
	p.after(old.Sequence, action)
	if e != nil {
		fail(w, 400, safeError(e))
		return
	}
	s, e := h.current()
	if e != nil {
		fail(w, 500, safeError(e))
		return
	}
	jsonBody(w, 200, s)
}
func (h *host) switchProject(w http.ResponseWriter, r *http.Request) {
	o, e := readObject(w, r)
	if e != nil {
		fail(w, 400, "Invalid project request")
		return
	}
	rev, e := revision(o)
	if e != nil {
		fail(w, 400, e.Error())
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.stopping {
		fail(w, 409, "CUT is closing")
		return
	}
	if h.Project.J.Head().RevisionID != rev {
		fail(w, 409, "Revision changed; refresh state")
		return
	}
	if h.importing || h.exporting || h.packaging || h.companionBusy {
		fail(w, 409, "Wait for or cancel the active local media operation")
		return
	}
	var p *project
	if r.URL.Path == "/api/new" {
		if !fields(o, "revisionId", "title") {
			fail(w, 400, "Invalid new-project fields")
			return
		}
		title, e := str(o["title"])
		if e != nil || len(title) > 400 {
			fail(w, 400, "Invalid project title")
			return
		}
		p, e = h.Store.create(title)
		if e != nil {
			fail(w, 400, safeError(e))
			return
		}
	} else {
		if !fields(o, "revisionId", "projectId") {
			fail(w, 400, "Invalid open-project fields")
			return
		}
		id, e := str(o["projectId"])
		if e != nil || !assetID.MatchString(id) {
			fail(w, 400, "Invalid project")
			return
		}
		p, e = h.Store.open(id)
		if e != nil {
			fail(w, 400, safeError(e))
			return
		}
	}
	if e = h.Store.selectProject(p); e != nil {
		fail(w, 400, safeError(e))
		return
	}
	h.Project = p
	s, e := h.current()
	if e != nil {
		fail(w, 500, safeError(e))
		return
	}
	jsonBody(w, 200, s)
}

func smallPart(p *multipart.Part, name string, limit int64) (string, error) {
	if p.FormName() != name || p.FileName() != "" {
		return "", errors.New("unexpected form part")
	}
	defer p.Close()
	b, e := io.ReadAll(io.LimitReader(p, limit+1))
	if e != nil || int64(len(b)) > limit {
		return "", errors.New("form field limit")
	}
	return string(b), nil
}
func copyPart(ctx context.Context, p *multipart.Part, path string) (string, int64, error) {
	if p.FormName() != "file" || p.FileName() == "" {
		return "", 0, errors.New("select one local media file")
	}
	defer p.Close()
	f, e := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if e != nil {
		return "", 0, e
	}
	defer f.Close()
	n, e := io.Copy(f, io.LimitReader(p, maxUpload+1))
	if e != nil || ctx.Err() != nil || n < 1 || n > maxUpload {
		return "", 0, mediaError("upload cancelled or file exceeds 256 MiB")
	}
	if e = f.Sync(); e != nil {
		return "", 0, e
	}
	if e = f.Close(); e != nil {
		return "", 0, e
	}
	sha, i, e := hashFile(path, maxUpload)
	if e != nil || i.Size() != n {
		return "", 0, mediaError("selected bytes changed while staging")
	}
	return sha, n, nil
}
func (h *host) importMedia(w http.ResponseWriter, r *http.Request) {
	audioOnly := r.URL.Path == "/api/audio/import"
	if h.Tools.FFmpeg == "" {
		fail(w, 400, "Media adapter unavailable")
		return
	}
	if len(r.Header.Values("Content-Type")) != 1 {
		fail(w, 400, "One multipart request required")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxUpload+65536)
	defer r.Body.Close()
	m, e := r.MultipartReader()
	if e != nil {
		fail(w, 400, "Select one local media file")
		return
	}
	first, e := m.NextPart()
	if e != nil {
		fail(w, 400, "Visible revision required before file")
		return
	}
	rev, e := smallPart(first, "revisionId", 64)
	if e != nil || !assetID.MatchString(rev) {
		fail(w, 400, "Exact visible revision required")
		return
	}
	h.mu.Lock()
	if h.stopping {
		h.mu.Unlock()
		fail(w, 409, "CUT is closing")
		return
	}
	p := h.Project
	if p.Meta.Imported || h.packaging || h.companionBusy {
		h.mu.Unlock()
		fail(w, 409, "Use a local project for new original imports; imported package catalog remains immutable")
		return
	}
	if p.J.Head().RevisionID != rev {
		h.mu.Unlock()
		fail(w, 409, "Revision changed; refresh before importing")
		return
	}
	if h.importing {
		h.mu.Unlock()
		fail(w, 409, "An import is already running")
		return
	}
	h.importing = true
	h.mu.Unlock()
	defer func() { h.mu.Lock(); h.importing = false; h.mu.Unlock() }()
	stage, e := os.MkdirTemp(p.assetsDir(), ".selected-")
	if e != nil {
		fail(w, 400, safeError(e))
		return
	}
	defer os.RemoveAll(stage)
	// Direct profile is never converted invisibly. Only an explicit form choice
	// requests a separate prepared copy, with separate unspecified-color consent.
	part, e := m.NextPart()
	if e != nil {
		fail(w, 400, "Select a file")
		return
	}
	normalize, assume := false, false
	if !audioOnly && part.FormName() == "conversion" {
		v, e := smallPart(part, "conversion", 32)
		if e != nil || v != "normalize" {
			fail(w, 400, "Invalid preparation choice")
			return
		}
		normalize = true
		part, e = m.NextPart()
		if e != nil {
			fail(w, 400, "Color consent field required")
			return
		}
		v, e = smallPart(part, "assumeRec709", 8)
		if e != nil || (v != "true" && v != "false") {
			fail(w, 400, "Explicit color consent required")
			return
		}
		assume = v == "true"
		part, e = m.NextPart()
		if e != nil {
			fail(w, 400, "Select a file")
			return
		}
	}
	name := label(part.FileName())
	input := filepath.Join(stage, "selected.media")
	sha, n, e := copyPart(r.Context(), part, input)
	if e != nil {
		fail(w, 400, safeError(e))
		return
	}
	if extra, e := m.NextPart(); e != io.EOF {
		if extra != nil {
			extra.Close()
		}
		fail(w, 400, "Only one selected file is allowed")
		return
	}
	id, e := timeline.NewID()
	if e != nil {
		fail(w, 500, safeError(e))
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 6*time.Minute)
	defer cancel()
	var prepared *preservedInput
	if audioOnly {
		dest := filepath.Join(stage, "prepared.wav")
		report, e := prepareSelectedAudio(ctx, h.Tools, input, dest)
		if e != nil {
			fail(w, 400, "Audio preparation failed or media is outside the supported ten-minute mono/stereo profile. The selected original is unchanged.")
			return
		}
		if report.OriginalSHA256 != sha {
			fail(w, 400, "Selected original changed during audio preparation")
			return
		}
		prepared = &preservedInput{Bytes: n, SHA256: sha}
		if e = os.Rename(input, filepath.Join(stage, "input.original")); e != nil {
			fail(w, 400, safeError(e))
			return
		}
		if e = os.Rename(dest, filepath.Join(stage, "original.media")); e != nil {
			fail(w, 400, safeError(e))
			return
		}
		name = label(name + " · prepared PCM")
	} else if normalize {
		dest := filepath.Join(stage, "prepared.mov")
		report, e := ingest.NormalizeBounded(ctx, ingest.Tools{FFmpeg: h.Tools.FFmpeg, FFprobe: h.Tools.FFprobe}, input, dest, ingest.Options{Width: 1280, Height: 720, AssumeUnspecifiedRec709: assume}, 600, maxUpload)
		if e != nil {
			msg := "Preparation failed or this media profile is unsupported. The selected original is unchanged."
			if strings.Contains(e.Error(), "source color metadata is unspecified") {
				msg = "Source color is unspecified; explicitly confirm Rec.709 SDR before preparing a copy."
			}
			fail(w, 400, msg)
			return
		}
		if report.OriginalSHA256 != sha {
			fail(w, 400, "Selected original changed during preparation")
			return
		}
		prepared = &preservedInput{Bytes: n, SHA256: sha, ColorAssumed: report.SourceColorAssumed}
		if e = os.Rename(input, filepath.Join(stage, "input.original")); e != nil {
			fail(w, 400, safeError(e))
			return
		}
		if e = os.Rename(dest, filepath.Join(stage, "original.media")); e != nil {
			fail(w, 400, safeError(e))
			return
		}
		name = label(name + " · prepared 30 fps")
	} else {
		if e = os.Rename(input, filepath.Join(stage, "original.media")); e != nil {
			fail(w, 400, safeError(e))
			return
		}
	}
	prepare := h.Tools.prepare
	if audioOnly {
		prepare = h.Tools.prepareAudio
	}
	receipt, e := prepare(ctx, stage, id, name)
	if e != nil {
		fail(w, 400, safeError(e))
		return
	}
	receipt.Preserved = prepared
	if ctx.Err() != nil {
		fail(w, 400, "Import cancelled; previous project unchanged")
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.stopping || h.Project != p || p.J.Head().RevisionID != rev {
		fail(w, 409, "Revision changed; review before importing this media again")
		return
	}
	if p.bytesUsed()+receipt.Bytes+(func() int64 {
		if prepared != nil {
			return prepared.Bytes
		}
		return 0
	})() > maxProjectBytes {
		fail(w, 400, "Private project source budget is 1 GiB")
		return
	}
	// Reuse byte-identical direct assets already in this project's verified bin;
	// another explicit import places a new clip, not a second original copy.
	if prepared == nil {
		for aid, a := range p.Records {
			if a.Available && a.Receipt.SHA256 == receipt.SHA256 && a.Receipt.Preserved == nil {
				before := p.J.Head().Sequence
				e = p.J.Apply(func(d *timeline.Document) error {
					found := false
					for _, s := range d.Sources {
						if s.AssetID == aid {
							found = true
							if !a.matches(s) {
								return mediaError("existing receipt no longer matches source")
							}
							break
						}
					}
					if !found {
						d.Sources = append(d.Sources, a.Receipt.Source)
					}
					cid, e := timeline.NewID()
					if e != nil {
						return e
					}
					d.Clips = append(d.Clips, timeline.Clip{ID: cid, AssetID: aid, Start: timeline.Time{Numerator: 0, Denominator: 1}, End: a.Receipt.Source.Video.Duration})
					return nil
				})
				p.after(before, "edit")
				if e != nil {
					fail(w, 400, safeError(e))
					return
				}
				s, e := h.current()
				if e != nil {
					fail(w, 500, safeError(e))
					return
				}
				jsonBody(w, 200, s)
				return
			}
		}
	}
	if e = p.addAsset(stage, receipt, !audioOnly); e != nil {
		fail(w, 400, safeError(e))
		return
	}
	s, e := h.current()
	if e != nil {
		fail(w, 500, safeError(e))
		return
	}
	jsonBody(w, 200, s)
}
func (h *host) export(w http.ResponseWriter, r *http.Request) {
	o, e := readObject(w, r)
	explicit := fields(o, "revisionId", "captionRevision", "captionMode")
	if e != nil || !fields(o, "revisionId") && !explicit {
		fail(w, 400, "Invalid export request")
		return
	}
	rev, e := revision(o)
	if e != nil {
		fail(w, 400, e.Error())
		return
	}
	h.mu.Lock()
	if h.stopping {
		h.mu.Unlock()
		fail(w, 409, "CUT is closing")
		return
	}
	if h.Tools.FFmpeg == "" {
		h.mu.Unlock()
		fail(w, 400, "Export adapter unavailable")
		return
	}
	p := h.Project
	s := p.J.Head()
	if s.RevisionID != rev {
		h.mu.Unlock()
		fail(w, 409, "Revision changed; refresh state")
		return
	}
	cs, e := p.captionState()
	if e != nil {
		h.mu.Unlock()
		fail(w, 400, safeError(e))
		return
	}
	mode := ""
	if explicit {
		expected, e := capRev(o)
		if e != nil || expected != cs.Revision {
			h.mu.Unlock()
			fail(w, 409, "Caption revision changed; review before export")
			return
		}
		mode, e = str(o["captionMode"])
		if e != nil || (mode != "soft" && mode != "omit") {
			h.mu.Unlock()
			fail(w, 400, "Select soft captions or explicitly omit captions")
			return
		}
		if mode == "soft" && (!h.Tools.MovText || len(cs.Track.Cues) == 0) {
			h.mu.Unlock()
			fail(w, 400, "Selectable caption mux unavailable or caption track empty")
			return
		}
	} else if len(cs.Track.Cues) > 0 {
		h.mu.Unlock()
		fail(w, 409, "Choose selectable captions or explicitly omit captions before exporting.")
		return
	}
	if h.exporting {
		h.mu.Unlock()
		fail(w, 409, "An export is already running")
		return
	}
	h.exporting = true
	records := map[string]*assetRecord{}
	for id, a := range p.Records {
		records[id] = a
	}
	h.mu.Unlock()
	defer func() { h.mu.Lock(); h.exporting = false; h.mu.Unlock() }()
	d, e := timeline.Parse(s.Timeline)
	if e != nil {
		fail(w, 500, safeError(e))
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Minute)
	defer cancel()
	out, e := h.Tools.render(ctx, d, records)
	if e != nil {
		fail(w, 400, safeError(e))
		return
	}
	if mode == "soft" {
		if e = h.Tools.muxCaptions(ctx, out, cs.Track, cs.DurationMS); e != nil {
			out.close()
			fail(w, 400, safeError(e))
			return
		}
	}
	if ctx.Err() != nil {
		out.close()
		fail(w, 400, "Export cancelled")
		return
	}
	id, e := token()
	if e != nil {
		out.close()
		fail(w, 500, "Export publication failed")
		return
	}
	result := exportResult{RevisionID: s.RevisionID, DownloadURL: "/exports/" + id, Bytes: out.Size, SHA256: out.SHA, Frames: out.Frames, Samples: out.Samples, CaptionRevision: cs.Revision, CaptionMode: mode}
	h.mu.Lock()
	if h.stopping || ctx.Err() != nil {
		h.mu.Unlock()
		out.close()
		fail(w, 400, "Export cancelled")
		return
	}
	old := h.exported
	h.exported = &exportValue{id, out, result}
	h.mu.Unlock()
	if old != nil {
		old.media.close()
	}
	jsonBody(w, 200, result)
}

func (h *host) quit(w http.ResponseWriter, r *http.Request) {
	o, e := readObject(w, r)
	if e != nil || !fields(o, "revisionId") && !fields(o, "revisionId", "confirmActive") {
		fail(w, 400, "Invalid close request")
		return
	}
	rev, e := revision(o)
	if e != nil {
		fail(w, 400, e.Error())
		return
	}
	confirm := false
	if raw, ok := o["confirmActive"]; ok {
		confirm, e = boolean(raw)
		if e != nil {
			fail(w, 400, "Explicit confirmation required")
			return
		}
	}
	h.mu.Lock()
	if h.Project.J.Head().RevisionID != rev {
		h.mu.Unlock()
		fail(w, 409, "Revision changed; refresh and review before closing")
		return
	}
	if h.Stop == nil {
		h.mu.Unlock()
		fail(w, 400, "Local close unavailable")
		return
	}
	if (h.importing || h.exporting || h.packaging || h.companionBusy || h.visualJobs > 0 || h.High.busy()) && !confirm {
		h.mu.Unlock()
		fail(w, 409, "Active local work is running. Confirm cancellation and close CUT.")
		return
	}
	stop := h.Stop
	h.stopping = true
	h.mu.Unlock()
	jsonBody(w, 200, map[string]bool{"ok": true})
	if f, ok := w.(http.Flusher); ok {
		f.Flush()
	}
	stop()
}
