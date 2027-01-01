package main

// Explicit test-only ordinary storage/receipt adapter. All actual composition
// uses shared paired-styled renderer/proof via the separate Go test bridge;
// no shipping portable path or native storage authority is added.
import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/geminert6-art/cut/streammedia"
	"github.com/geminert6-art/cut/timeline"
	"github.com/geminert6-art/cut/timeline2"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

type styledPortableHost struct {
	*linkedPortableHost
	docHash string
}
type styledPortableLUT struct {
	Ref  timeline2.LUTEdit `json:"ref"`
	Cube []byte            `json:"cube"`
}

func (x *styledPortableHost) selectedEffectsLUT(h *highWorkspace) (*timeline2.LUTEdit, []byte, error) {
	if h.active == nil {
		return nil, nil, errors.New("fixture project unavailable")
	}
	path := filepath.Join(h.active.Dir, "fixture-lut.json")
	b, e := readFileBounded(path, 128<<10)
	if errors.Is(e, os.ErrNotExist) {
		return nil, nil, nil
	}
	if e != nil {
		return nil, nil, e
	}
	var r styledPortableLUT
	if e = json.Unmarshal(b, &r); e != nil {
		return nil, nil, e
	}
	raw, _ := json.Marshal(r)
	l, e := streammedia.ParseWindowsEffectsFixtureLUT(r.Cube)
	if e != nil || !bytes.Equal(raw, b) || highLUTRef(l) != r.Ref {
		return nil, nil, errors.New("fixture LUT receipt differs")
	}
	return &r.Ref, bytes.Clone(r.Cube), nil
}
func (x *styledPortableHost) importLUT(h *highWorkspace, w http.ResponseWriter, r *http.Request) {
	if !h.styledLinkedPilot || h.active == nil || h.highBusy() {
		fail(w, 409, "fixture project unavailable")
		return
	}
	head, e := h.active.J.Head()
	if e != nil || r.Header.Get("X-CUT-Workspace") != head.WorkspaceID || r.Header.Get("X-CUT-Revision") != head.RevisionID || r.Header.Get("Content-Type") != "application/octet-stream" || r.Header.Get("X-CUT-LUT-Format") != "cube" || r.Header.Get("X-CUT-LUT-Bits") != "0" {
		fail(w, 409, "fixture scope differs")
		return
	}
	b, e := io.ReadAll(http.MaxBytesReader(w, r.Body, streammedia.WindowsEffectsFixtureMaxLUTBytes))
	if e != nil {
		fail(w, 400, "fixture LUT bound")
		return
	}
	l, e := streammedia.ParseWindowsEffectsFixtureLUT(b)
	if e != nil {
		fail(w, 400, "fixture LUT invalid")
		return
	}
	ref := highLUTRef(l)
	old, raw, e := x.selectedEffectsLUT(h)
	if e != nil {
		fail(w, 409, "fixture receipt differs")
		return
	}
	if old != nil {
		if *old != ref || !bytes.Equal(raw, b) {
			fail(w, 409, "immutable fixture LUT")
			return
		}
		jsonBody(w, 200, ref)
		return
	}
	data, _ := json.Marshal(styledPortableLUT{ref, b})
	if e = writeNew(filepath.Join(h.active.Dir, "fixture-lut.json"), data); e != nil {
		fail(w, 409, "fixture LUT unavailable")
		return
	}
	jsonBody(w, 200, ref)
}
func (x *styledPortableHost) validateLUTEdit(*highWorkspace, timeline2.Command) error {
	return errors.New("generic fixture editing refused")
}
func (x *styledPortableHost) pinStyledLinked(ctx context.Context, h *highWorkspace, d timeline2.Document, c highCaptionSummary, ref *timeline2.LUTEdit) (func(), error) {
	if ctx.Err() != nil || h.active == nil || len(d.Sources) != 1 || !timeline2.StyledLinkedShape(d) || ref == nil {
		return nil, errors.New("fixture scope")
	}
	r := h.active.Records[d.Sources[0].AssetID]
	if r == nil || !r.available(d.Sources[0]) {
		return nil, errors.New("fixture source")
	}
	l, _, e := x.selectedEffectsLUT(h)
	pin := *ref
	pin.IntensityPermille = 1000
	if e != nil || l == nil || *l != pin {
		return nil, errors.New("fixture grade differs")
	}
	f, _, e := openOrdinary(filepath.Join(r.Dir, "original.mp4"), streammedia.NativePairedSourceBytes)
	if e != nil {
		return nil, e
	}
	return func() { f.Close() }, nil
}
func (x *styledPortableHost) pinOptionalStyledLinked(ctx context.Context, h *highWorkspace, d timeline2.Document, c highCaptionSummary, ref *timeline2.LUTEdit) (func(), error) {
	if ctx.Err() != nil || !h.styledLinkedPilot || h.active == nil || len(d.Sources) != 1 || !timeline2.StyledLinkedOptionalShape(d) || (ref == nil && c.Cues != 0) {
		return nil, errors.New("fixture optional scope")
	}
	r := h.active.Records[d.Sources[0].AssetID]
	if r == nil || !r.available(d.Sources[0]) {
		return nil, errors.New("fixture source")
	}
	if ref != nil {
		l, _, e := x.selectedEffectsLUT(h)
		pin := *ref
		pin.IntensityPermille = 1000
		if e != nil || l == nil || *l != pin {
			return nil, errors.New("fixture grade differs")
		}
	}
	f, _, e := openOrdinary(filepath.Join(r.Dir, "original.mp4"), streammedia.NativePairedSourceBytes)
	if e != nil {
		return nil, e
	}
	return func() { f.Close() }, nil
}
func (x *styledPortableHost) neutral(h *highWorkspace, d timeline2.Document, c highCaptionSummary) bool {
	return h != nil && h.styledLinkedPilot && c.Cues == 0 && len(d.Tracks) == 2 && timeline2.PairedPilotShape(d)
}
func (x *styledPortableHost) profile(h *highWorkspace, d timeline2.Document, c highCaptionSummary) (string, error) {
	if x.neutral(h, d, c) {
		return x.linkedPortableHost.profile(h, d, c)
	}
	pin, e := h.captureCaptions()
	if e != nil || pin.Summary != c || pin.Cues != 1 || len(d.Tracks) != 2 {
		return "", errors.New("fixture caption scope")
	}
	l := d.Tracks[0].Clips[0].Video.LUT
	release, e := x.pinStyledLinked(context.Background(), h, d, c, l)
	if e != nil {
		return "", e
	}
	defer release()
	_, cube, e := x.selectedEffectsLUT(h)
	if e != nil || streammedia.AdmitWindowsProtectedPairedStyled(d, cube, pin.TrackJSON) != nil {
		return "", errors.New("fixture styled admission")
	}
	return streammedia.WindowsPairedStyledFixtureProfile, nil
}
func (x *styledPortableHost) current(h *highWorkspace) *highExportView {
	if x.last == nil || h.active == nil || h.closing {
		return nil
	}
	v := x.last.view
	if v.RenderProfile == streammedia.WindowsPairedFixtureProfile {
		d, e := h.active.J.Document()
		cp, pe := h.captureCaptions()
		if e != nil || pe != nil || !x.neutral(h, d, cp.Summary) || len(v.LUTs) != 0 || v.Styled != nil {
			return nil
		}
		return x.linkedPortableHost.current(h)
	}
	head, e := h.active.J.Head()
	if e != nil || head.WorkspaceID != v.WorkspaceID || head.RevisionID != v.RevisionID || head.DocumentSHA256 != x.docHash {
		return nil
	}
	d, e := h.active.J.Document()
	if e != nil {
		return nil
	}
	cp, e := h.captureCaptions()
	if e != nil || cp.Cues != 1 || cp.CaptionRevisionID != v.CaptionRevisionID || cp.TrackSHA256 != v.CaptionTrackSHA256 {
		return nil
	}
	if _, e = x.profile(h, d, cp.Summary); e != nil {
		return nil
	}
	r := h.active.Records[d.Sources[0].AssetID]
	if r == nil || r.Receipt.SHA256 != x.last.source {
		return nil
	}
	return &v
}
func (x *styledPortableHost) start(h *highWorkspace, w http.ResponseWriter, req string, d timeline2.Document, c highCaptionPin) {
	if x.neutral(h, d, c.Summary) {
		x.linkedPortableHost.start(h, w, req, d, c)
		return
	}
	if _, e := x.profile(h, d, c.Summary); e != nil {
		fail(w, 409, "fixture styled profile refused")
		return
	}
	_, cube, e := x.selectedEffectsLUT(h)
	if e != nil {
		fail(w, 409, "fixture grade unavailable")
		return
	}
	id, e := timeline.NewID()
	if e != nil {
		fail(w, 500, "fixture job unavailable")
		return
	}
	r := h.active.Records[d.Sources[0].AssetID]
	ctx, cancel := context.WithCancel(context.Background())
	j := &highRender{ID: id, RequestID: req, Workspace: c.WorkspaceID, Revision: c.RevisionID, State: "rendering", Project: h.active, Doc: d, CaptionPin: c, Ctx: ctx, Cancel: cancel}
	h.renderJob = j
	h.renderRequests[req] = j
	h.wg.Add(1)
	go x.renderStyled(h, j, filepath.Join(r.Dir, "original.mp4"), r.Receipt.SHA256, cube)
	jsonBody(w, 200, j.view())
}
func (x *styledPortableHost) renderStyled(h *highWorkspace, j *highRender, path, sha string, cube []byte) {
	defer h.wg.Done()
	defer j.Cancel()
	ctx, stop := context.WithTimeout(j.Ctx, 100*time.Second)
	defer stop()
	b, proof, e := styledPortableEncode(ctx, h.tools, path, x.root, j.ID, sha, j.Doc, cube, j.CaptionPin.TrackJSON)
	h.mu.Lock()
	defer h.mu.Unlock()
	if e != nil || ctx.Err() != nil || h.closing || h.active != j.Project || h.renderJob != j {
		j.State = "failed"
		j.Error = "Portable styled fixture failed"
		if e != nil {
			j.Error += ": " + e.Error()
		}
		if ctx.Err() != nil || h.closing {
			j.State = "cancelled"
			j.Error = ""
		}
		return
	}
	head, e := h.active.J.Head()
	if e != nil || head.DocumentSHA256 != proof.DocumentSHA256 || head.RevisionID != j.Revision {
		j.State = "failed"
		return
	}
	pin, e := h.captureCaptions()
	if e != nil || pin.Summary != j.CaptionPin.Summary {
		j.State = "failed"
		return
	}
	if _, e = x.profile(h, j.Doc, pin.Summary); e != nil {
		j.State = "failed"
		return
	}
	key, e := token()
	if e != nil {
		j.State = "failed"
		return
	}
	cap := proof.PresentedCaptions
	v := highExportView{WorkspaceID: j.Workspace, RevisionID: j.Revision, CaptionRevisionID: pin.CaptionRevisionID, CaptionTrackSHA256: pin.TrackSHA256, DownloadURL: "/high/exports/" + key, SHA256: proof.OutputSHA256, Bytes: proof.OutputBytes, Frames: proof.Frames, Width: proof.Width, Height: proof.Height, Rate: proof.FrameRate, Audio: true, PresentedSamples: proof.AACDecode.PresentedSamples, RenderProfile: proof.Profile, LUTs: []timeline2.LUTEdit{proof.LUT}, Styled: &highStyledProof{cap.TrackSHA256, cap.FontSHA256, cap.Frames, cap.ActiveFrames, cap.VisibleFrames, cap.StrongChangedPixels, cap.ReferenceRGBA, cap.DecodedRGBA}}
	x.last = &linkedPortableTicket{view: v, bytes: b, source: sha}
	x.docHash = proof.DocumentSHA256
	j.State = "done"
	j.Receipt = &v
}
func (x *styledPortableHost) serve(h *highWorkspace, w http.ResponseWriter, r *http.Request) {
	h.mu.Lock()
	v := x.current(h)
	if v == nil || v.DownloadURL != r.URL.Path || r.URL.RawQuery != "" || r.URL.RawPath != "" || (r.Method != "GET" && r.Method != "HEAD") {
		h.mu.Unlock()
		fail(w, 404, "fixture output unavailable")
		return
	}
	ranges := r.Header.Values("Range")
	if len(ranges) > 1 || len(ranges) == 1 && strings.Contains(ranges[0], ",") {
		h.mu.Unlock()
		fail(w, 416, "one range required")
		return
	}
	if v.RenderProfile == streammedia.WindowsPairedFixtureProfile {
		h.mu.Unlock()
		x.linkedPortableHost.serve(h, w, r)
		return
	}
	b := x.last.bytes
	h.mu.Unlock()
	for k, val := range map[string]string{"Content-Type": "video/mp4", "Content-Disposition": "attachment; filename=cut-styled-fixture.mp4", "X-CUT-Workspace": v.WorkspaceID, "X-CUT-Revision": v.RevisionID, "X-CUT-Caption-Revision": v.CaptionRevisionID, "X-CUT-Caption-SHA256": v.CaptionTrackSHA256, "X-CUT-Output-SHA256": v.SHA256, "X-CUT-Audio-Present": "true", "X-CUT-Presented-Samples": strconv.FormatInt(v.PresentedSamples, 10), "X-CUT-LUT-Source-SHA256": v.LUTs[0].SourceSHA256, "X-CUT-LUT-Transform-SHA256": v.LUTs[0].TransformSHA256, "X-CUT-LUT-Intensity": strconv.Itoa(v.LUTs[0].IntensityPermille), "X-CUT-Caption-Visible-Frames": strconv.FormatInt(v.Styled.VisibleFrames, 10)} {
		w.Header().Set(k, val)
	}
	http.ServeContent(w, r, "cut-styled-fixture.mp4", time.Time{}, bytes.NewReader(b))
}
func styledPortableEncode(ctx context.Context, t mediaTools, source, root, job, sha string, d timeline2.Document, cube, caption []byte) ([]byte, streammedia.NativePairedStyledProof, error) {
	var proof streammedia.NativePairedStyledProof
	if !assetID.MatchString(job) || ctx.Err() != nil || streammedia.AdmitWindowsProtectedPairedStyled(d, cube, caption) != nil {
		return nil, proof, errors.New("fixture bound")
	}
	target := filepath.Join(root, job+".mp4")
	receipt := filepath.Join(root, job+".json")
	defer os.Remove(target)
	defer os.Remove(receipt)
	doc, e := d.Bytes()
	if e != nil {
		return nil, proof, e
	}
	cfg, e := json.Marshal(struct {
		Source, Output, Proof, FFmpeg, FFprobe, SHA256 string
		Document                                       json.RawMessage
		Cube, Caption                                  []byte
	}{source, target, receipt, t.FFmpeg, t.FFprobe, sha, doc, cube, caption})
	if e != nil {
		return nil, proof, e
	}
	cmd := exec.CommandContext(ctx, "go", "test", "-race", "-count=1", "-timeout", "90s", "-run", "^TestStyledLinkedRoomPortableEncoderBridge$", "./streammedia")
	cmd.Dir = ".."
	cmd.Env = append(os.Environ(), "CUT_TEST_STYLED_LINKED_BRIDGE="+string(cfg))
	cmd.WaitDelay = 2 * time.Second
	var log roomFixtureMedia
	cmd.Stdout = &log
	cmd.Stderr = &log
	if e = cmd.Run(); e != nil {
		return nil, proof, fmt.Errorf("shared styled proof fixture: %w: %.1200s", e, log.Bytes())
	}
	r, e := readFileBounded(receipt, 128<<10)
	if e != nil {
		return nil, proof, e
	}
	if e = json.Unmarshal(r, &proof); e != nil {
		return nil, proof, e
	}
	b, e := readFileBounded(target, streammedia.NativePairedSourceBytes)
	if e != nil || digestBytes(b) != proof.OutputSHA256 || int64(len(b)) != proof.OutputBytes || proof.CaptionTrackSHA256 != digestBytes(caption) || proof.SourceSHA256 != sha || proof.LUT != *d.Tracks[0].Clips[0].Video.LUT {
		return nil, proof, errors.New("actual fixture result proof differs")
	}
	return b, proof, nil
}
