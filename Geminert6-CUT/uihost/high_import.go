package main

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/geminert6-art/cut/stillmedia"
	"github.com/geminert6-art/cut/streammedia"
	"github.com/geminert6-art/cut/timeline"
	"github.com/geminert6-art/cut/timeline2"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

const highChunk int64 = 8 << 20
const highReserveFloor int64 = 128 << 20

type highImport struct {
	ID, RequestID, Workspace, Revision, Kind, Label string
	Total, Received                                 int64
	State, Error, AcceptedRevision, AssetID         string
	Project                                         *highProject
	Stage                                           string
	StageInfo                                       os.FileInfo
	File                                            highUploadWriter
	native                                          nativeHighUpload
	Ctx                                             context.Context
	Cancel                                          context.CancelFunc
}
type highImportView struct {
	ID               string `json:"id"`
	RequestID        string `json:"requestId"`
	WorkspaceID      string `json:"workspaceId"`
	RevisionID       string `json:"revisionId"`
	State            string `json:"state"`
	Kind             string `json:"kind"`
	Label            string `json:"label"`
	Total            int64  `json:"total"`
	Received         int64  `json:"received"`
	Error            string `json:"error,omitempty"`
	AcceptedRevision string `json:"acceptedRevision,omitempty"`
	AssetID          string `json:"assetId,omitempty"`
}

func (j *highImport) view() highImportView {
	return highImportView{j.ID, j.RequestID, j.Workspace, j.Revision, j.State, j.Kind, j.Label, j.Total, j.Received, j.Error, j.AcceptedRevision, j.AssetID}
}
func (j *highImport) busy() bool {
	return j != nil && (j.State == "uploading" || j.State == "verifying")
}
func (h *highWorkspace) highBusy() bool {
	return h.importJob.busy() || h.renderJob.busy() || h.previewCancel != nil
}
func highUsage(p *highProject) (int64, error) {
	if p.native != nil {
		return p.native.Usage()
	}
	entries, e := os.ReadDir(filepath.Join(p.Dir, "assets"))
	if e != nil || len(entries) > 2*timeline2.MaxSources {
		return 0, errors.New("asset directory bound")
	}
	var total int64
	for _, d := range entries {
		n := d.Name()
		if !d.IsDir() || (!assetID.MatchString(n) && !(strings.HasPrefix(n, ".selected-") && assetID.MatchString(strings.TrimPrefix(n, ".selected-")))) {
			return 0, errors.New("unexpected private asset member")
		}
		dir := filepath.Join(p.Dir, "assets", n)
		if ordinaryDir(dir) != nil {
			return 0, errors.New("asset directory changed")
		}
		files, e := os.ReadDir(dir)
		if e != nil || len(files) > 5 {
			return 0, errors.New("asset files differ")
		}
		for _, f := range files {
			if f.Name() != "original.mp4" && f.Name() != "receipt.json" && f.Name() != "proxy.mp4" && f.Name() != "proxy.wav" && f.Name() != "proxy.json" && f.Name() != "normalized.wav" && f.Name() != "normalized.mp4" {
				return 0, errors.New("unexpected asset file")
			}
			i, e := os.Lstat(filepath.Join(dir, f.Name()))
			if e != nil || !i.Mode().IsRegular() || i.Size() < 0 || i.Size() > highMaxProject-total {
				return 0, errors.New("asset storage bound")
			}
			total += i.Size()
		}
	}
	return total, nil
}
func (j *highImport) cleanup() bool {
	if j.File != nil {
		_ = j.File.Close()
		j.File = nil
	}
	if j.native != nil {
		n := j.native
		j.native = nil
		return n.Abort() == nil
	}
	if j.Stage == "" {
		return true
	}
	i, e := os.Lstat(j.Stage)
	if os.IsNotExist(e) {
		j.Stage = ""
		return true
	}
	if e != nil || !i.IsDir() || i.Mode()&os.ModeSymlink != 0 || j.StageInfo == nil || !os.SameFile(i, j.StageInfo) {
		return false
	}
	if e = os.RemoveAll(j.Stage); e != nil {
		return false
	}
	j.Stage = ""
	return true
}
func (h *highWorkspace) finishImport(j *highImport, state, msg string) {
	j.State = state
	j.Error = msg
	if j.Cancel != nil {
		j.Cancel()
	}
	if !j.cleanup() {
		j.State = "needs-review"
		j.Error = "Private staging cleanup unconfirmed; original retained"
	}
}
func (h *highWorkspace) startImport(w http.ResponseWriter, r *http.Request, o map[string]json.RawMessage) {
	if !fields(o, "workspaceId", "revisionId", "requestId", "kind", "label", "bytes") {
		fail(w, 400, "Invalid selected source request")
		return
	}
	ws, a := str(o["workspaceId"])
	rev, b := str(o["revisionId"])
	req, c := str(o["requestId"])
	kind, d := str(o["kind"])
	name, f := str(o["label"])
	size, g := num(o["bytes"])
	paired, pairedHost := h.nativeDirect.(nativeHighPairedHost)
	if a != nil || b != nil || c != nil || d != nil || f != nil || g != nil || !assetID.MatchString(req) || !assetID.MatchString(ws) || !assetID.MatchString(rev) || (kind != "video" && kind != "audio" && kind != "audio-normalized" && kind != "video-normalized" && kind != "video-normalized-confirm" && kind != "image" && !(pairedHost && kind == "paired-av")) || size < 1 || size > highMaxAsset || (kind == "image" && size > stillmedia.MaxBytes) {
		fail(w, 400, "Invalid source receipt or byte ceiling")
		return
	}
	if h.pilotLimited() && (kind != "video" || size > 4<<20) {
		fail(w, 400, "One silent MP4 of at most 4 MiB is required")
		return
	}
	name = label(name)
	if h.native != nil && (kind == "image" || kind == "audio-normalized" || kind == "video-normalized" || kind == "video-normalized-confirm" || h.tools.FFprobe == "" || h.tools.FFmpeg == "") {
		fail(w, 409, "Native qualification currently accepts only exact video or PCM original imports")
		return
	}
	if old := h.importRequests[req]; old != nil {
		if old.Workspace != ws || old.Revision != rev || (old.Kind != "" && (old.Kind != kind || old.Label != name || old.Total != size)) {
			fail(w, 409, "Request identity already bound")
			return
		}
		jsonBody(w, 200, old.view())
		return
	}
	if h.active == nil || !h.pinned(o) || h.highBusy() || len(h.importRequests) >= 512 {
		fail(w, 409, "Source selection requires current idle workspace")
		return
	}
	if pairedHost && !paired.pairedImportAllowed(h, kind, size) {
		fail(w, 409, "One selected paired MP4 is required")
		return
	}
	if h.pilotLimited() {
		doc, x := h.active.J.Document()
		if x != nil || !timeline2.PilotShape(doc) || len(doc.Sources) != 0 {
			fail(w, 409, "Create a new trim project for a different source")
			return
		}
	}
	used, e := highUsage(h.active)
	free, x := highFree(h.active.Dir)
	if e != nil || x != nil || size > highMaxProject-used-maxReceipt || free < highReserveFloor || size > free-highReserveFloor {
		fail(w, 409, "Insufficient verified private storage")
		return
	}
	id, e := timeline.NewID()
	if e != nil {
		fail(w, 500, "Job ID unavailable")
		return
	}
	asset, e := timeline.NewID()
	if e != nil {
		fail(w, 500, "Asset ID unavailable")
		return
	}
	var stage string
	var info os.FileInfo
	var file highUploadWriter
	var native nativeHighUpload
	if h.active.native != nil {
		native, file, e = h.active.native.BeginImport(asset, size)
		if e != nil {
			fail(w, 409, "Protected native staging unavailable")
			return
		}
	} else {
		stage = filepath.Join(h.active.Dir, "assets", ".selected-"+id)
		if e = os.Mkdir(stage, 0700); e != nil {
			fail(w, 409, "Staging unavailable")
			return
		}
		info, e = os.Lstat(stage)
		if e != nil {
			fail(w, 409, "Staging retained for review")
			return
		}
		file, e = os.OpenFile(filepath.Join(stage, "original.mp4"), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
		if e != nil {
			fail(w, 409, "Staging retained for review")
			return
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	j := &highImport{ID: id, RequestID: req, Workspace: ws, Revision: rev, Kind: kind, Label: name, Total: size, State: "uploading", Project: h.active, Stage: stage, StageInfo: info, File: file, native: native, Ctx: ctx, Cancel: cancel, AssetID: asset}
	h.importJob = j
	h.importRequests[req] = j
	jsonBody(w, 200, j.view())
}
func (h *highWorkspace) chunkImport(w http.ResponseWriter, r *http.Request, id string) {
	j := h.importJob
	if j == nil || j.ID != id || j.State != "uploading" || j.Project != h.active || r.Header.Get("Content-Type") != "application/octet-stream" {
		fail(w, 409, "No matching receiving source job")
		return
	}
	off, e := strconv.ParseInt(r.Header.Get("X-CUT-Offset"), 10, 64)
	n := r.ContentLength
	if e != nil || strconv.FormatInt(off, 10) != r.Header.Get("X-CUT-Offset") || off != j.Received || n < 1 || n > highChunk || n > j.Total-off {
		fail(w, 409, "Unexpected source chunk offset or length")
		return
	}
	free, e := highFree(j.Project.Dir)
	if e != nil || free < highReserveFloor+n {
		h.finishImport(j, "failed", "Private disk budget exhausted")
		fail(w, 409, "Insufficient storage")
		return
	}
	// At most one bounded chunk is buffered; broken uploads never change
	// the committed count or enter the verification phase.
	r.Body = http.MaxBytesReader(w, r.Body, highChunk)
	defer r.Body.Close()
	buf, e := io.ReadAll(r.Body)
	if e != nil || int64(len(buf)) != n {
		fail(w, 400, "Incomplete source chunk")
		return
	}
	if e = r.Context().Err(); e != nil {
		fail(w, 409, "Chunk cancelled")
		return
	}
	k, e := j.File.Write(buf)
	if e != nil || int64(k) != n {
		h.finishImport(j, "failed", "Private source copy failed")
		fail(w, 409, "Private copy failed")
		return
	}
	j.Received += n
	jsonBody(w, 200, j.view())
}
func (h *highWorkspace) beginVerifyImport(w http.ResponseWriter, r *http.Request, o map[string]json.RawMessage) {
	if !fields(o, "workspaceId", "revisionId", "requestId") {
		fail(w, 400, "Exact job scope required")
		return
	}
	req, e := str(o["requestId"])
	j := h.importRequests[req]
	ws, _ := str(o["workspaceId"])
	rev, _ := str(o["revisionId"])
	if e != nil || j == nil || j.Workspace != ws || j.Revision != rev {
		fail(w, 409, "Job scope differs")
		return
	}
	if j.State != "uploading" {
		jsonBody(w, 200, j.view())
		return
	}
	if j != h.importJob || j.Project != h.active || !h.pinned(o) || j.Received != j.Total {
		fail(w, 409, "Source incomplete or workspace changed")
		return
	}
	e = j.File.Sync()
	if ce := j.File.Close(); e == nil {
		e = ce
	}
	j.File = nil
	if e != nil {
		h.finishImport(j, "failed", "Private copy flush failed")
		fail(w, 409, "Copy flush failed")
		return
	}
	j.State = "verifying"
	h.wg.Add(1)
	go h.verifyImport(j)
	jsonBody(w, 200, j.view())
}
func (h *highWorkspace) cancelImport(w http.ResponseWriter, o map[string]json.RawMessage) {
	if !fields(o, "workspaceId", "revisionId", "requestId") {
		fail(w, 400, "Exact job scope required")
		return
	}
	ws, a := str(o["workspaceId"])
	rev, b := str(o["revisionId"])
	req, c := str(o["requestId"])
	if a != nil || b != nil || c != nil || !assetID.MatchString(req) {
		fail(w, 400, "Invalid request ID")
		return
	}
	j := h.importRequests[req]
	if j == nil {
		if !h.pinned(o) || h.active == nil || len(h.importRequests) >= 512 {
			fail(w, 409, "Current workspace required")
			return
		}
		id, e := timeline.NewID()
		if e != nil {
			fail(w, 500, "Job ID unavailable")
			return
		}
		j = &highImport{ID: id, RequestID: req, Workspace: ws, Revision: rev, State: "cancelled"}
		h.importRequests[req] = j
	} else if j.Workspace != ws || j.Revision != rev {
		fail(w, 409, "Request scope differs")
		return
	} else if j.State == "uploading" {
		h.finishImport(j, "cancelled", "")
	} else if j.State == "verifying" {
		j.Cancel()
	}
	jsonBody(w, 200, j.view())
}
func (h *highWorkspace) verifyImport(j *highImport) {
	defer h.wg.Done()
	ctx, cancel := context.WithTimeout(j.Ctx, 10*time.Minute)
	defer cancel()
	path := filepath.Join(j.Stage, "original.mp4")
	var hash string
	var i os.FileInfo
	var e error
	var locked *os.File
	if j.native != nil {
		hash, i, locked, path, e = j.native.SealOriginal(ctx)
	} else {
		hash, i, e = highHash(ctx, path, highMaxAsset)
	}
	src := timeline2.Source{AssetID: j.AssetID}
	var pcm *streammedia.PCMEvidence
	var norm *highNormalized
	var stillProof *stillmedia.Info
	if e == nil && i.Size() == j.Total {
		t := streammedia.DirectTools{FFmpeg: h.tools.FFmpeg, FFprobe: h.tools.FFprobe}
		if j.Kind == "paired-av" {
			if _, ok := h.nativeDirect.(nativeHighPairedHost); !ok || locked == nil || j.native == nil {
				e = errors.New("paired original is not a protected selection")
			} else {
				var proof streammedia.PCMEvidence
				src, proof, e = streammedia.DiscoverProtectedPairedOriginal(ctx, t, path, j.AssetID, locked, j.Total)
				if e == nil {
					pcm = &proof
				}
			}
		} else if j.Kind == "image" {
			raw, x := readFileBounded(path, stillmedia.MaxBytes)
			e = x
			if e == nil {
				im, x := stillmedia.DecodeContext(ctx, raw)
				e = x
				if e == nil {
					info := im.Info()
					if info.SHA256 != hash {
						e = errors.New("still source changed")
					} else {
						src, e = timeline2.NewStillSource(j.AssetID, timeline2.Still{Format: info.Format, Width: info.Width, Height: info.Height, HasAlpha: info.HasAlpha})
						if e == nil {
							stillProof = &info
						}
					}
				}
			}
		} else if j.Kind == "video" {
			var v timeline2.Video
			var x error
			if h.pilotLimited() {
				v, x = streammedia.DiscoverWindowsTrimVideo(ctx, t.FFprobe, path)
			} else {
				v, x = streammedia.DiscoverDirectVideo(ctx, t.FFprobe, path, timeline2.MaxFrames)
			}
			if h.pilotLimited() && x == nil && !timeline2.PilotVideo(&v) {
				x = errors.New("not an exact silent 720p30 source")
			}
			e = x
			if e == nil {
				src.Video = &v
			}
		} else if j.Kind == "video-normalized" || j.Kind == "video-normalized-confirm" {
			used, x := highUsage(j.Project)
			free, y := highFree(j.Project.Dir)
			if x != nil || y != nil {
				e = errors.New("video normalization storage unavailable")
			} else {
				cap := min(highMaxProject-used-maxReceipt, free-highReserveFloor, highMaxAsset)
				n, x := streammedia.NormalizeSelectedVideo(ctx, t, streammedia.DirectAsset{Path: path, SHA256: hash, Bytes: j.Total}, filepath.Join(j.Stage, "normalized.mp4"), streammedia.VideoNormalizeOptions{MaxOriginalBytes: highMaxAsset, MaxNormalizedBytes: cap, MaxFrames: timeline2.MaxFrames, MaxDecodedPixels: 120_000_000_000, ConfirmUntaggedSDR709: j.Kind == "video-normalized-confirm"})
				e = x
				if e == nil {
					src.Video = &n.Video
					norm = &highNormalized{SHA256: n.NormalizedSHA256, Bytes: n.Bytes, OriginalCodec: n.OriginalCodec, OriginalContainer: n.OriginalContainer, VideoProof: &n}
				}
			}
		} else if j.Kind == "audio-normalized" {
			used, x := highUsage(j.Project)
			free, y := highFree(j.Project.Dir)
			if x != nil || y != nil {
				e = errors.New("normalization storage unavailable")
			} else {
				cap := min(highMaxProject-used-maxReceipt, free-highReserveFloor, highMaxAsset)
				n, x := streammedia.NormalizeSelectedAudio(ctx, t, streammedia.DirectAsset{Path: path, SHA256: hash, Bytes: j.Total}, filepath.Join(j.Stage, "normalized.wav"), streammedia.AudioNormalizeOptions{MaxOriginalBytes: highMaxAsset, MaxNormalizedBytes: cap, MaxSamples: min(timeline2.MaxSamples, (cap-44)/4)})
				e = x
				if e == nil {
					src.Audio = &n.Audio
					pcm = &n.PCM
					norm = &highNormalized{SHA256: n.NormalizedSHA256, Bytes: n.Bytes, OriginalCodec: n.OriginalCodec, OriginalContainer: n.OriginalContainer}
				}
			}
		} else {
			a, p, x := streammedia.DiscoverDirectPCM(ctx, t, streammedia.DirectAsset{Path: path, SHA256: hash, Bytes: j.Total}, highMaxAsset, timeline2.MaxSamples)
			e = x
			if e == nil {
				src.Audio = &a
				pcm = &p
			}
		}
	} else {
		e = errors.New("source digest/length failed")
	}
	if e == nil && j.native == nil {
		sha, x, er := highHash(ctx, path, highMaxAsset)
		if er != nil || sha != hash || !highIdentity(x, i) {
			e = errors.New("source changed during validation")
		}
	}
	var proxyFiles []string
	if locked != nil {
		if ce := locked.Close(); e == nil {
			e = ce
		}
	}
	if e == nil && j.native == nil && !h.pilotLimited() && src.Still == nil {
		proxyFiles, e = h.prepareProxy(j, src, pcm, hash, norm)
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if j.Ctx.Err() != nil || ctx.Err() != nil || h.closing {
		h.finishImport(j, "cancelled", "")
		return
	}
	if e != nil {
		h.finishImport(j, "failed", "Selected file did not match verified video or PCM profile")
		return
	}
	head, x := j.Project.J.Head()
	if h.active != j.Project || x != nil || head.RevisionID != j.Revision {
		h.finishImport(j, "failed", "Saved workspace changed")
		return
	}
	receipt := highReceipt{Format: highReceiptFormat, Label: j.Label, Source: src, SHA256: hash, Bytes: j.Total, PCM: pcm, Normalized: norm, StillProof: stillProof}
	b, x := json.Marshal(receipt)
	if x != nil {
		h.finishImport(j, "failed", "Receipt serialization failed")
		return
	}
	var rec *highRecord
	if j.native != nil {
		if x = j.native.Commit(ctx, b); x != nil {
			h.finishImport(j, "needs-review", "Native source publication uncertain; reopen to review")
			return
		}
		rec, x = j.Project.native.LoadRecord(ctx, src)
		if x != nil {
			h.finishImport(j, "needs-review", "Native published source needs review")
			return
		}
	} else {
		if writeNew(filepath.Join(j.Stage, "receipt.json"), b) != nil {
			h.finishImport(j, "failed", "Receipt publication failed")
			return
		}
		dest := filepath.Join(j.Project.Dir, "assets", j.AssetID)
		if x = os.Mkdir(dest, 0700); x != nil {
			h.finishImport(j, "failed", "Source destination already exists")
			return
		} // Fresh destination never replaces any record.
		files := append([]string{"original.mp4", "receipt.json"}, proxyFiles...)
		if norm != nil {
			files = append(files, normalizedName(src))
		}
		for _, name := range files {
			if x = os.Link(filepath.Join(j.Stage, name), filepath.Join(dest, name)); x != nil {
				h.finishImport(j, "needs-review", "Incomplete source receipt retained for review")
				return
			}
		}
		if x = syncDir(dest); x == nil {
			x = syncDir(filepath.Dir(dest))
		}
		if x != nil {
			h.finishImport(j, "needs-review", "Private source durability uncertain")
			return
		}
		rec, x = loadHighRecord(ctx, dest, src)
		if x != nil {
			h.finishImport(j, "needs-review", "Published source needs review")
			return
		}
	}
	next, x := j.Project.J.Apply(ctx, j.Revision, timeline2.Command{Op: "add-source", Source: &src})
	if x != nil {
		h.finishImport(j, "needs-review", "Source commit uncertain; reopen workspace")
		return
	}
	j.Project.Records[src.AssetID] = rec
	j.AcceptedRevision = next.RevisionID
	h.finishImport(j, "done", "")
}
