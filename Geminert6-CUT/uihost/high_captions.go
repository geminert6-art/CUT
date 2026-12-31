package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"

	"github.com/geminert6-art/cut/captions/stylev2"
	captionhistory "github.com/geminert6-art/cut/captions/stylev2/history"
	"github.com/geminert6-art/cut/timeline2"
)

// This API only runs behind the original authenticated, same-origin loopback
// high workspace. It never opens a client path or modifies an R0 caption lane.
type highCaptionJournal = captionhistory.Journal
type highCaptionSummary = captionhistory.Summary
type highCaptionPin = captionhistory.Snapshot

const highCaptionRequest = stylev2.MaxDocument + 4096

func (p *highProject) openCaptions(ctx context.Context, head timeline2.Head, d timeline2.Document) error {
	j, e := captionhistory.Open(ctx, p.Dir, p.Meta.ProjectID, p.Meta.ID, head.RevisionID, d.Duration)
	if e == nil {
		p.Captions = j
	}
	return e
}
func (p *highProject) close() {
	if p.Captions != nil {
		_ = p.Captions.Close()
	}
	if p.J != nil {
		_ = p.J.Close()
	}
}
func (h *highWorkspace) captureCaptions() (highCaptionPin, error) {
	if h.active == nil || h.active.Captions == nil {
		return highCaptionPin{}, errors.New("no open styled caption lane")
	}
	head, e := h.active.J.Head()
	if e != nil {
		return highCaptionPin{}, e
	}
	d, e := timeline2.Parse(head.Timeline)
	if e != nil {
		return highCaptionPin{}, e
	}
	return h.active.Captions.Snapshot(head.RevisionID, d.Duration)
}
func (h *highWorkspace) getCaptions(w http.ResponseWriter) {
	s, e := h.captureCaptions()
	if e != nil {
		fail(w, 409, "Open a saved high-profile project with readable caption history")
		return
	}
	jsonBody(w, 200, s)
}
func captionKeys(o map[string]json.RawMessage, extra ...string) bool {
	return fields(o, append([]string{"workspaceId", "revisionId", "captionRevisionId"}, extra...)...)
}
func yes(o map[string]json.RawMessage, k string) bool           { return string(o[k]) == "true" }
func captionText(o map[string]json.RawMessage, k string) string { s, _ := str(o[k]); return s }
func (h *highWorkspace) captionOperation(w http.ResponseWriter, r *http.Request, o map[string]json.RawMessage) {
	path := r.URL.Path
	if h.active == nil || !h.pinned(o) {
		fail(w, 409, "Timeline changed; refresh before using captions")
		return
	}
	snap, e := h.captureCaptions()
	if e != nil {
		fail(w, 409, "Styled caption history unavailable; reopen project")
		return
	}
	expected := captionText(o, "captionRevisionId")
	if expected != snap.CaptionRevisionID {
		fail(w, 409, "Caption revision changed; refresh and review")
		return
	}
	if path != "/api/high/captions/export" && h.highBusy() {
		fail(w, 409, "Wait for the active project job before editing captions")
		return
	}
	save := func(b []byte) {
		next, err := h.active.Captions.Save(r.Context(), snap.RevisionID, expected, snap.Duration, b)
		if err != nil {
			fail(w, 409, "Caption revision was not acknowledged; refresh before retrying")
			return
		}
		jsonBody(w, 200, next)
	}
	switch path {
	case "/api/high/captions/undo", "/api/high/captions/redo":
		if !captionKeys(o) {
			fail(w, 400, "Exact caption history request required")
			return
		}
		next, err := h.active.Captions.Move(r.Context(), snap.RevisionID, expected, snap.Duration, path == "/api/high/captions/redo")
		if err != nil {
			fail(w, 409, "No valid caption history step, or saved history changed")
			return
		}
		jsonBody(w, 200, next)
	case "/api/high/captions/edit":
		op := captionText(o, "op")
		keys := []string{"op", "cueId"}
		if op != "delete" {
			keys = append(keys, "value")
		}
		if !captionKeys(o, keys...) {
			fail(w, 400, "Exact cue, operation, and value required")
			return
		}
		track, err := stylev2.Decode(snap.TrackJSON, snap.Duration)
		if err != nil {
			fail(w, 409, "Saved caption track is unreadable")
			return
		}
		b, err := stylev2.EditCue(track, snap.Duration, op, captionText(o, "cueId"), o["value"])
		if err != nil {
			fail(w, 400, err.Error())
			return
		}
		save(b)
	case "/api/high/captions/import":
		format := captionText(o, "format")
		if !yes(o, "replaceAll") {
			fail(w, 400, "Import replaces the whole caption lane; explicitly confirm replaceAll")
			return
		}
		var b []byte
		var err error
		if format == "stylev2" && captionKeys(o, "format", "replaceAll", "track") {
			var tr stylev2.Track
			tr, err = stylev2.Decode(o["track"], snap.Duration)
			if err == nil {
				b, err = tr.CanonicalBytes(snap.Duration)
			}
		} else if (format == "srt" || format == "vtt") && captionKeys(o, "format", "replaceAll", "text", "style") {
			text, tErr := str(o["text"])
			if tErr != nil {
				fail(w, 400, "Sidecar text must be a string")
				return
			}
			b, err = stylev2.ImportPlain([]byte(text), format, o["style"], snap.Duration)
		} else {
			fail(w, 400, "Use complete stylev2 JSON, or plain SRT/VTT with an explicit full base style")
			return
		}
		if err != nil {
			fail(w, 400, err.Error())
			return
		}
		save(b)
	case "/api/high/captions/export":
		format := captionText(o, "format")
		if format == "stylev2" && captionKeys(o, "format") {
			jsonBody(w, 200, snap)
			return
		}
		if !captionKeys(o, "format", "allowPlain", "timing") || (format != "srt" && format != "vtt") {
			fail(w, 400, "Choose lossless stylev2 or explicitly text-only SRT/VTT")
			return
		}
		track, err := stylev2.Decode(snap.TrackJSON, snap.Duration)
		if err != nil {
			fail(w, 409, "Saved caption track unreadable")
			return
		}
		out, err := stylev2.ExportPlain(track, format, captionText(o, "timing"), yes(o, "allowPlain"), snap.Duration)
		if err != nil {
			fail(w, 400, err.Error())
			return
		}
		jsonBody(w, 200, struct {
			highCaptionSummary
			Sidecar stylev2.PlainExport `json:"sidecar"`
		}{snap.Summary, out})
	default:
		fail(w, 404, "Unknown caption operation")
	}
}
