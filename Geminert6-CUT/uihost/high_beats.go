package main

import (
	"context"
	"errors"
	"github.com/geminert6-art/cut/beatmarkers"
	"github.com/geminert6-art/cut/streammedia"
	"github.com/geminert6-art/cut/timeline2"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"time"
)

type highBeatReceipt struct {
	AssetID      string             `json:"assetId"`
	RenderSHA256 string             `json:"renderSha256"`
	PCMSHA256    string             `json:"pcmSha256"`
	Result       beatmarkers.Result `json:"result"`
}

func readBeatReceipt(path, id, renderHash, pcmHash string, samples int64) (highBeatReceipt, error) {
	var v highBeatReceipt
	b, e := readFileBounded(path, 4<<20)
	if e != nil {
		return v, e
	}
	if e = strictStruct(b, &v); e != nil || v.AssetID != id || v.RenderSHA256 != renderHash || v.PCMSHA256 != pcmHash || v.Result.Samples != samples || len(v.Result.Markers) > beatmarkers.DefaultMaxMarkers || v.Result.Model != beatmarkers.ModelID {
		return highBeatReceipt{}, errors.New("beat receipt scope differs")
	}
	previous := int64(-1)
	for _, m := range v.Result.Markers {
		if m.Sample <= previous || m.Sample >= samples || m.ConfidencePermille < 0 || m.ConfidencePermille > 1000 {
			return highBeatReceipt{}, errors.New("invalid beat marker")
		}
		previous = m.Sample
	}
	return v, nil
}
func (h *highWorkspace) beatMarkers(w http.ResponseWriter, r *http.Request) {
	if r.Method != "POST" {
		fail(w, 405, "POST required")
		return
	}
	o, e := highReadObject(w, r)
	if e != nil || !fields(o, "workspaceId", "revisionId", "assetId") {
		fail(w, 400, "Exact audio analysis scope required")
		return
	}
	id, e := str(o["assetId"])
	if e != nil || !assetID.MatchString(id) {
		fail(w, 400, "Invalid audio source")
		return
	}
	h.mu.Lock()
	if h.check() != nil || h.active == nil || !h.pinned(o) || h.highBusy() {
		h.mu.Unlock()
		fail(w, 409, "Current idle saved workspace required")
		return
	}
	d, e := h.active.J.Document()
	if e != nil {
		h.mu.Unlock()
		fail(w, 409, "Saved project unavailable")
		return
	}
	var src timeline2.Source
	for _, s := range d.Sources {
		if s.AssetID == id {
			src = s
			break
		}
	}
	a := h.active.Records[id]
	if src.Audio == nil || src.Video != nil || !a.available(src) || a.Receipt.PCM == nil {
		h.mu.Unlock()
		fail(w, 409, "Verified separate stereo PCM source required")
		return
	}
	input := a.renderAsset()
	pcm := *a.Receipt.PCM
	audio := *src.Audio
	dir := filepath.Join(h.active.Dir, "beats")
	if e = os.Mkdir(dir, 0700); e == nil {
		e = syncDir(h.active.Dir)
	} else if os.IsExist(e) {
		e = nil
	}
	if e != nil || ordinaryDir(dir) != nil {
		h.mu.Unlock()
		fail(w, 409, "Private beat storage unavailable")
		return
	}
	dest := filepath.Join(dir, id+"-"+input.SHA256+".json")
	if _, e = os.Lstat(dest); e == nil {
		receipt, x := readBeatReceipt(dest, id, input.SHA256, pcm.SHA256, audio.DurationSamples)
		h.mu.Unlock()
		if x != nil {
			fail(w, 409, "Saved beat analysis differs")
			return
		}
		jsonBody(w, 200, receipt)
		return
	} else if !os.IsNotExist(e) {
		h.mu.Unlock()
		fail(w, 409, "Beat storage unavailable")
		return
	}
	jobs := filepath.Join(h.active.Dir, "jobs")
	if e = os.Mkdir(jobs, 0700); e != nil && !os.IsExist(e) {
		h.mu.Unlock()
		fail(w, 409, "Private analysis directory unavailable")
		return
	}
	if ordinaryDir(jobs) != nil {
		h.mu.Unlock()
		fail(w, 409, "Private analysis directory changed")
		return
	}
	free, e := highFree(jobs)
	if e != nil || free < highReserveFloor {
		h.mu.Unlock()
		fail(w, 409, "Working storage unavailable for verified analysis")
		return
	}
	tmp, e := os.MkdirTemp(jobs, "beat-analysis-")
	if e != nil {
		h.mu.Unlock()
		fail(w, 409, "Private analysis stage unavailable")
		return
	}
	identity, e := os.Lstat(tmp)
	if e != nil {
		h.mu.Unlock()
		fail(w, 409, "Private stage identity unavailable")
		return
	}
	tools := streammedia.DirectTools{FFmpeg: h.tools.FFmpeg, FFprobe: h.tools.FFprobe}
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Minute)
	h.previewCancel = cancel
	h.wg.Add(1)
	h.mu.Unlock()
	defer func() {
		cancel()
		if i, e := os.Lstat(tmp); e == nil && i.IsDir() && os.SameFile(i, identity) {
			_ = os.RemoveAll(tmp)
		}
		h.mu.Lock()
		h.previewCancel = nil
		h.mu.Unlock()
		h.wg.Done()
	}()
	var reader io.ReadCloser
	window := timeline2.AudioInterval{SourceStartSample: 0, SourceEndSample: audio.DurationSamples}
	canonical, e := streammedia.VerifyCanonicalPCM(ctx, tools, input, audio, highMaxAsset, &pcm)
	if e == nil {
		reader, e = canonical.Slice(ctx, window)
	} else if errors.Is(e, streammedia.ErrNotCanonicalPCM) {
		if audio.DurationSamples*4 > free-highReserveFloor {
			fail(w, 409, "Working storage unavailable for noncanonical PCM analysis")
			return
		}
		spool, x := streammedia.SpoolSelectedPCM(ctx, tools, input, audio, filepath.Join(tmp, "verified.pcm"), highMaxAsset, audio.DurationSamples*4)
		if x != nil || spool.Evidence != pcm {
			fail(w, 409, "Exact source PCM proof failed")
			return
		}
		reader, e = spool.Slice(ctx, window)
	}
	if e != nil {
		fail(w, 409, "Verified sample reader unavailable")
		return
	}
	result, e := beatmarkers.Analyze(ctx, reader, audio.DurationSamples, beatmarkers.Options{})
	reader.Close()
	if e != nil || result.Samples != audio.DurationSamples {
		fail(w, 409, "Beat analysis could not qualify within the current budget")
		return
	}
	receipt := highBeatReceipt{AssetID: id, RenderSHA256: input.SHA256, PCMSHA256: pcm.SHA256, Result: result}
	raw, e := jsonBytes(receipt)
	h.mu.Lock()
	defer h.mu.Unlock()
	if e != nil || len(raw) > 4<<20 || h.check() != nil || !h.pinned(o) || ctx.Err() != nil || ordinaryDir(dir) != nil {
		fail(w, 409, "Analysis scope changed")
		return
	}
	if e = writeNew(dest, raw); e != nil || syncDir(dir) != nil {
		fail(w, 409, "Beat analysis could not be saved")
		return
	}
	if _, e = readBeatReceipt(dest, id, input.SHA256, pcm.SHA256, audio.DurationSamples); e != nil {
		fail(w, 409, "Beat readback differs")
		return
	}
	jsonBody(w, 200, receipt)
}
