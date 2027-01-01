//go:build windows && (amd64 || arm64) && go1.25

package main

import (
	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/geminert6-art/cut/captions/raster"
	"github.com/geminert6-art/cut/streammedia"
	"github.com/geminert6-art/cut/timeline"
	"github.com/geminert6-art/cut/timeline2"
)

const windowsStyledLinkedRoomMarker = "CUT private Windows Styled Linked Room v1\n"

// Only a separate marked private collection satisfies both the paired and
// immutable LUT interfaces. No ordinary direct/paired/effects job uses this.
type windowsStyledLinkedHost struct{ *windowsPairedHost }

func newWindowsStyledLinkedHost() *windowsStyledLinkedHost {
	return &windowsStyledLinkedHost{&windowsPairedHost{&windowsDirectHost{paired: true}}}
}
func (x *windowsStyledLinkedHost) bits() *windowsEffectsHost {
	return &windowsEffectsHost{x.windowsDirectHost}
}
func (x *windowsStyledLinkedHost) importLUT(h *highWorkspace, w http.ResponseWriter, r *http.Request) {
	if !h.styledLinkedPilot {
		fail(w, 404, "No styled linked room")
		return
	}
	x.bits().importLUT(h, w, r)
}
func (x *windowsStyledLinkedHost) validateLUTEdit(h *highWorkspace, c timeline2.Command) error {
	return errors.New("generic LUT edit unavailable in styled linked room")
}
func (x *windowsStyledLinkedHost) selectedEffectsLUT(h *highWorkspace) (*timeline2.LUTEdit, []byte, error) {
	if !h.styledLinkedPilot {
		return nil, nil, errors.New("not styled linked room")
	}
	return x.bits().selectedEffectsLUT(h)
}
func styledOriginal(h *highWorkspace, d timeline2.Document, c highCaptionSummary) (*windowsHighProject, []timeline2.HighAssetFile, error) {
	if !h.styledLinkedPilot || !timeline2.StyledLinkedShape(d) {
		return nil, nil, errors.New("outside private paired grade scope")
	}
	return windowsProtectedOriginalScope(h, d, c, true)
}
func (x *windowsStyledLinkedHost) pinStyledLinked(ctx context.Context, h *highWorkspace, d timeline2.Document, c highCaptionSummary, ref *timeline2.LUTEdit) (func(), error) {
	p, m, e := styledOriginal(h, d, c)
	if e != nil || ref == nil {
		return nil, errors.New("protected styled original unavailable")
	}
	l, e := p.readEffectsSelection(ref)
	if e != nil {
		return nil, e
	}
	lease, e := p.assets.OpenVerifiedOriginalRenderLease(ctx, d.Sources[0].AssetID, m)
	if e != nil {
		l.close()
		return nil, e
	}
	return func() { _ = lease.Close(); l.close() }, nil
}

// The v2 source-only or explicit-grade save is permitted only in the same
// marked styled collection. A neutral selection never opens a LUT lease;
// the saved document carries no LUT and the caption pin must be empty.
func (x *windowsStyledLinkedHost) pinOptionalStyledLinked(ctx context.Context, h *highWorkspace, d timeline2.Document, c highCaptionSummary, ref *timeline2.LUTEdit) (func(), error) {
	if !h.styledLinkedPilot || !timeline2.StyledLinkedOptionalShape(d) || (ref == nil && c.Cues != 0) {
		return nil, errors.New("outside optional styled source scope")
	}
	p, m, e := windowsProtectedOriginalScope(h, d, c, true)
	if e != nil {
		return nil, e
	}
	var l *windowsEffectsSelection
	if ref != nil {
		l, e = p.readEffectsSelection(ref)
		if e != nil {
			return nil, e
		}
	}
	lease, e := p.assets.OpenVerifiedOriginalRenderLease(ctx, d.Sources[0].AssetID, m)
	if e != nil {
		l.close()
		return nil, e
	}
	return func() { _ = lease.Close(); l.close() }, nil
}

// Only the exact neutral paired plan and empty saved captions may use the
// existing qualified paired publisher. Require the styled collection marker
// before handing anything to it; never use this as an effects failure fallback.
func (x *windowsStyledLinkedHost) qualifiedNeutral(h *highWorkspace, d timeline2.Document, c highCaptionSummary) bool {
	if h == nil || !h.styledLinkedPilot || c.Cues != 0 || len(d.Tracks) != 2 || !timeline2.PairedPilotShape(d) {
		return false
	}
	p, _, e := windowsProtectedOriginalScope(h, d, c, true)
	return e == nil && p != nil && p.paired && p.effects
}

func (p *windowsHighProject) admitStyledBudget(reserve int64) error {
	if reserve < 1 || reserve > 100<<20 {
		return errors.New("styled reservation bound")
	}
	count, used, e := p.directFootprint()
	if e != nil {
		return e
	}
	assets, e := p.protectedInputsUsage()
	if e != nil {
		return e
	}
	free, e := p.assets.AvailableBytes()
	if e != nil || count >= windowsDirectRetain || assets > highMaxProject-used-reserve || free < highReserveFloor+reserve {
		return errors.New("protected styled export capacity unavailable")
	}
	return nil
}
func (x *windowsStyledLinkedHost) prepare(h *highWorkspace, d timeline2.Document, c highCaptionPin) (*windowsHighProject, []timeline2.HighAssetFile, *windowsEffectsSelection, int64, error) {
	if c.Cues != 1 || len(d.Tracks) != 2 {
		return nil, nil, nil, 0, errors.New("one saved visible caption and linked grade required")
	}
	if cue, e := styledCueOf(c); e != nil || cue.ID == "" {
		return nil, nil, nil, 0, errors.New("caption pin differs")
	}
	p, m, e := styledOriginal(h, d, c.Summary)
	if e != nil {
		return nil, nil, nil, 0, e
	}
	ref := d.Tracks[0].Clips[0].Video.LUT
	l, e := p.readEffectsSelection(ref)
	if e != nil {
		return nil, nil, nil, 0, e
	}
	n, e := streammedia.ProtectedPairedStyledReservation(d, l.cube, c.TrackJSON)
	if e != nil || p.admitStyledBudget(n) != nil {
		l.close()
		return nil, nil, nil, 0, errors.New("protected styled profile exceeds exact admission")
	}
	return p, m, l, n, nil
}
func (x *windowsStyledLinkedHost) profile(h *highWorkspace, d timeline2.Document, c highCaptionSummary) (string, error) {
	if x.qualifiedNeutral(h, d, c) {
		return x.windowsPairedHost.profile(h, d, c)
	}
	pin, e := h.captureCaptions()
	if e != nil || pin.Summary != c {
		return "", errors.New("caption snapshot differs")
	}
	_, _, l, _, e := x.prepare(h, d, pin)
	if e != nil {
		return "", e
	}
	l.close()
	return streammedia.WindowsPairedStyledFixtureProfile, nil
}
func (x *windowsStyledLinkedHost) start(h *highWorkspace, w http.ResponseWriter, req string, d timeline2.Document, c highCaptionPin) {
	if x.qualifiedNeutral(h, d, c.Summary) {
		x.windowsPairedHost.start(h, w, req, d, c)
		return
	}
	p, m, l, n, e := x.prepare(h, d, c)
	if e != nil {
		fail(w, 409, "Protected linked grade and caption profile refused; previous output retained")
		return
	}
	id, e := timeline.NewID()
	if e != nil {
		l.close()
		fail(w, 500, "Cannot allocate styled linked job")
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	j := &highRender{ID: id, RequestID: req, Workspace: c.WorkspaceID, Revision: c.RevisionID, State: "rendering", Project: h.active, Doc: d, CaptionPin: c, Ctx: ctx, Cancel: cancel}
	h.renderJob = j
	h.renderRequests[req] = j
	h.wg.Add(1)
	go x.runStyled(h, j, p, m, l, n)
	jsonBody(w, 200, j.view())
}
func (x *windowsStyledLinkedHost) runStyled(h *highWorkspace, j *highRender, p *windowsHighProject, manifest []timeline2.HighAssetFile, lut *windowsEffectsSelection, n int64) {
	defer h.wg.Done()
	defer lut.close()
	defer j.Cancel()
	ctx, stop := context.WithTimeout(j.Ctx, 3*time.Minute)
	defer stop()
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
		opt := streammedia.WindowsDirectFixtureOptions{Scope: windowsScope(j.CaptionPin.Summary), OutputID: j.ID, Reserve: func(c context.Context, reserve int64) (func(), error) {
			if c.Err() != nil || reserve != n || !x.reserved.CompareAndSwap(0, n) {
				return nil, errors.New("exclusive protected styled reservation unavailable")
			}
			release := func() { x.reserved.Store(0) }
			if e := p.admitStyledBudget(n); e != nil {
				release()
				return nil, e
			}
			return release, nil
		}, Progress: func(phase string, done, total int64) {
			h.mu.Lock()
			j.Phase = phase
			j.Completed = done
			j.Total = total
			h.mu.Unlock()
		}}
		candidate, e := streammedia.RenderWindowsProtectedPairedStyled(ctx, streammedia.DirectTools{FFmpeg: h.tools.FFmpeg, FFprobe: h.tools.FFprobe}, j.Doc, lut.cube, j.CaptionPin.TrackJSON, p.assets, jobs, exports, manifest, opt)
		if e != nil {
			return e
		}
		defer candidate.Abort()
		proof := candidate.Proof()
		cap := proof.PresentedCaptions
		if proof.Profile != streammedia.WindowsPairedStyledFixtureProfile || proof.SourceSHA256 != manifest[0].SHA256 || proof.SourceReceiptSHA256 != manifest[1].SHA256 || proof.CaptionTrackSHA256 != j.CaptionPin.TrackSHA256 || proof.CaptionCues != 1 || proof.LUT != lut.ref || proof.Width != 1280 || proof.Height != 720 || proof.FrameRate != timeline2.PilotOutput().FrameRate || proof.AACDecode.PresentedSamples != proof.Frames*1600 || proof.SelectedPCM.Samples != proof.Frames*1600 || cap.TrackSHA256 != j.CaptionPin.TrackSHA256 || cap.FontSHA256 != raster.DejaVuSHA || cap.ActiveFrames <= 0 || cap.VisibleFrames != cap.ActiveFrames || cap.StrongChangedPixels < 32 || cap != proof.StoredCaptions {
			return errors.New("combined native proof differs")
		}
		if x.beforePublish != nil {
			if e = x.beforePublish(ctx, j.RequestID); e != nil {
				return e
			}
		}
		h.mu.Lock()
		defer h.mu.Unlock()
		if h.closing || h.renderJob != j || h.renderRequests[j.RequestID] != j || h.active != j.Project || h.check() != nil || ctx.Err() != nil {
			return errors.New("current styled job changed")
		}
		current, e := h.captureCaptions()
		if e != nil || windowsScope(current.Summary) != opt.Scope || digestBytes(current.TrackJSON) != proof.CaptionTrackSHA256 {
			return errors.New("caption revision changed")
		}
		doc, e := h.active.J.Document()
		if e != nil {
			return e
		}
		pp, fresh, e := styledOriginal(h, doc, current.Summary)
		if e != nil || pp != p || !samePairedManifest(fresh, manifest) {
			return errors.New("original receipt changed")
		}
		if e = p.verifyEffectsSelection(lut); e != nil {
			return e
		}
		key, e := token()
		if e != nil {
			return e
		}
		dir, receipt, e := candidate.Commit(ctx, windowsScope(current.Summary), doc, lut.cube, current.TrackJSON, fresh)
		if e != nil {
			return e
		}
		media := timeline2.WindowsMediaEvidence{Name: "output.mp4", Bytes: proof.OutputBytes, SHA256: proof.OutputSHA256}
		pin, e := dir.OpenCommittedDirectDownload(ctx, j.ID, media, receipt)
		if e != nil {
			dir.Close()
			return errors.Join(timeline2.ErrReopenJournal, e)
		}
		v := highExportView{WorkspaceID: j.Workspace, RevisionID: j.Revision, CaptionRevisionID: current.CaptionRevisionID, CaptionTrackSHA256: current.TrackSHA256, DownloadURL: "/high/exports/" + key, SHA256: proof.OutputSHA256, Bytes: proof.OutputBytes, Frames: proof.Frames, Width: proof.Width, Height: proof.Height, Rate: proof.FrameRate, Audio: true, PresentedSamples: proof.AACDecode.PresentedSamples, RenderProfile: proof.Profile, LUTs: []timeline2.LUTEdit{lut.ref}, Styled: &highStyledProof{cap.TrackSHA256, cap.FontSHA256, cap.Frames, cap.ActiveFrames, cap.VisibleFrames, cap.StrongChangedPixels, cap.ReferenceRGBA, cap.DecodedRGBA}}
		x.close()
		ref := lut.ref
		x.last = &windowsDirectTicket{view: v, dir: dir, pin: pin, receipt: receipt, media: media, id: j.ID, token: key, docHash: proof.DocumentSHA256, lut: &ref, pairedManifest: append([]timeline2.HighAssetFile(nil), manifest...)}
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
		j.Error = "Protected styled linked export failed; previous output and original retained."
		if errors.Is(err, timeline2.ErrReopenJournal) {
			j.State = "needs-review"
			j.Error = "Protected output may already exist; reopen to review. It was not replaced."
		} else if ctx.Err() != nil || h.closing {
			j.State = "cancelled"
			j.Error = ""
		}
	}
}
func (x *windowsStyledLinkedHost) current(h *highWorkspace) *highExportView {
	t := x.last
	if t != nil && t.view.RenderProfile == streammedia.WindowsPairedFixtureProfile {
		if h == nil || h.closing || !h.styledLinkedPilot || h.active == nil || t.lut != nil || t.view.Styled != nil || len(t.view.LUTs) != 0 || !t.view.Audio {
			return nil
		}
		d, e := h.active.J.Document()
		cp, pe := h.captureCaptions()
		if e != nil || pe != nil || !x.qualifiedNeutral(h, d, cp.Summary) {
			return nil
		}
		return x.windowsDirectHost.current(h)
	}
	if t == nil || h.closing || !h.styledLinkedPilot || h.active == nil || h.active.Meta.ID != t.view.WorkspaceID || h.check() != nil || t.lut == nil || t.view.Styled == nil {
		return nil
	}
	head, e := h.active.J.Head()
	if e != nil || head.RevisionID != t.view.RevisionID || head.DocumentSHA256 != t.docHash {
		return nil
	}
	d, e := h.active.J.Document()
	if e != nil {
		return nil
	}
	cp, e := h.captureCaptions()
	if e != nil || cp.Cues != 1 || cp.CaptionRevisionID != t.view.CaptionRevisionID || cp.TrackSHA256 != t.view.CaptionTrackSHA256 {
		return nil
	}
	p, m, e := styledOriginal(h, d, cp.Summary)
	if e != nil || !samePairedManifest(m, t.pairedManifest) {
		return nil
	}
	l, e := p.readEffectsSelection(t.lut)
	if e != nil {
		return nil
	}
	l.close()
	ctx, stop := context.WithTimeout(context.Background(), 5*time.Second)
	defer stop()
	lease, e := p.assets.OpenVerifiedOriginalRenderLease(ctx, d.Sources[0].AssetID, m)
	if e != nil {
		return nil
	}
	if lease.Close() != nil {
		return nil
	}
	v := t.view
	return &v
}
func (x *windowsStyledLinkedHost) serve(h *highWorkspace, w http.ResponseWriter, r *http.Request) {
	x.windowsDirectHost.serveCurrent(h, w, r, x.current)
}

// Test-only callers must supply a fresh explicitly named qualification root.
func newWindowsStyledLinkedWorkspaceForTests(path string, t mediaTools) (*highWorkspace, error) {
	if filepath.Base(path) != "styled-linked-profile" || !filepath.IsAbs(path) || filepath.Clean(path) != path || !filepath.IsAbs(t.FFmpeg) || !filepath.IsAbs(t.FFprobe) {
		return nil, errors.New("explicit private styled linked qualification collection required")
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
	h, e := initWindowsHighCollection(root, path, t, fresh, windowsStyledLinkedRoomMarker)
	if e != nil {
		return nil, e
	}
	h.styledLinkedPilot = true
	h.nativeDirect = newWindowsStyledLinkedHost()
	return h, nil
}
