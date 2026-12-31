//go:build linux && !android && go1.25

package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/geminert6-art/cut/captions/stylev2"
	"github.com/geminert6-art/cut/timeline2"
)

func styledSample(t *testing.T) stylev2.Track {
	t.Helper()
	b, e := os.ReadFile("../captions/stylev2/testdata/styled-track.json")
	must(t, e)
	tr, e := stylev2.Decode(b, timeline2.Time{Numerator: 2, Denominator: 1})
	must(t, e)
	return tr
}
func captionPin(s highCaptionPin) map[string]any {
	return map[string]any{"workspaceId": s.WorkspaceID, "revisionId": s.RevisionID, "captionRevisionId": s.CaptionRevisionID}
}
func addFields(base map[string]any, kv ...any) map[string]any {
	m := map[string]any{}
	for k, v := range base {
		m[k] = v
	}
	for i := 0; i < len(kv); i += 2 {
		m[kv[i].(string)] = kv[i+1]
	}
	return m
}
func TestHighStyledCaptionHTTPAndTimelineScope(t *testing.T) {
	r := launch(t, mediaTools{})
	h, e := newHighWorkspace(filepath.Join(r.root, "high-profile"), mediaTools{})
	must(t, e)
	r.h.High = h
	r.call(t, "GET", "/api/high/captions", nil, "", nil, 401)
	r.login(t)
	r.call(t, "GET", "/api/high/captions", nil, "", nil, 409)
	send := func(path string, m map[string]any, status int) []byte {
		t.Helper()
		b, e := json.Marshal(m)
		must(t, e)
		_, resp := r.call(t, "POST", "/api/high/"+path, b, r.s.URL, nil, status)
		return resp
	}
	get := func() highCaptionPin {
		t.Helper()
		_, b := r.call(t, "GET", "/api/high/captions", nil, "", nil, 200)
		var s highCaptionPin
		must(t, json.Unmarshal(b, &s))
		return s
	}
	p := timeline2.Output{Width: 1280, Height: 720, FrameRate: timeline2.Time{Numerator: 240, Denominator: 1}, SampleRate: 48000, Color: "bt709", BitDepth: 8}
	short := timeline2.Time{Numerator: 1, Denominator: 120}
	long := timeline2.Time{Numerator: 2, Denominator: 1}
	var h1 highState
	must(t, json.Unmarshal(send("new", map[string]any{"workspaceId": "", "revisionId": "", "title": "Caption lab", "duration": short, "output": p}, 200), &h1))
	tp := func(s highState) map[string]any {
		return map[string]any{"workspaceId": s.WorkspaceID, "revisionId": s.RevisionID}
	}
	gen := get()
	if h1.Caption == nil || gen.Sequence != 1 || gen.Cues != 0 || !h1.Capabilities["captionEditing"] || h1.Capabilities["captionBurnIn"] {
		t.Fatal(h1, gen)
	}
	var h2 highState
	must(t, json.Unmarshal(send("edit", addFields(tp(h1), "command", map[string]any{"op": "set-duration", "duration": long}), 200), &h2))
	tr := styledSample(t)
	cue := tr.Cues[0]
	st := get()
	send("captions/edit", addFields(captionPin(gen), "op", "add", "cueId", cue.ID, "value", cue), 409)
	var add highCaptionPin
	must(t, json.Unmarshal(send("captions/edit", addFields(captionPin(st), "op", "add", "cueId", cue.ID, "value", cue), 200), &add))
	if add.RevisionID != h2.RevisionID || add.Cues != 1 || !add.CanUndo {
		t.Fatal(add)
	}
	send("edit", addFields(tp(h2), "command", map[string]any{"op": "set-duration", "duration": short}), 409)
	send("undo", tp(h2), 409)
	invalid := addFields(captionPin(add), "op", "change", "cueId", cue.ID, "value", map[string]any{"style": map[string]any{"fontId": "dejavu-sans"}})
	send("captions/edit", invalid, 400)
	if get().CaptionRevisionID != add.CaptionRevisionID {
		t.Fatal("invalid edit advanced head")
	}
	out := send("captions/export", addFields(captionPin(add), "format", "stylev2"), 200)
	var lossless highCaptionPin
	must(t, json.Unmarshal(out, &lossless))
	if !bytes.Equal(lossless.TrackJSON, add.TrackJSON) {
		t.Fatal("lossless export changed track")
	}
	send("captions/export", addFields(captionPin(add), "format", "srt", "allowPlain", false, "timing", "nearest-ms"), 400)
	send("captions/export", addFields(captionPin(add), "format", "srt", "allowPlain", true, "timing", "exact"), 400)
	var text struct {
		Sidecar stylev2.PlainExport `json:"sidecar"`
	}
	must(t, json.Unmarshal(send("captions/export", addFields(captionPin(add), "format", "vtt", "allowPlain", true, "timing", "nearest-ms"), 200), &text))
	if text.Sidecar.RoundedBoundaries != 2 || text.Sidecar.StylesIncluded || !strings.Contains(text.Sidecar.Text, "First light") {
		t.Fatal(text)
	}
	send("captions/import", addFields(captionPin(add), "format", "vtt", "replaceAll", false, "text", text.Sidecar.Text, "style", cue.Style), 400)
	var imp highCaptionPin
	must(t, json.Unmarshal(send("captions/import", addFields(captionPin(add), "format", "vtt", "replaceAll", true, "text", text.Sidecar.Text, "style", cue.Style), 200), &imp))
	if imp.CaptionRevisionID == add.CaptionRevisionID || imp.Cues != 1 {
		t.Fatal(imp)
	}
	var undo highCaptionPin
	must(t, json.Unmarshal(send("captions/undo", captionPin(imp), 200), &undo))
	if undo.TrackSHA256 != add.TrackSHA256 || undo.CaptionRevisionID == add.CaptionRevisionID || !undo.CanRedo {
		t.Fatal("incorrect undo/pin", undo)
	}
	send("captions/delete", captionPin(undo), 404)
	send("reopen", map[string]any{"workspaceId": undo.WorkspaceID}, 200)
	if got := get(); got.Summary != undo.Summary || !bytes.Equal(got.TrackJSON, undo.TrackJSON) {
		t.Fatal("reopen changed caption track")
	}
	ss := captionPin(undo)
	ss["workspaceId"] = "10000000-0000-4000-8000-000000000099"
	send("captions/redo", ss, 409)
	r.call(t, "GET", "/api/high/captions", nil, "https://example.invalid", nil, 403)
	send("render/start", addFields(tp(h2), "requestId", "10000000-0000-4000-8000-000000000151"), 409)
	send("render/start", addFields(tp(h2), "requestId", "10000000-0000-4000-8000-000000000151", "captionRevisionId", add.CaptionRevisionID), 409)
	tiny := addFields(captionPin(undo), "op", "delete", "cueId", cue.ID)
	var removed highCaptionPin
	must(t, json.Unmarshal(send("captions/edit", tiny, 200), &removed))
	if removed.Cues != 0 {
		t.Fatal(removed)
	}
	send("undo", tp(h2), 200)
	newSnap := get()
	if newSnap.CanUndo {
		t.Fatal("can undo to out-of-bounds track")
	}
	send("captions/undo", captionPin(newSnap), 409)
}

// Run inside the actual authenticated original-media import/export fixture, so
// no mocked caption raster, video, audio, publication or download is involved.
func testPinnedStyledAVDownload(t *testing.T, r *running, post func(string, map[string]any, int) []byte) {
	t.Helper()
	_, raw := r.call(t, "GET", "/api/high/captions", nil, "", nil, 200)
	var before, saved highCaptionPin
	must(t, json.Unmarshal(raw, &before))
	tr := styledSample(t)
	must(t, json.Unmarshal(post("/api/high/captions/import", addFields(captionPin(before), "format", "stylev2", "replaceAll", true, "track", tr), 200), &saved))
	_, raw = r.call(t, "GET", "/api/high/state", nil, "", nil, 200)
	var state highState
	must(t, json.Unmarshal(raw, &state))
	if !state.Capabilities["render"] || !state.Capabilities["captionBurnIn"] {
		t.Fatal("styled render admission", state.CaptionRenderReason)
	}
	req := "10000000-0000-4000-8000-000000000552"
	var job highRenderView
	must(t, json.Unmarshal(post("/api/high/render/start", addFields(captionPin(saved), "requestId", req), 200), &job))
	if job.State != "rendering" {
		t.Fatal(job)
	}
	limit := time.Now().Add(70 * time.Second)
	for job.State == "rendering" {
		if time.Now().After(limit) {
			t.Fatal("styled AV timeout")
		}
		time.Sleep(100 * time.Millisecond)
		_, raw = r.call(t, "GET", "/api/high/jobs/current", nil, "", nil, 200)
		var jobs struct {
			Render *highRenderView `json:"render"`
		}
		must(t, json.Unmarshal(raw, &jobs))
		if jobs.Render == nil {
			t.Fatal("lost styled job")
		}
		job = *jobs.Render
	}
	out := job.Receipt
	if job.State != "done" || out == nil || out.Styled == nil {
		t.Fatal("real styled job", job.State, job.Error)
	}
	proof := out.Styled
	if out.CaptionRevisionID != saved.CaptionRevisionID || out.CaptionTrackSHA256 != saved.TrackSHA256 || proof.TrackSHA256 != saved.TrackSHA256 || proof.Frames != 12 || proof.ActiveFrames != 8 || proof.VisibleFrames != 8 || proof.StrongChangedPixels < 256 || !out.Audio || out.PresentedSamples != 2400 {
		t.Fatal("incorrect styled per-frame/audio proof", out, proof)
	}
	_, download := r.call(t, "GET", out.DownloadURL, nil, "", nil, 200)
	sum := sha256.Sum256(download)
	if len(download) != int(out.Bytes) || hex.EncodeToString(sum[:]) != out.SHA256 {
		t.Fatal("styled download mismatch")
	}
	t.Logf("verified authenticated styled MP4 download: %d frames, %d visible, %d changed pixels, %d stereo pairs, %d bytes; track=%s", proof.Frames, proof.VisibleFrames, proof.StrongChangedPixels, out.PresentedSamples, len(download), proof.TrackSHA256)
	// An explicitly unsupported face remains editable, but cannot silently turn
	// the previous scoped movie into an export of the new revision.
	tr.Cues[0].Style.FontID = "unqualified-face"
	var nb highCaptionPin
	must(t, json.Unmarshal(post("/api/high/captions/import", addFields(captionPin(saved), "format", "stylev2", "replaceAll", true, "track", tr), 200), &nb))
	_, raw = r.call(t, "GET", "/api/high/state", nil, "", nil, 200)
	must(t, json.Unmarshal(raw, &state))
	if state.Capabilities["render"] || state.Capabilities["captionBurnIn"] || state.CaptionRenderReason == "" {
		t.Fatal("unqualified font advertised")
	}
	post("/api/high/render/start", addFields(captionPin(nb), "requestId", fmt.Sprintf("10000000-0000-4000-8000-%012d", 553)), 409)
	post("/api/high/render/start", addFields(captionPin(nb), "requestId", req), 409)
	// Restore an empty lane for the unrelated cache-recovery assertions.
	post("/api/high/captions/edit", addFields(captionPin(nb), "op", "delete", "cueId", tr.Cues[0].ID), 200)
}
