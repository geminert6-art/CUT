package main

import (
	"context"
	"encoding/json"
	"github.com/geminert6-art/cut/captions/raster"
	"github.com/geminert6-art/cut/captions/stylev2"
	"github.com/geminert6-art/cut/streammedia"
	"net/http"
	"strconv"
	"time"
)

func (h *highWorkspace) programFrame(w http.ResponseWriter, r *http.Request) {
	if r.Method != "POST" {
		fail(w, 405, "POST required")
		return
	}
	o, e := highReadObject(w, r)
	if e != nil || !fields(o, "workspaceId", "revisionId", "captionRevisionId", "frame") {
		fail(w, 400, "Exact program preview scope required")
		return
	}
	var ordinal int64
	if e = json.Unmarshal(o["frame"], &ordinal); e != nil || ordinal < 0 {
		fail(w, 400, "Invalid output frame")
		return
	}
	h.mu.Lock()
	if h.check() != nil || h.active == nil || !h.pinned(o) || h.highBusy() {
		h.mu.Unlock()
		fail(w, 409, "Current idle saved workspace required")
		return
	}
	cp, e := h.captureCaptions()
	captionRev, ce := str(o["captionRevisionId"])
	if e != nil || ce != nil || captionRev != cp.CaptionRevisionID {
		h.mu.Unlock()
		fail(w, 409, "Current caption revision required")
		return
	}
	rev, _ := str(o["revisionId"])
	ws, _ := str(o["workspaceId"])
	d, e := h.active.J.Document()
	if e != nil {
		h.mu.Unlock()
		fail(w, 409, "Saved timeline unavailable")
		return
	}
	plan, e := d.Plan()
	if e != nil || ordinal >= plan.Frames {
		h.mu.Unlock()
		fail(w, 400, "Output frame outside project")
		return
	}
	var styled *streammedia.DirectCaptionSpec
	if cp.Cues > 0 {
		if cp.Cues > highStyledCues || digestBytes(cp.TrackJSON) != cp.TrackSHA256 {
			h.mu.Unlock()
			fail(w, 409, "Caption preview receipt unavailable")
			return
		}
		tr, e := stylev2.Decode(cp.TrackJSON, cp.Duration)
		if e != nil {
			h.mu.Unlock()
			fail(w, 409, "Caption track invalid")
			return
		}
		face := raster.BundledFace()
		styled = &streammedia.DirectCaptionSpec{Track: tr, Face: face, MaxCues: highStyledCues, MaxPixelWork: highStyledPixelWork}
	}
	records := map[string]streammedia.DirectAsset{}
	for _, s := range d.Sources {
		a := h.active.Records[s.AssetID]
		if a.available(s) {
			records[s.AssetID] = a.renderAsset()
		}
	}
	luts := highRenderLUTs(h.active, d)
	ctx, cancel := context.WithTimeout(r.Context(), 50*time.Second)
	h.previewCancel = cancel
	h.wg.Add(1)
	tools := streammedia.DirectTools{FFmpeg: h.tools.FFmpeg, FFprobe: h.tools.FFprobe}
	h.mu.Unlock()
	defer func() { cancel(); h.mu.Lock(); h.previewCancel = nil; h.mu.Unlock(); h.wg.Done() }()
	result, e := streammedia.PreviewProgramFrame(ctx, tools, d, records, ordinal, streammedia.ProgramPreviewOptions{MaxAssetBytes: highMaxAsset, MaxDecodedFrames: 120000, MaxWidth: 960, MaxHeight: 960, StyledCaptions: styled, LUTs: luts})
	if e != nil || result == nil || len(result.PNG) == 0 || len(result.PNG) > 8<<20 || result.Frame != ordinal || digestBytes(result.PNG) != result.SHA256 {
		fail(w, 409, "Program frame could not be qualified within this preview budget")
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.check() != nil || h.active == nil || !h.pinned(o) || ctx.Err() != nil {
		fail(w, 409, "Program preview scope changed")
		return
	}
	latest, e := h.captureCaptions()
	if e != nil || latest.CaptionRevisionID != captionRev || latest.TrackSHA256 != cp.TrackSHA256 {
		fail(w, 409, "Caption preview scope changed")
		return
	}
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("Content-Length", strconv.Itoa(len(result.PNG)))
	w.Header().Set("X-CUT-Workspace", ws)
	w.Header().Set("X-CUT-Revision", rev)
	w.Header().Set("X-CUT-Caption-Revision", captionRev)
	w.Header().Set("X-CUT-Frame", strconv.FormatInt(ordinal, 10))
	w.Header().Set("X-CUT-Frame-SHA256", result.SHA256)
	w.WriteHeader(200)
	_, _ = w.Write(result.PNG)
}
