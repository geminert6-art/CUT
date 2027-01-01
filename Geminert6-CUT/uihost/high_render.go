package main

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/geminert6-art/cut/streammedia"
	"github.com/geminert6-art/cut/timeline"
	"github.com/geminert6-art/cut/timeline2"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const highRenderBytes int64 = 512 << 20
const highMaxRenderFile int64 = 8 << 30

// This host's fifteen-minute direct profile has an actual synthetic export gate.
// Longer explicit arithmetic lives in streammedia and is not exposed by this
// host until a longer qualification is complete.
const highDirectSeconds int64 = 900

type highRender struct {
	Styled                                           *streammedia.DirectCaptionSpec
	Composite                                        bool
	CaptionActiveFrames                              int64
	ID, RequestID, Workspace, Revision, State, Error string
	CaptionPin                                       highCaptionPin
	Project                                          *highProject
	Doc                                              timeline2.Document
	Records                                          map[string]streammedia.DirectAsset
	Ctx                                              context.Context
	Cancel                                           context.CancelFunc
	Phase                                            string
	Completed, Total                                 int64
	Receipt                                          *highExportView
}
type highExportView struct {
	StreamedPCM        bool                                 `json:"streamedPcm,omitempty"`
	Styled             *highStyledProof                     `json:"styled,omitempty"`
	CaptionRevisionID  string                               `json:"captionRevisionId"`
	CaptionTrackSHA256 string                               `json:"captionTrackSha256"`
	WorkspaceID        string                               `json:"workspaceId"`
	RevisionID         string                               `json:"revisionId"`
	DownloadURL        string                               `json:"downloadUrl"`
	SHA256             string                               `json:"sha256"`
	Bytes              int64                                `json:"bytes"`
	Frames             int64                                `json:"frames"`
	Width              int                                  `json:"width"`
	Height             int                                  `json:"height"`
	Rate               timeline2.Time                       `json:"frameRate"`
	PresentedSamples   int64                                `json:"presentedSamples"`
	Audio              bool                                 `json:"audio"`
	RenderProfile      string                               `json:"renderProfile"`
	Mix                *streammedia.MixEvidence             `json:"mix,omitempty"`
	LUTs               []timeline2.LUTEdit                  `json:"luts,omitempty"`
	Stream             *streammedia.CompositeStreamEvidence `json:"stream,omitempty"`
}
type highRenderView struct {
	ID          string          `json:"id"`
	RequestID   string          `json:"requestId"`
	WorkspaceID string          `json:"workspaceId"`
	RevisionID  string          `json:"revisionId"`
	State       string          `json:"state"`
	Error       string          `json:"error,omitempty"`
	Phase       string          `json:"phase,omitempty"`
	Completed   int64           `json:"completed"`
	Total       int64           `json:"total"`
	Receipt     *highExportView `json:"receipt,omitempty"`
}
type highExport struct {
	token   string
	result  *streammedia.DirectResult
	info    os.FileInfo
	view    highExportView
	refs    int
	retired bool
}

func (j *highRender) busy() bool { return j != nil && j.State == "rendering" }
func (j *highRender) view() highRenderView {
	return highRenderView{j.ID, j.RequestID, j.Workspace, j.Revision, j.State, j.Error, j.Phase, j.Completed, j.Total, j.Receipt}
}
func (h *highWorkspace) renderOpts(p *highProject, doc timeline2.Document) streammedia.DirectAVOptions {
	cap := highRenderBytes
	var pcm int64
	canonical := false
	streamedPCM := false
	plan, e := doc.AudioMixPlan()
	if e == nil && hasAudioClips(doc) {
		canonical = true
		pcm = plan.Samples * 4
		seen := map[string]bool{}
		for _, a := range plan.Audio {
			if a.Muted || seen[a.AssetID] {
				continue
			}
			seen[a.AssetID] = true
			rec := p.Records[a.AssetID]
			if rec == nil || rec.Receipt.Normalized == nil || rec.Receipt.Source.Audio == nil {
				canonical = false
			}
		}
		if canonical && plan.Samples <= 360*48000 {
			streamedPCM = true
			pcm = 0
		}
		if !canonical {
			for _, src := range doc.Sources {
				if seen[src.AssetID] && src.Audio != nil {
					pcm += src.Audio.DurationSamples * 4
				}
			}
		}
	}
	if free, e := highFree(p.Dir); e == nil {
		available := free - highReserveFloor - pcm - streammedia.StyledCaptionScratch
		files := int64(2)
		if hasAudioClips(doc) {
			available -= streammedia.MinAVMuxReserve
			files = 3
		}
		// A longer profile may use additional available local storage, not
		// arbitrary RAM or an unchecked unlimited encoder. Reserve all files.
		if doc.Duration.Numerator > 300*doc.Duration.Denominator {
			cap = highMaxRenderFile
		}
		cap = max(1<<20, min(cap, available/files))
	}
	return streammedia.DirectAVOptions{DirectOptions: streammedia.DirectOptions{JobRoot: filepath.Join(p.Dir, "jobs"), MaxAssetBytes: highMaxAsset, MaxSpoolBytes: cap, MaxOutputBytes: cap, MaxFrames: doc.Output.FrameRate.Numerator * highDirectSeconds, MaxClips: 64, MaxDecodedFrames: 1200000, Reserve: func(c context.Context, dir string, n int64) (func(), error) {
		if c.Err() != nil {
			return nil, c.Err()
		}
		free, e := highFree(dir)
		if e != nil || n < 1 || n > free-highReserveFloor {
			return nil, errors.New("Working storage unavailable")
		}
		return func() {}, nil
	}, OnOrphan: func(r *streammedia.DirectResult) { /* retained private candidate, never published */ }}, MaxPCMSpoolBytes: max(512<<20, pcm), MaxPCMDecodeSamples: 4 * timeline2.MaxSamples, MuxReserveBytes: streammedia.MinAVMuxReserve, MaxPresentationSamples: highDirectSeconds * 48000, CanonicalPCMOnly: canonical, StreamMixedPCM: streamedPCM, MaxMixWorkPairs: 10 * timeline2.MaxSamples}
}
func (h *highWorkspace) compositeOpts(p *highProject, d timeline2.Document, styled *streammedia.DirectCaptionSpec) streammedia.DirectOptions {
	o := h.renderOpts(p, d).DirectOptions
	o.StyledCaptions = styled
	o.LUTs = highRenderLUTs(p, d)
	o.StreamComposite = true
	return o
}
func needsComposite(d timeline2.Document) bool {
	if _, e := d.DirectVisualCutPlan(); e != nil {
		return true
	}
	n := 0
	for _, t := range d.Tracks {
		if t.Kind == "video" {
			n++
		}
	}
	return n != 1
}
func hasAudioClips(d timeline2.Document) bool {
	for _, t := range d.Tracks {
		if t.Kind == "audio" && len(t.Clips) > 0 {
			return true
		}
	}
	return false
}
func (h *highWorkspace) startRender(w http.ResponseWriter, r *http.Request, o map[string]json.RawMessage) {
	if !fields(o, "workspaceId", "revisionId", "requestId") && !fields(o, "workspaceId", "revisionId", "requestId", "captionRevisionId") {
		fail(w, 400, "Exact render scope required")
		return
	}
	ws, a := str(o["workspaceId"])
	rev, b := str(o["revisionId"])
	req, c := str(o["requestId"])
	if a != nil || b != nil || c != nil || !assetID.MatchString(ws) || !assetID.MatchString(rev) || !assetID.MatchString(req) {
		fail(w, 400, "Invalid render scope")
		return
	}
	if h.active == nil || !h.pinned(o) {
		fail(w, 409, "Current saved workspace required")
		return
	}
	cp, err := h.captureCaptions()
	if err != nil {
		fail(w, 409, "Styled caption scope unavailable; reopen before rendering")
		return
	}
	requestedCaption, provided := o["captionRevisionId"]
	if provided {
		v, e := str(requestedCaption)
		if e != nil || v != cp.CaptionRevisionID {
			fail(w, 409, "Caption scope changed; refresh")
			return
		}
	} else if cp.Sequence > 1 || h.native != nil {
		fail(w, 409, "Pin the exact saved caption revision before rendering")
		return
	}
	if old := h.renderRequests[req]; old != nil {
		if old.Workspace != ws || old.Revision != rev || (old.CaptionPin.CaptionRevisionID != "" && old.CaptionPin.CaptionRevisionID != cp.CaptionRevisionID) {
			fail(w, 409, "Render request already bound")
			return
		}
		if h.nativeDirect != nil && old.Receipt != nil {
			now := h.nativeDirect.current(h)
			if now == nil || now.DownloadURL != old.Receipt.DownloadURL {
				fail(w, 409, "Protected export is no longer current")
				return
			}
		}
		jsonBody(w, 200, old.view())
		return
	}
	if h.active == nil || !h.pinned(o) || h.highBusy() || len(h.renderRequests) >= 512 {
		fail(w, 409, "Current idle saved workspace required")
		return
	}
	d, e := h.active.J.Document()
	if e != nil {
		fail(w, 409, "Saved timeline unavailable")
		return
	}
	if h.native != nil {
		if h.nativeDirect == nil {
			fail(w, 409, "Native render disabled")
			return
		}
		h.nativeDirect.start(h, w, req, d, cp)
		return
	}
	p, e := d.Plan()
	if e != nil {
		fail(w, 400, "Invalid saved timeline")
		return
	}
	if p.Frames < 1 || p.Frames > p.FrameRate.Numerator*highDirectSeconds || p.FrameRate.Denominator != 1 || !streammedia.QualifiedDirectRate(p.FrameRate.Numerator) {
		fail(w, 400, "Current development output profile is bounded exact integer CFR")
		return
	}
	styled, nActive, styleErr := highStyledSpec(cp, p)
	if styleErr != nil {
		fail(w, 409, styleErr.Error())
		return
	}
	composite := needsComposite(d)
	if !hasAudioClips(d) && composite {
		if _, e = streammedia.AdmitConfiguredComposite(d, h.compositeOpts(h.active, d, styled)); e != nil {
			fail(w, 400, "Current composite profile exceeds verified resolution, frame, layer or caption budget")
			return
		}
	}
	rec := map[string]streammedia.DirectAsset{}
	for _, s := range d.Sources {
		a := h.active.Records[s.AssetID]
		if !a.available(s) {
			fail(w, 409, "Verified original unavailable")
			return
		}
		rec[s.AssetID] = a.renderAsset()
	}
	if hasAudioClips(d) {
		avopts := h.renderOpts(h.active, d)
		avopts.StyledCaptions = styled
		if composite {
			avopts.DirectOptions = h.compositeOpts(h.active, d, styled)
		}
		if _, e = streammedia.AdmitDirectAV(d, avopts); e != nil {
			fail(w, 400, "Current A/V profile requires qualified video and exact separate stereo PCM within bounded workload")
			return
		}
	} else if !composite && len(d.Tracks) != 1 {
		fail(w, 400, "Current silent profile requires one enabled video track")
		return
	}
	dir := filepath.Join(h.active.Dir, "jobs")
	if e = os.Mkdir(dir, 0700); e != nil && !os.IsExist(e) {
		fail(w, 409, "Private render directory unavailable")
		return
	}
	if ordinaryDir(dir) != nil {
		fail(w, 409, "Render directory changed")
		return
	}
	id, e := timeline.NewID()
	if e != nil {
		fail(w, 500, "Render ID unavailable")
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	j := &highRender{ID: id, RequestID: req, Workspace: ws, Revision: rev, State: "rendering", Project: h.active, CaptionPin: cp, Styled: styled, Composite: composite, CaptionActiveFrames: nActive, Doc: d, Records: rec, Ctx: ctx, Cancel: cancel}
	h.renderJob = j
	h.renderRequests[req] = j
	h.wg.Add(1)
	go h.runRender(j)
	jsonBody(w, 200, j.view())
}
func (h *highWorkspace) cancelRender(w http.ResponseWriter, o map[string]json.RawMessage) {
	if !fields(o, "workspaceId", "revisionId", "requestId") {
		fail(w, 400, "Exact render scope required")
		return
	}
	ws, a := str(o["workspaceId"])
	rev, b := str(o["revisionId"])
	req, c := str(o["requestId"])
	if a != nil || b != nil || c != nil || !assetID.MatchString(req) {
		fail(w, 400, "Invalid render scope")
		return
	}
	// Protected native requests cannot disclose historical job metadata from
	// another workspace or a superseded media revision. Do not prevent an
	// active, exactly pinned job from being cancelled.
	if h.nativeDirect != nil && (h.active == nil || !h.pinned(o)) {
		fail(w, 409, "Current protected workspace required")
		return
	}
	j := h.renderRequests[req]
	if j == nil {
		if !h.pinned(o) || h.active == nil || len(h.renderRequests) >= 512 {
			fail(w, 409, "Current workspace required")
			return
		}
		id, e := timeline.NewID()
		if e != nil {
			fail(w, 500, "Job ID unavailable")
			return
		}
		j = &highRender{ID: id, RequestID: req, Workspace: ws, Revision: rev, State: "cancelled"}
		h.renderRequests[req] = j
	} else if j.Workspace != ws || j.Revision != rev {
		fail(w, 409, "Render scope differs")
		return
	} else if j.busy() {
		j.Cancel()
	}
	v := j.view()
	// Match the protected status route: a completed request remains an
	// idempotent acknowledgement, but only the live ticket may supply its
	// receipt. A caption-only change or a later publication retires it.
	if h.nativeDirect != nil && v.Receipt != nil {
		current := h.nativeDirect.current(h)
		if current == nil || current.DownloadURL != v.Receipt.DownloadURL {
			v.Receipt = nil
		} else {
			v.Receipt = current
		}
	}
	jsonBody(w, 200, v)
}
func (h *highWorkspace) retire(v *highExport) {
	if v == nil {
		return
	}
	v.retired = true
	if v.refs == 0 {
		_ = v.result.Cleanup()
	}
}
func (h *highWorkspace) runRender(j *highRender) {
	defer h.wg.Done()
	defer func() { h.mu.Lock(); j.Styled = nil; j.CaptionPin.TrackJSON = nil; h.mu.Unlock() }()
	seconds := j.Doc.Duration.Numerator / j.Doc.Duration.Denominator
	ctx, cancel := context.WithTimeout(j.Ctx, max(20*time.Minute, time.Duration(seconds*8)*time.Second))
	defer cancel()
	defer j.Cancel()
	o := h.renderOpts(j.Project, j.Doc)
	o.StyledCaptions = j.Styled
	if j.Composite {
		o.DirectOptions = h.compositeOpts(j.Project, j.Doc, j.Styled)
	}
	o.Progress = func(p string, n, total int64) {
		h.mu.Lock()
		defer h.mu.Unlock()
		j.Phase = p
		j.Completed = n
		j.Total = total
	}
	t := streammedia.DirectTools{FFmpeg: h.tools.FFmpeg, FFprobe: h.tools.FFprobe}
	var out *streammedia.DirectResult
	var e error
	var samples int64
	var mix *streammedia.MixEvidence
	streamedPCM := false
	audio := hasAudioClips(j.Doc)
	if audio {
		var r *streammedia.DirectAVResult
		r, e = streammedia.RenderDirectAV(ctx, t, j.Doc, j.Records, o)
		if r != nil {
			out = r.DirectResult
			samples = r.Audio.PresentedSamples
			mix = r.Mix
			streamedPCM = r.StreamedPCM
		}
	} else if j.Composite {
		cp := h.compositeOpts(j.Project, j.Doc, j.Styled)
		cp.Progress = o.Progress
		out, e = streammedia.RenderConfiguredComposite(ctx, t, j.Doc, j.Records, cp)
	} else {
		out, e = streammedia.RenderDirectVideo(ctx, t, j.Doc, j.Records, o.DirectOptions)
	}
	var styledProof *highStyledProof
	if e == nil {
		styledProof, e = highVerifyStyled(out, j)
	}
	var hash string
	var info os.FileInfo
	if e == nil && out != nil {
		hash, info, e = highHash(ctx, out.Path, highMaxRenderFile)
		if e == nil && (hash != out.SHA256 || info.Size() != out.Bytes) {
			e = errors.New("Render receipt mismatch")
		}
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if e != nil || out == nil || h.closing || ctx.Err() != nil || h.active != j.Project {
		if out != nil {
			_ = out.Cleanup()
		}
		j.State = "failed"
		j.Error = "Render verification failed; previous saved project retained"
		var clipping *streammedia.PCMClippingError
		if errors.As(e, &clipping) {
			j.Error = "Mixed audio clips. Reduce track gain before rendering; previous output retained."
		}
		if j.CaptionPin.Cues > 0 && clipping == nil {
			j.Error = "Captioned movie was not verified or published. Check text fit, size and effects; the saved captions and last verified export are retained."
		}
		if ctx.Err() != nil || h.closing {
			j.State = "cancelled"
			j.Error = ""
		}
		return
	}
	head, e := j.Project.J.Head()
	cp, capErr := j.Project.Captions.Summary(j.Revision, j.Doc.Duration)
	if e != nil || capErr != nil || head.RevisionID != j.Revision || cp.CaptionRevisionID != j.CaptionPin.CaptionRevisionID || cp.TrackSHA256 != j.CaptionPin.TrackSHA256 {
		out.Cleanup()
		j.State = "failed"
		j.Error = "Saved revision changed"
		return
	}
	id, e := token()
	if e != nil {
		out.Cleanup()
		j.State = "failed"
		j.Error = "Download receipt unavailable"
		return
	}
	profile := "direct"
	if j.Composite {
		profile = "static-composite"
	}
	var luts []timeline2.LUTEdit
	if plan, err := j.Doc.Plan(); err == nil {
		for _, v := range plan.Visuals {
			if l := v.VideoEdit().LUT; l != nil {
				luts = append(luts, *l)
			}
		}
	}
	v := highExportView{StreamedPCM: streamedPCM, Stream: out.Stream, LUTs: luts, RenderProfile: profile, Mix: mix, Styled: styledProof, CaptionRevisionID: j.CaptionPin.CaptionRevisionID, CaptionTrackSHA256: j.CaptionPin.TrackSHA256, WorkspaceID: j.Workspace, RevisionID: j.Revision, DownloadURL: "/high/exports/" + id, SHA256: hash, Bytes: out.Bytes, Frames: out.Frames, Width: out.Width, Height: out.Height, Rate: out.Rate, PresentedSamples: samples, Audio: audio}
	old := h.exported
	h.exported = &highExport{token: id, result: out, info: info, view: v}
	h.retire(old)
	j.State = "done"
	j.Receipt = &v
}
func (h *highWorkspace) serveExport(w http.ResponseWriter, r *http.Request) {
	if h.native != nil {
		if h.nativeDirect == nil {
			fail(w, 404, "Verified local render unavailable")
			return
		}
		h.nativeDirect.serve(h, w, r)
		return
	}
	key := strings.TrimPrefix(r.URL.Path, "/high/exports/")
	h.mu.Lock()
	v := h.exported
	if h.closing || h.active == nil || v == nil || v.retired || h.active.Meta.ID != v.view.WorkspaceID || !equal(key, v.token) {
		h.mu.Unlock()
		fail(w, 404, "Verified local render unavailable")
		return
	}
	f, i, e := openOrdinary(v.result.Path, highMaxRenderFile)
	if e != nil || !highIdentity(i, v.info) {
		if f != nil {
			f.Close()
		}
		h.mu.Unlock()
		fail(w, 409, "Verified candidate changed")
		return
	}
	v.refs++
	h.wg.Add(1)
	h.mu.Unlock()
	defer h.wg.Done()
	defer func() {
		f.Close()
		h.mu.Lock()
		v.refs--
		if v.retired && v.refs == 0 {
			_ = v.result.Cleanup()
		}
		h.mu.Unlock()
	}()
	w.Header().Set("Content-Type", "video/mp4")
	w.Header().Set("Content-Disposition", "attachment; filename=cut-verified.mp4")
	_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(2 * time.Minute))
	http.ServeContent(w, r, "cut-verified.mp4", i.ModTime(), f)
}
