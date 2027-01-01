package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/geminert6-art/cut/streammedia"
	"github.com/geminert6-art/cut/timeline2"
)

// Portable-only browser fixture. It stores selected bytes in the ordinary
// cloud editor's local test directory and uses its actual CPU compositor.
// It adapts a real verified portable output to the UI's expected receipt
// schema; this tests browser behavior, NOT Windows ACLs/installation/native
// export. It is absent from all normal binaries.
type effectsBrowserFixture struct {
	h    *highWorkspace
	refs map[string]timeline2.LUTEdit
}

func (x *effectsBrowserFixture) selectedEffectsLUT(h *highWorkspace) (*timeline2.LUTEdit, []byte, error) {
	if h.active == nil {
		return nil, nil, nil
	}
	ref, ok := x.refs[h.active.Meta.ID]
	if !ok {
		return nil, nil, nil
	}
	b, e := readFileBounded(lutPath(h.active, ref), streammedia.WindowsEffectsFixtureMaxLUTBytes)
	if e != nil {
		return nil, nil, e
	}
	l, e := streammedia.ParseWindowsEffectsFixtureLUT(b)
	if e != nil || highLUTRef(l) != ref {
		return nil, nil, errors.New("fixture LUT differs")
	}
	return &ref, b, nil
}
func (x *effectsBrowserFixture) importLUT(h *highWorkspace, w http.ResponseWriter, r *http.Request) {
	if h.active == nil || h.highBusy() {
		fail(w, 409, "idle fixture required")
		return
	}
	head, e := h.active.J.Head()
	if e != nil || r.Header.Get("X-CUT-Workspace") != head.WorkspaceID || r.Header.Get("X-CUT-Revision") != head.RevisionID {
		fail(w, 409, "fixture scope changed")
		return
	}
	if r.Header.Get("Content-Type") != "application/octet-stream" || r.Header.Get("X-CUT-LUT-Format") != "cube" || r.Header.Get("X-CUT-LUT-Bits") != "0" {
		fail(w, 400, "fixture selected 1D cube required")
		return
	}
	b, e := io.ReadAll(io.LimitReader(r.Body, streammedia.WindowsEffectsFixtureMaxLUTBytes+1))
	if e != nil {
		fail(w, 400, "fixture selection failed")
		return
	}
	l, e := streammedia.ParseWindowsEffectsFixtureLUT(b)
	if e != nil {
		fail(w, 400, "fixture 1D LUT refused")
		return
	}
	ref := highLUTRef(l)
	old, ok := x.refs[h.active.Meta.ID]
	if ok && old != ref {
		fail(w, 409, "fixture one immutable LUT")
		return
	}
	r.Body = io.NopCloser(bytes.NewReader(b))
	// Genuine existing cloud LUT import. Read back the stored bytes before
	// accepting them as the fixture's selected LUT. Native slot is not faked
	// as a Windows storage proof.
	h.importLUT(w, r)
	if got, e := readHighLUT(h.active, ref); e == nil && highLUTRef(got) == ref {
		x.refs[h.active.Meta.ID] = ref
	}
}
func (x *effectsBrowserFixture) validateLUTEdit(*highWorkspace, timeline2.Command) error {
	return errors.New("room-specific atomic command only")
}
func (x *effectsBrowserFixture) profile(h *highWorkspace, d timeline2.Document, c highCaptionSummary) (string, error) {
	_, b, e := x.selectedEffectsLUT(h)
	if e != nil || c.Cues != 0 {
		return "", errors.New("fixture scope differs")
	}
	if e = streammedia.AdmitWindowsProtectedEffects(d, b); e != nil {
		return "", e
	}
	return streammedia.WindowsEffectsFixtureProfile, nil // receipt schema adapter, TEST ONLY
}
func (x *effectsBrowserFixture) start(*highWorkspace, http.ResponseWriter, string, timeline2.Document, highCaptionPin) {
	panic("portable renderer does not call native start")
}
func (x *effectsBrowserFixture) current(h *highWorkspace) *highExportView {
	if h.active == nil || h.exported == nil || h.exported.retired {
		return nil
	}
	v := h.exported.view
	head, e := h.active.J.Head()
	if e != nil || head.WorkspaceID != v.WorkspaceID || head.RevisionID != v.RevisionID || v.RenderProfile != "static-composite" || len(v.LUTs) != 1 {
		return nil
	}
	d, e := h.active.J.Document()
	if e != nil {
		return nil
	}
	c, e := h.active.Captions.Summary(head.RevisionID, d.Duration)
	if e != nil || c.CaptionRevisionID != v.CaptionRevisionID || c.TrackSHA256 != v.CaptionTrackSHA256 || c.Cues != 0 {
		return nil
	}
	if _, e = x.profile(h, d, c); e != nil {
		return nil
	}
	v.RenderProfile = streammedia.WindowsEffectsFixtureProfile // explicit browser receipt adapter; no native claim
	return &v
}
func (x *effectsBrowserFixture) serve(h *highWorkspace, w http.ResponseWriter, r *http.Request) {
	h.mu.Lock()
	v := x.current(h)
	h.mu.Unlock()
	if v == nil || v.DownloadURL != r.URL.Path {
		fail(w, 404, "fixture current result unavailable")
		return
	}
	w.Header().Set("X-CUT-Workspace", v.WorkspaceID)
	w.Header().Set("X-CUT-Revision", v.RevisionID)
	w.Header().Set("X-CUT-Caption-Revision", v.CaptionRevisionID)
	w.Header().Set("X-CUT-Caption-SHA256", v.CaptionTrackSHA256)
	w.Header().Set("X-CUT-Output-SHA256", v.SHA256)
	h.serveExport(w, r)
}
func (x *effectsBrowserFixture) close() { x.h.retire(x.h.exported); x.h.exported = nil }
func effectsRoomBrowserHost(t *testing.T, tools mediaTools) *trimRunning {
	t.Helper()
	if runtime.GOOS != "linux" {
		t.Skip("portable browser receipt fixture only")
	}
	x, e := newHighWorkspace(filepath.Join(t.TempDir(), "high-profile"), tools)
	must(t, e)
	x.effectsPilot = true
	x.nativeDirect = &effectsBrowserFixture{h: x, refs: map[string]timeline2.LUTEdit{}}
	return startRoomFixtureHost(t, x, tools)
}
func startRoomFixtureHost(t *testing.T, x *highWorkspace, tools mediaTools) *trimRunning {
	t.Helper()
	static, e := effectsRoomStatic()
	must(t, e)
	s := httptest.NewUnstartedServer(nil)
	h, e := newHost(nil, nil, tools, s.Listener.Addr().String(), static)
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
	return &trimRunning{running: &running{h, s, &http.Client{Jar: jar, Timeout: 120 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}, ""}}
}
func TestEffectsRoomNarrowRoutes(t *testing.T) {
	r := effectsRoomBrowserHost(t, mediaTools{})
	r.running.call(t, "GET", "/pilot/state", nil, "", nil, 401)
	r.login(t)
	for _, p := range []string{"/api/high/lut/import", "/api/high/state", "/api/high/edit", "/api/state", "/api/high/captions", "/pilot/program-frame", "/pilot/unsupported"} {
		r.call(t, "GET", p, nil, "", nil, 404)
	}
	r.call(t, "POST", "/api/high/lut/import", []byte("{}"), r.s.URL, nil, 404)
	r.call(t, "POST", "/api/high/edit", []byte("{}"), r.s.URL, nil, 404)
	r.call(t, "POST", "/pilot/lut", []byte("file:///not-selected.cube"), r.s.URL, nil, 400)
	_, b := r.call(t, "POST", "/pilot/new", []byte(`{"workspaceId":"","revisionId":"","title":"Effects room test"}`), r.s.URL, nil, 200)
	var s effectsRoomState
	must(t, json.Unmarshal(b, &s))
	if s.Workspace == "" || s.LUT != nil || s.Saved || s.CanExport {
		t.Fatal("new effects room state")
	}
	h := map[string]string{"Content-Type": "application/octet-stream", "X-CUT-LUT-Format": "cube", "X-CUT-LUT-Bits": "0", "X-CUT-Workspace": s.Workspace, "X-CUT-Revision": s.Revision}
	cube := []byte("LUT_1D_SIZE 2\n1 0 0\n0 1 1\n")
	r.running.call(t, "POST", "/pilot/lut", cube, r.s.URL, h, 401)
	r.call(t, "POST", "/pilot/lut", cube, "https://untrusted.invalid", h, 403)
	q, e := http.NewRequest("POST", r.s.URL+"/pilot/lut", bytes.NewReader(cube))
	must(t, e)
	for k, v := range h {
		q.Header.Set(k, v)
	}
	q.Header.Set("Origin", r.s.URL)
	q.Header.Set(trimSessionHeader, r.credential)
	q.Header.Add("X-CUT-Revision", s.Revision)
	resp, e := r.c.Do(q)
	must(t, e)
	io.Copy(io.Discard, resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 400 {
		t.Fatal("duplicate pinned LUT header admitted", resp.StatusCode)
	}
	r.call(t, "POST", "/pilot/lut", cube, r.s.URL, h, 200)
	r.call(t, "POST", "/pilot/lut", []byte("LUT_1D_SIZE 2\n0 0 0\n1 1 1\n"), r.s.URL, h, 409)
	_, b = r.call(t, "GET", "/pilot/state", nil, "", nil, 200)
	must(t, json.Unmarshal(b, &s))
	if s.LUT == nil || s.LUT.SourceSHA256 != digestBytes(cube) || s.CanExport {
		t.Fatal("selected LUT fixture state")
	}
	r.call(t, "POST", "/pilot/save", []byte(`{}`), r.s.URL, nil, 409)
}
func TestEffectsRoomPortableChromiumWorkflow(t *testing.T) {
	if testing.Short() {
		t.Skip("actual Chromium and portable codec fixture")
	}
	chrome := os.Getenv("CUT_TEST_EFFECTS_ROOM_CHROMIUM")
	if chrome == "" {
		t.Skip("explicit Chromium fixture executable required")
	}
	ff, fp := os.Getenv("CUT_TEST_FFMPEG"), os.Getenv("CUT_TEST_FFPROBE")
	if !filepath.IsAbs(ff) || !filepath.IsAbs(fp) {
		t.Fatal("explicit local media tools required")
	}
	r := effectsRoomBrowserHost(t, mediaTools{FFmpeg: ff, FFprobe: fp})
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	root := t.TempDir()
	source := filepath.Join(root, "Nine synthetic marker frames.mp4")
	// Exact fixture from the native effects HTTP test, intentionally no
	// audio/music and only synthetic geometric markers.
	cmd := exec.CommandContext(ctx, ff, "-nostdin", "-loglevel", "error", "-f", "lavfi", "-i", "nullsrc=s=1280x720:r=30,geq=lum='32+14*N+12*gte(X,640)':cb=128:cr=128", "-frames:v", "9", "-vf", "setsar=1,format=yuv420p", "-c:v", "libx264", "-qp", "0", "-threads", "2", "-preset", "ultrafast", "-bf", "0", "-pix_fmt", "yuv420p", "-x264-params", "colorprim=bt709:transfer=bt709:colormatrix=bt709:range=tv", "-color_range", "tv", "-color_primaries", "bt709", "-color_trc", "bt709", "-colorspace", "bt709", "-video_track_timescale", "30000", "-movflags", "+frag_keyframe+delay_moov+default_base_moof", source)
	if b, e := cmd.CombinedOutput(); e != nil {
		t.Fatalf("fixture generation: %v %.80s", e, b)
	}
	lut := filepath.Join(root, "Original synthetic 1D.cube")
	must(t, os.WriteFile(lut, []byte("LUT_1D_SIZE 2\n1 0 0\n0 1 1\n"), 0600))
	launch := r.s.URL + "/?open=" + r.h.bootstrap
	cfg, e := json.Marshal(map[string]string{"url": launch, "origin": r.s.URL, "file": source, "lut": lut, "chrome": chrome, "ffmpeg": ff, "screenshot": os.Getenv("CUT_TEST_EFFECTS_ROOM_SCREENSHOT")})
	must(t, e)
	py := exec.CommandContext(ctx, "python3", "../qa/windows/effects_browser_smoke.py")
	py.Stdin = bytes.NewReader(cfg)
	out, e := py.CombinedOutput()
	if e != nil {
		safe := strings.NewReplacer(launch, "[local launch]", r.h.session, "[private session]", source, "[synthetic input]", lut, "[synthetic LUT]").Replace(string(out))
		t.Fatalf("Effects browser fixture failed: %v %s", e, safe)
	}
	t.Log(string(out))
}

type roomFixtureMedia struct{ bytes.Buffer }

func (b *roomFixtureMedia) Write(p []byte) (int, error) {
	if len(p) > 4194304-b.Len() {
		return 0, errors.New("synthetic fixture exceeded 4MiB")
	}
	return b.Buffer.Write(p)
}
func roomID(n int) string { return fmt.Sprintf("82912345-1234-4678-9abc-%012d", n) }
func roomFixtureSource(t *testing.T, ctx context.Context, tools mediaTools) []byte {
	t.Helper()
	var b roomFixtureMedia
	cmd := exec.CommandContext(ctx, tools.FFmpeg, "-nostdin", "-loglevel", "error", "-f", "lavfi", "-i", "nullsrc=s=1280x720:r=30,geq=lum='32+14*N+12*gte(X,640)':cb=128:cr=128", "-frames:v", "9", "-vf", "setsar=1,format=yuv420p", "-c:v", "libx264", "-qp", "0", "-threads", "2", "-preset", "ultrafast", "-bf", "0", "-pix_fmt", "yuv420p", "-x264-params", "colorprim=bt709:transfer=bt709:colormatrix=bt709:range=tv", "-color_range", "tv", "-color_primaries", "bt709", "-color_trc", "bt709", "-colorspace", "bt709", "-video_track_timescale", "30000", "-movflags", "+frag_keyframe+delay_moov+default_base_moof", "-f", "mp4", "pipe:1")
	cmd.Stdout = &b
	must(t, cmd.Run())
	if b.Len() == 0 {
		t.Fatal("empty fixture")
	}
	return b.Bytes()
}
func roomDecodeFrames(t *testing.T, ctx context.Context, tools mediaTools, data []byte, n int, visit func(int, []byte)) {
	t.Helper()
	if n < 1 || n > 9 || len(data) == 0 || len(data) > 4194304 {
		t.Fatal("room media oracle bounds")
	}
	cmd := exec.CommandContext(ctx, tools.FFmpeg, "-hide_banner", "-loglevel", "error", "-nostdin", "-threads", "2", "-filter_threads", "1", "-protocol_whitelist", "pipe", "-format_whitelist", "mov,mp4,m4a,3gp,3g2,mj2", "-f", "mov", "-i", "pipe:0", "-map", "0:v:0", "-an", "-sn", "-dn", "-vf", "scale=in_color_matrix=bt709:in_range=tv:out_range=pc,format=rgb24", "-pix_fmt", "rgb24", "-fps_mode", "passthrough", "-threads", "1", "-f", "rawvideo", "pipe:1")
	cmd.Stdin = bytes.NewReader(data)
	var stderr roomFixtureMedia
	cmd.Stderr = &stderr
	cmd.WaitDelay = 2 * time.Second
	rd, e := cmd.StdoutPipe()
	must(t, e)
	must(t, cmd.Start())
	done := false
	defer func() {
		if !done {
			rd.Close()
			_ = cmd.Process.Kill()
			_ = cmd.Wait()
		}
	}()
	frame := make([]byte, 1280*720*3)
	for f := 0; f < n; f++ {
		_, e = io.ReadFull(rd, frame)
		must(t, e)
		visit(f, frame)
	}
	var extra [1]byte
	k, e := rd.Read(extra[:])
	if k != 0 || e != io.EOF {
		t.Fatal("extra media frame")
	}
	e = cmd.Wait()
	done = true
	must(t, e)
	if stderr.Len() != 0 {
		t.Fatal("fixture decoder reported error")
	}
}
func roomPixelOracle(t *testing.T, ctx context.Context, tools mediaTools, src, out []byte, moving bool, intensity int) {
	t.Helper()
	colors := [9][2][3]int{}
	diff := func(a, b int) int {
		if a > b {
			return a - b
		}
		return b - a
	}
	pixel := func(b []byte, x, k int) int { return int(b[(360*1280+x)*3+k]) }
	roomDecodeFrames(t, ctx, tools, src, 9, func(f int, b []byte) {
		for region, x := range []int{400, 880} {
			nominal := ((32+14*f+12*region-16)*255 + 109) / 219
			for k := 0; k < 3; k++ {
				v := pixel(b, x, k)
				if diff(v, nominal) > 5 {
					t.Fatal("synthetic ordinal marker differs")
				}
				colors[f][region][k] = v
			}
		}
	})
	roomDecodeFrames(t, ctx, tools, out, 5, func(f int, b []byte) {
		left, right := 0, 1280
		samples := []int{24, 160, 400, 800, 1000, 1256}
		if moving {
			left = 160 + 80*f
			right = left + 640
			samples = []int{left - 24, left + 24, left + 280, left + 360, right - 24, right + 24}
		}
		for _, x := range samples {
			region := 0
			if x >= (left+right)/2 {
				region = 1
			}
			for k := 0; k < 3; k++ {
				want := 0
				if x >= left && x < right {
					g := colors[f+2][region][k]
					want = g
					if k == 0 {
						want = ((1000-intensity)*g + intensity*(255-g) + 500) / 1000
					}
				}
				if diff(pixel(b, x, k), want) > 5 {
					t.Fatalf("independent Room HTTP frame %d x=%d ch=%d wanted=%d", f, x, k, want)
				}
			}
		}
	})
}

type effectsRoomJobs struct {
	Import *highImportView
	Render *highRenderView
	Export *highExportView
}

func roomJobs(t *testing.T, r *trimRunning) effectsRoomJobs {
	t.Helper()
	_, b := r.call(t, "GET", "/pilot/jobs", nil, "", nil, 200)
	var j effectsRoomJobs
	must(t, json.Unmarshal(b, &j))
	return j
}
func waitRoomJob(t *testing.T, r *trimRunning, req string, render bool, want string) effectsRoomJobs {
	t.Helper()
	end := time.Now().Add(120 * time.Second)
	for {
		j := roomJobs(t, r)
		if render {
			if v := j.Render; v != nil && v.RequestID == req && v.State != "rendering" {
				if v.State != want {
					t.Fatalf("Room render got %s wanted %s: %s", v.State, want, v.Error)
				}
				return j
			}
		} else {
			if v := j.Import; v != nil && v.RequestID == req && v.State != "verifying" && v.State != "uploading" {
				if v.State != want {
					t.Fatalf("Room source got %s wanted %s: %s", v.State, want, v.Error)
				}
				return j
			}
		}
		if time.Now().After(end) {
			t.Fatal("room job timeout")
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// Exercised both by Linux portable fixture and separate real Windows native
// qualification fixture. Explicit header scope and the exact user-facing
// atomic command, not previous generic high HTTP operations. The fixture
// itself supplies the typed renderer and never simulates a native installation.
type roomRenderEvidence struct {
	first, second     highExportView
	firstID, secondID string
	source            []byte
}

func runEffectsRoomHTTP(t *testing.T, r *trimRunning, tools mediaTools, cancelReached <-chan struct{}) roomRenderEvidence {
	t.Helper()
	r.login(t)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	src := roomFixtureSource(t, ctx, tools)
	var s effectsRoomState
	post := func(path string, m map[string]any, code int) []byte {
		t.Helper()
		b, e := json.Marshal(m)
		must(t, e)
		_, v := r.call(t, "POST", path, b, r.s.URL, nil, code)
		return v
	}
	update := func() { _, b := r.call(t, "GET", "/pilot/state", nil, "", nil, 200); must(t, json.Unmarshal(b, &s)) }
	must(t, json.Unmarshal(post("/pilot/new", map[string]any{"workspaceId": "", "revisionId": "", "title": "Actual room fixture"}, 200), &s))
	wid := s.Workspace
	scope := func(req string) map[string]any {
		return map[string]any{"workspaceId": wid, "revisionId": s.Revision, "requestId": req}
	}
	startPin := func(req string) map[string]any { m := scope(req); m["captionRevisionId"] = s.Caption; return m }
	req := roomID(1)
	m := scope(req)
	m["kind"] = "video"
	m["label"] = "Synthetic silent source"
	m["bytes"] = len(src)
	var imp highImportView
	must(t, json.Unmarshal(post("/pilot/source", m, 200), &imp))
	r.call(t, "POST", "/pilot/chunk/"+imp.ID, src, r.s.URL, map[string]string{"Content-Type": "application/octet-stream", "X-CUT-Offset": "0"}, 200)
	post("/pilot/upload", scope(req), 200)
	waitRoomJob(t, r, req, false, "done")
	update()
	if s.Frames != 9 || s.Saved || s.CanExport {
		t.Fatal("incorrect imported room state")
	}
	m = scope(roomID(2))
	m["kind"] = "video"
	m["label"] = "second source"
	m["bytes"] = len(src)
	post("/pilot/source", m, 409)
	headers := map[string]string{"Content-Type": "application/octet-stream", "X-CUT-LUT-Format": "cube", "X-CUT-LUT-Bits": "0", "X-CUT-Workspace": wid, "X-CUT-Revision": s.Revision}
	cube := []byte("LUT_1D_SIZE 2\n1 0 0\n0 1 1\n")
	r.call(t, "POST", "/pilot/lut", cube, r.s.URL, headers, 200)
	update()
	if s.LUT == nil || s.LUT.SourceSHA256 != digestBytes(cube) {
		t.Fatal("actual selected receipt")
	}
	ref := *s.LUT
	save := func(look effectsLook) map[string]any {
		return map[string]any{"workspaceId": wid, "revisionId": s.Revision, "captionRevisionId": s.Caption, "in": 2, "end": 7, "lutSourceSha256": ref.SourceSHA256, "lutTransformSha256": ref.TransformSHA256, "look": look}
	}
	look := effectsLook{Intensity: 750, Left: 250, Right: 250, X0: -125, X1: 125}
	bad := save(look)
	bad["lutTransformSha256"] = strings.Repeat("b", 64)
	post("/pilot/save", bad, 400)
	bad = save(look)
	bad["look"] = map[string]any{"intensity": 750, "left": nil, "right": 250, "top": 0, "bottom": 0, "x0": -125, "y0": 0, "x1": 125, "y1": 0}
	post("/pilot/save", bad, 400)
	old := s.Revision
	before, e := r.h.High.active.J.Head()
	must(t, e)
	post("/pilot/save", save(look), 200)
	update()
	after, e := r.h.High.active.J.Head()
	must(t, e)
	if s.Revision == old || after.Sequence != before.Sequence+1 || !s.CanExport || s.Look != look || s.In != 2 || s.End != 7 {
		t.Fatal("Room save failed exact atomic revision")
	}
	d, e := r.h.High.active.J.Document()
	must(t, e)
	if !timeline2.PilotEffectsShape(d) || timeline2.PilotShape(d) {
		t.Fatal("effects saved as wrong document type")
	}
	bad = save(look)
	bad["revisionId"] = old
	post("/pilot/save", bad, 409)
	post("/pilot/render", scope(roomID(3)), 409)
	post("/pilot/render", startPin(roomID(3)), 200)
	first := waitRoomJob(t, r, roomID(3), true, "done")
	verify := func(v *highExportView, moving bool, strength int) []byte {
		t.Helper()
		if v == nil || v.Frames != 5 || v.RenderProfile != streammedia.WindowsEffectsFixtureProfile || len(v.LUTs) != 1 || v.LUTs[0].SourceSHA256 != ref.SourceSHA256 || v.LUTs[0].IntensityPermille != strength {
			t.Fatal("typed current effects receipt")
		}
		r.running.call(t, "GET", v.DownloadURL, nil, "", nil, 401)
		h, b := r.call(t, "GET", v.DownloadURL, nil, "", nil, 200)
		if digestBytes(b) != v.SHA256 || int64(len(b)) != v.Bytes || h.Get("X-CUT-Output-SHA256") != v.SHA256 || h.Get("X-CUT-Revision") != s.Revision {
			t.Fatal("actual room downloaded bytes differ")
		}
		_, part := r.call(t, "GET", v.DownloadURL, nil, "", map[string]string{"Range": "bytes=3-18"}, 206)
		if !bytes.Equal(part, b[3:19]) {
			t.Fatal("range result differs")
		}
		roomPixelOracle(t, ctx, tools, src, b, moving, strength)
		return b
	}
	firstBytes := verify(first.Export, true, 750)
	// Existing generic cancellation acknowledgement stays reachable through
	// the room-only endpoint, including idempotent pre-cancellation.
	post("/pilot/cancel-render", scope(roomID(4)), 200)
	var pre highRenderView
	must(t, json.Unmarshal(post("/pilot/render", startPin(roomID(4)), 200), &pre))
	if pre.State != "cancelled" {
		t.Fatal("pre-canceled Room request rendered")
	}
	if cancelReached != nil {
		post("/pilot/render", startPin(roomID(5)), 200)
		select {
		case <-cancelReached:
		case <-time.After(90 * time.Second):
			t.Fatal("native room candidate never reached publish barrier")
		}
		post("/pilot/cancel-render", scope(roomID(5)), 200)
		c := waitRoomJob(t, r, roomID(5), true, "cancelled")
		if c.Export == nil || c.Export.DownloadURL != first.Export.DownloadURL {
			t.Fatal("cancelled Room candidate retired previous output")
		}
		_, unchanged := r.call(t, "GET", first.Export.DownloadURL, nil, "", nil, 200)
		if !bytes.Equal(unchanged, firstBytes) {
			t.Fatal("native room cancel changed existing bytes")
		}
	}
	look = effectsLook{Intensity: 1000}
	post("/pilot/save", save(look), 200)
	update()
	if s.Look != look {
		t.Fatal("updated grade")
	}
	r.call(t, "GET", first.Export.DownloadURL, nil, "", nil, 404)
	post("/pilot/render", startPin(roomID(6)), 200)
	second := waitRoomJob(t, r, roomID(6), true, "done")
	secondBytes := verify(second.Export, false, 1000)
	if bytes.Equal(firstBytes, secondBytes) {
		t.Fatal("edits did not alter output")
	}
	newBytes := post("/pilot/new", map[string]any{"workspaceId": wid, "revisionId": s.Revision, "title": "Other room"}, 200)
	var other effectsRoomState
	must(t, json.Unmarshal(newBytes, &other))
	r.call(t, "GET", second.Export.DownloadURL, nil, "", nil, 404)
	post("/pilot/open", map[string]any{"workspaceId": other.Workspace, "revisionId": other.Revision, "targetWorkspaceId": wid}, 200)
	update()
	if s.Look != look || s.LUT == nil || *s.LUT != ref || !s.CanExport {
		t.Fatal("saved room state missing on reopen")
	}
	r.call(t, "GET", second.Export.DownloadURL, nil, "", nil, 404)
	post("/pilot/quit", map[string]any{"workspaceId": wid, "revisionId": s.Revision}, 200)
	r.call(t, "GET", "/pilot/state", nil, "", nil, 401)
	t.Log("Room-only header-authenticated upload/LUT/atomic edit/export/download workflow: two exact 720p30 five-frame clips and 180 independent RGB checks; stale revisions, malformed settings refusal, pre-cancel, scope switch and reopen")
	return roomRenderEvidence{first: *first.Export, second: *second.Export, firstID: first.Render.ID, secondID: second.Render.ID, source: src}
}
func TestEffectsRoomPortableHTTPRealRender(t *testing.T) {
	if testing.Short() {
		t.Skip("actual portable encoder fixture")
	}
	ff, fp := os.Getenv("CUT_TEST_FFMPEG"), os.Getenv("CUT_TEST_FFPROBE")
	if !filepath.IsAbs(ff) || !filepath.IsAbs(fp) {
		t.Skip("explicit media tools")
	}
	r := effectsRoomBrowserHost(t, mediaTools{FFmpeg: ff, FFprobe: fp})
	runEffectsRoomHTTP(t, r, mediaTools{FFmpeg: ff, FFprobe: fp}, nil)
	t.Log("portable CPU output with receipt adapter only; no native Windows runtime/installation result")
}
