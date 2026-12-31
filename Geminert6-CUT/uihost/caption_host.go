package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"time"

	"github.com/geminert6-art/cut/captions"
	captionstore "github.com/geminert6-art/cut/captions/store"
	"github.com/geminert6-art/cut/timeline"
)

type captionState struct {
	captionstore.Snapshot
	Capabilities map[string]bool `json:"capabilities"`
}

func captionDuration(d timeline.Document) (int64, error) {
	if len(d.Clips) == 0 {
		return 0, nil
	}
	p, e := d.Plan()
	if e != nil {
		return 0, e
	}
	// Exact output frame count rounded downward to the final complete ms;
	// timeline rates/duration are validated and bounded by the immutable core.
	n := p.Frames * 1000 * p.FrameRate.Denominator / p.FrameRate.Numerator
	if n < 0 || n > captions.MaxDurationMS {
		return 0, errors.New("caption duration outside profile")
	}
	return n, nil
}
func (p *project) captionJournal() (*captionstore.Journal, error) {
	if p.Caption != nil {
		return p.Caption, nil
	}
	c, e := captionstore.Open(filepath.Join(p.Dir, "captions"), p.Meta.slot())
	if e != nil {
		return nil, e
	}
	p.Caption = c
	return c, nil
}
func (p *project) captionState() (captionState, error) {
	h := p.J.Head()
	d, e := timeline.Parse(h.Timeline)
	if e != nil {
		return captionState{}, e
	}
	duration, e := captionDuration(d)
	if e != nil {
		return captionState{}, e
	}
	c, e := p.captionJournal()
	if e != nil {
		return captionState{}, e
	}
	s, e := c.Snapshot(h.RevisionID, duration)
	return captionState{s, map[string]bool{"edit": true, "import": true, "export": true}}, e
}
func (p *project) validateCaptionTimeline(d timeline.Document) error {
	duration, e := captionDuration(d)
	if e != nil {
		return e
	}
	c, e := p.captionJournal()
	if e != nil {
		return e
	}
	if e = c.ValidateTimeline(duration); e != nil {
		return mediaError("This timeline change would shorten past an existing caption. Shorten or remove that caption first.")
	}
	return nil
}
func (p *project) timelineHistoryTarget(action string) (timeline.Document, error) {
	dir := filepath.Join(p.Dir, "journal")
	if p.Meta.Imported {
		dir = filepath.Join(p.Dir, "bundle", "journal")
	}
	undo, redo := []int{}, []int{}
	read := func(n int) (timeline.Snapshot, error) {
		var s timeline.Snapshot
		b, e := readFileBounded(filepath.Join(dir, fmt.Sprintf("commit-%08d.json", n)), timeline.MaxDocument+4096)
		if e != nil {
			return s, e
		}
		if e = json.Unmarshal(b, &s); e != nil || s.Sequence != n {
			return s, errors.New("invalid local revision")
		}
		return s, nil
	}
	for n := 1; n <= p.J.Head().Sequence; n++ {
		s, e := read(n)
		if e != nil {
			return timeline.Document{}, e
		}
		switch s.Action {
		case "init":
			if n != 1 {
				return timeline.Document{}, errors.New("invalid history")
			}
		case "edit":
			undo = append(undo, n-1)
			redo = nil
		case "undo":
			if len(undo) == 0 {
				return timeline.Document{}, errors.New("invalid undo history")
			}
			undo = undo[:len(undo)-1]
			redo = append(redo, n-1)
		case "redo":
			if len(redo) == 0 {
				return timeline.Document{}, errors.New("invalid redo history")
			}
			redo = redo[:len(redo)-1]
			undo = append(undo, n-1)
		default:
			return timeline.Document{}, errors.New("invalid history")
		}
	}
	stack := undo
	if action == "redo" {
		stack = redo
	}
	if len(stack) == 0 {
		return timeline.Document{}, errors.New("no retained revision")
	}
	s, e := read(stack[len(stack)-1])
	if e != nil {
		return timeline.Document{}, e
	}
	if digestBytes(s.Timeline) != s.DocumentSHA256 {
		return timeline.Document{}, errors.New("historical document changed")
	}
	return timeline.Parse(s.Timeline)
}
func capRev(o map[string]json.RawMessage) (string, error) {
	v, e := str(o["captionRevision"])
	if e != nil || !hexDigest.MatchString(v) {
		return "", errors.New("combined caption revision required")
	}
	return v, nil
}
func captionCue(raw json.RawMessage) (captions.Cue, error) {
	o, e := object(raw)
	if e != nil || !fields(o, "startMs", "endMs", "text") {
		return captions.Cue{}, errors.New("exact plain caption cue required")
	}
	a, e := num(o["startMs"])
	if e != nil {
		return captions.Cue{}, e
	}
	b, e := num(o["endMs"])
	if e != nil {
		return captions.Cue{}, e
	}
	text, e := str(o["text"])
	if e != nil || len(text) > captions.MaxCueText {
		return captions.Cue{}, errors.New("caption text limit")
	}
	return captions.Cue{StartMS: a, EndMS: b, Text: text}, nil
}
func captionIndex(o map[string]json.RawMessage) (int, error) {
	n, e := num(o["index"])
	if e != nil || n < 0 || n >= captions.MaxCues {
		return 0, errors.New("invalid cue index")
	}
	return int(n), nil
}
func (h *host) captionGet(w http.ResponseWriter, r *http.Request) {
	rev, ok := strings.CutPrefix(r.URL.RawQuery, "revisionId=")
	if !ok || !assetID.MatchString(rev) {
		fail(w, 400, "Exact visible timeline revision required")
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.Project.J.Head().RevisionID != rev {
		fail(w, 409, "Timeline revision changed; review captions")
		return
	}
	s, e := h.Project.captionState()
	if e != nil {
		fail(w, 400, safeError(e))
		return
	}
	jsonBody(w, 200, s)
}
func captionError(e error) string {
	if errors.Is(e, captionstore.ErrDurabilityUnconfirmed) {
		return "Caption revision may be saved; directory durability not confirmed. Refresh and review."
	}
	if e != nil {
		return "Caption change rejected: check text, non-overlapping cue order and current timeline duration."
	}
	return ""
}
func (h *host) captionEdit(w http.ResponseWriter, r *http.Request) {
	o, e := readObject(w, r)
	if e != nil {
		fail(w, 400, "Invalid caption request")
		return
	}
	rev, e := revision(o)
	if e != nil {
		fail(w, 400, e.Error())
		return
	}
	expected, e := capRev(o)
	if e != nil {
		fail(w, 400, e.Error())
		return
	}
	action, e := str(o["action"])
	if e != nil {
		fail(w, 400, "Caption action required")
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.stopping {
		fail(w, 409, "CUT is closing")
		return
	}
	p := h.Project
	if p.J.Head().RevisionID != rev {
		fail(w, 409, "Timeline changed; review captions")
		return
	}
	s, e := p.captionState()
	if e != nil {
		fail(w, 400, safeError(e))
		return
	}
	if s.Revision != expected {
		fail(w, 409, "Caption or timeline revision changed; refresh and review")
		return
	}
	c, e := p.captionJournal()
	if e != nil {
		fail(w, 400, safeError(e))
		return
	}
	duration := s.DurationMS
	var out captionstore.Snapshot
	switch action {
	case "insert":
		if !fields(o, "revisionId", "captionRevision", "action", "cue") {
			fail(w, 400, "Invalid insert fields")
			return
		}
		cue, e := captionCue(o["cue"])
		if e != nil {
			fail(w, 400, e.Error())
			return
		}
		out, e = c.Apply(expected, rev, duration, func(t captions.Track) (captions.Track, error) { return t.Insert(cue, duration) })
		if e != nil {
			fail(w, 400, captionError(e))
			return
		}
	case "replace":
		if !fields(o, "revisionId", "captionRevision", "action", "index", "cue") {
			fail(w, 400, "Invalid replace fields")
			return
		}
		idx, e := captionIndex(o)
		if e != nil {
			fail(w, 400, e.Error())
			return
		}
		cue, e := captionCue(o["cue"])
		if e != nil {
			fail(w, 400, e.Error())
			return
		}
		out, e = c.Apply(expected, rev, duration, func(t captions.Track) (captions.Track, error) { return t.Replace(idx, cue, duration) })
		if e != nil {
			fail(w, 400, captionError(e))
			return
		}
	case "remove":
		if !fields(o, "revisionId", "captionRevision", "action", "index") {
			fail(w, 400, "Invalid remove fields")
			return
		}
		idx, e := captionIndex(o)
		if e != nil {
			fail(w, 400, e.Error())
			return
		}
		out, e = c.Apply(expected, rev, duration, func(t captions.Track) (captions.Track, error) { return t.Remove(idx, duration) })
		if e != nil {
			fail(w, 400, captionError(e))
			return
		}
	case "undo", "redo":
		if !fields(o, "revisionId", "captionRevision", "action") {
			fail(w, 400, "Invalid history request")
			return
		}
		if action == "undo" {
			if !s.CanUndo {
				fail(w, 409, "No valid caption undo")
				return
			}
			out, e = c.Undo(expected, rev, duration)
		} else {
			if !s.CanRedo {
				fail(w, 409, "No valid caption redo")
				return
			}
			out, e = c.Redo(expected, rev, duration)
		}
		if e != nil {
			fail(w, 400, captionError(e))
			return
		}
	default:
		fail(w, 400, "Unsupported caption action")
		return
	}
	jsonBody(w, 200, captionState{out, s.Capabilities})
}
func (h *host) importCaption(w http.ResponseWriter, r *http.Request) {
	if len(r.Header.Values("Content-Type")) != 1 {
		fail(w, 400, "One selected sidecar required")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, captions.MaxBytes+65536)
	defer r.Body.Close()
	m, e := r.MultipartReader()
	if e != nil {
		fail(w, 400, "Select an SRT or WebVTT file")
		return
	}
	p1, e := m.NextPart()
	if e != nil {
		fail(w, 400, "Timeline revision required")
		return
	}
	rev, e := smallPart(p1, "revisionId", 64)
	if e != nil || !assetID.MatchString(rev) {
		fail(w, 400, "Exact timeline revision required")
		return
	}
	p2, e := m.NextPart()
	if e != nil {
		fail(w, 400, "Caption revision required")
		return
	}
	expected, e := smallPart(p2, "captionRevision", 64)
	if e != nil || !hexDigest.MatchString(expected) {
		fail(w, 400, "Combined caption revision required")
		return
	}
	p3, e := m.NextPart()
	if e != nil {
		fail(w, 400, "Sidecar format required")
		return
	}
	kind, e := smallPart(p3, "format", 8)
	if e != nil || (kind != "srt" && kind != "vtt") {
		fail(w, 400, "Select SRT or WebVTT")
		return
	}
	p4, e := m.NextPart()
	if e != nil || p4.FormName() != "file" || p4.FileName() == "" {
		fail(w, 400, "Select one caption file")
		return
	}
	b, e := io.ReadAll(io.LimitReader(p4, captions.MaxBytes+1))
	p4.Close()
	if e != nil || len(b) > captions.MaxBytes {
		fail(w, 400, "Caption file exceeds size limit")
		return
	}
	if extra, e := m.NextPart(); e != io.EOF {
		if extra != nil {
			extra.Close()
		}
		fail(w, 400, "Only one caption sidecar is allowed")
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	p := h.Project
	if h.stopping || p.J.Head().RevisionID != rev {
		fail(w, 409, "Timeline changed; review captions")
		return
	}
	s, e := p.captionState()
	if e != nil {
		fail(w, 400, safeError(e))
		return
	}
	if s.Revision != expected {
		fail(w, 409, "Caption revision changed; review before import")
		return
	}
	track, e := captions.ParseSidecar(b, kind, s.DurationMS)
	if e != nil {
		fail(w, 400, captionError(e))
		return
	}
	c, e := p.captionJournal()
	if e != nil {
		fail(w, 400, safeError(e))
		return
	}
	out, e := c.Apply(expected, rev, s.DurationMS, func(captions.Track) (captions.Track, error) { return track, nil })
	if e != nil {
		fail(w, 400, captionError(e))
		return
	}
	jsonBody(w, 200, captionState{out, s.Capabilities})
}
func captionQuery(q string) (rev, capRev, kind string, ok bool) {
	a := strings.Split(q, "&")
	if len(a) != 3 {
		return
	}
	rev, p := strings.CutPrefix(a[0], "revisionId=")
	capRev, qok := strings.CutPrefix(a[1], "captionRevision=")
	kind, r := strings.CutPrefix(a[2], "format=")
	ok = p && qok && r && assetID.MatchString(rev) && hexDigest.MatchString(capRev) && (kind == "srt" || kind == "vtt")
	return
}
func (h *host) exportCaption(w http.ResponseWriter, r *http.Request) {
	rev, expected, kind, ok := captionQuery(r.URL.RawQuery)
	if !ok {
		fail(w, 400, "Exact timeline/caption revisions and sidecar format required")
		return
	}
	h.mu.Lock()
	p := h.Project
	if p.J.Head().RevisionID != rev {
		h.mu.Unlock()
		fail(w, 409, "Timeline changed; review before download")
		return
	}
	s, e := p.captionState()
	if e != nil {
		h.mu.Unlock()
		fail(w, 400, safeError(e))
		return
	}
	current := s.Revision == expected
	h.mu.Unlock()
	if !current {
		fail(w, 409, "Caption revision changed; review before download")
		return
	}
	b, e := s.Track.Sidecar(kind, s.DurationMS)
	if e != nil {
		fail(w, 400, captionError(e))
		return
	}
	mime := "application/x-subrip"
	if kind == "vtt" {
		mime = "text/vtt; charset=utf-8"
	}
	name := "CUT-captions." + kind
	w.Header().Set("Content-Type", mime)
	w.Header().Set("Content-Disposition", "attachment; filename="+name)
	http.ServeContent(w, r, name, time.Time{}, bytes.NewReader(b))
}
