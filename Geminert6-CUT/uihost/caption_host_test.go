package main

import (
	"bytes"
	"context"
	"encoding/json"
	"mime/multipart"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/geminert6-art/cut/captions"
)

func (r *running) captions(t *testing.T, s state) captionState {
	t.Helper()
	_, b := r.call(t, "GET", "/api/captions?revisionId="+s.Snapshot.RevisionID, nil, "", nil, 200)
	var out captionState
	must(t, json.Unmarshal(b, &out))
	return out
}
func (r *running) capEdit(t *testing.T, s state, c captionState, f map[string]any, code int) captionState {
	t.Helper()
	f["captionRevision"] = c.Revision
	b := r.post(t, "/api/captions/edit", s, f, code)
	var out captionState
	if code == 200 {
		must(t, json.Unmarshal(b, &out))
	}
	return out
}
func (r *running) capUpload(t *testing.T, s state, c captionState, kind string, b []byte, code int) captionState {
	t.Helper()
	var raw bytes.Buffer
	w := multipart.NewWriter(&raw)
	must(t, w.WriteField("revisionId", s.Snapshot.RevisionID))
	must(t, w.WriteField("captionRevision", c.Revision))
	must(t, w.WriteField("format", kind))
	p, e := w.CreateFormFile("file", "chosen."+kind)
	must(t, e)
	_, e = p.Write(b)
	must(t, e)
	must(t, w.Close())
	_, out := r.call(t, "POST", "/api/captions/import", raw.Bytes(), r.s.URL, map[string]string{"Content-Type": w.FormDataContentType()}, code)
	var result captionState
	if code == 200 {
		must(t, json.Unmarshal(out, &result))
	}
	return result
}
func TestActualCaptionRevisionsSidecarAndMux(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	tools, e := newMediaTools(ctx, "", "")
	if e != nil {
		t.Skipf("local media tools unavailable: %v", e)
	}
	dir := t.TempDir()
	source := synthetic(t, tools, dir, "caption.mov", 30, 2, true, true)
	r := launch(t, tools)
	r.login(t)
	s := r.state(t)
	s = decodeState(t, r.upload(t, s, source, "caption.mov", false, false, 200))
	if !s.Capabilities["captions"] || s.CaptionCount != 0 || !hexDigest.MatchString(s.CaptionRevision) {
		t.Fatal("real caption state unavailable")
	}
	c := r.captions(t, s)
	if c.DurationMS != 2000 || c.Revision != s.CaptionRevision {
		t.Fatal("caption clock not exact")
	}
	old := c
	cue := captions.Cue{StartMS: 500, EndMS: 1400, Text: "First caption"}
	c = r.capEdit(t, s, c, map[string]any{"action": "insert", "cue": cue}, 200)
	c = r.capEdit(t, s, c, map[string]any{"action": "insert", "cue": captions.Cue{StartMS: 1400, EndMS: 1900, Text: "Second caption"}}, 200)
	r.capEdit(t, s, old, map[string]any{"action": "remove", "index": 0}, 409)
	r.post(t, "/api/edit", s, map[string]any{"action": "trim", "clipId": s.Document.Clips[0].ID, "start": tm(0, 1), "end": tm(1, 1)}, 400)
	if r.state(t).Snapshot.RevisionID != s.Snapshot.RevisionID {
		t.Fatal("caption-crossing shorten committed")
	}
	c = r.capEdit(t, s, c, map[string]any{"action": "undo"}, 200)
	if len(c.Track.Cues) != 1 || !c.CanRedo {
		t.Fatal("caption undo")
	}
	c = r.capEdit(t, s, c, map[string]any{"action": "redo"}, 200)
	if len(c.Track.Cues) != 2 {
		t.Fatal("caption redo")
	}
	c = r.capEdit(t, s, c, map[string]any{"action": "remove", "index": 1}, 200)
	previous := s
	s = r.edit(t, s, map[string]any{"action": "trim", "clipId": s.Document.Clips[0].ID, "start": tm(0, 1), "end": tm(3, 2)})
	frames(t, s, 45)
	next := r.captions(t, s)
	if next.Revision == c.Revision || next.DurationMS != 1500 || len(next.Track.Cues) != 1 {
		t.Fatal("caption revision not bound to timeline")
	}
	r.call(t, "GET", "/api/captions?revisionId="+previous.Snapshot.RevisionID, nil, "", nil, 409)
	stalePath := "/api/captions/export?revisionId=" + s.Snapshot.RevisionID + "&captionRevision=" + c.Revision + "&format=vtt"
	for _, method := range []string{"GET", "HEAD"} {
		h, _ := r.call(t, method, stalePath, nil, "", nil, 409)
		if h.Get("Content-Disposition") != "" {
			t.Fatal("stale caption attachment")
		}
	}
	c = next
	// Timeline history cannot silently shorten a caption track either.
	s = r.edit(t, s, map[string]any{"action": "undo"})
	c = r.captions(t, s)
	c = r.capEdit(t, s, c, map[string]any{"action": "insert", "cue": captions.Cue{StartMS: 1500, EndMS: 1900, Text: "Tail"}}, 200)
	r.post(t, "/api/edit", s, map[string]any{"action": "redo"}, 400)
	c = r.capEdit(t, s, c, map[string]any{"action": "remove", "index": 1}, 200)
	s = r.edit(t, s, map[string]any{"action": "redo"})
	frames(t, s, 45)
	c = r.captions(t, s)
	vtt := []byte("WEBVTT\n\n00:00.200 --> 00:00.800\nOne\n\n00:00.800 --> 00:01.400\nTwo\n")
	r.capUpload(t, s, c, "vtt", []byte("invalid sidecar"), 400)
	before := c.Revision
	c = r.capUpload(t, s, c, "vtt", vtt, 200)
	if c.Revision == before || len(c.Track.Cues) != 2 {
		t.Fatal("real sidecar import not committed")
	}
	path := "/api/captions/export?revisionId=" + s.Snapshot.RevisionID + "&captionRevision=" + c.Revision + "&format=vtt"
	_, got := r.call(t, "GET", path, nil, "", nil, 200)
	want, e := c.Track.Sidecar("vtt", 1500)
	must(t, e)
	if !bytes.Equal(got, want) {
		t.Fatal("revision-bound sidecar differs from saved track")
	}
	r.post(t, "/api/export", s, map[string]any{}, 409)
	omit := r.post(t, "/api/export", s, map[string]any{"captionRevision": c.Revision, "captionMode": "omit"}, 200)
	var plain exportResult
	must(t, json.Unmarshal(omit, &plain))
	if plain.CaptionMode != "omit" {
		t.Fatal("explicit video-only choice lost")
	}
	if !tools.MovText {
		t.Skip("local selectable caption encoder unavailable")
	}
	raw := r.post(t, "/api/export", s, map[string]any{"captionRevision": c.Revision, "captionMode": "soft"}, 200)
	var out exportResult
	must(t, json.Unmarshal(raw, &out))
	if out.CaptionMode != "soft" || out.CaptionRevision != c.Revision || out.Frames != 45 {
		t.Fatal("actual captioned output receipt")
	}
	_, video := r.call(t, "GET", out.DownloadURL, nil, "", nil, 200)
	path2 := filepath.Join(dir, "actual-captioned.mp4")
	must(t, os.WriteFile(path2, video, 0600))
	probe, e := tools.probe(ctx, path2, false)
	must(t, e)
	if len(probe.Streams) != 3 || probe.Streams[2].Codec != "mov_text" {
		t.Fatal("actual selectable caption missing")
	}
	reopened, e := r.h.Store.open(s.WorkspaceID)
	must(t, e)
	cs, e := reopened.captionState()
	must(t, e)
	if cs.Revision != c.Revision || len(cs.Track.Cues) != 2 {
		t.Fatal("caption history failed real reopen")
	}
	t.Logf("actual caption sidecar, immutable history, redo-shortening gate and selectable MP4 SHA %s", out.SHA256)
}
