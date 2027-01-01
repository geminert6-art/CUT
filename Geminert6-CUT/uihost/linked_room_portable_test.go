package main

// TEST-ONLY ordinary-filesystem adapter for the actual portable paired
// ingress, journal and Room HTTP/UI contract. It is not a Windows protected
// storage substitute and cannot be constructed by production binaries. Its
// renderer invokes the separate test-only bridge to the actual shared
// bounded paired mux/PCM/RGB proof functions. Only native Windows can
// qualify the protected renderer/storage.
import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/geminert6-art/cut/streammedia"
	"github.com/geminert6-art/cut/timeline"
	"github.com/geminert6-art/cut/timeline2"
)

type linkedPortableCollection struct{ root string }
type linkedPortableProject struct{ dir string }
type linkedPortableUpload struct {
	stage, dest string
	total       int64
	done        bool
}

func (p *linkedPortableCollection) Check() error {
	return ordinaryDir(filepath.Join(p.root, "projects"))
}
func (p *linkedPortableCollection) Close() {}
func (p *linkedPortableCollection) ProjectIDs(limit int) ([]string, error) {
	if e := p.Check(); e != nil {
		return nil, e
	}
	d, e := os.ReadDir(filepath.Join(p.root, "projects"))
	if e != nil || len(d) > limit {
		return nil, errors.New("portable fixture project bound")
	}
	ids := []string{}
	for _, entry := range d {
		if !assetID.MatchString(entry.Name()) || !entry.IsDir() {
			return nil, errors.New("unexpected fixture project")
		}
		ids = append(ids, entry.Name())
	}
	return ids, nil
}
func (p *linkedPortableCollection) Project(id string) (nativeHighProject, error) {
	if !assetID.MatchString(id) || p.Check() != nil {
		return nil, errors.New("unexpected fixture project ID")
	}
	v := &linkedPortableProject{dir: filepath.Join(p.root, "projects", id)}
	if e := v.Check(); e != nil {
		return nil, e
	}
	return v, nil
}
func (p *linkedPortableCollection) CreateProject(id string, b []byte) (nativeHighProject, error) {
	if !assetID.MatchString(id) || p.Check() != nil {
		return nil, errors.New("unexpected fixture project ID")
	}
	dir := filepath.Join(p.root, "projects", id)
	if e := os.Mkdir(dir, 0700); e != nil {
		return nil, e
	}
	if e := os.Mkdir(filepath.Join(dir, "assets"), 0700); e != nil {
		return nil, e
	}
	if e := writeNew(filepath.Join(dir, "project.json"), b); e != nil {
		return nil, e
	}
	return p.Project(id)
}
func (p *linkedPortableProject) Check() error {
	if e := ordinaryDir(p.dir); e != nil {
		return e
	}
	return ordinaryDir(filepath.Join(p.dir, "assets"))
}
func (p *linkedPortableProject) ReadMeta() ([]byte, error) {
	return readFileBounded(filepath.Join(p.dir, "project.json"), maxReceipt)
}
func (p *linkedPortableProject) Usage() (int64, error) { return highUsage(&highProject{Dir: p.dir}) }
func (p *linkedPortableProject) LoadRecord(ctx context.Context, src timeline2.Source) (*highRecord, error) {
	if !assetID.MatchString(src.AssetID) || p.Check() != nil {
		return nil, errors.New("fixture selection ID")
	}
	dir := filepath.Join(p.dir, "assets", src.AssetID)
	if e := ordinaryDir(dir); e != nil {
		return nil, e
	}
	b, e := readFileBounded(filepath.Join(dir, "receipt.json"), maxReceipt)
	if e != nil {
		return nil, e
	}
	r, e := decodeHighReceiptProfile(b, src, true)
	if e != nil {
		return nil, e
	}
	path := filepath.Join(dir, "original.mp4")
	hash, info, e := highHash(ctx, path, streammedia.NativePairedSourceBytes)
	if e != nil || hash != r.SHA256 || info.Size() != r.Bytes {
		return nil, errors.New("portable fixture source digest differs")
	}
	rec := &highRecord{Receipt: r, Info: info, Dir: dir}
	rec.nativeAvailable = func() bool {
		h, i, e := highHash(context.Background(), path, streammedia.NativePairedSourceBytes)
		return e == nil && h == r.SHA256 && highIdentity(info, i)
	}
	return rec, nil
}
func (p *linkedPortableProject) BeginImport(asset string, total int64) (nativeHighUpload, highUploadWriter, error) {
	if !assetID.MatchString(asset) || p.Check() != nil || total < 1 || total > streammedia.NativePairedSourceBytes {
		return nil, nil, errors.New("fixture source bound")
	}
	base := filepath.Join(p.dir, "assets")
	u := &linkedPortableUpload{stage: filepath.Join(base, ".selected-"+asset), dest: filepath.Join(base, asset), total: total}
	if e := os.Mkdir(u.stage, 0700); e != nil {
		return nil, nil, e
	}
	f, e := os.OpenFile(filepath.Join(u.stage, "original.mp4"), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if e != nil {
		_ = u.Abort()
		return nil, nil, e
	}
	return u, f, nil
}
func (u *linkedPortableUpload) SealOriginal(ctx context.Context) (string, os.FileInfo, *os.File, string, error) {
	path := filepath.Join(u.stage, "original.mp4")
	if u.done {
		return "", nil, nil, "", errors.New("fixture already closed")
	}
	hash, i, e := highHash(ctx, path, u.total)
	if e != nil || i.Size() != u.total {
		return "", nil, nil, "", errors.New("fixture source bytes differ")
	}
	f, j, e := openOrdinary(path, u.total)
	if e != nil {
		return "", nil, nil, "", e
	}
	if !highIdentity(i, j) {
		f.Close()
		return "", nil, nil, "", errors.New("fixture source identity differs")
	}
	return hash, i, f, path, nil
}
func (u *linkedPortableUpload) Commit(ctx context.Context, b []byte) error {
	if u.done || ctx.Err() != nil {
		return errors.New("fixture canceled")
	}
	if _, e := os.Lstat(u.dest); !errors.Is(e, os.ErrNotExist) {
		return errors.New("fixture destination already exists")
	}
	if e := writeNew(filepath.Join(u.stage, "receipt.json"), b); e != nil {
		return e
	}
	if e := os.Rename(u.stage, u.dest); e != nil {
		return e
	}
	u.done = true
	return nil
}
func (u *linkedPortableUpload) Abort() error {
	if u.done {
		return nil
	}
	u.done = true
	for _, n := range []string{"original.mp4", "receipt.json"} {
		if e := os.Remove(filepath.Join(u.stage, n)); e != nil && !errors.Is(e, os.ErrNotExist) {
			return e
		}
	}
	if e := os.Remove(u.stage); e != nil && !errors.Is(e, os.ErrNotExist) {
		return e
	}
	return nil
}

type linkedPortableTicket struct {
	view   highExportView
	bytes  []byte
	source string
}
type linkedPortableHost struct {
	root string
	last *linkedPortableTicket
}

func (x *linkedPortableHost) pairedImportAllowed(h *highWorkspace, kind string, size int64) bool {
	if h.active == nil || kind != "paired-av" || size < 1 || size > streammedia.NativePairedSourceBytes {
		return false
	}
	d, e := h.active.J.Document()
	return e == nil && timeline2.PilotShape(d) && len(d.Sources) == 0 && len(d.Tracks) == 0
}
func (x *linkedPortableHost) pairedTrim(h *highWorkspace, w http.ResponseWriter, r *http.Request, o map[string]json.RawMessage) {
	if h.active == nil || h.highBusy() || !h.pinned(o) || !fields(o, "workspaceId", "revisionId", "trim") {
		fail(w, 409, "portable linked scope differs")
		return
	}
	req, e := parsePairedTrim(o["trim"])
	if e != nil {
		fail(w, 400, "portable linked request invalid")
		return
	}
	d, e := h.active.J.Document()
	if e != nil || !timeline2.PairedPilotShape(d) || !h.active.Records[d.Sources[0].AssetID].available(d.Sources[0]) {
		fail(w, 409, "portable selected source differs")
		return
	}
	c, e := h.captureCaptions()
	if e != nil || c.Cues != 0 {
		fail(w, 409, "portable captions differ")
		return
	}
	if _, e = h.active.J.Apply(r.Context(), c.RevisionID, timeline2.Command{Op: "paired-pilot-trim-v1", PairedTrim: &req}); e != nil {
		fail(w, 409, "portable linked save refused")
		return
	}
	x.close()
	h.respond(w)
}
func (x *linkedPortableHost) profile(h *highWorkspace, d timeline2.Document, c highCaptionSummary) (string, error) {
	if h.active == nil || c.Cues != 0 || len(d.Sources) != 1 || !h.active.Records[d.Sources[0].AssetID].available(d.Sources[0]) {
		return "", errors.New("portable linked source unavailable")
	}
	if _, e := streammedia.AdmitProtectedPairedDocument(d); e != nil {
		return "", e
	}
	return streammedia.WindowsPairedFixtureProfile, nil // explicit UI receipt-schema adapter ONLY
}
func (x *linkedPortableHost) current(h *highWorkspace) *highExportView {
	if x.last == nil || h.active == nil || h.closing {
		return nil
	}
	v := x.last.view
	head, e := h.active.J.Head()
	if e != nil || head.WorkspaceID != v.WorkspaceID || head.RevisionID != v.RevisionID {
		return nil
	}
	d, e := h.active.J.Document()
	if e != nil || len(d.Sources) != 1 {
		return nil
	}
	c, e := h.active.Captions.Summary(head.RevisionID, d.Duration)
	if e != nil || c.CaptionRevisionID != v.CaptionRevisionID || c.TrackSHA256 != v.CaptionTrackSHA256 || c.Cues != 0 {
		return nil
	}
	if _, e = x.profile(h, d, c); e != nil {
		return nil
	}
	if rec := h.active.Records[d.Sources[0].AssetID]; rec == nil || rec.Receipt.SHA256 != x.last.source {
		return nil
	}
	return &v
}
func (x *linkedPortableHost) close() { x.last = nil }
func (x *linkedPortableHost) start(h *highWorkspace, w http.ResponseWriter, req string, d timeline2.Document, c highCaptionPin) {
	if _, e := x.profile(h, d, c.Summary); e != nil {
		fail(w, 409, "portable fixture paired scope refused")
		return
	}
	id, e := timeline.NewID()
	if e != nil {
		fail(w, 500, "portable fixture job unavailable")
		return
	}
	rec := h.active.Records[d.Sources[0].AssetID]
	ctx, cancel := context.WithCancel(context.Background())
	j := &highRender{ID: id, RequestID: req, Workspace: c.WorkspaceID, Revision: c.RevisionID, State: "rendering", Project: h.active, Doc: d, CaptionPin: c, Ctx: ctx, Cancel: cancel}
	h.renderJob = j
	h.renderRequests[req] = j
	h.wg.Add(1)
	path, sha := filepath.Join(rec.Dir, "original.mp4"), rec.Receipt.SHA256
	go x.render(h, j, path, sha)
	jsonBody(w, 200, j.view())
}
func (x *linkedPortableHost) render(h *highWorkspace, j *highRender, path, sha string) {
	defer h.wg.Done()
	defer j.Cancel()
	ctx, cancel := context.WithTimeout(j.Ctx, 60*time.Second)
	defer cancel()
	var result []byte
	plan, e := j.Doc.Plan()
	if e == nil {
		got, _, err := highHash(ctx, path, streammedia.NativePairedSourceBytes)
		if err != nil || got != sha {
			e = errors.New("fixture source changed")
		}
	}
	if e == nil {
		result, e = linkedPortableEncode(ctx, h.tools, path, x.root, j.ID, sha, j.Doc)
	}

	h.mu.Lock()
	defer h.mu.Unlock()
	if e != nil || ctx.Err() != nil || h.closing {
		j.State = "failed"
		j.Error = "Portable test fixture could not encode exact paired output"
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
	if e != nil || h.active != j.Project || head.RevisionID != j.Revision || h.renderJob != j {
		j.State = "failed"
		return
	}
	c, e := h.active.Captions.Summary(head.RevisionID, j.Doc.Duration)
	if e != nil || c.CaptionRevisionID != j.CaptionPin.CaptionRevisionID || c.TrackSHA256 != j.CaptionPin.TrackSHA256 || c.Cues != 0 {
		j.State = "failed"
		return
	}
	key, e := token()
	if e != nil {
		j.State = "failed"
		return
	}
	v := highExportView{CaptionRevisionID: c.CaptionRevisionID, CaptionTrackSHA256: c.TrackSHA256, WorkspaceID: j.Workspace, RevisionID: j.Revision, DownloadURL: "/high/exports/" + key, SHA256: digestBytes(result), Bytes: int64(len(result)), Frames: plan.Frames, Width: plan.Width, Height: plan.Height, Rate: plan.FrameRate, Audio: true, PresentedSamples: plan.Samples, RenderProfile: streammedia.WindowsPairedFixtureProfile}
	x.last = &linkedPortableTicket{view: v, bytes: result, source: sha}
	j.State = "done"
	j.Receipt = &v
}
func (x *linkedPortableHost) serve(h *highWorkspace, w http.ResponseWriter, r *http.Request) {
	h.mu.Lock()
	v := x.current(h)
	if v == nil || v.DownloadURL != r.URL.Path || r.URL.RawQuery != "" || (r.Method != "GET" && r.Method != "HEAD") {
		h.mu.Unlock()
		fail(w, 404, "portable linked receipt unavailable")
		return
	}
	rangeHeader := r.Header.Values("Range")
	if len(rangeHeader) > 1 || len(rangeHeader) == 1 && strings.Contains(rangeHeader[0], ",") {
		h.mu.Unlock()
		fail(w, 416, "one range")
		return
	}
	b := x.last.bytes
	h.mu.Unlock()
	w.Header().Set("Content-Type", "video/mp4")
	w.Header().Set("Content-Disposition", "attachment; filename=cut-verified.mp4")
	w.Header().Set("X-CUT-Workspace", v.WorkspaceID)
	w.Header().Set("X-CUT-Revision", v.RevisionID)
	w.Header().Set("X-CUT-Caption-Revision", v.CaptionRevisionID)
	w.Header().Set("X-CUT-Caption-SHA256", v.CaptionTrackSHA256)
	w.Header().Set("X-CUT-Output-SHA256", v.SHA256)
	w.Header().Set("X-CUT-Audio-Present", "true")
	w.Header().Set("X-CUT-Presented-Samples", strconv.FormatInt(v.PresentedSamples, 10))
	http.ServeContent(w, r, "cut-linked-fixture.mp4", time.Time{}, bytes.NewReader(b))
}
func linkedPortableEncode(ctx context.Context, t mediaTools, source, root, job, sourceHash string, d timeline2.Document) ([]byte, error) {
	if !assetID.MatchString(job) || ctx.Err() != nil {
		return nil, errors.New("fixture output bound")
	}
	if _, e := streammedia.AdmitProtectedPairedDocument(d); e != nil {
		return nil, e
	}
	target := filepath.Join(root, job+".mp4")
	defer os.Remove(target)
	b, e := d.Bytes()
	if e != nil {
		return nil, e
	}
	cfg, e := json.Marshal(struct {
		Source, Output, FFmpeg, FFprobe, SHA256 string
		Document                                json.RawMessage
	}{source, target, t.FFmpeg, t.FFprobe, sourceHash, b})
	if e != nil {
		return nil, e
	}
	// The native pair helpers are deliberately unexported; this test-only
	// subprocess uses the actual shared compositor/proof functions without
	// adding a shipping portable or unprotected bypass route.
	cmd := exec.CommandContext(ctx, "go", "test", "-race", "-count=1", "-timeout", "75s", "-run", "^TestLinkedRoomPortableSharedEncoderBridge$", "./streammedia")
	cmd.Dir = ".."
	cmd.Env = append(os.Environ(), "CUT_TEST_LINKED_ROOM_BRIDGE="+string(cfg))
	cmd.WaitDelay = 2 * time.Second
	var log roomFixtureMedia
	cmd.Stdout = &log
	cmd.Stderr = &log
	if e = cmd.Run(); e != nil {
		return nil, fmt.Errorf("portable shared pair fixture: %w: %.1500s", e, log.Bytes())
	}
	f, i, e := openOrdinary(target, streammedia.NativePairedSourceBytes)
	if e != nil {
		return nil, e
	}
	defer f.Close()
	data, e := io.ReadAll(io.LimitReader(f, i.Size()+1))
	if e != nil || i.Size() < 1 || int64(len(data)) != i.Size() {
		return nil, errors.New("fixture output readback")
	}
	return data, nil
}
