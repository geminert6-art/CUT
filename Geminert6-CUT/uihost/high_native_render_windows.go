//go:build windows && (amd64 || arm64) && go1.25

package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/geminert6-art/cut/streammedia"
	"github.com/geminert6-art/cut/timeline"
	"github.com/geminert6-art/cut/timeline2"
)

const windowsDirectRetain = 32
const windowsDirectStreams = 4

// Internal qualification only. The opt-in pilot has its own constructor,
// tool receipt/held handles, collection marker, host, request surface and UI.
// Ordinary launchers do not use this adapter.
func newWindowsDirectHighWorkspaceForTests(path string, t mediaTools) (*highWorkspace, error) {
	if !filepath.IsAbs(t.FFmpeg) || !filepath.IsAbs(t.FFprobe) {
		return nil, errors.New("explicit native media tools required")
	}
	h, e := newWindowsHighWorkspaceForTests(path, t)
	if e != nil {
		return nil, e
	}
	h.nativeDirect = &windowsDirectHost{}
	return h, nil
}

type windowsDirectHost struct {
	paired bool // true only on separately marked paired qualification host
	// A nil-by-default fixture checkpoint for deterministic cancellation after
	// full encoding and verification, before the locked publication gate. It
	// is never populated from a request, environment variable or launcher.
	beforePublish func(context.Context, string) error
	// The high workspace already permits only one active job. This independent
	// reservation is held across ffmpeg, proof and commit/abort, not just admission.
	reserved  atomic.Int64
	downloads int // protected by h.mu
	last      *windowsDirectTicket
}
type windowsDirectTicket struct {
	view           highExportView
	dir            *timeline2.WindowsHighStorage
	pin            *timeline2.WindowsMediaDownload
	receipt        []byte
	media          timeline2.WindowsMediaEvidence
	id, token      string
	docHash        string
	lut            *timeline2.LUTEdit        // only effects-host tickets
	pairedManifest []timeline2.HighAssetFile // only paired-host tickets
}

func (x *windowsDirectHost) close() {
	if x.last != nil {
		_ = x.last.pin.Close()
		_ = x.last.dir.Close()
		x.last = nil
	}
}
func windowsScope(c highCaptionSummary) streammedia.WindowsDirectScope {
	return streammedia.WindowsDirectScope{WorkspaceID: c.WorkspaceID, RevisionID: c.RevisionID, CaptionRevisionID: c.CaptionRevisionID, CaptionTrackSHA256: c.TrackSHA256, CaptionCues: c.Cues}
}

func windowsDirectSource(h *highWorkspace, d timeline2.Document, cap highCaptionSummary) (*windowsHighProject, []timeline2.HighAssetFile, error) {
	if _, e := streammedia.AdmitWindowsProtectedDirect(d); e != nil {
		return nil, nil, e
	}
	return windowsProtectedOriginal(h, d, cap)
}

// Shared immutable original receipt admission, not a grant to render any
// particular edit. Each caller separately proves its exact editorial profile.
func windowsProtectedOriginal(h *highWorkspace, d timeline2.Document, cap highCaptionSummary) (*windowsHighProject, []timeline2.HighAssetFile, error) {
	return windowsProtectedOriginalScope(h, d, cap, false)
}

func windowsProtectedOriginalScope(h *highWorkspace, d timeline2.Document, cap highCaptionSummary, styled bool) (*windowsHighProject, []timeline2.HighAssetFile, error) {
	if h == nil || h.active == nil || len(d.Sources) != 1 || (!styled && cap.Cues != 0) || (styled && (!h.styledLinkedPilot || cap.Cues < 0 || cap.Cues > 1)) || cap.WorkspaceID != h.active.Meta.ID || !assetID.MatchString(cap.RevisionID) || !assetID.MatchString(cap.CaptionRevisionID) || !hexDigest.MatchString(cap.TrackSHA256) || !filepath.IsAbs(h.tools.FFmpeg) || !filepath.IsAbs(h.tools.FFprobe) {
		return nil, nil, errors.New("current exact original workspace required")
	}
	p, ok := h.active.native.(*windowsHighProject)
	if !ok || p.Check() != nil || (styled && (!p.effects || !p.paired)) {
		return nil, nil, errors.New("protected native project required")
	}
	src := d.Sources[0]
	rec := h.active.Records[src.AssetID]
	if !rec.available(src) || rec.Receipt.Normalized != nil || rec.Proxy != nil || rec.Receipt.Bytes < 1 || rec.Receipt.Bytes > streammedia.WindowsDirectFixtureMaxSourceBytes || !hexDigest.MatchString(rec.Receipt.SHA256) {
		return nil, nil, errors.New("verified native original unavailable")
	}
	b, e := json.Marshal(rec.Receipt)
	if e != nil || len(b) > maxReceipt {
		return nil, nil, errors.New("protected source receipt unavailable")
	}
	return p, []timeline2.HighAssetFile{{Name: "original.mp4", Bytes: rec.Receipt.Bytes, SHA256: rec.Receipt.SHA256}, {Name: "receipt.json", Bytes: int64(len(b)), SHA256: digestBytes(b)}}, nil
}

// Check all retained pilot output when admitting more asset or media bytes,
// including after closing/reopening the host. A private orphan is not silently
// ignored or automatically removed.
func (p *windowsHighProject) directFootprint() (int, int64, error) {
	var count int
	var total int64
	j, e := p.proj.OpenChild("jobs")
	if e == nil {
		stages, err := j.MediaStages(1)
		ce := j.Close()
		if err != nil || ce != nil || len(stages) != 0 {
			return 0, 0, errors.New("unfinished native work retained")
		}
	} else if !errors.Is(e, os.ErrNotExist) {
		return 0, 0, e
	}
	ex, e := p.proj.OpenChild("exports")
	if e == nil {
		count, total, e = ex.DirectExportUsage(windowsDirectRetain, streammedia.WindowsDirectFixtureMaxOutputBytes)
		ce := ex.Close()
		if e != nil || ce != nil {
			return 0, 0, errors.Join(e, ce)
		}
	} else if !errors.Is(e, os.ErrNotExist) {
		return 0, 0, e
	}
	return count, total, nil
}

const windowsDirectReservation = streammedia.WindowsDirectFixtureMaxOutputBytes + streammedia.WindowsDirectFixtureMaxSpoolBytes + timeline2.HighMetadataLimit

func (p *windowsHighProject) admitDirectBudget() error {
	count, used, e := p.directFootprint()
	if e != nil {
		return e
	}
	assets, e := p.protectedInputsUsage()
	if e != nil {
		return e
	}
	free, e := p.assets.AvailableBytes()
	if e != nil || count >= windowsDirectRetain || assets > highMaxProject-used-windowsDirectReservation || free < highReserveFloor+windowsDirectReservation {
		return errors.New("protected export retention or capacity limit")
	}
	return nil
}

func (x *windowsDirectHost) profile(h *highWorkspace, d timeline2.Document, c highCaptionSummary) (string, error) {
	p, _, e := windowsDirectSource(h, d, c)
	if e != nil {
		return "", e
	}
	if e = p.admitDirectBudget(); e != nil {
		return "", e
	}
	return streammedia.WindowsDirectFixtureProfile, nil
}
func (x *windowsDirectHost) start(h *highWorkspace, w http.ResponseWriter, req string, d timeline2.Document, c highCaptionPin) {
	p, manifest, e := windowsDirectSource(h, d, c.Summary)
	if e != nil {
		fail(w, 409, "Native pilot refused this edit, source or storage budget; previous output retained")
		return
	}
	x.startPrepared(h, w, req, d, c, p, manifest, nil)
}
func (x *windowsDirectHost) startPrepared(h *highWorkspace, w http.ResponseWriter, req string, d timeline2.Document, c highCaptionPin, p *windowsHighProject, manifest []timeline2.HighAssetFile, lut *windowsEffectsSelection) {
	// Ownership of the read-only LUT handle transfers to the worker ONLY
	// after job registration. Ordinary direct jobs always pass nil.
	if e := p.admitDirectBudget(); e != nil {
		lut.close()
		fail(w, 409, "Native pilot refused this edit, source or storage budget; previous output retained")
		return
	}
	id, e := timeline.NewID()
	if e != nil {
		lut.close()
		fail(w, 500, "Cannot allocate native job")
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	j := &highRender{ID: id, RequestID: req, Workspace: c.WorkspaceID, Revision: c.RevisionID, State: "rendering", Project: h.active, Doc: d, CaptionPin: c, Ctx: ctx, Cancel: cancel}
	h.renderJob = j
	h.renderRequests[req] = j
	h.wg.Add(1)
	go x.run(h, j, p, manifest, lut)
	jsonBody(w, 200, j.view())
}
func windowsDirectChild(p *timeline2.WindowsHighStorage, leaf string) (*timeline2.WindowsHighStorage, error) {
	c, e := p.OpenChild(leaf)
	if errors.Is(e, os.ErrNotExist) {
		return p.CreateChild(leaf)
	}
	return c, e
}
func (x *windowsDirectHost) run(h *highWorkspace, j *highRender, p *windowsHighProject, manifest []timeline2.HighAssetFile, lut *windowsEffectsSelection) {
	defer h.wg.Done()
	defer lut.close()
	defer j.Cancel()
	ctx, cancel := context.WithTimeout(j.Ctx, 4*time.Minute)
	defer cancel()
	err := func() error {
		jobs, e := windowsDirectChild(p.proj, "jobs")
		if e != nil {
			return e
		}
		defer jobs.Close()
		exports, e := windowsDirectChild(p.proj, "exports")
		if e != nil {
			return e
		}
		defer exports.Close()
		reservation := int64(windowsDirectReservation)
		if x.paired {
			reservation, e = streammedia.AdmitProtectedPairedDocument(j.Doc)
			if e != nil || reservation > windowsDirectReservation || !p.paired || lut != nil {
				return errors.New("paired reservation or profile differs")
			}
		}
		opt := streammedia.WindowsDirectFixtureOptions{Scope: windowsScope(j.CaptionPin.Summary), OutputID: j.ID,
			Reserve: func(ctx context.Context, n int64) (func(), error) {
				if ctx.Err() != nil || n != reservation || !x.reserved.CompareAndSwap(0, n) {
					return nil, errors.New("exclusive protected working reservation unavailable")
				}
				release := func() { x.reserved.Store(0) }
				if e := p.admitDirectBudget(); e != nil {
					release()
					return nil, e
				}
				return release, nil
			},
			Progress: func(phase string, done, total int64) {
				h.mu.Lock()
				j.Phase = phase
				j.Completed = done
				j.Total = total
				h.mu.Unlock()
			},
		}
		var (
			candidate        windowsVerifiedCandidate
			paired           *streammedia.WindowsPairedCandidate
			proof            windowsVerifiedMedia
			presentedSamples int64
		)
		tools := streammedia.DirectTools{FFmpeg: h.tools.FFmpeg, FFprobe: h.tools.FFprobe}
		if x.paired {
			paired, e = streammedia.RenderWindowsProtectedPaired(ctx, tools, j.Doc, p.assets, jobs, exports, manifest, opt)
			if e != nil {
				return e
			}
			defer paired.Abort()
			raw := paired.Proof()
			if raw.SourceSHA256 != manifest[0].SHA256 || raw.SourceReceiptSHA256 != manifest[1].SHA256 || raw.Profile != streammedia.WindowsPairedFixtureProfile || raw.AACDecode.PresentedSamples != raw.Frames*1600 {
				return errors.New("paired media proof differs")
			}
			proof = windowsVerifiedMedia{raw.Profile, raw.DocumentSHA256, raw.OutputSHA256, raw.OutputBytes, raw.Frames, 1280, 720, timeline2.PilotOutput().FrameRate}
			presentedSamples = raw.AACDecode.PresentedSamples
		} else {
			candidate, proof, e = renderPreparedWindowsCandidate(ctx, tools, j.Doc, p.assets, jobs, exports, manifest, opt, lut)
			if e != nil {
				return e
			}
			defer candidate.Abort()
		}
		if x.beforePublish != nil {
			if e = x.beforePublish(ctx, j.RequestID); e != nil {
				return e
			}
		}
		// Two independent pins, fresh under the collection lock. No client path,
		// duplicate request or stale snapshot can enter the publication step.
		h.mu.Lock()
		defer h.mu.Unlock()
		if h.closing || h.renderJob != j || h.renderRequests[j.RequestID] != j || h.active != j.Project || h.check() != nil || ctx.Err() != nil {
			return errors.New("native authenticated job changed")
		}
		current, e := h.captureCaptions()
		if e != nil || windowsScope(current.Summary) != opt.Scope {
			return errors.New("native caption scope changed")
		}
		doc, e := h.active.J.Document()
		if e != nil {
			return e
		}
		key, e := token()
		if e != nil {
			return e
		}
		if lut != nil {
			if e = p.verifyEffectsSelection(lut); e != nil {
				return e
			}
		}
		var dir *timeline2.WindowsHighStorage
		var receipt []byte
		if x.paired {
			pp, fresh, err := windowsProtectedOriginal(h, doc, current.Summary)
			if err != nil || pp != p || !samePairedManifest(fresh, manifest) {
				return errors.New("current paired original or receipt changed")
			}
			dir, receipt, e = paired.Commit(ctx, windowsScope(current.Summary), doc, fresh)
		} else {
			dir, receipt, e = candidate.Commit(ctx, windowsScope(current.Summary), doc)
		}
		if e != nil {
			return e
		}
		media := timeline2.WindowsMediaEvidence{Name: "output.mp4", Bytes: proof.OutputBytes, SHA256: proof.OutputSHA256}
		pin, e := dir.OpenCommittedDirectDownload(ctx, j.ID, media, receipt)
		if e != nil {
			dir.Close()
			return errors.Join(timeline2.ErrReopenJournal, e)
		}
		// No exported candidate is overwritten on disk. Retiring the previous
		// token only releases its read pins; it does not remove its directory.
		v := highExportView{CaptionRevisionID: opt.Scope.CaptionRevisionID, CaptionTrackSHA256: opt.Scope.CaptionTrackSHA256, WorkspaceID: j.Workspace, RevisionID: j.Revision, DownloadURL: "/high/exports/" + key, SHA256: media.SHA256, Bytes: media.Bytes, Frames: proof.Frames, Width: proof.Width, Height: proof.Height, Rate: proof.FrameRate, RenderProfile: proof.Profile}
		if x.paired {
			v.Audio = true
			v.PresentedSamples = presentedSamples
		}
		if lut != nil {
			v.LUTs = []timeline2.LUTEdit{lut.ref}
		}
		x.close()
		x.last = &windowsDirectTicket{dir: dir, pin: pin, id: j.ID, token: key, media: media, receipt: receipt, docHash: proof.DocumentSHA256, view: v}
		if x.paired {
			x.last.pairedManifest = append([]timeline2.HighAssetFile{}, manifest...)
		}
		if lut != nil {
			ref := lut.ref
			x.last.lut = &ref
		}
		j.State = "done"
		j.Receipt = &v
		j.CaptionPin.TrackJSON = nil
		return nil
	}()
	if err != nil {
		h.mu.Lock()
		defer h.mu.Unlock()
		j.CaptionPin.TrackJSON = nil
		j.State = "failed"
		j.Error = "Protected native export failed; previous output and original retained."
		if errors.Is(err, timeline2.ErrReopenJournal) {
			j.State = "needs-review"
			j.Error = "Protected output may already exist. Reopen to review; it was not replaced."
		} else if ctx.Err() != nil || h.closing {
			j.State = "cancelled"
			j.Error = ""
		}
	}
}

type windowsVerifiedCandidate interface {
	Abort() error
	Commit(context.Context, streammedia.WindowsDirectScope, timeline2.Document) (*timeline2.WindowsHighStorage, []byte, error)
}
type windowsVerifiedMedia struct {
	Profile, DocumentSHA256, OutputSHA256 string
	OutputBytes, Frames                   int64
	Width, Height                         int
	FrameRate                             timeline2.Time
}

func renderPreparedWindowsCandidate(ctx context.Context, t streammedia.DirectTools, d timeline2.Document, assets, jobs, exports *timeline2.WindowsHighStorage, manifest []timeline2.HighAssetFile, opt streammedia.WindowsDirectFixtureOptions, lut *windowsEffectsSelection) (windowsVerifiedCandidate, windowsVerifiedMedia, error) {
	if lut != nil {
		r, e := streammedia.RenderWindowsProtectedEffects(ctx, t, d, lut.cube, assets, jobs, exports, manifest, opt)
		if e != nil {
			return nil, windowsVerifiedMedia{}, e
		}
		p := r.Proof()
		if p.LUT != lut.ref {
			_ = r.Abort()
			return nil, windowsVerifiedMedia{}, errors.New("native effects output LUT proof differs")
		}
		return r, windowsVerifiedMedia{p.Profile, p.DocumentSHA256, p.OutputSHA256, p.OutputBytes, p.Frames, p.Width, p.Height, p.FrameRate}, nil
	}
	r, e := streammedia.RenderWindowsProtectedDirectVideo(ctx, t, d, assets, jobs, exports, manifest, opt)
	if e != nil {
		return nil, windowsVerifiedMedia{}, e
	}
	p := r.Proof()
	return r, windowsVerifiedMedia{p.Profile, p.DocumentSHA256, p.OutputSHA256, p.OutputBytes, p.Frames, p.Width, p.Height, p.FrameRate}, nil
}
func (x *windowsDirectHost) current(h *highWorkspace) *highExportView {
	t := x.last
	if t == nil || h.closing || h.active == nil || h.active.Meta.ID != t.view.WorkspaceID || h.active.Captions == nil || h.check() != nil {
		return nil
	}
	head, e := h.active.J.Head()
	if e != nil || head.RevisionID != t.view.RevisionID || head.WorkspaceID != t.view.WorkspaceID || head.DocumentSHA256 != t.docHash {
		return nil
	}
	doc, e := timeline2.Parse(head.Timeline)
	if e != nil {
		return nil
	}
	if t.lut != nil {
		p, ok := h.active.native.(*windowsHighProject)
		if !ok {
			return nil
		}
		selection, e := p.readEffectsSelection(t.lut)
		if e != nil {
			return nil
		}
		selection.close()
	}
	c, e := h.active.Captions.Summary(head.RevisionID, doc.Duration)
	if e != nil || c.WorkspaceID != t.view.WorkspaceID || c.RevisionID != t.view.RevisionID || c.Cues != 0 || c.CaptionRevisionID != t.view.CaptionRevisionID || c.TrackSHA256 != t.view.CaptionTrackSHA256 {
		return nil
	}
	if x.paired {
		ctx, stop := context.WithTimeout(context.Background(), 5*time.Second)
		defer stop()
		if pairedCurrentSource(ctx, h, doc, c, t.pairedManifest) != nil {
			return nil
		}
	}
	v := t.view
	return &v
}
func (x *windowsDirectHost) serve(h *highWorkspace, w http.ResponseWriter, r *http.Request) {
	x.serveCurrent(h, w, r, x.current)
}

func (x *windowsDirectHost) serveCurrent(h *highWorkspace, w http.ResponseWriter, r *http.Request, current func(*highWorkspace) *highExportView) {
	key := strings.TrimPrefix(r.URL.Path, "/high/exports/")
	h.mu.Lock()
	// The native backend has no inline review or stale-revision attachment
	// fallback. The generated token pins the current complete saved scope.
	if (r.Method != "GET" && r.Method != "HEAD") || r.URL.RawQuery != "" || (x.paired && r.URL.RawPath != "") || len(key) != 43 || x.last == nil || !equal(key, x.last.token) || current(h) == nil {
		h.mu.Unlock()
		fail(w, 404, "Current protected export unavailable")
		return
	}
	ranges := r.Header.Values("Range")
	if len(ranges) > 1 || (len(ranges) == 1 && (!strings.HasPrefix(ranges[0], "bytes=") || len(ranges[0]) <= 6 || strings.Contains(ranges[0], ","))) {
		h.mu.Unlock()
		fail(w, 416, "One byte range required")
		return
	}
	if x.downloads >= windowsDirectStreams {
		h.mu.Unlock()
		fail(w, 429, "Too many active protected downloads")
		return
	}
	t := x.last
	f, e := t.dir.OpenCommittedDirectDownload(r.Context(), t.id, t.media, t.receipt)
	if e != nil {
		h.mu.Unlock()
		fail(w, 409, "Protected output no longer verified")
		return
	}
	x.downloads++
	h.wg.Add(1)
	h.mu.Unlock()
	defer func() { f.Close(); h.mu.Lock(); x.downloads--; h.mu.Unlock(); h.wg.Done() }()
	w.Header().Set("Content-Type", "video/mp4")
	w.Header().Set("Content-Disposition", "attachment; filename=cut-verified.mp4")
	w.Header().Set("X-CUT-Workspace", t.view.WorkspaceID)
	w.Header().Set("X-CUT-Revision", t.view.RevisionID)
	w.Header().Set("X-CUT-Caption-Revision", t.view.CaptionRevisionID)
	w.Header().Set("X-CUT-Caption-SHA256", t.view.CaptionTrackSHA256)
	w.Header().Set("X-CUT-Output-SHA256", t.media.SHA256)
	if x.paired && (h.linkedPilot || h.styledLinkedPilot) {
		w.Header().Set("X-CUT-Audio-Present", strconv.FormatBool(t.view.Audio))
		w.Header().Set("X-CUT-Presented-Samples", strconv.FormatInt(t.view.PresentedSamples, 10))
	}
	if h.styledLinkedPilot && t.lut != nil && t.view.Styled != nil {
		w.Header().Set("X-CUT-LUT-Source-SHA256", t.lut.SourceSHA256)
		w.Header().Set("X-CUT-LUT-Transform-SHA256", t.lut.TransformSHA256)
		w.Header().Set("X-CUT-LUT-Intensity", strconv.Itoa(t.lut.IntensityPermille))
		w.Header().Set("X-CUT-Caption-Visible-Frames", strconv.FormatInt(t.view.Styled.VisibleFrames, 10))
	}
	_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(2 * time.Minute))
	http.ServeContent(w, r, "cut-verified.mp4", time.Time{}, f)
}
