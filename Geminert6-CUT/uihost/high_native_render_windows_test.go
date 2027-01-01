//go:build windows && (amd64 || arm64) && go1.25

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/geminert6-art/cut/captions/stylev2"
	"github.com/geminert6-art/cut/streammedia"
	"github.com/geminert6-art/cut/timeline2"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type winBoundedFixture struct{ bytes.Buffer }

func (w *winBoundedFixture) Write(b []byte) (int, error) {
	if int64(len(b)) > streammedia.WindowsDirectFixtureMaxSourceBytes-int64(w.Len()) {
		return 0, errors.New("synthetic source exceeded bound")
	}
	return w.Buffer.Write(b)
}

type winHostJobs struct {
	Import *highImportView
	Render *highRenderView
	Export *highExportView
}

func winDirectJobs(t *testing.T, r *running) winHostJobs {
	t.Helper()
	_, b := r.call(t, "GET", "/api/high/jobs/current", nil, "", nil, 200)
	var j winHostJobs
	must(t, json.Unmarshal(b, &j))
	return j
}
func winWaitNative(t *testing.T, r *running, req string, render bool) winHostJobs {
	t.Helper()
	end := time.Now().Add(3 * time.Minute)
	for {
		j := winDirectJobs(t, r)
		if !render && j.Import != nil && j.Import.RequestID == req && j.Import.State != "verifying" {
			if j.Import.State != "done" {
				t.Fatalf("native import: %s", j.Import.State)
			}
			return j
		}
		if render && j.Render != nil && j.Render.RequestID == req && j.Render.State != "rendering" {
			if j.Render.State != "done" || j.Render.Receipt == nil || j.Export == nil {
				t.Fatalf("protected host render: state=%s error=%s", j.Render.State, j.Render.Error)
			}
			return j
		}
		if time.Now().After(end) {
			t.Fatal("native HTTP job timed out")
		}
		time.Sleep(60 * time.Millisecond)
	}
}
func winRequestID(n int) string { return fmt.Sprintf("52912345-1234-4678-9abc-%012d", n) }

// Decode the actual HTTP response bytes, not a path to the candidate or its
// receipt. The fixture is fragmented MP4; piped decoding takes no file path,
// has bounded stdout and does not truncate the expected frame count.
func winHTTPMarkers(t *testing.T, ctx context.Context, tools mediaTools, mp4 []byte, frames int) []byte {
	t.Helper()
	cmd := exec.CommandContext(ctx, tools.FFmpeg, "-hide_banner", "-loglevel", "error", "-nostdin", "-threads", "2", "-filter_threads", "1", "-protocol_whitelist", "pipe", "-format_whitelist", "mov,mp4,m4a,3gp,3g2,mj2", "-f", "mov", "-i", "pipe:0", "-map", "0:v:0", "-an", "-sn", "-dn", "-vf", "scale=16:9:flags=area", "-pix_fmt", "rgb24", "-fps_mode", "passthrough", "-threads", "1", "-f", "rawvideo", "pipe:1")
	cmd.Stdin = bytes.NewReader(mp4)
	var markers winBoundedFixture
	cmd.Stdout = &markers
	must(t, cmd.Run())
	if markers.Len() != frames*16*9*3 {
		t.Fatalf("HTTP marker decode: expected %d frames, got %d bytes", frames, markers.Len())
	}
	return markers.Bytes()
}

func winCompareHTTPMarkers(t *testing.T, ctx context.Context, tools mediaTools, src, mp4 []byte) {
	t.Helper()
	const size = 16 * 9 * 3
	expected := winHTTPMarkers(t, ctx, tools, src, 12)
	actual := winHTTPMarkers(t, ctx, tools, mp4, 6)
	for frame := 0; frame < 6; frame++ {
		b := actual[frame*size : (frame+1)*size]
		best, other, ordinal := 1<<30, 1<<30, -1
		for n := 0; n < 12; n++ {
			diff := 0
			for i, p := range b {
				d := int(p) - int(expected[n*size+i])
				if d < 0 {
					d = -d
				}
				diff += d
			}
			if diff < best {
				other, best, ordinal = best, diff, n
			} else if diff < other {
				other = diff
			}
		}
		if ordinal != frame+3 || other-best < size*8 {
			t.Fatalf("HTTP frame %d not uniquely source ordinal %d: closest=%d, errors=%d/%d", frame, frame+3, ordinal, best, other)
		}
	}
}

// Real HTTP calls from the launcher host boundary. Controlled synthetic
// media only; no public launcher flag, hardware or consumer install claim.
func TestWindowsHighNativeDirectHostHTTP720p30(t *testing.T) {
	if testing.Short() {
		t.Skip("actual Windows protected native host integration")
	}
	tools := mediaTools{FFmpeg: os.Getenv("CUT_TEST_FFMPEG"), FFprobe: os.Getenv("CUT_TEST_FFPROBE")}
	if !filepath.IsAbs(tools.FFmpeg) || !filepath.IsAbs(tools.FFprobe) {
		t.Skip("explicit installed native tools required")
	}
	r, path := windowsHighFixture(t, tools)
	if _, e := newHighWorkspace(path, tools); e == nil {
		t.Fatal("ordinary Windows launcher unexpectedly enabled")
	}
	r.login(t)
	nativeHighPost(t, r, "/api/high/render/start", map[string]any{}, 409)
	r.h.High.close()
	var e error
	r.h.High, e = newWindowsDirectHighWorkspaceForTests(path, tools)
	must(t, e)
	reached := make(chan struct{})
	unblock := make(chan struct{})
	defer close(unblock)
	r.h.High.nativeDirect.(*windowsDirectHost).beforePublish = func(ctx context.Context, id string) error {
		if id != winRequestID(60) {
			return nil
		}
		close(reached)
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-unblock:
			return errors.New("test closed")
		}
	}
	anonymous := *r
	anonymous.c = &http.Client{Timeout: 15 * time.Second}
	anonymous.call(t, "GET", "/api/high/state", nil, "", nil, 401)
	r0 := r.state(t)
	rate := timeline2.Time{Numerator: 30, Denominator: 1}
	dur := timeline2.Time{Numerator: 1, Denominator: 5} // six frames
	output := timeline2.Output{Width: 1280, Height: 720, FrameRate: rate, SampleRate: 48000, Color: "bt709", BitDepth: 8}
	var s highState
	must(t, json.Unmarshal(nativeHighPost(t, r, "/api/high/new", map[string]any{"workspaceId": "", "revisionId": "", "title": "Protected host trim", "output": output, "duration": dur}, 200), &s))
	if s.Capabilities["render"] {
		t.Fatal("empty project admitted")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	// Small, deterministic 12 distinct gray source frames, stdout-only.
	cmd := exec.CommandContext(ctx, tools.FFmpeg, "-hide_banner", "-loglevel", "error", "-nostdin", "-f", "lavfi", "-i", "nullsrc=s=1280x720:r=30,geq=lum=16+18*N:cb=128:cr=128", "-frames:v", "12", "-vf", "setsar=1,format=yuv420p", "-c:v", "libx264", "-preset", "ultrafast", "-threads", "2", "-bf", "0", "-pix_fmt", "yuv420p", "-x264-params", "colorprim=bt709:transfer=bt709:colormatrix=bt709:range=tv", "-color_range", "tv", "-color_primaries", "bt709", "-color_trc", "bt709", "-colorspace", "bt709", "-video_track_timescale", "30000", "-movflags", "+frag_keyframe+delay_moov+default_base_moof", "-f", "mp4", "pipe:1")
	var fixture winBoundedFixture
	cmd.Stdout = &fixture
	must(t, cmd.Run())
	src := fixture.Bytes()
	if len(src) == 0 || len(src) > int(streammedia.WindowsDirectFixtureMaxSourceBytes) {
		t.Fatal("synthetic source outside fixture budget")
	}
	wid := s.WorkspaceID
	request := winRequestID(1)
	args := map[string]any{"workspaceId": wid, "revisionId": s.RevisionID, "requestId": request, "kind": "video", "label": "Gray ramp", "bytes": len(src)}
	var imp highImportView
	must(t, json.Unmarshal(nativeHighPost(t, r, "/api/high/import/start", args, 200), &imp))
	scope := func(req string) map[string]any {
		return map[string]any{"workspaceId": wid, "revisionId": s.RevisionID, "requestId": req}
	}
	r.call(t, "POST", "/api/high/import/chunk/"+imp.ID, src, r.s.URL, map[string]string{"Content-Type": "application/octet-stream", "X-CUT-Offset": "0"}, 200)
	nativeHighPost(t, r, "/api/high/import/finish", scope(request), 200)
	winWaitNative(t, r, request, false)
	s = nativeHighState(t, r)
	if len(s.SourceViews) != 1 || s.SourceViews[0].SHA256 != digestBytes(src) || !s.SourceViews[0].Available {
		t.Fatal("selected original identity")
	}
	edit := func(c timeline2.Command) {
		var n highState
		must(t, json.Unmarshal(nativeHighPost(t, r, "/api/high/edit", map[string]any{"workspaceId": wid, "revisionId": s.RevisionID, "command": c}, 200), &n))
		s = n
	}
	vid := winRequestID(2)
	edit(timeline2.Command{Op: "add-track", TrackID: vid, Kind: "video", Name: "Protected video"})
	neutral := timeline2.NeutralVideoEdit()
	cl := timeline2.Clip{ID: winRequestID(3), AssetID: s.SourceViews[0].AssetID, At: tm(0, 1), Start: tm(1, 10), End: tm(3, 10), Speed: tm(1, 1), Enabled: true, Video: &neutral}
	edit(timeline2.Command{Op: "insert-clip", TrackID: vid, Clip: &cl})
	if !s.Capabilities["render"] || s.RenderProfile != streammedia.WindowsDirectFixtureProfile || s.Capabilities["programPreview"] || s.Capabilities["renderReview"] {
		t.Fatalf("incorrect native scope: %+v %s", s.Capabilities, s.CaptionRenderReason)
	}
	originalTimeline := append([]byte(nil), s.Head.Timeline...)
	addPin := func(req string) map[string]any {
		m := scope(req)
		m["captionRevisionId"] = s.Caption.CaptionRevisionID
		return m
	}
	start := "/api/high/render/start"
	cancelPath := "/api/high/render/cancel"
	checkCancel := func(args map[string]any, wantID string, expected *highExportView, retired *highExportView) {
		t.Helper()
		b := nativeHighPost(t, r, cancelPath, args, 200)
		var got highRenderView
		must(t, json.Unmarshal(b, &got))
		if got.ID != wantID || got.State != "done" || (got.Receipt == nil) != (expected == nil) || (expected != nil && got.Receipt.DownloadURL != expected.DownloadURL) {
			t.Fatal("completed protected cancellation was not idempotent and current", got.State, got.ID, got.Receipt != nil)
		}
		if retired != nil && (bytes.Contains(b, []byte(retired.DownloadURL)) || bytes.Contains(b, []byte(retired.SHA256))) {
			t.Fatal("stale protected receipt disclosed by cancel")
		}
	}
	nativeHighPost(t, r, start, scope(winRequestID(10)), 409) // no caption pin
	stale := addPin(winRequestID(10))
	stale["revisionId"] = winRequestID(91)
	nativeHighPost(t, r, start, stale, 409)
	stale = addPin(winRequestID(10))
	stale["captionRevisionId"] = winRequestID(92)
	nativeHighPost(t, r, start, stale, 409)
	data, e := json.Marshal(addPin(winRequestID(10)))
	must(t, e)
	r.call(t, "POST", start, data, "https://wrong.invalid", nil, 403)
	anonymous.call(t, "POST", start, data, r.s.URL, nil, 401)
	nativeHighPost(t, r, "/api/high/render/cancel", scope(winRequestID(11)), 200)
	var canceled highRenderView
	must(t, json.Unmarshal(nativeHighPost(t, r, start, addPin(winRequestID(11)), 200), &canceled))
	if canceled.State != "cancelled" {
		t.Fatal("precancelled request executed")
	}
	req := winRequestID(12)
	var begun highRenderView
	must(t, json.Unmarshal(nativeHighPost(t, r, start, addPin(req), 200), &begun))
	j := winWaitNative(t, r, req, true)
	out := j.Export
	if begun.ID != j.Render.ID || out.Frames != 6 || out.Audio || out.PresentedSamples != 0 || out.Width != 1280 || out.Height != 720 || out.Rate != rate || out.RenderProfile != streammedia.WindowsDirectFixtureProfile || out.CaptionTrackSHA256 != s.Caption.TrackSHA256 || out.RevisionID != s.RevisionID || out.WorkspaceID != wid {
		t.Fatal("native HTTP proof fields differ")
	}
	var duplicate highRenderView
	must(t, json.Unmarshal(nativeHighPost(t, r, start, addPin(req), 200), &duplicate))
	if duplicate.ID != j.Render.ID || duplicate.State != "done" || duplicate.Receipt.DownloadURL != out.DownloadURL {
		t.Fatal("one request did not map to one result")
	}
	checkCancel(scope(req), begun.ID, out, nil) // completed current receipt remains idempotent
	h, mp4 := r.call(t, "GET", out.DownloadURL, nil, "", nil, 200)
	if digestBytes(mp4) != out.SHA256 || int64(len(mp4)) != out.Bytes || len(mp4) < 40 || h.Get("Content-Type") != "video/mp4" || h.Get("X-CUT-Caption-SHA256") != s.Caption.TrackSHA256 || h.Get("X-CUT-Revision") != s.RevisionID || h.Get("X-CUT-Output-SHA256") != out.SHA256 {
		t.Fatal("wrong native download bytes, scope or content type")
	}
	markerCtx, stopMarkers := context.WithTimeout(context.Background(), 30*time.Second)
	defer stopMarkers()
	winCompareHTTPMarkers(t, markerCtx, tools, src, mp4)
	stopMarkers()
	hh, b := r.call(t, "HEAD", out.DownloadURL, nil, "", nil, 200)
	if len(b) != 0 || hh.Get("Content-Length") != fmt.Sprint(len(mp4)) {
		t.Fatal("native HEAD")
	}
	hdr, b := r.call(t, "GET", out.DownloadURL, nil, "", map[string]string{"Range": "bytes=2-32"}, 206)
	if !bytes.Equal(b, mp4[2:33]) || hdr.Get("Content-Range") != fmt.Sprintf("bytes 2-32/%d", len(mp4)) {
		t.Fatal("protected range")
	}
	anonymous.call(t, "GET", out.DownloadURL, nil, "", nil, 401)
	r.call(t, "GET", out.DownloadURL, nil, "", map[string]string{"Range": "bytes=2-3,6-8"}, 416)
	r.call(t, "GET", out.DownloadURL, nil, "", map[string]string{"Range": fmt.Sprintf("bytes=%d-", len(mp4)+1)}, 416)
	r.call(t, "GET", out.DownloadURL, nil, "", map[string]string{"Sec-Fetch-Site": "cross-site"}, 403)
	queryResp, e := r.c.Get(r.s.URL + out.DownloadURL + "?sha256=" + out.SHA256)
	must(t, e)
	queryResp.Body.Close()
	if queryResp.StatusCode != 400 && queryResp.StatusCode != 404 {
		t.Fatal("unqualified native inline review was not refused", queryResp.StatusCode)
	}
	wrong, e := token()
	must(t, e)
	r.call(t, "GET", "/high/exports/"+wrong, nil, "", nil, 404)
	host := r.h.High
	host.mu.Lock()
	old := host.nativeDirect.(*windowsDirectHost).last
	if !bytes.Contains(old.receipt, []byte(`"sourceFirstFrame":3`)) || !bytes.Contains(old.receipt, []byte(`"sourceEndFrame":9`)) || !bytes.Contains(old.receipt, []byte(out.SHA256)) {
		host.mu.Unlock()
		t.Fatal("commit receipt did not bind original frame ordinals")
	}
	host.mu.Unlock()
	nativeHighPost(t, r, "/api/high/render/cancel", scope(winRequestID(13)), 200)
	r.call(t, "GET", out.DownloadURL, nil, "", nil, 200) // unsuccessful job keeps the previous result
	// An active cancellation is acknowledged before publication even when
	// the candidate was fully encoded and verified. Drive the real HTTP
	// cancel entry, then confirm all private staging was cleaned and the
	// *previous* token is unchanged. Do not time a race against FFmpeg.
	nativeHighPost(t, r, start, addPin(winRequestID(60)), 200)
	select {
	case <-reached:
	case <-time.After(150 * time.Second):
		t.Fatal("candidate failed to reach prepublication boundary")
	}
	sBusy := nativeHighState(t, r)
	if sBusy.Capabilities["edit"] || sBusy.Capabilities["render"] {
		t.Fatal("live job allowed concurrent editing or render")
	}
	nativeHighPost(t, r, "/api/high/render/cancel", scope(winRequestID(60)), 200)
	until := time.Now().Add(20 * time.Second)
	for {
		j := winDirectJobs(t, r)
		if j.Render != nil && j.Render.RequestID == winRequestID(60) && j.Render.State != "rendering" {
			if j.Render.State != "cancelled" || j.Render.Receipt != nil || j.Export == nil || j.Export.DownloadURL != out.DownloadURL {
				t.Fatal("cancelled native candidate replaced prior publication")
			}
			break
		}
		if time.Now().After(until) {
			t.Fatal("native cancellation did not finish")
		}
		time.Sleep(60 * time.Millisecond)
	}
	if !nativeHighState(t, r).Capabilities["render"] {
		t.Fatal("working reservation or orphan not cleared after cancellation")
	}
	var repeatCanceled highRenderView
	must(t, json.Unmarshal(nativeHighPost(t, r, cancelPath, scope(winRequestID(60)), 200), &repeatCanceled))
	if repeatCanceled.State != "cancelled" || repeatCanceled.Receipt != nil {
		t.Fatal("active cancellation not idempotent")
	}
	// Rotate the winning token WITHOUT changing timeline or captions; the
	// original request can acknowledge its historical completion but not its
	// retired URL, digest or full receipt. The successful replacement stays
	// available and independently idempotent (including repeat cancel).
	rotReq := winRequestID(15)
	nativeHighPost(t, r, start, addPin(rotReq), 200)
	rotated := winWaitNative(t, r, rotReq, true)
	rot := rotated.Export
	if rot.DownloadURL == out.DownloadURL || rot.RevisionID != out.RevisionID || rot.CaptionRevisionID != out.CaptionRevisionID {
		t.Fatal("same-scope token rotation missing")
	}
	checkCancel(scope(req), begun.ID, nil, out)
	checkCancel(scope(rotReq), rotated.Render.ID, rot, nil)
	nativeHighPost(t, r, start, addPin(req), 409)
	r.call(t, "GET", out.DownloadURL, nil, "", nil, 404)
	r.call(t, "GET", rot.DownloadURL, nil, "", nil, 200)
	// A caption-only change must invalidate HTTP Range even when the main
	// timeline revision did not change. The pilot never discards a cue.
	sample, e := os.ReadFile("../captions/stylev2/testdata/styled-track.json")
	must(t, e)
	track, e := stylev2.Decode(sample, tm(2, 1))
	must(t, e)
	cue := track.Cues[0]
	cue.Start = tm(0, 1)
	cue.End = tm(1, 10)
	oldRevision, oldCaption := s.RevisionID, s.Caption.CaptionRevisionID
	nativeHighPost(t, r, "/api/high/captions/edit", map[string]any{"workspaceId": wid, "revisionId": s.RevisionID, "captionRevisionId": oldCaption, "op": "add", "cueId": cue.ID, "value": cue}, 200)
	s = nativeHighState(t, r)
	if s.RevisionID != oldRevision || s.Caption.CaptionRevisionID == oldCaption || s.Caption.Cues != 1 || s.Capabilities["render"] || winDirectJobs(t, r).Export != nil {
		t.Fatal("caption change did not gate native renderer")
	}
	checkCancel(scope(rotReq), rotated.Render.ID, nil, rot)
	nativeHighPost(t, r, start, addPin(winRequestID(77)), 409)
	r.call(t, "GET", rot.DownloadURL, nil, "", map[string]string{"Range": "bytes=1-2"}, 404)
	nativeHighPost(t, r, "/api/high/captions/undo", map[string]any{"workspaceId": wid, "revisionId": s.RevisionID, "captionRevisionId": s.Caption.CaptionRevisionID}, 200)
	s = nativeHighState(t, r)
	if s.Caption.Cues != 0 || s.Caption.CaptionRevisionID == oldCaption || !s.Capabilities["render"] {
		t.Fatal("new empty-caption revision not admitted")
	}
	// A successful second job rotates the token without deleting the old export.
	nativeHighPost(t, r, start, addPin(winRequestID(14)), 200)
	next := winWaitNative(t, r, winRequestID(14), true).Export
	if next.DownloadURL == out.DownloadURL {
		t.Fatal("token reused")
	}
	r.call(t, "GET", out.DownloadURL, nil, "", nil, 404)
	r.call(t, "GET", next.DownloadURL, nil, "", nil, 200)
	host.mu.Lock()
	project := host.active.native.(*windowsHighProject)
	host.mu.Unlock()
	exports, e := project.proj.OpenChild("exports")
	must(t, e)
	defer exports.Close()
	previous, e := exports.OpenVerifiedMediaExport(context.Background(), old.id, old.media, old.receipt)
	must(t, e)
	previous.Close()
	asset, e := project.assets.OpenChild(s.SourceViews[0].AssetID)
	must(t, e)
	original, _, e := asset.OpenRegular("original.mp4", int64(len(src)))
	must(t, e)
	originalBytes, e := io.ReadAll(io.LimitReader(original, int64(len(src))+1))
	must(t, e)
	original.Close()
	asset.Close()
	if !bytes.Equal(originalBytes, src) {
		t.Fatal("retained selected original bytes changed")
	}
	jobs, e := project.proj.OpenChild("jobs")
	must(t, e)
	interrupted, e := jobs.BeginAnnexSpool(1024)
	must(t, e)
	if current := nativeHighState(t, r); current.Capabilities["render"] {
		t.Fatal("unfinished private job should block additional writes")
	}
	nativeHighPost(t, r, start, addPin(winRequestID(76)), 409)
	r.call(t, "GET", next.DownloadURL, nil, "", nil, 200)
	must(t, interrupted.Abort())
	jobs.Close()

	count, n, e := exports.DirectExportUsage(windowsDirectRetain, streammedia.WindowsDirectFixtureMaxOutputBytes)
	must(t, e)
	if count != 3 || n < out.Bytes+rot.Bytes+next.Bytes {
		t.Fatal("retained output accounting")
	}
	now := nativeHighState(t, r)
	if !bytes.Equal(now.Head.Timeline, originalTimeline) || now.SourceViews[0].SHA256 != digestBytes(src) {
		t.Fatal("source or saved timeline changed during render")
	}
	// Switch away while the latest render is otherwise exactly current. Its
	// known request ID and revision must not acknowledge a different active
	// workspace. Reopen before checking independent timeline invalidation.
	var other highState
	must(t, json.Unmarshal(nativeHighPost(t, r, "/api/high/new", map[string]any{"workspaceId": wid, "revisionId": s.RevisionID, "title": "Other private workspace", "output": output, "duration": dur}, 200), &other))
	if other.WorkspaceID == wid || winDirectJobs(t, r).Export != nil {
		t.Fatal("other workspace did not replace active scope")
	}
	staleCancel := scope(winRequestID(14))
	b = nativeHighPost(t, r, cancelPath, staleCancel, 409)
	if bytes.Contains(b, []byte(next.DownloadURL)) || bytes.Contains(b, []byte(next.SHA256)) {
		t.Fatal("inactive workspace receipt disclosure")
	}
	r.call(t, "GET", next.DownloadURL, nil, "", nil, 404)
	must(t, json.Unmarshal(nativeHighPost(t, r, "/api/high/open", map[string]any{"workspaceId": other.WorkspaceID, "revisionId": other.RevisionID, "targetWorkspaceId": wid}, 200), &s))
	if s.RevisionID != now.RevisionID {
		t.Fatal("workspace switch altered retained timeline")
	}
	r.call(t, "GET", next.DownloadURL, nil, "", nil, 200)
	edit(timeline2.Command{Op: "add-track", TrackID: winRequestID(8), Kind: "audio", Name: "New revision"})
	if winDirectJobs(t, r).Export != nil {
		t.Fatal("old token advertised for edited revision")
	}
	b = nativeHighPost(t, r, cancelPath, staleCancel, 409)
	if bytes.Contains(b, []byte(next.DownloadURL)) || bytes.Contains(b, []byte(next.SHA256)) {
		t.Fatal("superseded media revision receipt disclosure")
	}
	r.call(t, "GET", next.DownloadURL, nil, "", map[string]string{"Range": "bytes=0-15"}, 404)
	if r0.Snapshot.RevisionID != r.state(t).Snapshot.RevisionID {
		t.Fatal("native pilot modified R0")
	}
	if !strings.HasPrefix(next.DownloadURL, "/high/exports/") {
		t.Fatal("unexpected output target")
	}
}
