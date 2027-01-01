package main

import (
	"context"
	"encoding/json"
	"github.com/geminert6-art/cut/internal/trimtools"
	"github.com/geminert6-art/cut/timeline2"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

type trimRunning struct {
	*running
	credential string
}

func (r *trimRunning) login(t *testing.T) {
	t.Helper()
	h, b := r.running.call(t, "GET", "/?open="+r.h.bootstrap, nil, "", nil, 303)
	if len(b) != 0 || h.Get("Set-Cookie") != "" || h.Get("Location") != "/#cut-session="+r.h.session {
		t.Fatal("trim bootstrap must have only a fragment capability and no cookie")
	}
	r.credential = r.h.session
	u, e := url.Parse(r.s.URL)
	must(t, e)
	if len(r.c.Jar.Cookies(u)) != 0 {
		t.Fatal("trim left an ambient cookie")
	}
}
func (r *trimRunning) call(t *testing.T, method, path string, body []byte, origin string, headers map[string]string, code int) (http.Header, []byte) {
	t.Helper()
	vals := map[string]string{}
	for k, v := range headers {
		vals[k] = v
	}
	if r.credential != "" {
		vals[trimSessionHeader] = r.credential
	}
	return r.running.call(t, method, path, body, origin, vals, code)
}

func trimHostForBrowser(t *testing.T, tools mediaTools) *trimRunning {
	t.Helper()
	if runtime.GOOS != "linux" {
		t.Skip("portable test host; never a non-Windows product switch")
	}
	x, e := newHighWorkspace(filepath.Join(t.TempDir(), "high-profile"), tools)
	must(t, e)
	x.trimPilot = true
	fs, e := trimStatic()
	must(t, e)
	s := httptest.NewUnstartedServer(nil)
	h, e := newHost(nil, nil, tools, s.Listener.Addr().String(), fs)
	must(t, e)
	h.High = x
	h.trimOnly = true
	h.Stop = func() {}
	s.Config.Handler = h
	s.Start()
	t.Cleanup(h.close)
	t.Cleanup(s.Close)
	jar, e := cookiejar.New(nil)
	must(t, e)
	return &trimRunning{running: &running{h, s, &http.Client{Jar: jar, Timeout: 90 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}, ""}}
}
func TestTrimPilotRouteBoundary(t *testing.T) {
	r := trimHostForBrowser(t, mediaTools{})
	r.call(t, "GET", "/pilot/state", nil, "", nil, 401)
	bootstrap := r.h.bootstrap
	r.login(t)
	// Ordinary CUT's cookie, absent/bad/duplicated/URL-derived capability
	// and neighboring-port origins never grant trim access.
	r.running.call(t, "GET", "/?open="+bootstrap, nil, "", nil, 401)
	r.running.call(t, "GET", "/pilot/state", nil, "", map[string]string{"Cookie": r.h.cookieName + "=" + r.credential}, 401)
	r.running.call(t, "GET", "/pilot/state", nil, "", map[string]string{trimSessionHeader: "wrong"}, 401)
	r.running.call(t, "GET", "/pilot/state?session=bad", nil, "", nil, 400)
	r.running.call(t, "GET", "/pilot/projects", nil, "", nil, 401)
	r.running.call(t, "GET", "/pilot/jobs", nil, "", nil, 401)
	r.running.call(t, "GET", "/high/exports/"+strings.Repeat("a", 43), nil, "", nil, 401)
	r.call(t, "GET", "/pilot/state", nil, "http://127.0.0.1:1", nil, 403)
	q, e := http.NewRequest("GET", r.s.URL+"/pilot/state", nil)
	must(t, e)
	q.Header.Add(trimSessionHeader, r.credential)
	q.Header.Add(trimSessionHeader, r.credential)
	resp, e := r.c.Do(q)
	must(t, e)
	_, _ = io.Copy(io.Discard, resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 401 || resp.Header.Get("Access-Control-Allow-Origin") != "" || resp.Header.Get("Set-Cookie") != "" {
		t.Fatal("duplicate trim auth or ambient authority admitted")
	}
	q, e = http.NewRequest("OPTIONS", r.s.URL+"/pilot/state", nil)
	must(t, e)
	q.Header.Set("Origin", "http://127.0.0.1:1")
	q.Header.Set("Access-Control-Request-Method", "GET")
	q.Header.Set("Access-Control-Request-Headers", trimSessionHeader)
	resp, e = r.c.Do(q)
	must(t, e)
	_, _ = io.Copy(io.Discard, resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 403 || resp.Header.Get("Access-Control-Allow-Origin") != "" {
		t.Fatal("foreign origin enabled by CORS")
	}
	for _, path := range []string{"/", "/index.html", "/trim.js", "/trim.css"} {
		h, b := r.running.call(t, "GET", path, nil, "", nil, 200)
		if h.Get("Set-Cookie") != "" || h.Get("Access-Control-Allow-Origin") != "" || h.Get("Referrer-Policy") != "no-referrer" || h.Get("Cache-Control") != "no-store" || !strings.Contains(h.Get("Content-Security-Policy"), "connect-src 'self'") || strings.Contains(string(b), r.credential) {
			t.Fatal("immutable shell leaked session or weakened policy")
		}
	}
	for _, path := range []string{"/api/state", "/api/high/state", "/api/high/captions", "/api/visuals/x", "/highprofile/editor.html", "/not-there"} {
		r.call(t, "GET", path, nil, "", nil, 404)
	}
	for _, path := range []string{"/api/high/edit", "/api/high/open", "/api/quit", "/api/high/render/start", "/api/high/lut/import", "/api/high/captions/edit", "/api/import", "/pilot/arbitrary"} {
		r.call(t, "POST", path, []byte("{}"), r.s.URL, nil, 404)
	}
	r.call(t, "POST", "/pilot/new", []byte("{}"), "", nil, 403)
	r.call(t, "GET", "/pilot/state", nil, "", map[string]string{"Sec-Fetch-Site": "same-site"}, 403)
	r.call(t, "GET", "/pilot/state?profile=high", nil, "", nil, 400)
	_, b := r.call(t, "GET", "/", nil, "", nil, 200)
	if !strings.Contains(string(b), "A precise little cut") || strings.Contains(string(b), "240 FPS") {
		t.Fatal("wrong UI")
	}
	_, b = r.call(t, "GET", "/pilot/state", nil, "", nil, 200)
	var s trimState
	must(t, json.Unmarshal(b, &s))
	if s.Workspace != "" || s.CanExport {
		t.Fatal("unexpected active collection")
	}
	_, b = r.call(t, "POST", "/pilot/new", []byte(`{"workspaceId":"","revisionId":"","title":"My first trim","output":{}}`), r.s.URL, nil, 400)
	_, b = r.call(t, "POST", "/pilot/new", []byte(`{"workspaceId":"","revisionId":"","title":"My first trim"}`), r.s.URL, nil, 200)
	must(t, json.Unmarshal(b, &s))
	if s.Title != "My first trim" || s.Workspace == "" || s.Frames != 0 {
		t.Fatal("missing new project")
	}
	post := func(path string, params map[string]interface{}, code int) {
		if _, ok := params["workspaceId"]; !ok {
			params["workspaceId"] = s.Workspace
		}
		if _, ok := params["revisionId"]; !ok {
			params["revisionId"] = s.Revision
		}
		raw, e := json.Marshal(params)
		must(t, e)
		r.call(t, "POST", path, raw, r.s.URL, nil, code)
	}
	for _, p := range []map[string]interface{}{{"kind": "audio", "bytes": 50}, {"kind": "video", "bytes": 4194305}, {"kind": "video-normalized", "bytes": 20}} {
		p["requestId"] = "a34b9d92-20d6-4c43-9ad9-eebe99269f38"
		p["label"] = "source"
		post("/pilot/source", p, 400)
	}
	post("/pilot/save", map[string]interface{}{"in": 0, "end": 1, "captionRevisionId": s.Caption}, 409)
	id := "af335745-a386-4de7-b855-89e3b10f2611"
	post("/pilot/source", map[string]interface{}{"requestId": id, "kind": "video", "bytes": 64, "label": "cancel sample"}, 200)
	post("/pilot/quit", map[string]interface{}{}, 409)
	post("/pilot/cancel-upload", map[string]interface{}{"requestId": id}, 200)
	oldWs, oldRev := s.Workspace, s.Revision
	raw, _ := json.Marshal(map[string]string{"workspaceId": s.Workspace, "revisionId": s.Revision, "title": "Different project"})
	_, b = r.call(t, "POST", "/pilot/new", raw, r.s.URL, nil, 200)
	must(t, json.Unmarshal(b, &s))
	for _, ep := range []string{"/pilot/upload", "/pilot/cancel-upload"} {
		post(ep, map[string]interface{}{"workspaceId": oldWs, "revisionId": oldRev, "requestId": id}, 409)
	}
	post("/pilot/source", map[string]interface{}{"workspaceId": oldWs, "revisionId": oldRev, "requestId": id, "kind": "video", "bytes": 64, "label": "cancel sample"}, 409)
	post("/pilot/quit", map[string]interface{}{"revisionId": "stale"}, 409)
	post("/pilot/quit", map[string]interface{}{}, 200)
	if !r.h.stopping {
		t.Fatal("quit crossed R0 or did not close")
	}
	r.call(t, "GET", "/pilot/state", nil, "", nil, 401)
}
func TestTrimPilotHostedChromiumInteractions(t *testing.T) {
	if testing.Short() {
		t.Skip("real browser and FFmpeg required")
	}
	if os.Getenv("CUT_TEST_TRIM_CHROMIUM") == "" {
		t.Skip("set CUT_TEST_TRIM_CHROMIUM to an explicit local Chromium path")
	}
	ff, fp := os.Getenv("CUT_TEST_FFMPEG"), os.Getenv("CUT_TEST_FFPROBE")
	if !filepath.IsAbs(ff) || !filepath.IsAbs(fp) {
		t.Fatal("explicit local test media tools required")
	}
	r := trimHostForBrowser(t, mediaTools{FFmpeg: ff, FFprobe: fp})
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	src := filepath.Join(t.TempDir(), "Twelve gray frames.mp4")
	gen := exec.CommandContext(ctx, ff, "-nostdin", "-loglevel", "error", "-f", "lavfi", "-i", "nullsrc=s=1280x720:r=30,geq=lum=16+18*N:cb=128:cr=128", "-frames:v", "12", "-vf", "setsar=1,format=yuv420p", "-c:v", "libx264", "-threads", "2", "-preset", "ultrafast", "-bf", "0", "-pix_fmt", "yuv420p", "-x264-params", "colorprim=bt709:transfer=bt709:colormatrix=bt709:range=tv", "-color_range", "tv", "-color_primaries", "bt709", "-color_trc", "bt709", "-colorspace", "bt709", "-video_track_timescale", "30000", "-movflags", "+frag_keyframe+delay_moov+default_base_moof", src)
	if _, e := gen.CombinedOutput(); e != nil {
		t.Fatal("synthetic source creation failed", e)
	}
	launchURL := r.s.URL + "/?open=" + r.h.bootstrap
	in, e := json.Marshal(map[string]string{"url": launchURL, "origin": r.s.URL, "file": src, "chrome": os.Getenv("CUT_TEST_TRIM_CHROMIUM"), "screenshot": os.Getenv("CUT_TEST_TRIM_SCREENSHOT")})
	must(t, e)
	cmd := exec.CommandContext(ctx, "python3", "../qa/windows/trim_browser_smoke.py")
	cmd.Stdin = strings.NewReader(string(in))
	out, e := cmd.CombinedOutput()
	if e != nil {
		clean := strings.NewReplacer(launchURL, "[local launch]", r.h.session, "[local session]", src, "[synthetic source]").Replace(string(out))
		t.Fatalf("browser smoke failed (%s): %s", e, clean)
	}
	t.Log(string(out))
}
func TestTrimPilotArgsNoScopeMix(t *testing.T) {
	ok := []string{"--approved-media-archive", "zip", "--ffmpeg", "a", "--ffprobe", "b"}
	if _, _, _, e := trimtools.Arguments(ok); e != nil {
		t.Fatal(e)
	}
	for _, bad := range [][]string{nil, ok[:4], append(append([]string{}, ok...), "--workspace"), {"--workspace", "x", "--ffmpeg", "a", "--ffprobe", "b"}} {
		if _, _, _, e := trimtools.Arguments(bad); e == nil {
			t.Fatal("mixed/invalid argument accepted")
		}
	}
}

// Test double only counts ticket retirement; never a mock renderer or
// runtime adapter. The ordinary high workspace retains its previous behavior.
type trimTicketCounter struct{ closes int }

func (*trimTicketCounter) profile(*highWorkspace, timeline2.Document, highCaptionSummary) (string, error) {
	panic("not a renderer")
}
func (*trimTicketCounter) start(*highWorkspace, http.ResponseWriter, string, timeline2.Document, highCaptionPin) {
	panic("not a renderer")
}
func (*trimTicketCounter) current(*highWorkspace) *highExportView { panic("not a renderer") }
func (*trimTicketCounter) serve(*highWorkspace, http.ResponseWriter, *http.Request) {
	panic("not a renderer")
}
func (c *trimTicketCounter) close() { c.closes++ }

func TestTrimPilotProjectSwitchRetiresOnlyPilotTicket(t *testing.T) {
	for _, trim := range []bool{true, false} {
		counter := &trimTicketCounter{}
		first := &highProject{Meta: highMeta{ID: "first"}}
		h := &highWorkspace{trimPilot: trim, nativeDirect: counter, active: first}
		h.activate(&highProject{Meta: highMeta{ID: "first"}})
		if counter.closes != 0 {
			t.Fatal("same project retired the ticket")
		}
		h.activate(&highProject{Meta: highMeta{ID: "other"}})
		want := 0
		if trim {
			want = 1
		}
		if counter.closes != want {
			t.Fatal("ticket retirement crossed ordinary scope or was missed")
		}
		h.activate(&highProject{Meta: highMeta{ID: "first"}})
		if counter.closes != 2*want {
			t.Fatal("scope returned without retirement")
		}
	}
}
