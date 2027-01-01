package main

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"math"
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

func linkedID(n int) string { return fmt.Sprintf("72912345-1234-4678-9abc-%012d", n) }
func linkedPortableRoomHost(t *testing.T, tools mediaTools) *trimRunning {
	t.Helper()
	if runtime.GOOS != "linux" {
		t.Skip("portable fixture; actual Windows has separate protected Room gate")
	}
	root := filepath.Join(t.TempDir(), "linked-fixture")
	x, e := newHighWorkspace(root, tools)
	must(t, e)
	x.native = &linkedPortableCollection{root: root}
	outRoot := filepath.Join(t.TempDir(), "private-encoded-outputs")
	must(t, os.Mkdir(outRoot, 0700))
	x.nativeDirect = &linkedPortableHost{root: outRoot}
	x.linkedPilot = true
	return startLinkedRoomFixtureHost(t, x, tools)
}
func startLinkedRoomFixtureHost(t *testing.T, x *highWorkspace, tools mediaTools) *trimRunning {
	t.Helper()
	static, e := linkedRoomStatic()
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

// Independent synthetic footage and separate stereo test tones, through an
// exclusively opened local test descriptor, never a writable product path.
func linkedSyntheticFile(t *testing.T, ctx context.Context, tools mediaTools) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "Synthetic linked stereo.mp4")
	f, e := os.OpenFile(path, os.O_RDWR|os.O_CREATE|os.O_EXCL, 0600)
	must(t, e)
	cmd := exec.CommandContext(ctx, tools.FFmpeg, "-hide_banner", "-v", "error", "-nostdin", "-f", "lavfi", "-i", "nullsrc=s=1280x720:r=30:d=1.6,geq=lum='32+4*mod(13*N,47)+10*gte(X,640)':cb=128:cr=128", "-f", "lavfi", "-i", "aevalsrc=0.30*sin(2*PI*(350*t+34*t*t))|0.20*sin(2*PI*(810*t+90*t*t)):s=48000:d=1.6", "-map", "0:v:0", "-map", "1:a:0", "-vf", "setsar=1,format=yuv420p", "-c:v", "libx264", "-qp", "10", "-threads:v", "2", "-preset", "ultrafast", "-bf", "0", "-g", "48", "-x264-params", "scenecut=0:colorprim=bt709:transfer=bt709:colormatrix=bt709:range=tv", "-pix_fmt", "yuv420p", "-colorspace", "bt709", "-color_range", "tv", "-color_primaries", "bt709", "-color_trc", "bt709", "-c:a", "aac", "-b:a", "192k", "-ar", "48000", "-ac", "2", "-movie_timescale", "240000", "-video_track_timescale", "30000", "-use_editlist", "1", "-f", "mp4", "-fd", "1", "fd:")
	cmd.Stdout = f
	cmd.WaitDelay = 2 * time.Second
	e = cmd.Run()
	ce := f.Close()
	must(t, e)
	must(t, ce)
	i, e := os.Stat(path)
	must(t, e)
	if i.Size() < 1 || i.Size() > streammedia.NativePairedSourceBytes {
		t.Fatal("linked synthetic file bound")
	}
	return path
}
func linkedIndependentOracle(t *testing.T, ctx context.Context, tools mediaTools, src, out []byte, first, end int64) {
	t.Helper()
	decode := func(data []byte, kind string) []byte {
		path := filepath.Join(t.TempDir(), "clone.mp4")
		must(t, os.WriteFile(path, data, 0600))
		a := []string{"-hide_banner", "-loglevel", "error", "-nostdin", "-threads", "2", "-filter_threads", "1", "-protocol_whitelist", "file,pipe", "-format_whitelist", "mov", "-f", "mov", "-enable_drefs", "0", "-use_absolute_path", "0", "-i", path}
		if kind == "picture" {
			a = append(a, "-map", "0:v:0", "-an", "-vf", "scale=2:2:flags=area", "-pix_fmt", "rgb24", "-fps_mode", "passthrough", "-threads", "1", "-f", "rawvideo", "pipe:1")
		} else {
			a = append(a, "-map", "0:a:0", "-vn", "-c:a", "pcm_s16le", "-f", "s16le", "pipe:1")
		}
		cmd := exec.CommandContext(ctx, tools.FFmpeg, a...)
		cmd.WaitDelay = 2 * time.Second
		rd, e := cmd.StdoutPipe()
		must(t, e)
		must(t, cmd.Start())
		b, e := io.ReadAll(io.LimitReader(rd, 1<<20+1))
		if e != nil || len(b) > 1<<20 {
			rd.Close()
			cmd.Process.Kill()
			cmd.Wait()
			t.Fatal("oracle bound", e)
		}
		must(t, cmd.Wait())
		return b
	}
	a, b := decode(src, "picture"), decode(out, "picture")
	if len(a) != 48*12 || int64(len(b)) != (end-first)*12 {
		t.Fatal("picture count drift")
	}
	for i, v := range b {
		if math.Abs(float64(v)-float64(a[int(first)*12+i])) > 3 {
			t.Fatal("picture frame marker drift", i/12)
		}
	}
	x, y := decode(src, "audio"), decode(out, "audio")
	samples := (end - first) * 1600
	if int64(len(y)) != 4*((samples+1023)/1024)*1024 || int64(len(x)) < end*1600*4 {
		t.Fatal("stereo decoded sample count drift", len(y), samples)
	}
	for at := int64(0); at < samples; at += 1600 {
		for c := int64(0); c < 2; c++ {
			var xx, xy, yy float64
			for j := int64(0); j < 1600; j++ {
				i := (at+j)*4 + c*2
				s := first*1600*4 + i
				u := float64(int16(binary.LittleEndian.Uint16(x[s:])))
				v := float64(int16(binary.LittleEndian.Uint16(y[i:])))
				xx += u * u
				xy += u * v
				yy += v * v
			}
			if xx == 0 || yy == 0 || xy/math.Sqrt(xx*yy) < .96 {
				t.Fatalf("stereo frame %d channel %d drift", at/1600, c)
			}
		}
	}
}

type linkedRenderEvidence struct {
	first, second     highExportView
	firstID, secondID string
	source            []byte
}

func runLinkedRoomHTTP(t *testing.T, r *trimRunning, tools mediaTools, src []byte, cancelReached <-chan struct{}) linkedRenderEvidence {
	t.Helper()
	r.login(t)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	var s linkedRoomState
	post := func(path string, m map[string]any, code int) []byte {
		t.Helper()
		b, e := json.Marshal(m)
		must(t, e)
		_, v := r.call(t, "POST", path, b, r.s.URL, nil, code)
		return v
	}
	update := func() { _, b := r.call(t, "GET", "/pilot/state", nil, "", nil, 200); must(t, json.Unmarshal(b, &s)) }
	for _, p := range []string{"/api/state", "/api/high/state", "/api/high/edit", "/api/high/paired/trim", "/api/high/lut/import", "/api/high/captions"} {
		r.call(t, "GET", p, nil, "", nil, 404)
	}
	r.call(t, "POST", "/api/high/paired/trim", []byte("{}"), r.s.URL, nil, 404)
	r.call(t, "POST", "/pilot/lut", []byte("LUT_1D_SIZE 2"), r.s.URL, nil, 404)
	must(t, json.Unmarshal(post("/pilot/new", map[string]any{"workspaceId": "", "revisionId": "", "title": "Linked Room source fixture"}, 200), &s))
	if s.Workspace == "" || s.Frames != 0 || s.Saved || s.CanExport {
		t.Fatal("empty room flags")
	}
	wid := s.Workspace
	scope := func(req string) map[string]any {
		return map[string]any{"workspaceId": wid, "revisionId": s.Revision, "requestId": req}
	}
	pin := func(req string) map[string]any { m := scope(req); m["captionRevisionId"] = s.Caption; return m }
	req := linkedID(1)
	m := scope(req)
	m["kind"] = "video"
	m["label"] = "wrong kind"
	m["bytes"] = len(src)
	post("/pilot/source", m, 409)
	req = linkedID(2)
	m = scope(req)
	m["kind"] = "paired-av"
	m["label"] = "Synthetic paired markers"
	m["bytes"] = len(src)
	var imp highImportView
	must(t, json.Unmarshal(post("/pilot/source", m, 200), &imp))
	q, e := http.NewRequest("POST", r.s.URL+"/pilot/chunk/"+imp.ID, bytes.NewReader(src))
	must(t, e)
	q.Header.Set("Content-Type", "application/octet-stream")
	q.Header.Set("Origin", r.s.URL)
	q.Header.Set(trimSessionHeader, r.credential)
	q.Header.Add("X-CUT-Offset", "0")
	q.Header.Add("X-CUT-Offset", "1")
	response, e := r.c.Do(q)
	must(t, e)
	io.Copy(io.Discard, response.Body)
	response.Body.Close()
	if response.StatusCode != 400 {
		t.Fatal("duplicate chunk header accepted")
	}
	r.call(t, "POST", "/pilot/chunk/"+imp.ID, src, r.s.URL, map[string]string{"Content-Type": "application/octet-stream", "X-CUT-Offset": "0"}, 200)
	post("/pilot/upload", scope(req), 200)
	waitRoomJob(t, r, req, false, "done")
	update()
	if s.Frames != 48 || s.SourceSamples != 76800 || s.Samples != 76800 || s.Channels != 2 || s.SampleRate != 48000 || s.CanExport || s.Saved {
		t.Fatal("paired source clock did not arrive")
	}
	m = scope(linkedID(3))
	m["kind"] = "paired-av"
	m["label"] = "second MP4"
	m["bytes"] = len(src)
	post("/pilot/source", m, 409)
	save := func(a, b int64) map[string]any {
		return map[string]any{"workspaceId": wid, "revisionId": s.Revision, "captionRevisionId": s.Caption, "in": a, "end": b}
	}
	for _, pair := range [][2]int64{{3, 3}, {10, 2}, {0, 49}} {
		post("/pilot/save", save(pair[0], pair[1]), 400)
	}
	m = save(3, 43)
	m["mute"] = true
	post("/pilot/save", m, 409)
	m = save(3, 43)
	m["captionRevisionId"] = linkedID(90)
	post("/pilot/save", m, 409)
	before, e := r.h.High.active.J.Head()
	must(t, e)
	post("/pilot/save", save(3, 43), 200)
	update()
	after, e := r.h.High.active.J.Head()
	must(t, e)
	if after.Sequence != before.Sequence+1 || s.Samples != 64000 || s.In != 3 || s.End != 43 || !s.Saved || !s.CanExport {
		t.Fatal("linked atomic saved range mismatch")
	}
	d, e := r.h.High.active.J.Document()
	must(t, e)
	if !timeline2.PairedPilotShape(d) {
		t.Fatal("saved docs not exact pair")
	}
	origPair, e := linkedRequest(d, 3, 43)
	must(t, e)
	m = save(3, 43)
	m["revisionId"] = before.RevisionID
	post("/pilot/save", m, 409)
	post("/pilot/render", scope(linkedID(4)), 409)
	post("/pilot/render", pin(linkedID(4)), 200)
	first := waitRoomJob(t, r, linkedID(4), true, "done")
	verified := func(v *highExportView, a, b int64) []byte {
		t.Helper()
		if v == nil || !v.Audio || v.PresentedSamples != (b-a)*1600 || v.Frames != b-a || v.RenderProfile != streammedia.WindowsPairedFixtureProfile {
			t.Fatal("linked typed output receipt")
		}
		r.running.call(t, "GET", v.DownloadURL, nil, "", nil, 401)
		h, body := r.call(t, "GET", v.DownloadURL, nil, "", nil, 200)
		if digestBytes(body) != v.SHA256 || int64(len(body)) != v.Bytes || h.Get("X-CUT-Audio-Present") != "true" || h.Get("X-CUT-Presented-Samples") != fmt.Sprint(v.PresentedSamples) || h.Get("X-CUT-Revision") != s.Revision {
			t.Fatal("downloaded linked scope/PCM evidence differs")
		}
		_, part := r.call(t, "GET", v.DownloadURL, nil, "", map[string]string{"Range": "bytes=3-18"}, 206)
		if !bytes.Equal(part, body[3:19]) {
			t.Fatal("linked response range differs")
		}
		linkedIndependentOracle(t, ctx, tools, src, body, a, b)
		return body
	}
	firstBytes := verified(first.Export, 3, 43)
	post("/pilot/cancel-render", scope(linkedID(5)), 200)
	var pre highRenderView
	must(t, json.Unmarshal(post("/pilot/render", pin(linkedID(5)), 200), &pre))
	if pre.State != "cancelled" {
		t.Fatal("pre-cancelled linked job started")
	}
	if cancelReached != nil {
		post("/pilot/render", pin(linkedID(6)), 200)
		select {
		case <-cancelReached:
		case <-time.After(90 * time.Second):
			t.Fatal("actual linked candidate did not reach publication barrier")
		}
		post("/pilot/cancel-render", scope(linkedID(6)), 200)
		c := waitRoomJob(t, r, linkedID(6), true, "cancelled")
		if c.Export == nil || c.Export.DownloadURL != first.Export.DownloadURL {
			t.Fatal("cancelled linked job replaced prior output")
		}
		_, again := r.call(t, "GET", first.Export.DownloadURL, nil, "", nil, 200)
		if !bytes.Equal(again, firstBytes) {
			t.Fatal("cancelled linked output changed prior bytes")
		}
	}
	post("/pilot/save", save(12, 28), 200)
	update()
	if s.Samples != 25600 || s.In != 12 || s.End != 28 || !s.CanExport {
		t.Fatal("second range clock")
	}
	d, e = r.h.High.active.J.Document()
	must(t, e)
	next, e := linkedRequest(d, 3, 43)
	must(t, e)
	if next != origPair {
		t.Fatal("saved track, clip or link identities changed")
	}
	r.call(t, "GET", first.Export.DownloadURL, nil, "", nil, 404)
	post("/pilot/render", pin(linkedID(7)), 200)
	second := waitRoomJob(t, r, linkedID(7), true, "done")
	secondBytes := verified(second.Export, 12, 28)
	if bytes.Equal(firstBytes, secondBytes) {
		t.Fatal("different linked edit same bytes")
	}
	b := post("/pilot/new", map[string]any{"workspaceId": wid, "revisionId": s.Revision, "title": "Other linked room"}, 200)
	var other linkedRoomState
	must(t, json.Unmarshal(b, &other))
	r.call(t, "GET", second.Export.DownloadURL, nil, "", nil, 404)
	post("/pilot/open", map[string]any{"workspaceId": other.Workspace, "revisionId": other.Revision, "targetWorkspaceId": wid}, 200)
	update()
	if s.In != 12 || s.End != 28 || s.Samples != 25600 || !s.CanExport {
		t.Fatal("reopened linked range differs")
	}
	r.call(t, "GET", second.Export.DownloadURL, nil, "", nil, 404)
	post("/pilot/quit", map[string]any{"workspaceId": wid, "revisionId": s.Revision}, 200)
	r.call(t, "GET", "/pilot/state", nil, "", nil, 401)
	t.Log("Linked Room exact picture+stereo HTTP: 40-frame/64,000 pair and 16-frame/25,600 pair downloads, independent picture ordinals and per-frame dual-channel correlation, linked atomic save, retained IDs, invalid scope/cancel/token/reopen cases")
	return linkedRenderEvidence{first: *first.Export, second: *second.Export, firstID: first.Render.ID, secondID: second.Render.ID, source: src}
}
func TestLinkedRoomPortableHTTPActualStereo(t *testing.T) {
	if testing.Short() {
		t.Skip("actual portable synthetic media fixture")
	}
	ff, fp := os.Getenv("CUT_TEST_FFMPEG"), os.Getenv("CUT_TEST_FFPROBE")
	if !filepath.IsAbs(ff) || !filepath.IsAbs(fp) {
		t.Skip("explicit test media tools")
	}
	tools := mediaTools{FFmpeg: ff, FFprobe: fp}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	src, e := os.ReadFile(linkedSyntheticFile(t, ctx, tools))
	must(t, e)
	r := linkedPortableRoomHost(t, tools)
	runLinkedRoomHTTP(t, r, tools, src, nil)
	t.Log("portable fixture encoder and receipt-schema adapter only; not Windows protected renderer or installed app")
}
func TestLinkedRoomPortableChromiumStereo(t *testing.T) {
	if testing.Short() {
		t.Skip("actual portable browser and synthetic paired media")
	}
	chrome := os.Getenv("CUT_TEST_LINKED_ROOM_CHROMIUM")
	if chrome == "" {
		t.Skip("explicit browser executable required")
	}
	ff, fp := os.Getenv("CUT_TEST_FFMPEG"), os.Getenv("CUT_TEST_FFPROBE")
	if !filepath.IsAbs(ff) || !filepath.IsAbs(fp) {
		t.Fatal("explicit media tools required")
	}
	tools := mediaTools{FFmpeg: ff, FFprobe: fp}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	src := linkedSyntheticFile(t, ctx, tools)
	r := linkedPortableRoomHost(t, tools)
	launch := r.s.URL + "/?open=" + r.h.bootstrap
	cfg, e := json.Marshal(map[string]string{"url": launch, "origin": r.s.URL, "source": src, "chrome": chrome, "ffmpeg": ff, "screen": os.Getenv("CUT_TEST_LINKED_ROOM_SCREENSHOT")})
	must(t, e)
	py := exec.CommandContext(ctx, "python3", "../qa/windows/linked_browser_smoke.py")
	py.Stdin = bytes.NewReader(cfg)
	out, e := py.CombinedOutput()
	if e != nil {
		safe := strings.NewReplacer(launch, "[local launch]", r.h.session, "[private session]", src, "[synthetic source]").Replace(string(out))
		t.Fatalf("portable linked browser failed: %v %s", e, safe)
	}
	t.Log(string(out))
}
