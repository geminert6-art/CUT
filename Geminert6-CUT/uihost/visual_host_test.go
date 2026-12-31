package main

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	_ "image/jpeg"
	"os"
	"testing"
	"time"

	"github.com/geminert6-art/cut/visuals"
)

func TestReceiptVisualsAndExplicitQuit(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	tools, e := newMediaTools(ctx, "", "")
	if e != nil {
		t.Skipf("local media tools unavailable: %v", e)
	}
	original := synthetic(t, tools, t.TempDir(), "visual.mov", 30, 1, true, true)
	r := launch(t, tools)
	r.login(t)
	s := r.state(t)
	if !s.Capabilities["visuals"] {
		t.Fatal("actual visual capability unavailable")
	}
	s = decodeState(t, r.upload(t, s, original, "visual.mov", false, false, 200))
	id := s.Sources[0].AssetID
	r.h.mu.Lock()
	r.h.visualJobs = 16
	r.h.mu.Unlock()
	r.call(t, "GET", "/api/visuals/"+id, nil, "", nil, 429)
	r.h.mu.Lock()
	r.h.visualJobs = 0
	r.h.mu.Unlock()
	mh, b := r.call(t, "GET", "/api/visuals/"+id, nil, "", nil, 200)
	var result visuals.Result
	must(t, json.Unmarshal(b, &result))
	if result.Frames != 30 || result.Waveform == nil || result.Waveform.Samples != 48000 || len(result.Sprite.Cells) == 0 || mh.Get("Content-Type") != "application/json; charset=utf-8" {
		t.Fatalf("actual visual metadata %+v", result)
	}
	h, jpeg := r.call(t, "GET", "/media/"+id+"/sprite", nil, "", nil, 200)
	cfg, format, e := image.DecodeConfig(bytes.NewReader(jpeg))
	must(t, e)
	if format != "jpeg" || h.Get("Content-Type") != "image/jpeg" || cfg.Width != result.Sprite.Width || cfg.Height != result.Sprite.Height {
		t.Fatal("actual sprite dimensions/format mismatch")
	}
	r.h.Visuals.mu.Lock()
	count := len(r.h.Visuals.entries)
	r.h.Visuals.mu.Unlock()
	if count != 1 {
		t.Fatal("metadata/sprite failed to reuse bounded receipt cache")
	}
	r.h.mu.Lock()
	a := r.h.Project.Records[id]
	r.h.mu.Unlock()
	p := a.originalPath()
	b, e = os.ReadFile(p)
	must(t, e)
	b[len(b)-1] ^= 1
	must(t, os.WriteFile(p, b, 0600))
	must(t, os.Chtimes(p, a.OriginalInfo.ModTime(), a.OriginalInfo.ModTime()))
	// Same-length and restored mtime: a hot visual cache must still rehash.
	r.call(t, "GET", "/api/visuals/"+id, nil, "", nil, 409)
	r.call(t, "GET", "/media/"+id+"/sprite", nil, "", nil, 409)
	s = decodeState(t, r.post(t, "/api/new", s, map[string]any{"title": "Other project"}, 200))
	r.call(t, "GET", "/api/visuals/"+id, nil, "", nil, 404)
	r.call(t, "GET", "/media/"+id+"/sprite", nil, "", nil, 404)
	stopped := make(chan struct{}, 1)
	r.h.mu.Lock()
	r.h.Stop = func() { stopped <- struct{}{} }
	r.h.exporting = true
	r.h.mu.Unlock()
	r.post(t, "/api/quit", s, map[string]any{}, 409)
	select {
	case <-stopped:
		t.Fatal("unconfirmed active quit triggered")
	default:
	}
	out := r.post(t, "/api/quit", s, map[string]any{"confirmActive": true}, 200)
	if !bytes.Contains(out, []byte(`"ok":true`)) {
		t.Fatal("quit receipt")
	}
	select {
	case <-stopped:
	case <-time.After(time.Second):
		t.Fatal("explicit quit callback not called")
	}
	r.post(t, "/api/new", s, map[string]any{"title": "Not created"}, 409)
}
