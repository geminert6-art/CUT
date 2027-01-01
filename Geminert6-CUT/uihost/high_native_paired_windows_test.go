//go:build windows && (amd64 || arm64) && go1.25

package main

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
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

// Synthetic original is independently encoded through an exclusively opened
// fixture handle; neither production renderer nor paired finalizer makes it.
func pairedHTTPFixture(t *testing.T, ctx context.Context, tools mediaTools) []byte {
	t.Helper()
	f, e := os.OpenFile(filepath.Join(t.TempDir(), "independent.mp4"), os.O_RDWR|os.O_CREATE|os.O_EXCL, 0600)
	must(t, e)
	path := f.Name()
	cmd := exec.CommandContext(ctx, tools.FFmpeg, "-hide_banner", "-v", "error", "-nostdin", "-f", "lavfi", "-i", "nullsrc=s=1280x720:r=30:d=1.6,geq=lum='32+4*mod(13*N,47)+10*gte(X,640)':cb=128:cr=128", "-f", "lavfi", "-i", "aevalsrc=0.30*sin(2*PI*(350*t+34*t*t))|0.20*sin(2*PI*(810*t+90*t*t)):s=48000:d=1.6", "-map", "0:v:0", "-map", "1:a:0", "-vf", "setsar=1,format=yuv420p", "-c:v", "libx264", "-qp", "10", "-threads:v", "2", "-preset", "ultrafast", "-bf", "0", "-g", "48", "-x264-params", "scenecut=0:colorprim=bt709:transfer=bt709:colormatrix=bt709:range=tv", "-pix_fmt", "yuv420p", "-colorspace", "bt709", "-color_range", "tv", "-color_primaries", "bt709", "-color_trc", "bt709", "-c:a", "aac", "-b:a", "192k", "-ar", "48000", "-ac", "2", "-movie_timescale", "240000", "-video_track_timescale", "30000", "-use_editlist", "1", "-f", "mp4", "-fd", "1", "fd:")
	cmd.Stdout = f
	cmd.WaitDelay = 2 * time.Second
	e = cmd.Run()
	closeErr := f.Close()
	must(t, e)
	must(t, closeErr)
	src, e := os.ReadFile(path)
	must(t, e)
	if len(src) < 1 || int64(len(src)) > streammedia.NativePairedSourceBytes {
		t.Fatal("synthetic selected original ceiling")
	}
	return src
}

// Decode only copies of actual authenticated HTTP bytes in the disposable
// test directory. No private media path or CUT proof participates in this
// independent ordinal/stereo-channel oracle.
func pairedHTTPOracle(t *testing.T, ctx context.Context, tools mediaTools, source, output []byte, first, end int64) {
	t.Helper()
	decode := func(data []byte, kind string) []byte {
		path := filepath.Join(t.TempDir(), "downloaded.mp4")
		must(t, os.WriteFile(path, data, 0600))
		args := []string{"-hide_banner", "-loglevel", "error", "-nostdin", "-threads", "2", "-filter_threads", "1", "-protocol_whitelist", "file,pipe", "-format_whitelist", "mov", "-f", "mov", "-enable_drefs", "0", "-use_absolute_path", "0", "-i", path}
		if kind == "video" {
			args = append(args, "-map", "0:v:0", "-an", "-vf", "scale=2:2:flags=area", "-pix_fmt", "rgb24", "-fps_mode", "passthrough", "-threads", "1", "-f", "rawvideo", "pipe:1")
		} else {
			args = append(args, "-map", "0:a:0", "-vn", "-c:a", "pcm_s16le", "-f", "s16le", "pipe:1")
		}
		cmd := exec.CommandContext(ctx, tools.FFmpeg, args...)
		cmd.WaitDelay = 2 * time.Second
		reader, e := cmd.StdoutPipe()
		must(t, e)
		must(t, cmd.Start())
		b, e := io.ReadAll(io.LimitReader(reader, 1<<20+1))
		if len(b) > 1<<20 || e != nil {
			reader.Close()
			cmd.Process.Kill()
			cmd.Wait()
			t.Fatal("oracle output bound", e)
		}
		must(t, cmd.Wait())
		return b
	}
	a, b := decode(source, "video"), decode(output, "video")
	if len(a) != 48*12 || int64(len(b)) != (end-first)*12 {
		t.Fatal("downloaded picture frame count")
	}
	for i, x := range b {
		if math.Abs(float64(x)-float64(a[int(first)*12+i])) > 3 {
			t.Fatal("downloaded video frame drift", i/12)
		}
	}
	x, y := decode(source, "audio"), decode(output, "audio")
	samples := (end - first) * 1600
	if int64(len(y)) != 4*((samples+1023)/1024)*1024 || int64(len(x)) < end*1600*4 {
		t.Fatal("downloaded AAC sample count")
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
				t.Fatalf("downloaded audio channel/alignment mismatch frame %d channel %d", at/1600, c)
			}
		}
	}
	if _, e := streammedia.VerifyAACEditList(bytes.NewReader(output), int64(len(output)), samples); e != nil {
		t.Fatal("HTTP AAC presentation edit", e)
	}
}

func TestWindowsNativeProtectedPairedHostHTTP720p30(t *testing.T) {
	if testing.Short() {
		t.Skip("actual Windows protected paired HTTP qualification")
	}
	tools := mediaTools{FFmpeg: os.Getenv("CUT_TEST_FFMPEG"), FFprobe: os.Getenv("CUT_TEST_FFPROBE")}
	if !filepath.IsAbs(tools.FFmpeg) || !filepath.IsAbs(tools.FFprobe) {
		t.Skip("qualified absolute media tools required")
	}
	r, ordinaryPath := windowsHighFixture(t, tools)
	r.login(t)
	r0 := r.state(t)
	const trimPath = "/api/high/paired/trim"
	nativeHighPost(t, r, trimPath, map[string]any{"workspaceId": "", "revisionId": "", "trim": nil}, 409)
	r.h.High.close()
	root := filepath.Join(filepath.Dir(ordinaryPath), "paired-profile")
	if wrong, e := newWindowsPairedWorkspaceForTests(ordinaryPath, tools); e == nil {
		wrong.close()
		t.Fatal("paired host accepted ordinary collection")
	}
	var e error
	r.h.High, e = newWindowsPairedWorkspaceForTests(root, tools)
	must(t, e)
	host := r.h.High
	xh := host.nativeDirect.(*windowsPairedHost)
	reached := make(chan struct{})
	stopBarrier := make(chan struct{})
	defer close(stopBarrier)
	xh.beforePublish = func(ctx context.Context, req string) error {
		if req != winRequestID(952) {
			return nil
		}
		close(reached)
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-stopBarrier:
			return errors.New("fixture closed")
		}
	}
	anon := *r
	anon.c = &http.Client{Timeout: 30 * time.Second}
	ctx, stop := context.WithTimeout(context.Background(), 6*time.Minute)
	defer stop()
	src := pairedHTTPFixture(t, ctx, tools)
	var s highState
	newProject := func(wid, rev, title string) {
		must(t, json.Unmarshal(nativeHighPost(t, r, "/api/high/new", map[string]any{"workspaceId": wid, "revisionId": rev, "title": title, "output": timeline2.PilotOutput(), "duration": tm(1, 30)}, 200), &s))
	}
	newProject("", "", "Protected paired HTTP")
	wid := s.WorkspaceID
	scope := func(req string) map[string]any {
		return map[string]any{"workspaceId": s.WorkspaceID, "revisionId": s.RevisionID, "requestId": req}
	}
	renderPin := func(req string) map[string]any {
		m := scope(req)
		m["captionRevisionId"] = s.Caption.CaptionRevisionID
		return m
	}
	importArgs := func(req, kind string) map[string]any {
		m := scope(req)
		m["kind"] = kind
		m["label"] = "Two-track marker original"
		m["bytes"] = len(src)
		return m
	}
	nativeHighPost(t, r, "/api/high/import/start", importArgs(winRequestID(941), "video"), 409)
	// Authentic but invalid selected bytes must not create a source or revision.
	badRev := s.RevisionID
	badSrc := []byte("not an MP4")
	badReq := winRequestID(940)
	badArgs := importArgs(badReq, "paired-av")
	badArgs["bytes"] = len(badSrc)
	var badImport highImportView
	must(t, json.Unmarshal(nativeHighPost(t, r, "/api/high/import/start", badArgs, 200), &badImport))
	r.call(t, "POST", "/api/high/import/chunk/"+badImport.ID, badSrc, r.s.URL, map[string]string{"Content-Type": "application/octet-stream", "X-CUT-Offset": "0"}, 200)
	nativeHighPost(t, r, "/api/high/import/finish", scope(badReq), 200)
	badDeadline := time.Now().Add(30 * time.Second)
	for {
		j := winDirectJobs(t, r)
		if j.Import != nil && j.Import.RequestID == badReq && j.Import.State != "verifying" {
			if j.Import.State != "failed" {
				t.Fatal("invalid paired import state", j.Import.State)
			}
			break
		}
		if time.Now().After(badDeadline) {
			t.Fatal("invalid import deadline")
		}
		time.Sleep(60 * time.Millisecond)
	}
	s = nativeHighState(t, r)
	if s.RevisionID != badRev || len(s.SourceViews) != 0 {
		t.Fatal("invalid paired source published")
	}

	var imp highImportView
	req := winRequestID(942)
	must(t, json.Unmarshal(nativeHighPost(t, r, "/api/high/import/start", importArgs(req, "paired-av"), 200), &imp))
	r.call(t, "POST", "/api/high/import/chunk/"+imp.ID, src, r.s.URL, map[string]string{"Content-Type": "application/octet-stream", "X-CUT-Offset": "0"}, 200)
	nativeHighPost(t, r, "/api/high/import/finish", scope(req), 200)
	winWaitNative(t, r, req, false)
	s = nativeHighState(t, r)
	if len(s.SourceViews) != 1 || !s.SourceViews[0].Available || s.SourceViews[0].Kind != "paired-av" || s.SourceViews[0].SHA256 != digestBytes(src) || s.Capabilities["render"] || s.Capabilities["programPreview"] || s.Capabilities["lutEditing"] || s.Capabilities["audioMixEditing"] || s.Capabilities["edit"] || s.Capabilities["import"] || !s.Capabilities["pairedTrim"] {
		t.Fatal("paired source or qualification boundary", s.SourceViews, s.Capabilities)
	}
	aid := s.SourceViews[0].AssetID
	host.mu.Lock()
	p := host.active.native.(*windowsHighProject)
	host.mu.Unlock()
	nativeHighPost(t, r, "/api/high/import/start", importArgs(winRequestID(943), "paired-av"), 409)
	cut := timeline2.PairedPilotTrim{AssetID: aid, VideoTrackID: winRequestID(944), AudioTrackID: winRequestID(945), VideoClipID: winRequestID(946), AudioClipID: winRequestID(947), GroupID: winRequestID(948), FirstFrame: 5, EndFrameExclusive: 45}
	trimReq := func() map[string]any {
		return map[string]any{"workspaceId": s.WorkspaceID, "revisionId": s.RevisionID, "trim": cut}
	}
	b, _ := json.Marshal(trimReq())
	anon.call(t, "POST", trimPath, b, r.s.URL, map[string]string{"Content-Type": "application/json"}, 401)
	r.call(t, "POST", trimPath, b, "https://wrong.invalid", map[string]string{"Content-Type": "application/json"}, 403)
	staleTrim := trimReq()
	staleTrim["revisionId"] = winRequestID(999)
	nativeHighPost(t, r, trimPath, staleTrim, 409)
	wrong := cut
	wrong.EndFrameExclusive = 49
	invalid := trimReq()
	invalid["trim"] = wrong
	prior := s.RevisionID
	nativeHighPost(t, r, trimPath, invalid, 409)
	if nativeHighState(t, r).RevisionID != prior {
		t.Fatal("partial invalid trim")
	}
	before := trimReq()
	must(t, json.Unmarshal(nativeHighPost(t, r, trimPath, before, 200), &s))
	if !s.Capabilities["render"] || s.RenderProfile != streammedia.WindowsPairedFixtureProfile || s.Plan.Frames != 40 || s.Plan.Samples != 64000 || s.Plan.Audio[0].SourceStartSample != 8000 || s.Plan.Visuals[0].SourceFirstFrame != 5 {
		t.Fatal("linked source not ready", s.CaptionRenderReason)
	}
	nativeHighPost(t, r, trimPath, before, 409)
	nativeHighPost(t, r, "/api/high/edit", map[string]any{"workspaceId": wid, "revisionId": s.RevisionID, "command": timeline2.Command{Op: "paired-pilot-trim-v1", PairedTrim: &cut}}, 409)
	start := "/api/high/render/start"
	nativeHighPost(t, r, start, scope(winRequestID(951)), 409)
	staleCaption := renderPin(winRequestID(951))
	staleCaption["captionRevisionId"] = winRequestID(999)
	nativeHighPost(t, r, start, staleCaption, 409)

	nativeHighPost(t, r, start, renderPin(winRequestID(951)), 200)
	first := winWaitNative(t, r, winRequestID(951), true)
	get := func(v *highExportView, lo, hi int64) []byte {
		t.Helper()
		if v == nil || !v.Audio || v.RenderProfile != streammedia.WindowsPairedFixtureProfile || v.Frames != hi-lo || v.PresentedSamples != (hi-lo)*1600 || v.Width != 1280 || v.Height != 720 || v.Rate != tm(30, 1) || v.CaptionRevisionID != s.Caption.CaptionRevisionID || v.CaptionTrackSHA256 != s.Caption.TrackSHA256 {
			t.Fatal("actual paired export view", v)
		}
		anon.call(t, "GET", v.DownloadURL, nil, "", nil, 401)
		r.call(t, "GET", v.DownloadURL+"?unused=1", nil, "", nil, 400)
		tokenText := strings.TrimPrefix(v.DownloadURL, "/high/exports/")
		encoded := "/high/exports/" + fmt.Sprintf("%%%02X", tokenText[0]) + tokenText[1:]
		r.call(t, "GET", encoded, nil, "", nil, 404)

		head, _ := r.call(t, "HEAD", v.DownloadURL, nil, "", nil, 200)
		h, out := r.call(t, "GET", v.DownloadURL, nil, "", nil, 200)
		if int64(len(out)) != v.Bytes || digestBytes(out) != v.SHA256 || head.Get("X-CUT-Output-SHA256") != v.SHA256 || h.Get("X-CUT-Revision") != s.RevisionID || h.Get("X-CUT-Workspace") != wid {
			t.Fatal("download identity")
		}
		_, part := r.call(t, "GET", v.DownloadURL, nil, "", map[string]string{"Range": "bytes=7-31"}, 206)
		if !bytes.Equal(part, out[7:32]) {
			t.Fatal("download range mismatch")
		}
		r.call(t, "GET", v.DownloadURL, nil, "", map[string]string{"Range": "bytes=1-3,7-9"}, 416)
		pairedHTTPOracle(t, ctx, tools, src, out, lo, hi)
		return out
	}
	firstBytes := get(first.Export, 5, 45)
	host.mu.Lock()
	old := xh.last
	record := host.active.Records[aid]
	originalReceipt := record.Receipt
	record.Receipt.SHA256 = strings.Repeat("f", 64)
	host.mu.Unlock()
	r.call(t, "GET", first.Export.DownloadURL, nil, "", nil, 404)
	host.mu.Lock()
	record.Receipt = originalReceipt
	host.mu.Unlock()
	r.call(t, "GET", first.Export.DownloadURL, nil, "", nil, 200)
	nativeHighPost(t, r, start, renderPin(winRequestID(952)), 200)
	select {
	case <-reached:
	case <-time.After(3 * time.Minute):
		t.Fatal("paired candidate did not reach verified publish barrier")
	}
	nativeHighPost(t, r, trimPath, trimReq(), 409)
	nativeHighPost(t, r, "/api/high/render/cancel", scope(winRequestID(952)), 200)
	deadline := time.Now().Add(30 * time.Second)
	for {
		j := winDirectJobs(t, r)
		if j.Render != nil && j.Render.RequestID == winRequestID(952) && j.Render.State != "rendering" {
			if j.Render.State != "cancelled" || j.Render.Receipt != nil || j.Export == nil || j.Export.DownloadURL != first.Export.DownloadURL {
				t.Fatal("cancelled paired export changed winning token")
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("cancellation timed out")
		}
		time.Sleep(60 * time.Millisecond)
	}
	_, again := r.call(t, "GET", first.Export.DownloadURL, nil, "", nil, 200)
	if !bytes.Equal(again, firstBytes) {
		t.Fatal("cancelled paired render replaced previous output")
	}
	oldStart := renderPin(winRequestID(953))
	cut.FirstFrame, cut.EndFrameExclusive = 16, 32
	must(t, json.Unmarshal(nativeHighPost(t, r, trimPath, trimReq(), 200), &s))
	r.call(t, "GET", first.Export.DownloadURL, nil, "", nil, 404)
	nativeHighPost(t, r, start, oldStart, 409)
	nativeHighPost(t, r, start, renderPin(winRequestID(954)), 200)
	second := winWaitNative(t, r, winRequestID(954), true)
	secondBytes := get(second.Export, 16, 32)
	if bytes.Equal(secondBytes, firstBytes) {
		t.Fatal("different interval produced same result")
	}
	exports, e := p.proj.OpenChild("exports")
	must(t, e)
	firstDir, e := exports.OpenVerifiedMediaExport(ctx, old.id, old.media, old.receipt)
	must(t, e)
	saved, e := firstDir.OpenCommittedDirectDownload(ctx, old.id, old.media, old.receipt)
	must(t, e)
	data, e := io.ReadAll(saved)
	must(t, e)
	must(t, saved.Close())
	must(t, firstDir.Close())
	if !bytes.Equal(data, firstBytes) {
		t.Fatal("previous protected bytes replaced")
	}
	for _, leaf := range []string{"jobs", "exports"} {
		d, e := p.proj.OpenChild(leaf)
		must(t, e)
		stages, e := d.MediaStages(16)
		must(t, e)
		must(t, d.Close())
		if len(stages) != 0 {
			t.Fatal("unexpected retained stages", stages)
		}
	}
	must(t, exports.Close())
	asset, e := p.assets.OpenChild(aid)
	must(t, e)
	f, _, e := asset.OpenRegular("original.mp4", int64(len(src)))
	must(t, e)
	data, e = io.ReadAll(f)
	must(t, e)
	must(t, f.Close())
	must(t, asset.Close())
	if !bytes.Equal(data, src) {
		t.Fatal("uploaded original changed")
	}
	// Caption-only changes retire the exact output scope; never omit a cue.
	cueBytes, e := os.ReadFile("../captions/stylev2/testdata/styled-track.json")
	must(t, e)
	track, e := stylev2.Decode(cueBytes, tm(2, 1))
	must(t, e)
	cue := track.Cues[0]
	cue.Start = tm(0, 1)
	cue.End = tm(1, 10)
	mediaRevision := s.RevisionID
	nativeHighPost(t, r, "/api/high/captions/edit", map[string]any{"workspaceId": wid, "revisionId": s.RevisionID, "captionRevisionId": s.Caption.CaptionRevisionID, "op": "add", "cueId": cue.ID, "value": cue}, 200)
	s = nativeHighState(t, r)
	if s.RevisionID != mediaRevision || s.Caption.Cues != 1 || s.Capabilities["render"] {
		t.Fatal("edited caption scope was silently omitted")
	}
	r.call(t, "GET", second.Export.DownloadURL, nil, "", nil, 404)
	nativeHighPost(t, r, start, renderPin(winRequestID(955)), 409)
	nativeHighPost(t, r, "/api/high/captions/undo", map[string]any{"workspaceId": wid, "revisionId": s.RevisionID, "captionRevisionId": s.Caption.CaptionRevisionID}, 200)
	s = nativeHighState(t, r)
	if s.Caption.Cues != 0 || !s.Capabilities["render"] {
		t.Fatal("empty paired scope not restored")
	}
	nativeHighPost(t, r, start, renderPin(winRequestID(956)), 200)
	last := winWaitNative(t, r, winRequestID(956), true)
	get(last.Export, 16, 32)
	savedRev := s.RevisionID
	newProject(wid, s.RevisionID, "Separate project")
	r.call(t, "GET", last.Export.DownloadURL, nil, "", nil, 404)
	nativeHighPost(t, r, "/api/high/open", map[string]any{"workspaceId": s.WorkspaceID, "revisionId": s.RevisionID, "targetWorkspaceId": wid}, 200)
	s = nativeHighState(t, r)
	if s.RevisionID != savedRev || !s.Capabilities["render"] || s.Plan.Samples != 25600 {
		t.Fatal("paired reopen lost saved state")
	}
	r.call(t, "GET", last.Export.DownloadURL, nil, "", nil, 404)
	host.close()
	r.h.High, e = newWindowsPairedWorkspaceForTests(root, tools)
	must(t, e)
	nativeHighPost(t, r, "/api/high/open", map[string]any{"workspaceId": "", "revisionId": "", "targetWorkspaceId": wid}, 200)
	s = nativeHighState(t, r)
	if s.RevisionID != savedRev || !s.Capabilities["render"] || len(s.SourceViews) != 1 || s.SourceViews[0].SHA256 != digestBytes(src) {
		t.Fatal("protected source and linked trim lost after restart")
	}
	if winDirectJobs(t, r).Export != nil || !reflect.DeepEqual(r0, r.state(t)) {
		t.Fatal("old token or ordinary editor state changed")
	}
	r.call(t, "GET", last.Export.DownloadURL, nil, "", nil, 404)
	t.Log("Authenticated native paired HTTP: one original/receipt, 40f/64000 and 16f/25600 independent stereo and video checks, atomic trim, stale source/revision and ranges refused as applicable, cancellation/previous retention, scope and relaunch isolation")
}
