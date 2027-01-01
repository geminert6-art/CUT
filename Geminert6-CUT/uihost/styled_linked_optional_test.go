package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/geminert6-art/cut/streammedia"
)

func TestStyledLinkedOptionalPortableBrowserActual(t *testing.T) {
	if testing.Short() {
		t.Skip("actual optional paired browser fixture")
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
	neutral, styled := filepath.Join(root, "neutral.mp4"), filepath.Join(root, "styled.mp4")
	cfg, e := json.Marshal(map[string]string{"url": url, "origin": r.s.URL, "source": source, "cube": cube, "chrome": chrome, "neutral": neutral, "styled": styled, "screen": os.Getenv("CUT_TEST_STYLED_OPTIONAL_SCREENSHOT")})
	must(t, e)
	py := exec.CommandContext(ctx, "python3", "../qa/windows/styled_linked_optional_smoke.py")
	py.Stdin = bytes.NewReader(cfg)
	out, e := py.CombinedOutput()
	if e != nil {
		t.Fatal("portable optional linked workflow", e, strings.NewReplacer(url, "[private launch]", r.h.session, "[private session]", r.s.URL, "[private origin]", source, "[synthetic source]").Replace(string(out)))
	}
	src, e := os.ReadFile(source)
	must(t, e)
	a, e := os.ReadFile(neutral)
	must(t, e)
	b, e := os.ReadFile(styled)
	must(t, e)
	linkedIndependentOracle(t, ctx, tools, src, a, 5, 17)
	styledLinkedOracle(t, ctx, tools, src, b, 5, 17, 2, 10, 1000, "bottom")
	t.Log(string(out))
	t.Log("Independent neutral picture and styled visible cue/grade checks, 12 frames and 19,200 stereo pairs each. Portable test fixture, not actual native Windows.")
}

// Shared authenticated native fixture for the two modes, not the user-facing
// installed launcher. Its only new qualification is same-room dispatch to the
// neutral protected pair and then the preserved full styled renderer.
func runStyledOptionalHTTP(t *testing.T, r *trimRunning, tools mediaTools, src []byte) styledRoomEvidence {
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
	post("/pilot/new", map[string]any{"workspaceId": "", "revisionId": "", "title": "Optional linked fixture"}, 200)
	update()
	wid := s.Workspace
	scope := func(req string) map[string]any {
		return map[string]any{"workspaceId": wid, "revisionId": s.Revision, "requestId": req}
	}
	pin := func(req string) map[string]any { m := scope(req); m["captionRevisionId"] = s.Caption; return m }
	save := func(grade bool) map[string]any {
		m := map[string]any{"workspaceId": wid, "revisionId": s.Revision, "captionRevisionId": s.Caption, "in": 5, "end": 17, "gradeEnabled": grade}
		if grade {
			m["intensity"] = 1000
			m["lutSourceSHA256"] = s.LUT.SourceSHA256
			m["lutTransformSHA256"] = s.LUT.TransformSHA256
		}
		return m
	}
	m := scope(linkedID(81))
	m["kind"] = "paired-av"
	m["label"] = "Synthetic optional linked markers"
	m["bytes"] = len(src)
	var imp highImportView
	must(t, json.Unmarshal(post("/pilot/source", m, 200), &imp))
	r.call(t, "POST", "/pilot/chunk/"+imp.ID, src, r.s.URL, map[string]string{"Content-Type": "application/octet-stream", "X-CUT-Offset": "0"}, 200)
	post("/pilot/upload", scope(linkedID(81)), 200)
	waitRoomJob(t, r, linkedID(81), false, "done")
	update()
	post("/pilot/save-look-v2", save(false), 200)
	update()
	if !s.CanExport || s.ExportMode != styledModeNeutral || s.GradeEnabled || s.Samples != 19200 {
		t.Fatal("explicit neutral save")
	}
	post("/pilot/render", pin(linkedID(82)), 409)
	post("/pilot/render-neutral-v2", pin(linkedID(83)), 200)
	j := waitRoomJob(t, r, linkedID(83), true, "done")
	a := j.Export
	if a == nil || a.RenderProfile != streammedia.WindowsPairedFixtureProfile || !a.Audio || a.PresentedSamples != 19200 || a.Frames != 12 || len(a.LUTs) != 0 || a.Styled != nil || a.CaptionTrackSHA256 != s.CaptionHash {
		t.Fatal("neutral proof scope")
	}
	r.running.call(t, "GET", a.DownloadURL, nil, "", nil, 401)
	h, body := r.call(t, "GET", a.DownloadURL, nil, "", nil, 200)
	if digestBytes(body) != a.SHA256 || h.Get("X-CUT-LUT-Intensity") != "" || h.Get("X-CUT-Caption-Visible-Frames") != "" || h.Get("X-CUT-Audio-Present") != "true" {
		t.Fatal("neutral proof headers")
	}
	linkedIndependentOracle(t, ctx, tools, src, body, 5, 17)
	firstID := j.Render.ID
	headers := map[string]string{"Content-Type": "application/octet-stream", "X-CUT-LUT-Format": "cube", "X-CUT-LUT-Bits": "0", "X-CUT-Workspace": wid, "X-CUT-Revision": s.Revision}
	r.call(t, "POST", "/pilot/lut", []byte(styledRoomCube), r.s.URL, headers, 200)
	update()
	if !s.CanExport || s.GradeEnabled || s.LUT == nil {
		t.Fatal("grade selection applied implicitly")
	}
	post("/pilot/save-look-v2", save(true), 200)
	update()
	if s.CanExport || s.ExportMode != styledModeGradeOnly {
		t.Fatal("grade-only export widened")
	}
	r.call(t, "GET", a.DownloadURL, nil, "", nil, 404)
	post("/pilot/render", pin(linkedID(84)), 409)
	post("/pilot/render-neutral-v2", pin(linkedID(85)), 409)
	post("/pilot/caption", map[string]any{"workspaceId": wid, "revisionId": s.Revision, "captionRevisionId": s.Caption, "op": "save", "text": "Linked color and sound", "first": 2, "end": 10, "size": 550, "position": "bottom", "color": "white"}, 200)
	update()
	if !s.CanExport || s.ExportMode != styledModeStyled {
		t.Fatal("combined profile drift")
	}
	post("/pilot/save-look-v2", save(false), 409)
	update()
	post("/pilot/render-neutral-v2", pin(linkedID(86)), 409)
	post("/pilot/render", pin(linkedID(87)), 200)
	j = waitRoomJob(t, r, linkedID(87), true, "done")
	b := j.Export
	if b == nil || b.RenderProfile != streammedia.WindowsPairedStyledFixtureProfile || b.Styled == nil || b.Styled.VisibleFrames != 8 || b.PresentedSamples != 19200 || !b.Audio || len(b.LUTs) != 1 || b.LUTs[0].IntensityPermille != 1000 || b.SHA256 == a.SHA256 {
		t.Fatal("retained combined proof differs")
	}
	h, body = r.call(t, "GET", b.DownloadURL, nil, "", nil, 200)
	if digestBytes(body) != b.SHA256 || h.Get("X-CUT-LUT-Intensity") != "1000" || h.Get("X-CUT-Caption-Visible-Frames") != "8" {
		t.Fatal("combined proof headers")
	}
	styledLinkedOracle(t, ctx, tools, src, body, 5, 17, 2, 10, 1000, "bottom")
	post("/pilot/caption", map[string]any{"workspaceId": wid, "revisionId": s.Revision, "captionRevisionId": s.Caption, "op": "clear"}, 200)
	update()
	post("/pilot/save-look-v2", save(false), 200)
	update()
	if !s.CanExport || s.GradeEnabled || s.ExportMode != styledModeNeutral || s.LUT == nil {
		t.Fatal("explicit grade-off discarded selection or neutral scope")
	}
	r.call(t, "GET", b.DownloadURL, nil, "", nil, 404)
	post("/pilot/open", map[string]any{"workspaceId": wid, "revisionId": s.Revision, "targetWorkspaceId": wid}, 200)
	update()
	if !s.CanExport || s.GradeEnabled || s.LUT == nil || s.In != 5 || s.End != 17 {
		t.Fatal("same workspace optional reopen drift")
	}
	return styledRoomEvidence{*a, *b, firstID, j.Render.ID}
}
