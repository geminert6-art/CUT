package main

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/geminert6-art/cut/timeline"
)

func must(t *testing.T, e error) {
	t.Helper()
	if e != nil {
		t.Fatal(e)
	}
}

type running struct {
	h    *host
	s    *httptest.Server
	c    *http.Client
	root string
}

func launch(t *testing.T, tools mediaTools) *running {
	t.Helper()
	root := filepath.Join(t.TempDir(), "workspace")
	st, _, e := openStore(root)
	must(t, e)
	p, e := st.active()
	must(t, e)
	must(t, st.selectProject(p))
	s := httptest.NewUnstartedServer(nil)
	h, e := newHost(st, p, tools, s.Listener.Addr().String(), map[string]file{"/": {[]byte("<html>CUT</html>"), "text/html"}})
	must(t, e)
	s.Config.Handler = h
	s.Start()
	t.Cleanup(h.close)
	t.Cleanup(s.Close)
	jar, e := cookiejar.New(nil)
	must(t, e)
	return &running{h, s, &http.Client{Jar: jar, Timeout: 3 * time.Minute, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}, root}
}
func (r *running) call(t *testing.T, method, path string, body []byte, origin string, h map[string]string, code int) (http.Header, []byte) {
	t.Helper()
	q, e := http.NewRequest(method, r.s.URL+path, bytes.NewReader(body))
	must(t, e)
	if body != nil {
		q.Header.Set("Content-Type", "application/json")
	}
	if origin != "" {
		q.Header.Set("Origin", origin)
	}
	for k, v := range h {
		if k == "Host" {
			q.Host = v
		} else {
			q.Header.Set(k, v)
		}
	}
	resp, e := r.c.Do(q)
	must(t, e)
	defer resp.Body.Close()
	b, e := io.ReadAll(resp.Body)
	must(t, e)
	if resp.StatusCode != code {
		t.Fatalf("%s %s: got %d want %d: %.400s", method, path, resp.StatusCode, code, b)
	}
	return resp.Header, b
}
func (r *running) login(t *testing.T) {
	t.Helper()
	h, b := r.call(t, "GET", "/?open="+r.h.bootstrap, nil, "", nil, 303)
	if h.Get("Location") != "/" || len(b) != 0 || !strings.Contains(h.Get("Set-Cookie"), "HttpOnly") || !strings.Contains(h.Get("Set-Cookie"), "SameSite=Strict") {
		t.Fatal("restricted login expected")
	}
}
func decodeState(t *testing.T, b []byte) state {
	t.Helper()
	var s state
	must(t, json.Unmarshal(b, &s))
	return s
}
func (r *running) state(t *testing.T) state {
	_, b := r.call(t, "GET", "/api/state", nil, "", nil, 200)
	return decodeState(t, b)
}
func (r *running) post(t *testing.T, path string, s state, fields map[string]any, code int) []byte {
	t.Helper()
	fields["revisionId"] = s.Snapshot.RevisionID
	b, e := json.Marshal(fields)
	must(t, e)
	_, b = r.call(t, "POST", path, b, r.s.URL, nil, code)
	return b
}
func (r *running) edit(t *testing.T, s state, fields map[string]any) state {
	return decodeState(t, r.post(t, "/api/edit", s, fields, 200))
}
func tm(n, d int64) timeline.Time { return timeline.Time{Numerator: n, Denominator: d} }
func frames(t *testing.T, s state, n int64) {
	t.Helper()
	if n == 0 && s.Plan == nil {
		return
	}
	if s.Plan == nil || s.Plan.Frames != n {
		t.Fatalf("expected %d frames: %+v", n, s.Plan)
	}
}
func (r *running) upload(t *testing.T, s state, path, name string, normalize, assume bool, code int) []byte {
	t.Helper()
	var b bytes.Buffer
	w := multipart.NewWriter(&b)
	must(t, w.WriteField("revisionId", s.Snapshot.RevisionID))
	if normalize {
		must(t, w.WriteField("conversion", "normalize"))
		must(t, w.WriteField("assumeRec709", fmt.Sprint(assume)))
	}
	part, e := w.CreateFormFile("file", name)
	must(t, e)
	f, e := os.Open(path)
	must(t, e)
	_, e = io.Copy(part, f)
	f.Close()
	must(t, e)
	must(t, w.Close())
	_, out := r.call(t, "POST", "/api/import", b.Bytes(), r.s.URL, map[string]string{"Content-Type": w.FormDataContentType()}, code)
	return out
}
func TestLocalAuthProjectAndRevisionDownloads(t *testing.T) {
	r := launch(t, mediaTools{})
	r.call(t, "GET", "/", nil, "", nil, 401)
	r.call(t, "GET", "/api/state", nil, "", nil, 401)
	r.call(t, "GET", "/?open=invalid", nil, "", nil, 401)
	r.call(t, "GET", "/", nil, "", map[string]string{"Host": "different.invalid"}, 403)
	boot := r.h.bootstrap
	r.login(t)
	r.call(t, "GET", "/?open="+boot, nil, "", nil, 401)
	s := r.state(t)
	frames(t, s, 0)
	if s.Capabilities["import"] || s.CanUndo || s.CanRedo {
		t.Fatal("empty unavailable adapter capability")
	}
	h, _ := r.call(t, "GET", "/", nil, "", nil, 200)
	if h.Get("Cache-Control") != "no-store" || h.Get("Access-Control-Allow-Origin") != "" || !strings.Contains(h.Get("Content-Security-Policy"), "frame-ancestors 'none'") {
		t.Fatal("missing local security headers")
	}
	r.call(t, "GET", "/api/state", nil, "https://different.invalid", nil, 403)
	old := s
	body := []byte(`{"revisionId":"` + s.Snapshot.RevisionID + `","title":"Second project"}`)
	r.call(t, "POST", "/api/new", body, "", nil, 403)
	r.call(t, "POST", "/api/new", body, "http://127.0.0.1:1", nil, 403)
	r.call(t, "POST", "/api/new", body, r.s.URL, map[string]string{"Content-Type": "text/plain"}, 400)
	for _, bad := range []string{`{"revisionId":"` + s.Snapshot.RevisionID + `","title":"x","title":"y"}`, `{"revisionId":"` + s.Snapshot.RevisionID + `","title":"x","path":"/etc/passwd"}`} {
		r.call(t, "POST", "/api/new", []byte(bad), r.s.URL, nil, 400)
	}
	s = decodeState(t, r.post(t, "/api/new", s, map[string]any{"title": "Second project"}, 200))
	if s.ProjectTitle != "Second project" || s.Snapshot.ProjectID == old.Snapshot.ProjectID {
		t.Fatal("real retained project not created")
	}
	_, list := r.call(t, "GET", "/api/projects", nil, "", nil, 200)
	if !bytes.Contains(list, []byte(old.Snapshot.ProjectID)) || !bytes.Contains(list, []byte(s.Snapshot.ProjectID)) {
		t.Fatal("previous project disappeared")
	}
	for _, route := range []string{"/api/document", "/api/plan"} {
		for _, method := range []string{"GET", "HEAD"} {
			h, _ := r.call(t, method, route+"?revisionId="+old.Snapshot.RevisionID, nil, "", map[string]string{"Range": "bytes=0-7"}, 409)
			if h.Get("Content-Disposition") != "" || h.Get("Content-Range") != "" {
				t.Fatal("stale attachment")
			}
			for _, q := range []string{"", "?revisionId=bad", "?RevisionId=" + s.Snapshot.RevisionID, "?revisionId=" + s.Snapshot.RevisionID + "&revisionId=" + s.Snapshot.RevisionID, "?revisionId=" + s.Snapshot.RevisionID + "&path=x", "?%72evisionId=" + s.Snapshot.RevisionID} {
				h, _ = r.call(t, method, route+q, nil, "", nil, 400)
				if h.Get("Content-Disposition") != "" {
					t.Fatal("invalid query attachment")
				}
			}
		}
	}
	_, doc := r.call(t, "GET", "/api/document?revisionId="+s.Snapshot.RevisionID, nil, "", nil, 200)
	if !bytes.Equal(doc, s.Snapshot.Timeline) {
		t.Fatal("document mismatch")
	}
	s = decodeState(t, r.post(t, "/api/open", s, map[string]any{"projectId": old.Snapshot.ProjectID}, 200))
	if s.Snapshot.RevisionID != old.Snapshot.RevisionID {
		t.Fatal("open did not preserve old revision")
	}
	for _, route := range []string{"/api/state?x=1", "/media/anything?x=1", "/exports/any?x=1"} {
		r.call(t, "GET", route, nil, "", nil, 400)
	}
	for _, route := range []string{"/media/../../etc/passwd", "/exports/old", "/api/private", "/WORKSPACE"} {
		r.call(t, "GET", route, nil, "", nil, 404)
	}
}
func TestStaticOrdinaryAllowlist(t *testing.T) {
	dir := t.TempDir()
	must(t, os.WriteFile(filepath.Join(dir, "index.html"), []byte("x"), 0600))
	must(t, os.WriteFile(filepath.Join(dir, "private.txt"), []byte("private"), 0600))
	v, e := loadStatic(dir)
	must(t, e)
	if _, ok := v["/private.txt"]; ok {
		t.Fatal("unselected private file served")
	}
	if e = os.Symlink(filepath.Join(dir, "private.txt"), filepath.Join(dir, "alias.js")); e == nil {
		if _, e = loadStatic(dir); e == nil {
			t.Fatal("symlink accepted")
		}
	}
}
func wav(t *testing.T, path string, seconds int) {
	t.Helper()
	n := seconds * 48000
	data := make([]byte, n*4)
	for _, p := range []int{4800, 33600, 60000, 81600} {
		for j := p; j < p+96 && j < n; j++ {
			binary.LittleEndian.PutUint16(data[j*4:], 12000)
			binary.LittleEndian.PutUint16(data[j*4+2:], uint16(65536-12000))
		}
	}
	var b bytes.Buffer
	put := func(v any) { must(t, binary.Write(&b, binary.LittleEndian, v)) }
	b.WriteString("RIFF")
	put(uint32(36 + len(data)))
	b.WriteString("WAVEfmt ")
	put(uint32(16))
	put(uint16(1))
	put(uint16(2))
	put(uint32(48000))
	put(uint32(192000))
	put(uint16(4))
	put(uint16(16))
	b.WriteString("data")
	put(uint32(len(data)))
	b.Write(data)
	must(t, os.WriteFile(path, b.Bytes(), 0600))
}
func synthetic(t *testing.T, tools mediaTools, dir, name string, fps, seconds int, audio, tagged bool) string {
	t.Helper()
	path := filepath.Join(dir, name)
	args := ffbase()
	args = append(args, "-f", "lavfi", "-i", fmt.Sprintf("testsrc2=size=320x180:rate=%d", fps))
	if audio {
		a := filepath.Join(dir, name+".wav")
		wav(t, a, seconds)
		args = append(args, "-i", a, "-map", "0:v:0", "-map", "1:a:0", "-c:a", "pcm_s16le")
	} else {
		args = append(args, "-map", "0:v:0")
	}
	args = append(args, "-t", strconvI(seconds), "-c:v", "libx264", "-preset", "fast", "-threads", "2", "-crf", "14", "-pix_fmt", "yuv420p", "-video_track_timescale", "30000")
	if tagged {
		args = append(args, "-colorspace", "bt709", "-color_primaries", "bt709", "-color_trc", "bt709", "-x264-params", "colorprim=bt709:transfer=bt709:colormatrix=bt709", "-movflags", "+faststart+write_colr")
	}
	args = append(args, path)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	must(t, run(ctx, tools.FFmpeg, args...))
	return path
}
func strconvI(n int) string { return fmt.Sprint(n) }
func TestActualImportEditRenderReopen(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	tools, e := newMediaTools(ctx, "", "")
	if e != nil {
		t.Skipf("local media tools unavailable: %v", e)
	}
	dir := t.TempDir()
	direct := synthetic(t, tools, dir, "direct.mov", 30, 2, true, true)
	silent := synthetic(t, tools, dir, "silent.mov", 30, 1, false, true)
	convert := synthetic(t, tools, dir, "convert.mov", 24, 1, false, false)
	originalSHA, _, e := hashFile(direct, maxUpload)
	must(t, e)
	inputSHA, _, e := hashFile(convert, maxUpload)
	must(t, e)
	r := launch(t, tools)
	r.login(t)
	s := r.state(t)
	if !s.Capabilities["import"] || !s.Capabilities["normalizeImport"] || !s.Capabilities["render"] {
		t.Fatal("actual media adapter missing")
	}
	s = decodeState(t, r.upload(t, s, direct, "chosen.mov", false, false, 200))
	frames(t, s, 60)
	if len(s.Sources) != 1 || !s.Sources[0].Available || s.Document.Sources[0].Audio == nil {
		t.Fatal("direct source not actually imported")
	}
	a := s.Sources[0].AssetID
	h, b := r.call(t, "GET", s.Sources[0].URL, nil, "", map[string]string{"Range": "bytes=0-127"}, 206)
	if len(b) != 128 || h.Get("Content-Type") != "video/mp4" || !bytes.Contains(b, []byte("ftyp")) {
		t.Fatal("real MP4 proxy Range")
	}
	saved := s
	bad := filepath.Join(dir, "bad.mp4")
	must(t, os.WriteFile(bad, []byte("not a media file"), 0600))
	r.upload(t, s, bad, "bad.mp4", false, false, 400)
	r.upload(t, s, convert, "convert.mov", false, false, 400)
	r.upload(t, s, convert, "convert.mov", true, false, 400)
	if r.state(t).Snapshot.RevisionID != saved.Snapshot.RevisionID {
		t.Fatal("failed/uncleared import changed project")
	}
	s = decodeState(t, r.upload(t, s, convert, "convert.mov", true, true, 200))
	frames(t, s, 90)
	if len(s.Sources) != 2 || !s.Sources[1].Prepared || s.Document.Sources[1].Audio != nil {
		t.Fatal("explicit normalized copy absent")
	}
	r.h.mu.Lock()
	prepared := r.h.Project.Records[s.Sources[1].AssetID]
	r.h.mu.Unlock()
	if prepared.Receipt.Preserved == nil || prepared.Receipt.Preserved.SHA256 != inputSHA {
		t.Fatal("original preparation receipt missing")
	}
	actual, _, e := hashFile(filepath.Join(prepared.Dir, "input.original"), maxUpload)
	must(t, e)
	if actual != inputSHA {
		t.Fatal("private preserved input altered")
	}
	s = decodeState(t, r.upload(t, s, direct, "duplicate.mov", false, false, 200))
	frames(t, s, 150)
	if len(s.Document.Sources) != 2 || s.Document.Clips[2].AssetID != a {
		t.Fatal("duplicate source copied rather than safely reused")
	}
	s = decodeState(t, r.upload(t, s, silent, "chosen.mov", false, false, 200))
	frames(t, s, 180)
	if len(s.Document.Sources) != 3 || s.Document.Sources[2].Audio != nil {
		t.Fatal("same label distinct silent source not imported")
	}
	stale := s.Snapshot.RevisionID
	id := s.Document.Clips[0].ID
	s = r.edit(t, s, map[string]any{"action": "trim", "clipId": id, "start": tm(1, 2), "end": tm(3, 2)})
	frames(t, s, 150)
	for _, route := range []string{"/api/document", "/api/plan"} {
		hh, _ := r.call(t, "GET", route+"?revisionId="+stale, nil, "", nil, 409)
		if hh.Get("Content-Disposition") != "" {
			t.Fatal("stale download attached")
		}
	}
	s = r.edit(t, s, map[string]any{"action": "split", "clipId": id, "at": tm(1, 1)})
	if len(s.Document.Clips) != 5 {
		t.Fatal("split did not create clip")
	}
	s = r.edit(t, s, map[string]any{"action": "reorder", "clipId": s.Document.Clips[1].ID, "index": 0})
	s = r.edit(t, s, map[string]any{"action": "audio", "clipId": id, "muted": false, "gainMilliDb": -6000})
	s = r.edit(t, s, map[string]any{"action": "audio", "clipId": s.Document.Clips[3].ID, "muted": true, "gainMilliDb": 0})
	last := s.Document.Clips[len(s.Document.Clips)-1]
	s = r.edit(t, s, map[string]any{"action": "remove", "clipId": last.ID})
	frames(t, s, 120)
	s = r.edit(t, s, map[string]any{"action": "insert", "assetId": last.AssetID, "index": len(s.Document.Clips)})
	frames(t, s, 150)
	s = r.edit(t, s, map[string]any{"action": "undo"})
	frames(t, s, 120)
	s = r.edit(t, s, map[string]any{"action": "redo"})
	frames(t, s, 150)
	_, doc := r.call(t, "GET", "/api/document?revisionId="+s.Snapshot.RevisionID, nil, "", nil, 200)
	if !bytes.Equal(doc, s.Snapshot.Timeline) {
		t.Fatal("current document attachment does not match saved head")
	}
	_, plan := r.call(t, "GET", "/api/plan?revisionId="+s.Snapshot.RevisionID, nil, "", nil, 200)
	if !bytes.Equal(plan, s.Plan.Bytes()) {
		t.Fatal("plan attachment differs from captured visible revision")
	}
	b = r.post(t, "/api/export", s, map[string]any{}, 200)
	var out exportResult
	must(t, json.Unmarshal(b, &out))
	if out.RevisionID != s.Snapshot.RevisionID || out.Frames != 150 || out.Bytes < 1000 || out.Samples < 240000-1024 || out.Samples > 240000+1024 {
		t.Fatalf("actual export receipt %+v", out)
	}
	_, b = r.call(t, "GET", out.DownloadURL, nil, "", nil, 200)
	if int64(len(b)) != out.Bytes || digestBytes(b) != out.SHA256 {
		t.Fatal("download differed from verified rendered bytes")
	}
	// Active cancellation must not remove the last verified clip output.
	reqCtx, abort := context.WithCancel(context.Background())
	body, _ := json.Marshal(map[string]string{"revisionId": s.Snapshot.RevisionID})
	req, e := http.NewRequestWithContext(reqCtx, "POST", r.s.URL+"/api/export", bytes.NewReader(body))
	must(t, e)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Origin", r.s.URL)
	done := make(chan struct{})
	go func() {
		defer close(done)
		resp, e := r.c.Do(req)
		if e == nil {
			resp.Body.Close()
		}
	}()
	started := false
	for i := 0; i < 150; i++ {
		r.h.mu.Lock()
		started = r.h.exporting
		r.h.mu.Unlock()
		if started {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !started {
		abort()
		<-done
		t.Fatal("active export never started")
	}
	abort()
	<-done
	for i := 0; i < 300; i++ {
		r.h.mu.Lock()
		active := r.h.exporting
		r.h.mu.Unlock()
		if !active {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	r.h.mu.Lock()
	active := r.h.exporting
	r.h.mu.Unlock()
	if active {
		t.Fatal("cancelled encoder still active")
	}
	r.call(t, "GET", out.DownloadURL, nil, "", nil, 200)
	// Project switch and actual process-style journal reopen preserve edits/receipts.
	saved = s
	s = decodeState(t, r.post(t, "/api/new", s, map[string]any{"title": "Second"}, 200))
	frames(t, s, 0)
	s = decodeState(t, r.post(t, "/api/open", s, map[string]any{"projectId": saved.Snapshot.ProjectID}, 200))
	if s.Snapshot.RevisionID != saved.Snapshot.RevisionID {
		t.Fatal("retained project was not restored")
	}
	p, e := r.h.Store.open(s.Snapshot.ProjectID)
	must(t, e)
	if p.J.Head().RevisionID != s.Snapshot.RevisionID || len(p.Records) != 3 {
		t.Fatal("stored receipt autosave not recovered")
	}
	newSHA, _, e := hashFile(direct, maxUpload)
	must(t, e)
	if newSHA != originalSHA {
		t.Fatal("selected original changed")
	}
	t.Logf("real direct/silent/normalized/duplicate import, preview, edits, restart/export/cancel: frames=%d samples=%d sha=%s", out.Frames, out.Samples, out.SHA256)
}
