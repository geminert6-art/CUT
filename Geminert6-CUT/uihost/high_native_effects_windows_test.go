//go:build windows && (amd64 || arm64) && go1.25

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/geminert6-art/cut/captions/stylev2"
	"github.com/geminert6-art/cut/streammedia"
	"github.com/geminert6-art/cut/timeline2"
)

// Decode the actual HTTP response or selected source bytes through a pipe,
// not a private media path. Exactly one full RGB frame is retained, so
// samples far from crop/chroma boundaries do not suffer from downsampled
// chroma bleeding. Require EOF and a successful actual decoder exit.
func winEffectsHTTPFrames(t *testing.T, ctx context.Context, tools mediaTools, mp4 []byte, frames int, visit func(int, []byte)) {
	t.Helper()
	if frames < 1 || frames > 9 || len(mp4) == 0 || len(mp4) > int(streammedia.WindowsDirectFixtureMaxOutputBytes) {
		t.Fatal("HTTP decode fixture outside bounds")
	}
	cmd := exec.CommandContext(ctx, tools.FFmpeg, "-hide_banner", "-loglevel", "error", "-nostdin", "-threads", "2", "-filter_threads", "1", "-protocol_whitelist", "pipe", "-format_whitelist", "mov,mp4,m4a,3gp,3g2,mj2", "-f", "mov", "-i", "pipe:0", "-map", "0:v:0", "-an", "-sn", "-dn", "-vf", "scale=in_color_matrix=bt709:in_range=tv:out_range=pc,format=rgb24", "-pix_fmt", "rgb24", "-fps_mode", "passthrough", "-threads", "1", "-f", "rawvideo", "pipe:1")
	cmd.Stdin = bytes.NewReader(mp4)
	cmd.WaitDelay = 2 * time.Second
	var stderr winBoundedFixture
	cmd.Stderr = &stderr
	rd, e := cmd.StdoutPipe()
	must(t, e)
	must(t, cmd.Start())
	waited := false
	defer func() {
		if !waited {
			rd.Close()
			_ = cmd.Process.Kill()
			_ = cmd.Wait()
		}
	}()
	frame := make([]byte, 1280*720*3)
	for f := 0; f < frames; f++ {
		_, e = io.ReadFull(rd, frame)
		must(t, e)
		visit(f, frame)
	}
	var extra [1]byte
	n, e := rd.Read(extra[:])
	if n != 0 || e != io.EOF {
		t.Fatal("HTTP output contains unexpected decoded footage", n, e)
	}
	e = cmd.Wait()
	waited = true
	must(t, e)
	if stderr.Len() != 0 {
		t.Fatal("HTTP frame decoder reported an error")
	}
}

// Analytic color and geometry oracle: no CUT LUT evaluator, transform
// mapper, or expected framebuffer from the production implementation.
func winEffectsHTTPOracle(t *testing.T, ctx context.Context, tools mediaTools, source, result []byte, animated bool, intensity int) {
	t.Helper()
	colors := [9][2][3]int{}
	diff := func(a, b int) int {
		if a > b {
			return a - b
		}
		return b - a
	}
	sample := func(b []byte, x, k int) int { return int(b[(360*1280+x)*3+k]) }
	winEffectsHTTPFrames(t, ctx, tools, source, 9, func(f int, b []byte) {
		for region, x := range []int{400, 880} {
			nominal := ((32+14*f+12*region-16)*255 + 109) / 219
			for k := 0; k < 3; k++ {
				v := sample(b, x, k)
				colors[f][region][k] = v
				if diff(v, nominal) > 5 {
					t.Fatalf("source marker ordinal %d region %d channel %d differs", f, region, k)
				}
			}
		}
	})
	winEffectsHTTPFrames(t, ctx, tools, result, 5, func(f int, b []byte) {
		left, right := 0, 1280
		samples := []int{24, 160, 400, 800, 1000, 1256}
		if animated {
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
				if v := sample(b, x, k); diff(v, want) > 5 {
					t.Fatalf("HTTP actual edit mismatch frame=%d x=%d ch=%d got=%d want=%d cropMotion=%t intensity=%d", f, x, k, v, want, animated, intensity)
				}
			}
		}
	})
}
func TestWindowsNativeProtectedEffectsHostHTTP720p30(t *testing.T) {
	if testing.Short() {
		t.Skip("actual Windows protected effects HTTP lane")
	}
	tools := mediaTools{FFmpeg: os.Getenv("CUT_TEST_FFMPEG"), FFprobe: os.Getenv("CUT_TEST_FFPROBE")}
	if !filepath.IsAbs(tools.FFmpeg) || !filepath.IsAbs(tools.FFprobe) {
		t.Skip("qualified absolute media tools required")
	}
	r, oldPath := windowsHighFixture(t, tools)
	r.login(t)
	// Native storage alone and old trim hosts must not accept the same LUT route.
	const importPath = "/api/high/lut/import"
	cube := []byte("LUT_1D_SIZE 2\n1 0 0\n0 1 1\n")
	headers := map[string]string{"Content-Type": "application/octet-stream", "X-CUT-LUT-Format": "cube", "X-CUT-LUT-Bits": "0"}
	r.call(t, "POST", importPath, cube, r.s.URL, headers, 409)
	r.h.High.close()
	var e error
	r.h.High, e = newWindowsDirectHighWorkspaceForTests(oldPath, tools)
	must(t, e)
	r.call(t, "POST", importPath, cube, r.s.URL, headers, 409)
	r.h.High.close()
	root := filepath.Join(filepath.Dir(oldPath), "effects-profile")
	if old, e := newWindowsEffectsWorkspaceForTests(oldPath, tools); e == nil {
		old.close()
		t.Fatal("effects constructor accepted trim collection")
	}
	r.h.High, e = newWindowsEffectsWorkspaceForTests(root, tools)
	must(t, e)
	host := r.h.High
	x := host.nativeDirect.(*windowsEffectsHost)
	r0 := r.state(t)
	reached, stop := make(chan struct{}), make(chan struct{})
	defer close(stop)
	x.beforePublish = func(ctx context.Context, req string) error {
		if req != winRequestID(702) {
			return nil
		}
		close(reached)
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-stop:
			return errors.New("test closed")
		}
	}
	anon := *r
	anon.c = &http.Client{Timeout: 30 * time.Second}
	rate := tm(30, 1)
	var s highState
	must(t, json.Unmarshal(nativeHighPost(t, r, "/api/high/new", map[string]any{"workspaceId": "", "revisionId": "", "title": "Protected effects HTTP", "output": timeline2.Output{Width: 1280, Height: 720, FrameRate: rate, SampleRate: 48000, Color: "bt709", BitDepth: 8}, "duration": tm(1, 6)}, 200), &s))
	if !s.Capabilities["lutEditing"] || s.Capabilities["render"] || s.Capabilities["programPreview"] {
		t.Fatal("internal effects capability boundary")
	}
	wid := s.WorkspaceID
	scope := func(req string) map[string]any {
		return map[string]any{"workspaceId": wid, "revisionId": s.RevisionID, "requestId": req}
	}
	startPin := func(req string) map[string]any {
		m := scope(req)
		m["captionRevisionId"] = s.Caption.CaptionRevisionID
		return m
	}
	pinHeaders := func() map[string]string {
		return map[string]string{"Content-Type": "application/octet-stream", "X-CUT-LUT-Format": "cube", "X-CUT-LUT-Bits": "0", "X-CUT-Workspace": wid, "X-CUT-Revision": s.RevisionID}
	}
	// All upload operations follow authenticated native ingress; the tools
	// consume/produce only bounded synthetic bytes, not user filesystem paths.
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, tools.FFmpeg, "-hide_banner", "-loglevel", "error", "-nostdin", "-f", "lavfi", "-i", "nullsrc=s=1280x720:r=30,geq=lum='32+14*N+12*gte(X,640)':cb=128:cr=128", "-frames:v", "9", "-vf", "setsar=1,format=yuv420p", "-c:v", "libx264", "-qp", "0", "-preset", "ultrafast", "-threads", "2", "-bf", "0", "-pix_fmt", "yuv420p", "-x264-params", "colorprim=bt709:transfer=bt709:colormatrix=bt709:range=tv", "-color_range", "tv", "-color_primaries", "bt709", "-color_trc", "bt709", "-colorspace", "bt709", "-video_track_timescale", "30000", "-movflags", "+frag_keyframe+delay_moov+default_base_moof", "-f", "mp4", "pipe:1")
	var fixture winBoundedFixture
	cmd.Stdout = &fixture
	must(t, cmd.Run())
	src := fixture.Bytes()
	req := winRequestID(700)
	m := scope(req)
	m["kind"] = "video"
	m["label"] = "2-bar marker source"
	m["bytes"] = len(src)
	var imp highImportView
	must(t, json.Unmarshal(nativeHighPost(t, r, "/api/high/import/start", m, 200), &imp))
	r.call(t, "POST", "/api/high/import/chunk/"+imp.ID, src, r.s.URL, map[string]string{"Content-Type": "application/octet-stream", "X-CUT-Offset": "0"}, 200)
	nativeHighPost(t, r, "/api/high/import/finish", scope(req), 200)
	winWaitNative(t, r, req, false)
	s = nativeHighState(t, r)
	if len(s.SourceViews) != 1 || !s.SourceViews[0].Available || s.SourceViews[0].SHA256 != digestBytes(src) {
		t.Fatal("protected source identity")
	}
	aid := s.SourceViews[0].AssetID
	host.mu.Lock()
	p := host.active.native.(*windowsHighProject)
	host.mu.Unlock()
	beforeLUT, e := p.Usage()
	must(t, e)
	anon.call(t, "POST", importPath, cube, r.s.URL, pinHeaders(), 401)
	r.call(t, "POST", importPath, cube, "https://wrong.invalid", pinHeaders(), 403)
	stale := pinHeaders()
	stale["X-CUT-Revision"] = winRequestID(777)
	r.call(t, "POST", importPath, cube, r.s.URL, stale, 409)
	r.call(t, "POST", importPath+"?path=C:/forbidden.cube", cube, r.s.URL, pinHeaders(), 400)
	r.call(t, "POST", importPath, []byte("C:/not-a-LUT.cube"), r.s.URL, pinHeaders(), 400)
	r.call(t, "POST", importPath, make([]byte, streammedia.WindowsEffectsFixtureMaxLUTBytes+1), r.s.URL, pinHeaders(), 400)
	r.call(t, "POST", importPath, []byte("LUT_3D_SIZE 2\n0 0 0\n1 0 0\n0 1 0\n1 1 0\n0 0 1\n1 0 1\n0 1 1\n1 1 1\n"), r.s.URL, pinHeaders(), 400)
	_, receipt := r.call(t, "POST", importPath, cube, r.s.URL, pinHeaders(), 200)
	var ref timeline2.LUTEdit
	must(t, json.Unmarshal(receipt, &ref))
	if ref.IntensityPermille != 1000 || ref.SourceSHA256 != digestBytes(cube) || ref.Format != "cube" {
		t.Fatal("selected LUT receipt")
	}
	_, again := r.call(t, "POST", importPath, cube, r.s.URL, pinHeaders(), 200)
	if !bytes.Equal(again, receipt) {
		t.Fatal("duplicate LUT import changed receipt")
	}
	r.call(t, "POST", importPath, []byte("LUT_1D_SIZE 2\n0 0 0\n1 1 1\n"), r.s.URL, pinHeaders(), 409)
	used, e := p.Usage()
	must(t, e)
	fsel, e := p.readEffectsSelection(&ref)
	must(t, e)
	if used-beforeLUT != int64(len(fsel.receipt)) || !bytes.Equal(fsel.cube, cube) {
		fsel.close()
		t.Fatal("LUT receipt/original budget")
	}
	fsel.close()
	edit := func(c timeline2.Command, code int) {
		b := nativeHighPost(t, r, "/api/high/edit", map[string]any{"workspaceId": wid, "revisionId": s.RevisionID, "command": c}, code)
		if code == 200 {
			must(t, json.Unmarshal(b, &s))
		}
	}
	vid, cid := winRequestID(710), winRequestID(711)
	edit(timeline2.Command{Op: "add-track", TrackID: vid, Kind: "video", Name: "LUT and movement"}, 200)
	neutral := timeline2.NeutralVideoEdit()
	cl := timeline2.Clip{ID: cid, AssetID: aid, At: tm(0, 1), Start: tm(1, 15), End: tm(7, 30), Speed: tm(1, 1), Enabled: true, Video: &neutral}
	edit(timeline2.Command{Op: "insert-clip", TrackID: vid, Clip: &cl}, 200)
	if s.Capabilities["render"] {
		t.Fatal("neutral clip silently treated as effects")
	}
	grade := neutral
	badRef := ref
	badRef.TransformSHA256 = strings.Repeat("a", 64)
	grade.LUT = &badRef
	prior := s.RevisionID
	edit(timeline2.Command{Op: "set-video", ClipID: cid, Video: &grade}, 409)
	if nativeHighState(t, r).RevisionID != prior {
		t.Fatal("unselected transform edit committed")
	}
	amount := ref
	amount.IntensityPermille = 750
	grade.LUT = &amount
	grade.Crop = &timeline2.CropEdit{LeftPPM: 250000, RightPPM: 250000}
	edit(timeline2.Command{Op: "set-video", ClipID: cid, Video: &grade}, 200)
	left, right := timeline2.NeutralMotionPose(), timeline2.NeutralMotionPose()
	left.OffsetXPPM = -125000
	right.OffsetXPPM = 125000
	motion := timeline2.MotionTrack{Keys: []timeline2.MotionKey{{At: tm(0, 1), Curve: "linear", MotionPose: left}, {At: tm(2, 15), Curve: "hold", MotionPose: right}}}
	edit(timeline2.Command{Op: "set-motion", ClipID: cid, Motion: &motion}, 200)
	if !s.Capabilities["render"] || s.RenderProfile != streammedia.WindowsEffectsFixtureProfile {
		t.Fatal("supported effects not render-ready", s.CaptionRenderReason)
	}
	start := "/api/high/render/start"
	nativeHighPost(t, r, start, scope(winRequestID(701)), 409)
	stalePin := startPin(winRequestID(701))
	stalePin["captionRevisionId"] = winRequestID(777)
	nativeHighPost(t, r, start, stalePin, 409)
	nativeHighPost(t, r, start, startPin(winRequestID(701)), 200)
	first := winWaitNative(t, r, winRequestID(701), true)
	get := func(v *highExportView, want timeline2.LUTEdit, animated bool) []byte {
		t.Helper()
		if v == nil || v.RenderProfile != streammedia.WindowsEffectsFixtureProfile || v.Frames != 5 || v.Width != 1280 || v.Height != 720 || v.Rate != rate || !reflect.DeepEqual(v.LUTs, []timeline2.LUTEdit{want}) {
			t.Fatal("effect HTTP receipt")
		}
		anon.call(t, "GET", v.DownloadURL, nil, "", nil, 401)
		h, b := r.call(t, "GET", v.DownloadURL, nil, "", nil, 200)
		if int64(len(b)) != v.Bytes || digestBytes(b) != v.SHA256 || h.Get("X-CUT-Output-SHA256") != v.SHA256 || h.Get("X-CUT-Revision") != s.RevisionID {
			t.Fatal("HTTP downloaded evidence")
		}
		_, part := r.call(t, "GET", v.DownloadURL, nil, "", map[string]string{"Range": "bytes=3-18"}, 206)
		if !bytes.Equal(part, b[3:19]) {
			t.Fatal("protected range differs")
		}
		winEffectsHTTPOracle(t, ctx, tools, src, b, animated, want.IntensityPermille)
		return b
	}
	firstBytes := get(first.Export, amount, true)
	host.mu.Lock()
	old := x.last
	host.mu.Unlock()
	// Same-scope cancellation must retire only unfinished work. Test reaches
	// the actual completed renderer before canceling, not a timing guess.
	nativeHighPost(t, r, start, startPin(winRequestID(702)), 200)
	select {
	case <-reached:
	case <-time.After(90 * time.Second):
		t.Fatal("effects candidate did not reach protected publish barrier")
	}
	r.call(t, "POST", importPath, cube, r.s.URL, pinHeaders(), 409)
	nativeHighPost(t, r, "/api/high/render/cancel", scope(winRequestID(702)), 200)
	until := time.Now().Add(20 * time.Second)
	for {
		j := winDirectJobs(t, r)
		if j.Render != nil && j.Render.RequestID == winRequestID(702) && j.Render.State != "rendering" {
			if j.Render.State != "cancelled" || j.Render.Receipt != nil || j.Export == nil || j.Export.DownloadURL != first.Export.DownloadURL {
				t.Fatal("cancelled effects replaced current output")
			}
			break
		}
		if time.Now().After(until) {
			t.Fatal("effects cancellation timed out")
		}
		time.Sleep(50 * time.Millisecond)
	}
	_, unchanged := r.call(t, "GET", first.Export.DownloadURL, nil, "", nil, 200)
	if !bytes.Equal(unchanged, firstBytes) {
		t.Fatal("cancelled job changed committed bytes")
	}
	// Distinct exact revision: 100% full-frame LUT. This must retire old
	// export token and still retain its protected bytes and typed receipt.
	stalePin = startPin(winRequestID(704))
	changed := neutral
	changed.LUT = &ref
	edit(timeline2.Command{Op: "set-video", ClipID: cid, Video: &changed}, 200)
	r.call(t, "GET", first.Export.DownloadURL, nil, "", nil, 404)
	nativeHighPost(t, r, start, stalePin, 409)
	nativeHighPost(t, r, start, startPin(winRequestID(703)), 200)
	second := winWaitNative(t, r, winRequestID(703), true)
	secondBytes := get(second.Export, ref, false)
	if bytes.Equal(secondBytes, firstBytes) {
		t.Fatal("changing LUT strength and geometry did not change media")
	}
	exports, e := p.proj.OpenChild("exports")
	must(t, e)
	defer exports.Close()
	firstDir, e := exports.OpenVerifiedMediaExport(ctx, old.id, old.media, old.receipt)
	must(t, e)
	oldRead, e := firstDir.OpenCommittedDirectDownload(ctx, old.id, old.media, old.receipt)
	must(t, e)
	saved, e := io.ReadAll(oldRead)
	must(t, e)
	must(t, oldRead.Close())
	must(t, firstDir.Close())
	if !bytes.Equal(saved, firstBytes) {
		t.Fatal("previous export overwritten")
	}
	// Caption-only change, independent of main journal revision, must not
	// disclose an old winning token, and must never silently omit the cue.
	b, e := os.ReadFile("../captions/stylev2/testdata/styled-track.json")
	must(t, e)
	track, e := stylev2.Decode(b, tm(2, 1))
	must(t, e)
	cue := track.Cues[0]
	cue.Start = tm(0, 1)
	cue.End = tm(1, 10)
	oldRev := s.RevisionID
	nativeHighPost(t, r, "/api/high/captions/edit", map[string]any{"workspaceId": wid, "revisionId": s.RevisionID, "captionRevisionId": s.Caption.CaptionRevisionID, "op": "add", "cueId": cue.ID, "value": cue}, 200)
	s = nativeHighState(t, r)
	if s.RevisionID != oldRev || s.Caption.Cues != 1 || s.Capabilities["render"] {
		t.Fatal("caption scope not respected")
	}
	r.call(t, "GET", second.Export.DownloadURL, nil, "", nil, 404)
	nativeHighPost(t, r, start, startPin(winRequestID(705)), 409)
	nativeHighPost(t, r, "/api/high/captions/undo", map[string]any{"workspaceId": wid, "revisionId": s.RevisionID, "captionRevisionId": s.Caption.CaptionRevisionID}, 200)
	s = nativeHighState(t, r)
	if !s.Capabilities["render"] || s.Caption.Cues != 0 {
		t.Fatal("restored empty scope not admitted")
	}
	// A fresh empty-caption revision can publish, then switching projects
	// must retire its live token even when the original project is reopened.
	nativeHighPost(t, r, start, startPin(winRequestID(706)), 200)
	third := winWaitNative(t, r, winRequestID(706), true)
	r.call(t, "GET", third.Export.DownloadURL, nil, "", nil, 200)
	var other highState
	must(t, json.Unmarshal(nativeHighPost(t, r, "/api/high/new", map[string]any{"workspaceId": wid, "revisionId": s.RevisionID, "title": "Separate effects project", "output": timeline2.Output{Width: 1280, Height: 720, FrameRate: rate, SampleRate: 48000, Color: "bt709", BitDepth: 8}, "duration": tm(1, 6)}, 200), &other))
	r.call(t, "GET", third.Export.DownloadURL, nil, "", nil, 404)
	r.call(t, "POST", importPath, cube, r.s.URL, pinHeaders(), 409)
	nativeHighPost(t, r, "/api/high/open", map[string]any{"workspaceId": other.WorkspaceID, "revisionId": other.RevisionID, "targetWorkspaceId": wid}, 200)
	s = nativeHighState(t, r)
	r.call(t, "GET", third.Export.DownloadURL, nil, "", nil, 404)

	// Reopen by actual project route and independently verify chosen LUT
	// remains saved. Verify original preservation and no private leftovers.
	nativeHighPost(t, r, "/api/high/reopen", map[string]any{"workspaceId": wid}, 200)
	s = nativeHighState(t, r)
	if !s.Capabilities["render"] || s.Document.Tracks[0].Clips[0].Video.LUT == nil || *s.Document.Tracks[0].Clips[0].Video.LUT != ref {
		t.Fatal("persisted effects state lost")
	}
	asset, e := p.assets.OpenChild(aid)
	must(t, e)
	defer asset.Close()
	f, _, e := asset.OpenRegular("original.mp4", int64(len(src)))
	must(t, e)
	original, e := io.ReadAll(f)
	must(t, e)
	must(t, f.Close())
	if !bytes.Equal(original, src) {
		t.Fatal("selected original mutated")
	}
	jobs, e := p.proj.OpenChild("jobs")
	must(t, e)
	defer jobs.Close()
	for _, d := range []*timeline2.WindowsHighStorage{jobs, exports} {
		stages, e := d.MediaStages(32)
		must(t, e)
		if len(stages) != 0 {
			t.Fatal("unfinished native stage")
		}
	}
	// Restart the internal collection without an upload. Source and LUT
	// receipts persist, but no former download URL is resurrected.
	must(t, jobs.Close())
	must(t, exports.Close())
	must(t, asset.Close())
	host.close()
	r.h.High, e = newWindowsEffectsWorkspaceForTests(root, tools)
	must(t, e)
	nativeHighPost(t, r, "/api/high/open", map[string]any{"workspaceId": "", "revisionId": "", "targetWorkspaceId": wid}, 200)
	s = nativeHighState(t, r)
	if !s.Capabilities["render"] || s.RenderProfile != streammedia.WindowsEffectsFixtureProfile || s.Document.Tracks[0].Clips[0].Video.LUT == nil || *s.Document.Tracks[0].Clips[0].Video.LUT != ref {
		t.Fatal("protected LUT did not survive host restart")
	}
	if winDirectJobs(t, r).Export != nil {
		t.Fatal("old token resurrected after restart")
	}
	r.call(t, "GET", third.Export.DownloadURL, nil, "", nil, 404)
	if !reflect.DeepEqual(r0, r.state(t)) {
		t.Fatal("ordinary R0 state changed")
	}
	t.Log("actual authenticated protected effects HTTP: 2 x 5-frame 720p30 downloads, 180 independent RGB channel samples, changed grade/crop/motion revisions, original and previous output retained, pinned LUT selection, cancellation, caption/workspace/token isolation and host restart")
}
