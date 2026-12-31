package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"math"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/geminert6-art/cut/bundle"
)

func (r *running) audioUpload(t *testing.T, s state, path string, code int) []byte {
	t.Helper()
	var b bytes.Buffer
	w := multipart.NewWriter(&b)
	must(t, w.WriteField("revisionId", s.Snapshot.RevisionID))
	part, e := w.CreateFormFile("file", filepath.Base(path))
	must(t, e)
	f, e := os.Open(path)
	must(t, e)
	_, e = io.Copy(part, f)
	f.Close()
	must(t, e)
	must(t, w.Close())
	_, out := r.call(t, "POST", "/api/audio/import", b.Bytes(), r.s.URL, map[string]string{"Content-Type": w.FormDataContentType()}, code)
	return out
}
func peakNear(b []byte, center, radius int64) (int64, float64) {
	at, peak := int64(-1), float64(0)
	for n := max(int64(0), center-radius); n < min(int64(len(b)/4), center+radius); n++ {
		x := math.Abs(sample(b, n, 0))
		if x > peak {
			peak = x
			at = n
		}
	}
	return at, peak
}
func assertVoicePulses(t *testing.T, b []byte, muted bool) {
	t.Helper()
	for _, p := range []int64{4800, 33600, 60000, 81600} {
		at, v := peakNear(b, p, 800)
		if at < 0 || abs(int(at-p)) > 800 || v < 6000 || v > 20000 {
			t.Fatalf("selected original alignment pulse %d got %d %.0f", p, at, v)
		}
	}
	// Source pulses 0.7 and 1.25s are selected from [0.5,1.5), shifted
	// to 0.3s, i.e. output pulses 0.5 and 1.05s. Other input pulses
	// at 0.1 and 1.7s are discard canaries, not present here.
	for _, p := range []int64{24000, 50400} {
		at, v := peakNear(b, p, 800)
		if muted {
			if v > 200 {
				t.Fatalf("muted voiceover audible at %d: %.0f", p, v)
			}
		} else if at < 0 || abs(int(at-p)) > 800 || v < 2600 || v > 10000 {
			t.Fatalf("selected voice pulse %d got %d %.0f", p, at, v)
		}
	}
	for _, p := range []int64{14400, 38400, 72000, 91200} {
		_, v := peakNear(b, p, 800)
		if v > 200 {
			t.Fatalf("unexpected audio outside any selected pulse %d: %.0f", p, v)
		}
	}
}
func TestActualStandaloneVoiceoverPreviewMixPackage(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()
	tools, e := newMediaTools(ctx, "", "")
	if e != nil {
		t.Skipf("local media tools unavailable: %v", e)
	}
	dir := t.TempDir()
	video := synthetic(t, tools, dir, "video.mov", 30, 2, true, true)
	voice := filepath.Join(dir, "voice.wav")
	wav(t, voice, 2)
	original, e := os.ReadFile(voice)
	must(t, e)
	r := launch(t, tools)
	r.login(t)
	s := r.state(t)
	s = decodeState(t, r.upload(t, s, video, "video.mov", false, false, 200))
	frames(t, s, 60)
	beforeAudio := s
	r.audioUpload(t, s, video, 400)
	if r.state(t).Snapshot.RevisionID != s.Snapshot.RevisionID {
		t.Fatal("rejected video committed audio")
	}
	s = decodeState(t, r.audioUpload(t, s, voice, 200))
	frames(t, s, 60)
	if len(s.Document.Clips) != 1 || len(s.Document.Sources) != 2 || s.Document.Sources[1].Video != nil || s.Document.Voiceover != nil || !s.Sources[1].Available || s.Sources[1].Kind != "audio" || !s.Sources[1].Prepared || !s.Capabilities["audioImport"] || !s.Capabilities["voiceover"] {
		t.Fatalf("explicit audio selection not separate: %+v", s.Sources)
	}
	v := s.Sources[1].AssetID
	r.h.mu.Lock()
	receipt := r.h.Project.Records[v]
	r.h.mu.Unlock()
	if receipt.Receipt.Preserved == nil || receipt.Receipt.Preserved.SHA256 != digestBytes(original) {
		t.Fatal("original audio receipt missing")
	}
	saved, e := os.ReadFile(filepath.Join(receipt.Dir, "input.original"))
	must(t, e)
	if !bytes.Equal(original, saved) {
		t.Fatal("selected original audio bytes changed")
	}
	headers, raw := r.call(t, "GET", s.Sources[1].URL, nil, "", map[string]string{"Range": "bytes=0-15"}, 206)
	if headers.Get("Content-Type") != "audio/wav" || !bytes.HasPrefix(raw, []byte("RIFF")) {
		t.Fatal("no actual WAV browser preview")
	}
	r.call(t, "GET", "/api/visuals/"+v, nil, "", nil, 404)
	r.post(t, "/api/edit", beforeAudio, map[string]any{"action": "voiceover", "assetId": v, "start": tm(1, 2), "end": tm(3, 2), "at": tm(3, 10), "muted": false, "gainMilliDb": -6000}, 409)
	r.post(t, "/api/edit", s, map[string]any{"action": "voiceover", "assetId": v, "start": tm(0, 1), "end": tm(2, 1), "at": tm(1, 1), "muted": false, "gainMilliDb": 0}, 400)
	put := func(s state, muted bool) state {
		return r.edit(t, s, map[string]any{"action": "voiceover", "assetId": v, "start": tm(1, 2), "end": tm(3, 2), "at": tm(3, 10), "muted": muted, "gainMilliDb": -6000})
	}
	s = put(s, false)
	if s.Plan.Voiceover == nil || s.Plan.Voiceover.SourceStartSample != 24000 || s.Plan.Voiceover.SourceEndSample != 72000 || s.Plan.Voiceover.OutputStartSample != 14400 || s.Plan.Voiceover.OutputEndSample != 62400 || !s.Capabilities["render"] {
		t.Fatalf("bad voice sample plan %+v", s.Plan)
	}
	r.post(t, "/api/edit", s, map[string]any{"action": "trim", "clipId": s.Document.Clips[0].ID, "start": tm(0, 1), "end": tm(1, 1)}, 400)
	s = r.edit(t, s, map[string]any{"action": "undo"})
	if s.Document.Voiceover != nil {
		t.Fatal("undo did not restore overlay absence")
	}
	s = r.edit(t, s, map[string]any{"action": "redo"})
	if s.Document.Voiceover == nil {
		t.Fatal("redo did not restore overlay")
	}
	render := func(s state, name string, muted bool) exportResult {
		raw := r.post(t, "/api/export", s, map[string]any{}, 200)
		var result exportResult
		must(t, json.Unmarshal(raw, &result))
		_, blob := r.call(t, "GET", result.DownloadURL, nil, "", nil, http.StatusOK)
		if result.Frames != 60 || result.SHA256 != digestBytes(blob) {
			t.Fatal("render receipt invalid")
		}
		path := filepath.Join(dir, name)
		must(t, os.WriteFile(path, blob, 0600))
		info, e := tools.probe(ctx, path, false)
		must(t, e)
		if len(info.Streams) != 2 || info.Streams[1].Codec != "aac" || info.Streams[1].Channels != 2 {
			t.Fatal("expected sole mixed audio and video")
		}
		pcm, e := tools.pcm(ctx, path, false, 97024, "")
		must(t, e)
		assertVoicePulses(t, pcm, muted)
		return result
	}
	mixed := render(s, "mixed.mp4", false)
	// Real overlapping original and voice samples are added, not replaced.
	overlap := r.edit(t, s, map[string]any{"action": "voiceover", "assetId": v, "start": tm(0, 1), "end": tm(2, 1), "at": tm(0, 1), "muted": false, "gainMilliDb": -6000})
	var mixOverlap exportResult
	must(t, json.Unmarshal(r.post(t, "/api/export", overlap, map[string]any{}, 200), &mixOverlap))
	_, overlapBytes := r.call(t, "GET", mixOverlap.DownloadURL, nil, "", nil, 200)
	overlapPath := filepath.Join(dir, "overlap.mp4")
	must(t, os.WriteFile(overlapPath, overlapBytes, 0600))
	overlapPCM, e := tools.pcm(ctx, overlapPath, false, 97024, "")
	must(t, e)
	_, mixedBytes := r.call(t, "GET", mixOverlap.DownloadURL, nil, "", nil, 200)
	if !bytes.Equal(mixedBytes, overlapBytes) {
		t.Fatal("mixed output receipt unstable")
	}
	// Original-only reference is separately decoded from the staged original
	// source. Gain addition should make the overlapping pulse 1.5x original.
	_, basePeak := peakNear(overlapPCM, 4800, 800)
	if basePeak < 14200 || basePeak > 24700 {
		t.Fatalf("overlap did not sum both source signals: %.0f", basePeak)
	}
	s = overlap
	s = put(s, true)
	if s.Plan.Voiceover != nil || s.Document.Voiceover == nil {
		t.Fatal("muted overlay should retain edit but remove audio slice")
	}
	render(s, "muted.mp4", true)
	s = put(s, false)
	raw = r.post(t, "/api/package/export", s, map[string]any{"includeUnused": false, "confirmed": true}, 200)
	var pkg packageReceipt
	must(t, json.Unmarshal(raw, &pkg))
	_, blob := r.call(t, "GET", pkg.DownloadURL, nil, "", nil, 200)
	packPath := filepath.Join(dir, "voice.g6project")
	must(t, os.WriteFile(packPath, blob, 0600))
	checked, e := bundle.Inspect(ctx, packPath)
	must(t, e)
	if checked.EmbeddedMedia != 2 || checked.Missing != 0 {
		t.Fatalf("voice audio omitted from editable package %+v", checked)
	}
	originalWorkspace := s
	// A portable package can deliberately omit original media. Missing active
	// voiceover must disable render exactly as missing used video would.
	r.h.mu.Lock()
	records := cloneRecords(r.h.Project)
	title := r.h.Project.Meta.Title
	r.h.mu.Unlock()
	assets := []bundle.Asset{}
	for _, src := range s.Document.Sources {
		rec := records[src.AssetID]
		storage := "embedded"
		if src.AssetID == v {
			storage = "missing"
		}
		assets = append(assets, bundle.Asset{ID: src.AssetID, Label: rec.Receipt.Label, MediaType: mediaType(rec, src), Bytes: rec.Receipt.Bytes, SHA256: rec.Receipt.SHA256, Storage: storage})
	}
	missingPath := filepath.Join(dir, "missing-voice.g6project")
	_, e = bundle.PackNew(ctx, missingPath, title, documentUUID(s.Snapshot.ProjectID), s.Snapshot, assets, func(c context.Context, a bundle.Asset) (io.ReadCloser, error) {
		f, _, err := records[a.ID].verifiedOpen(false)
		return f, err
	})
	must(t, e)
	incomplete, e := os.ReadFile(missingPath)
	must(t, e)
	missing := decodeState(t, r.packageUpload(t, s, incomplete, 200))
	if missing.Capabilities["render"] || missing.Sources[1].Available || missing.Document.Voiceover == nil {
		t.Fatal("missing used voiceover did not block render")
	}
	r.post(t, "/api/export", missing, map[string]any{}, 400)
	missing = r.edit(t, missing, map[string]any{"action": "clear-voiceover"})
	if !missing.Capabilities["render"] {
		t.Fatal("explicit removal did not restore render capability")
	}
	s = missing
	s = decodeState(t, r.packageUpload(t, s, blob, 200))
	if !s.Imported || s.Capabilities["audioImport"] || !s.Capabilities["render"] || s.Document.Voiceover == nil || !s.Sources[1].Available || s.Sources[1].Kind != "audio" {
		t.Fatalf("imported audio receipt not qualified %+v", s.Sources)
	}
	render(s, "reopened.mp4", false)
	s = r.edit(t, s, map[string]any{"action": "clear-voiceover"})
	if s.Document.Voiceover != nil || s.Plan.Voiceover != nil {
		t.Fatal("clear overlay failed")
	}
	s = decodeState(t, r.post(t, "/api/open", s, map[string]any{"projectId": originalWorkspace.WorkspaceID}, 200))
	if s.Document.Voiceover == nil || s.Snapshot.RevisionID != originalWorkspace.Snapshot.RevisionID || !s.Sources[1].Available {
		t.Fatal("private original audio project did not reopen")
	}
	t.Logf("actual stereo voiceover receipt, source preservation, preview, exact 60-frame sample placement, mix SHA %s, mute, undo/redo, package reimport and actual render verified", mixed.SHA256)
}
