package main

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"github.com/geminert6-art/cut/streammedia"
	"github.com/geminert6-art/cut/timeline2"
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
)

const styledRoomCube = "TITLE \"Red Inverse\"\nLUT_1D_SIZE 2\n1 0 0\n0 1 1\n"

func styledRoomFixtureHost(t *testing.T, x *highWorkspace, tools mediaTools) *trimRunning {
	t.Helper()
	static, e := styledLinkedStatic()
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
func styledPortableRoom(t *testing.T, tools mediaTools) *trimRunning {
	t.Helper()
	if runtime.GOOS != "linux" {
		t.Skip("portable styled fixture")
	}
	root := filepath.Join(t.TempDir(), "styled-fixture")
	x, e := newHighWorkspace(root, tools)
	must(t, e)
	x.native = &linkedPortableCollection{root: root}
	out := filepath.Join(t.TempDir(), "encoded-fixture")
	must(t, os.Mkdir(out, 0700))
	x.nativeDirect = &styledPortableHost{linkedPortableHost: &linkedPortableHost{root: out}}
	x.styledLinkedPilot = true
	return styledRoomFixtureHost(t, x, tools)
}

// This focused test checks actual authenticated reopen routing and ticket
// retirement, using an in-memory sentinel instead of pretending to render media.
// The existing actual render gates separately exercise valid export revocation.
func TestStyledLinkedSameActiveReopenRetiresTicket(t *testing.T) {
	for _, styled := range []bool{true, false} {
		t.Run(fmt.Sprintf("styled=%t", styled), func(t *testing.T) {
			var r *trimRunning
			var native *linkedPortableHost
			if styled {
				r = styledPortableRoom(t, mediaTools{})
				native = r.h.High.nativeDirect.(*styledPortableHost).linkedPortableHost
			} else {
				r = linkedPortableRoomHost(t, mediaTools{})
				native = r.h.High.nativeDirect.(*linkedPortableHost)
			}
			r.login(t)
			post := func(path string, m map[string]string) {
				b, e := json.Marshal(m)
				must(t, e)
				r.call(t, "POST", path, b, r.s.URL, nil, 200)
			}
			readState := func() trimState {
				_, b := r.call(t, "GET", "/pilot/state", nil, "", nil, 200)
				var s trimState
				must(t, json.Unmarshal(b, &s))
				return s
			}
			post("/pilot/new", map[string]string{"workspaceId": "", "revisionId": "", "title": "Same active synthetic reopen"})
			before := readState()
			if before.Workspace == "" || before.Revision == "" {
				t.Fatal("empty saved scope")
			}
			key, e := token()
			must(t, e)
			path := "/high/exports/" + key
			sentinel := &linkedPortableTicket{view: highExportView{WorkspaceID: before.Workspace, RevisionID: before.Revision, DownloadURL: path}}
			r.h.High.mu.Lock()
			native.last = sentinel
			r.h.High.mu.Unlock()
			post("/pilot/open", map[string]string{"workspaceId": before.Workspace, "revisionId": before.Revision, "targetWorkspaceId": before.Workspace})
			after := readState()
			if after.Workspace != before.Workspace || after.Revision != before.Revision || after.Caption != before.Caption {
				t.Fatal("reopen changed saved identity")
			}
			r.h.High.mu.Lock()
			retained := native.last
			r.h.High.mu.Unlock()
			if styled {
				if retained != nil {
					t.Fatal("explicit styled same-active reopen did not retire ticket")
				}
				r.call(t, "GET", path, nil, "", nil, 404)
			} else if retained != sentinel {
				t.Fatal("legacy linked same-active scope changed")
			}
		})
	}
}

// Independent analytic RGB red-inverse blend outside caption region, literal
// visible pixels inside prescribed position only at exact cue frames, and
// independent per-frame stereo-channel correlations for actual downloaded MP4.
func styledLinkedOracle(t *testing.T, ctx context.Context, tools mediaTools, src, out []byte, a, b, ca, cb int64, intensity int, position string) {
	t.Helper()
	root := t.TempDir()
	source := filepath.Join(root, "source.mp4")
	output := filepath.Join(root, "output.mp4")
	must(t, os.WriteFile(source, src, 0600))
	must(t, os.WriteFile(output, out, 0600))
	decode := func(path string, a []string) (*exec.Cmd, io.ReadCloser) {
		args := []string{"-hide_banner", "-loglevel", "error", "-nostdin", "-threads", "2", "-filter_threads", "1", "-protocol_whitelist", "file,pipe", "-format_whitelist", "mov", "-f", "mov", "-enable_drefs", "0", "-use_absolute_path", "0", "-i", path}
		args = append(args, a...)
		cmd := exec.CommandContext(ctx, tools.FFmpeg, args...)
		cmd.WaitDelay = 2 * time.Second
		rd, e := cmd.StdoutPipe()
		must(t, e)
		must(t, cmd.Start())
		t.Cleanup(func() {
			rd.Close()
			if cmd.ProcessState == nil {
				cmd.Process.Kill()
				cmd.Wait()
			}
		})
		return cmd, rd
	}
	vf := "scale=in_color_matrix=bt709:in_range=tv:out_range=pc,format=rgb24"
	picture := func(path, filter string) (*exec.Cmd, io.ReadCloser) {
		return decode(path, []string{"-map", "0:v:0", "-an", "-vf", filter, "-pix_fmt", "rgb24", "-fps_mode", "passthrough", "-threads", "1", "-f", "rawvideo", "pipe:1"})
	}
	p, pr := picture(source, fmt.Sprintf("trim=start_frame=%d:end_frame=%d,", a, b)+vf)
	q, qr := picture(output, vf)
	x, y := make([]byte, 1280*720*3), make([]byte, 1280*720*3)
	weight := float64(intensity) / 1000
	low, hi, marker := 480, 666, 180
	if position == "top" {
		low, hi, marker = 40, 240, 450
	}
	abs := func(v int) int {
		if v < 0 {
			return -v
		}
		return v
	}
	want := func(v byte) int { return int(math.Round(float64(v)*(1-weight) + float64(255-int(v))*weight)) }
	for frame := int64(0); frame < b-a; frame++ {
		_, e := io.ReadFull(pr, x)
		must(t, e)
		_, e = io.ReadFull(qr, y)
		must(t, e)
		for _, col := range []int{100, 400, 880, 1150} {
			i := (marker*1280 + col) * 3
			if abs(want(x[i])-int(y[i])) > 6 || abs(int(x[i+1])-int(y[i+1])) > 6 || abs(int(x[i+2])-int(y[i+2])) > 6 {
				t.Fatal("analytic graded frame marker differs", frame, col)
			}
		}
		strong := 0
		for row := low; row < hi; row++ {
			for col := 250; col < 1030; col++ {
				i := (row*1280 + col) * 3
				if abs(want(x[i])-int(y[i]))+abs(int(x[i+1])-int(y[i+1]))+abs(int(x[i+2])-int(y[i+2])) > 65 {
					strong++
				}
			}
		}
		active := frame >= ca && frame < cb
		if active && strong < 300 || !active && strong > 30 {
			t.Fatal("independent visible caption frame boundary differs", frame, strong)
		}
	}
	var z [1]byte
	if n, _ := pr.Read(z[:]); n != 0 {
		t.Fatal("extra source frame")
	}
	if n, _ := qr.Read(z[:]); n != 0 {
		t.Fatal("extra output frame")
	}
	must(t, p.Wait())
	must(t, q.Wait())
	pr.Close()
	qr.Close()
	audio := func(path string) []byte {
		cmd, rd := decode(path, []string{"-map", "0:a:0", "-vn", "-c:a", "pcm_s16le", "-f", "s16le", "pipe:1"})
		b, e := io.ReadAll(io.LimitReader(rd, 1<<20+1))
		must(t, e)
		if len(b) > 1<<20 {
			t.Fatal("stereo fixture bound")
		}
		must(t, cmd.Wait())
		rd.Close()
		return b
	}
	raw, got := audio(source), audio(output)
	samples := (b - a) * 1600
	if int64(len(got)) != 4*((samples+1023)/1024)*1024 || int64(len(raw)) < b*1600*4 {
		t.Fatal("stereo length", len(got), samples)
	}
	for f := int64(0); f < samples; f += 1600 {
		for ch := int64(0); ch < 2; ch++ {
			var xx, xy, yy float64
			for i := int64(0); i < 1600; i++ {
				at := (f+i)*4 + ch*2
				u := float64(int16(binary.LittleEndian.Uint16(raw[a*1600*4+at:])))
				v := float64(int16(binary.LittleEndian.Uint16(got[at:])))
				xx += u * u
				xy += u * v
				yy += v * v
			}
			if xx == 0 || yy == 0 || xy/math.Sqrt(xx*yy) < .96 {
				t.Fatal("independent stereo ordinal differs", f/1600, ch)
			}
		}
	}
}

type styledRoomEvidence struct {
	first, second     highExportView
	firstID, secondID string
}

func runStyledRoomHTTP(t *testing.T, r *trimRunning, tools mediaTools, src []byte, reached <-chan struct{}) styledRoomEvidence {
	t.Helper()
	r.login(t)
	ctx, stop := context.WithTimeout(context.Background(), 4*time.Minute)
	defer stop()
	var s styledLinkedState
	post := func(path string, m map[string]any, code int) []byte {
		b, e := json.Marshal(m)
		must(t, e)
		_, v := r.call(t, "POST", path, b, r.s.URL, nil, code)
		return v
	}
	update := func() {
		_, v := r.call(t, "GET", "/pilot/state", nil, "", nil, 200)
		s = styledLinkedState{}
		must(t, json.Unmarshal(v, &s))
	}
	for _, p := range []string{"/api/high/captions/edit", "/api/high/edit", "/api/high/paired/trim", "/api/high/lut/import"} {
		r.call(t, "POST", p, []byte("{}"), r.s.URL, nil, 404)
	}
	post("/pilot/new", map[string]any{"workspaceId": "", "revisionId": "", "title": "Styled linked fixture"}, 200)
	update()
	wid := s.Workspace
	scope := func(req string) map[string]any {
		return map[string]any{"workspaceId": wid, "revisionId": s.Revision, "requestId": req}
	}
	pin := func(req string) map[string]any { m := scope(req); m["captionRevisionId"] = s.Caption; return m }
	req := linkedID(31)
	m := scope(req)
	m["kind"] = "paired-av"
	m["label"] = "Synthetic paired markers"
	m["bytes"] = len(src)
	var imp highImportView
	must(t, json.Unmarshal(post("/pilot/source", m, 200), &imp))
	r.call(t, "POST", "/pilot/chunk/"+imp.ID, src, r.s.URL, map[string]string{"Content-Type": "application/octet-stream", "X-CUT-Offset": "0"}, 200)
	post("/pilot/upload", scope(req), 200)
	waitRoomJob(t, r, req, false, "done")
	update()
	if s.Frames != 48 || s.Saved {
		t.Fatal("paired fixture state")
	}
	headers := map[string]string{"Content-Type": "application/octet-stream", "X-CUT-LUT-Format": "cube", "X-CUT-LUT-Bits": "0", "X-CUT-Workspace": wid, "X-CUT-Revision": s.Revision}
	r.call(t, "POST", "/pilot/lut", []byte(styledRoomCube), r.s.URL, headers, 200)
	r.call(t, "POST", "/pilot/lut", []byte(styledRoomCube+"# different\n"), r.s.URL, headers, 409)
	update()
	if s.LUT == nil {
		t.Fatal("grade selection")
	}
	save := func(a, b int64, intensity int) map[string]any {
		return map[string]any{"workspaceId": wid, "revisionId": s.Revision, "captionRevisionId": s.Caption, "in": a, "end": b, "intensity": intensity, "lutSourceSHA256": s.LUT.SourceSHA256, "lutTransformSHA256": s.LUT.TransformSHA256}
	}
	m = save(5, 17, 1000)
	m["lutSourceSHA256"] = strings.Repeat("a", 64)
	post("/pilot/save", m, 400)
	post("/pilot/save", save(5, 17, 1000), 200)
	update()
	if !s.Saved || s.CanExport || s.Samples != 19200 {
		t.Fatal("grade linked scope")
	}
	var oldIDs timeline2.PairedPilotTrim
	d, e := r.h.High.active.J.Document()
	must(t, e)
	oldIDs, e = styledLinkedRequest(d, 5, 17)
	must(t, e)
	cue := func(first, end int64, pos string) map[string]any {
		return map[string]any{"workspaceId": wid, "revisionId": s.Revision, "captionRevisionId": s.Caption, "op": "save", "text": "Linked color and sound", "first": first, "end": end, "size": 550, "position": pos, "color": "white"}
	}
	post("/pilot/caption", cue(2, 13, "bottom"), 400)
	post("/pilot/caption", cue(2, 10, "bottom"), 200)
	update()
	if !s.CanExport || s.Cue.ID == "" {
		t.Fatal("saved caption missing")
	}
	oldCue := s.Cue.ID
	post("/pilot/save", save(5, 10, 1000), 409)
	update()
	if s.End != 17 || s.Cue.ID != oldCue {
		t.Fatal("shorten discarded cue")
	}
	render := func(req string, a, b, ca, cb int64, intensity int, pos string) (*highExportView, string, []byte) {
		post("/pilot/render", pin(req), 200)
		j := waitRoomJob(t, r, req, true, "done")
		v := j.Export
		if v == nil || v.RenderProfile != streammedia.WindowsPairedStyledFixtureProfile || !v.Audio || v.PresentedSamples != (b-a)*1600 || v.Frames != b-a || v.Styled == nil || v.Styled.VisibleFrames != cb-ca || v.CaptionTrackSHA256 != s.CaptionHash || len(v.LUTs) != 1 || v.LUTs[0].IntensityPermille != intensity {
			t.Fatal("combined typed proof")
		}
		r.running.call(t, "GET", v.DownloadURL, nil, "", nil, 401)
		h, bytes := r.call(t, "GET", v.DownloadURL, nil, "", nil, 200)
		if digestBytes(bytes) != v.SHA256 || h.Get("X-CUT-Caption-SHA256") != s.CaptionHash || h.Get("X-CUT-LUT-Source-SHA256") != s.LUT.SourceSHA256 || h.Get("X-CUT-LUT-Transform-SHA256") != s.LUT.TransformSHA256 || h.Get("X-CUT-Audio-Present") != "true" {
			t.Fatal("combined output headers")
		}
		styledLinkedOracle(t, ctx, tools, src, bytes, a, b, ca, cb, intensity, pos)
		return v, j.Render.ID, bytes
	}
	first, firstID, firstBytes := render(linkedID(32), 5, 17, 2, 10, 1000, "bottom")
	if reached != nil {
		post("/pilot/render", pin(linkedID(33)), 200)
		select {
		case <-reached:
		case <-time.After(100 * time.Second):
			t.Fatal("combined output did not reach actual prepublish checkpoint")
		}
		post("/pilot/cancel-render", scope(linkedID(33)), 200)
		waitRoomJob(t, r, linkedID(33), true, "cancelled")
		_, again := r.call(t, "GET", first.DownloadURL, nil, "", nil, 200)
		if !bytes.Equal(firstBytes, again) {
			t.Fatal("cancellation changed prior output")
		}
	}
	m = cue(1, 8, "top")
	m["color"] = "amber"
	m["size"] = 650
	post("/pilot/caption", m, 200)
	update()
	if s.Cue.ID != oldCue {
		t.Fatal("cue identity changed")
	}
	r.call(t, "GET", first.DownloadURL, nil, "", nil, 404)
	post("/pilot/save", save(12, 24, 500), 200)
	update()
	d, e = r.h.High.active.J.Document()
	must(t, e)
	ids, e := styledLinkedRequest(d, 5, 17)
	must(t, e)
	if ids != oldIDs {
		t.Fatal("linked IDs changed")
	}
	second, secondID, _ := render(linkedID(34), 12, 24, 1, 8, 500, "top")
	beforeReopen := s
	post("/pilot/open", map[string]any{"workspaceId": wid, "revisionId": s.Revision, "targetWorkspaceId": wid}, 200)
	update()
	if s.Workspace != beforeReopen.Workspace || s.Revision != beforeReopen.Revision || s.Caption != beforeReopen.Caption || !s.CanExport || s.Cue.ID != oldCue || s.In != 12 || s.End != 24 || s.Intensity != 500 {
		t.Fatal("same-active reopen changed saved edit")
	}
	r.call(t, "GET", second.DownloadURL, nil, "", nil, 404)
	post("/pilot/render", pin(linkedID(34)), 409)
	post("/pilot/new", map[string]any{"workspaceId": wid, "revisionId": s.Revision, "title": "Other room fixture"}, 200)
	update()
	r.call(t, "GET", second.DownloadURL, nil, "", nil, 404)
	post("/pilot/open", map[string]any{"workspaceId": s.Workspace, "revisionId": s.Revision, "targetWorkspaceId": wid}, 200)
	update()
	if !s.CanExport || s.In != 12 || s.End != 24 || s.Intensity != 500 || s.Cue.Position != "top" || s.Cue.ID != oldCue {
		t.Fatal("reopened exact grade/caption scope")
	}
	r.call(t, "GET", second.DownloadURL, nil, "", nil, 404)
	t.Log("Two actual captioned graded paired outputs: independent RGB and visible cue boundaries, 19,200 stereo pairs each, protected cancellation/saved pins/reopen. Native/portable scope determined by caller.")
	return styledRoomEvidence{*first, *second, firstID, secondID}
}
func TestStyledLinkedRoomPortableChromiumActual(t *testing.T) {
	if testing.Short() {
		t.Skip("actual portable Chromium")
	}
	chrome := os.Getenv("CUT_TEST_LINKED_ROOM_CHROMIUM")
	ff, fp := os.Getenv("CUT_TEST_FFMPEG"), os.Getenv("CUT_TEST_FFPROBE")
	if chrome == "" || !filepath.IsAbs(ff) || !filepath.IsAbs(fp) {
		t.Skip("explicit portable fixture tools")
	}
	tools := mediaTools{FFmpeg: ff, FFprobe: fp}
	ctx, stop := context.WithTimeout(context.Background(), 4*time.Minute)
	defer stop()
	source := linkedSyntheticFile(t, ctx, tools)
	root := t.TempDir()
	cube := filepath.Join(root, "red-inverse.cube")
	must(t, os.WriteFile(cube, []byte(styledRoomCube), 0600))
	r := styledPortableRoom(t, tools)
	url := r.s.URL + "/?open=" + r.h.bootstrap
	a, b := filepath.Join(root, "first.mp4"), filepath.Join(root, "second.mp4")
	cfg, e := json.Marshal(map[string]string{"url": url, "origin": r.s.URL, "source": source, "cube": cube, "chrome": chrome, "first": a, "second": b, "screen": os.Getenv("CUT_TEST_STYLED_LINKED_SCREENSHOT")})
	must(t, e)
	py := exec.CommandContext(ctx, "python3", "../qa/windows/styled_linked_browser_smoke.py")
	py.Stdin = bytes.NewReader(cfg)
	out, e := py.CombinedOutput()
	if e != nil {
		t.Fatal("portable browser workflow", e, strings.NewReplacer(url, "[private launch]", r.h.session, "[private session]", source, "[synthetic source]").Replace(string(out)))
	}
	src, e := os.ReadFile(source)
	must(t, e)
	one, e := os.ReadFile(a)
	must(t, e)
	two, e := os.ReadFile(b)
	must(t, e)
	styledLinkedOracle(t, ctx, tools, src, one, 5, 17, 2, 10, 1000, "bottom")
	styledLinkedOracle(t, ctx, tools, src, two, 12, 24, 1, 8, 500, "top")
	t.Log(string(out))
	t.Log("Independent analytic grade markers, exact visible cue frames (8 then 7), 19,200 stereo sample pairs per output. Portable test-only; no native/installed claim.")
}

// One newly encoded paired edit demonstrates actual local browser decoding,
// source/download byte identity and review lifecycle. The existing two-edit
// browser oracle remains separate; no native installed or playback claim.
func TestStyledLinkedRoomPortableReviewActual(t *testing.T) {
	if testing.Short() {
		t.Skip("actual portable Chromium media review")
	}
	chrome := os.Getenv("CUT_TEST_LINKED_ROOM_CHROMIUM")
	ff, fp := os.Getenv("CUT_TEST_FFMPEG"), os.Getenv("CUT_TEST_FFPROBE")
	if chrome == "" || !filepath.IsAbs(ff) || !filepath.IsAbs(fp) {
		t.Skip("explicit portable review fixture tools")
	}
	tools := mediaTools{FFmpeg: ff, FFprobe: fp}
	ctx, stop := context.WithTimeout(context.Background(), 4*time.Minute)
	defer stop()
	source := linkedSyntheticFile(t, ctx, tools)
	root := t.TempDir()
	cube := filepath.Join(root, "red-inverse.cube")
	must(t, os.WriteFile(cube, []byte(styledRoomCube), 0600))
	r := styledPortableRoom(t, tools)
	url := r.s.URL + "/?open=" + r.h.bootstrap
	outPath := filepath.Join(root, "reviewed-output.mp4")
	cfg, e := json.Marshal(map[string]string{"url": url, "origin": r.s.URL, "source": source, "cube": cube, "chrome": chrome, "output": outPath, "screen": os.Getenv("CUT_TEST_STYLED_REVIEW_SCREENSHOT")})
	must(t, e)
	py := exec.CommandContext(ctx, "python3", "../qa/windows/styled_linked_review_smoke.py")
	py.Stdin = bytes.NewReader(cfg)
	out, e := py.CombinedOutput()
	if e != nil {
		t.Fatal("portable review workflow", e, strings.NewReplacer(url, "[private launch]", r.h.session, "[private session]", r.s.URL, "[private origin]", source, "[synthetic source]").Replace(string(out)))
	}
	src, e := os.ReadFile(source)
	must(t, e)
	result, e := os.ReadFile(outPath)
	must(t, e)
	styledLinkedOracle(t, ctx, tools, src, result, 5, 17, 2, 10, 1000, "bottom")
	t.Log(string(out))
	t.Log("Verified output independently decoded: exact 12 graded frames, 8 visible caption frames, 19,200 stereo presentation pairs. Portable browser only.")
}
