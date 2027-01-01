//go:build windows && (amd64 || arm64) && go1.25

package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"

	"github.com/geminert6-art/cut/streammedia"
	"github.com/geminert6-art/cut/timeline2"
)

const windowsPairedMarker = "CUT.INTERNAL.WINDOWS.PAIRED.1"
const windowsLinkedRoomMarker = "CUT private Windows Linked Edit Room v1\n"

type windowsPairedHost struct{ *windowsDirectHost }

func newWindowsPairedWorkspaceForTests(path string, t mediaTools) (*highWorkspace, error) {
	if filepath.Base(path) != "paired-profile" || !filepath.IsAbs(path) || filepath.Clean(path) != path || !filepath.IsAbs(t.FFmpeg) || !filepath.IsAbs(t.FFprobe) {
		return nil, errors.New("explicit private paired qualification collection required")
	}
	root, e := timeline2.OpenWindowsHighStorage(path)
	fresh := false
	if errors.Is(e, os.ErrNotExist) {
		if e = timeline2.CreatePrivateJournalParent(path); e != nil {
			return nil, e
		}
		root, e = timeline2.OpenWindowsHighStorage(path)
		fresh = true
	}
	if e != nil {
		return nil, e
	}
	h, e := initWindowsHighCollection(root, path, t, fresh, windowsPairedMarker)
	if e != nil {
		return nil, e
	}
	h.nativeDirect = &windowsPairedHost{windowsDirectHost: &windowsDirectHost{paired: true}}
	return h, nil
}
func (x *windowsPairedHost) pairedImportAllowed(h *highWorkspace, kind string, size int64) bool {
	if h == nil || h.active == nil || kind != "paired-av" || size < 1 || size > streammedia.NativePairedSourceBytes {
		return false
	}
	p, ok := h.active.native.(*windowsHighProject)
	if !ok || !p.paired || p.Check() != nil {
		return false
	}
	d, e := h.active.J.Document()
	return e == nil && d.Output == timeline2.PilotOutput() && d.Duration == (timeline2.Time{Numerator: 1, Denominator: 30}) && len(d.Sources) == 0 && len(d.Tracks) == 0 && len(d.Transitions) == 0
}
func (x *windowsPairedHost) pairedTrim(h *highWorkspace, w http.ResponseWriter, r *http.Request, o map[string]json.RawMessage) {
	if h == nil || h.active == nil || h.highBusy() || !h.pinned(o) || r.URL.RawQuery != "" || !fields(o, "workspaceId", "revisionId", "trim") {
		fail(w, 409, "Current idle paired workspace required")
		return
	}
	p, ok := h.active.native.(*windowsHighProject)
	if !ok || !p.paired || p.Check() != nil {
		fail(w, 409, "Protected paired collection required")
		return
	}
	request, e := parsePairedTrim(o["trim"])
	if e != nil {
		fail(w, 400, "Exact linked source/frame interval required")
		return
	}
	doc, e := h.active.J.Document()
	if e != nil || len(doc.Sources) != 1 || doc.Sources[0].AssetID != request.AssetID || !timeline2.PairedPilotSource(doc.Sources[0]) {
		fail(w, 409, "Verified source unavailable")
		return
	}
	pin, e := h.captureCaptions()
	if e != nil || pin.Cues != 0 {
		fail(w, 409, "Only empty caption scope is admitted")
		return
	}
	_, manifest, e := windowsProtectedOriginal(h, doc, pin.Summary)
	if e != nil {
		fail(w, 409, "Selected source receipt changed")
		return
	}
	lease, e := p.assets.OpenVerifiedOriginalRenderLease(r.Context(), request.AssetID, manifest)
	if e != nil {
		fail(w, 409, "Selected source changed")
		return
	}
	defer lease.Close()
	if _, e = h.active.J.Apply(r.Context(), pin.RevisionID, timeline2.Command{Op: "paired-pilot-trim-v1", PairedTrim: &request}); e != nil {
		fail(w, 409, "Linked trim refused; saved revision unchanged or requires reopening")
		return
	}
	// User-facing Room revisions retire only the active ticket. The
	// independently qualified internal fixture behavior stays unchanged.
	if h.linkedPilot {
		x.close()
	}
	h.respond(w)
}
func (x *windowsPairedHost) prepare(h *highWorkspace, d timeline2.Document, c highCaptionSummary) (*windowsHighProject, []timeline2.HighAssetFile, error) {
	reservation, e := streammedia.AdmitProtectedPairedDocument(d)
	if e != nil || reservation > windowsDirectReservation {
		return nil, nil, errors.New("linked pair outside protected fixture bounds")
	}
	p, m, e := windowsProtectedOriginal(h, d, c)
	if e != nil || p == nil || !p.paired {
		return nil, nil, errors.New("protected paired original and empty scope required")
	}
	return p, m, nil
}
func (x *windowsPairedHost) profile(h *highWorkspace, d timeline2.Document, c highCaptionSummary) (string, error) {
	p, _, e := x.prepare(h, d, c)
	if e != nil {
		return "", e
	}
	if e = p.admitDirectBudget(); e != nil {
		return "", e
	}
	return streammedia.WindowsPairedFixtureProfile, nil
}
func (x *windowsPairedHost) start(h *highWorkspace, w http.ResponseWriter, request string, d timeline2.Document, c highCaptionPin) {
	p, m, e := x.prepare(h, d, c.Summary)
	if e != nil {
		fail(w, 409, "Protected linked A/V profile refused; previous output retained")
		return
	}
	x.startPrepared(h, w, request, d, c, p, m, nil)
}
func samePairedManifest(a, b []timeline2.HighAssetFile) bool {
	return len(a) == 2 && len(b) == 2 && a[0] == b[0] && a[1] == b[1]
}

// Reacquire from current saved record and check its exact protected original
// and receipt bytes. A stale output token cannot become an alias for another
// media selection, even if the displayed revision still exists.
func pairedCurrentSource(ctx context.Context, h *highWorkspace, d timeline2.Document, c highCaptionSummary, old []timeline2.HighAssetFile) error {
	p, m, e := windowsProtectedOriginal(h, d, c)
	if e != nil || p == nil || !p.paired || !samePairedManifest(m, old) {
		return errors.New("paired source receipt changed")
	}
	lease, e := p.assets.OpenVerifiedOriginalRenderLease(ctx, d.Sources[0].AssetID, m)
	if e != nil {
		return e
	}
	return lease.Close()
}
