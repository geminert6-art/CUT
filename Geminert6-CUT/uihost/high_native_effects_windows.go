//go:build windows && (amd64 || arm64) && go1.25

package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"

	"github.com/geminert6-art/cut/streammedia"
	"github.com/geminert6-art/cut/timeline2"
)

const windowsEffectsMarker = "CUT.INTERNAL.WINDOWS.EFFECTS.1"
const windowsEffectsRoomMarker = "CUT private Windows Effects Room v1\n"
const windowsEffectsLeaf = "receipt.json" // protected project root; not an asset receipt
const windowsEffectsMetadataMax int64 = 128 << 10

// Separately marked collection, reachable only from package qualification
// code. The ordinary high-profile and opt-in trim collection are not accepted.
// No launcher command, environment variable or public website enables this.
func newWindowsEffectsWorkspaceForTests(path string, t mediaTools) (*highWorkspace, error) {
	if filepath.Base(path) != "effects-profile" || !filepath.IsAbs(path) || filepath.Clean(path) != path || !filepath.IsAbs(t.FFmpeg) || !filepath.IsAbs(t.FFprobe) {
		return nil, errors.New("explicit private effects qualification collection required")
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
	h, e := initWindowsHighCollection(root, path, t, fresh, windowsEffectsMarker)
	if e != nil {
		return nil, e
	}
	h.nativeDirect = &windowsEffectsHost{windowsDirectHost: &windowsDirectHost{}}
	return h, nil
}

// Exactly one durable, immutable 1D LUT per qualification project. The
// bounded record includes both original bytes and their transform receipt.
// Persist it atomically via the existing protected no-replace metadata API;
// never interpret the file as a generic asset, path, executable or filter.
type windowsEffectLUTRecord struct {
	Format string            `json:"format"`
	Ref    timeline2.LUTEdit `json:"ref"`
	Cube   []byte            `json:"cube"`
}
type windowsEffectsSelection struct {
	file          *os.File // held across native job and final publication
	receipt, cube []byte
	ref           timeline2.LUTEdit // exact selected intensity, not implied default 100%
}

func (l *windowsEffectsSelection) close() {
	if l != nil && l.file != nil {
		_ = l.file.Close()
		l.file = nil
	}
}
func (p *windowsHighProject) readEffectsSelection(ref *timeline2.LUTEdit) (*windowsEffectsSelection, error) {
	if p == nil || !p.effects || p.Check() != nil {
		return nil, errors.New("protected effects collection required")
	}
	f, fi, e := p.proj.OpenRegular(windowsEffectsLeaf, windowsEffectsMetadataMax)
	if e != nil {
		return nil, e
	}
	ok := false
	defer func() {
		if !ok {
			f.Close()
		}
	}()
	b, e := io.ReadAll(io.LimitReader(f, windowsEffectsMetadataMax+1))
	if e != nil || len(b) == 0 || int64(len(b)) != fi.Size() {
		return nil, errors.New("incomplete protected LUT receipt")
	}
	var r windowsEffectLUTRecord
	if e = json.Unmarshal(b, &r); e != nil {
		return nil, errors.New("protected LUT receipt malformed")
	}
	canonical, e := json.Marshal(r)
	if e != nil || !bytes.Equal(canonical, b) || r.Format != "cut.windows.effects.lut.1" {
		return nil, errors.New("protected LUT receipt differs")
	}
	l, e := streammedia.ParseWindowsEffectsFixtureLUT(r.Cube)
	if e != nil || r.Ref != highLUTRef(l) {
		return nil, errors.New("protected LUT bytes/interpretation differ")
	}
	pin := r.Ref
	if ref != nil {
		pin = *ref
		if pin.IntensityPermille < 1 || !pin.Valid() {
			return nil, errors.New("unsupported protected LUT intensity")
		}
		want := pin
		want.IntensityPermille = 1000
		if want != r.Ref {
			return nil, errors.New("selected protected LUT receipt changed")
		}
	}
	if e = p.proj.Check(); e != nil {
		return nil, e
	}
	ok = true
	return &windowsEffectsSelection{file: f, receipt: b, cube: bytes.Clone(r.Cube), ref: pin}, nil
}
func (p *windowsHighProject) verifyEffectsSelection(l *windowsEffectsSelection) error {
	if l == nil || l.file == nil {
		return errors.New("inactive captured protected LUT")
	}
	now, e := p.readEffectsSelection(&l.ref)
	if e != nil {
		return e
	}
	defer now.close()
	if !bytes.Equal(now.receipt, l.receipt) || !bytes.Equal(now.cube, l.cube) {
		return errors.New("protected LUT changed before publish")
	}
	return nil
}
func (p *windowsHighProject) protectedInputsUsage() (int64, error) {
	used, e := p.assets.MeasureAssets(highMaxProject)
	if e != nil || !p.effects {
		return used, e
	}
	// The ordinary/trim projects use exactly the same asset accounting as
	// before. Charge even malformed bytes in the new fixture's fixed slot.
	f, fi, e := p.proj.OpenRegular(windowsEffectsLeaf, windowsEffectsMetadataMax)
	if errors.Is(e, os.ErrNotExist) {
		return used, nil
	}
	if e != nil {
		return 0, e
	}
	defer f.Close()
	if fi.Size() > highMaxProject-used {
		return 0, errors.New("protected LUT exceeds project quota")
	}
	return used + fi.Size(), nil
}

type windowsEffectsHost struct{ *windowsDirectHost }

func (x *windowsEffectsHost) importLUT(h *highWorkspace, w http.ResponseWriter, r *http.Request) {
	if h.active == nil || h.highBusy() {
		fail(w, 409, "Current idle effects project required")
		return
	}
	head, e := h.active.J.Head()
	p, ok := h.active.native.(*windowsHighProject)
	if e != nil || !ok || !p.effects || r.Header.Get("X-CUT-Workspace") != head.WorkspaceID || r.Header.Get("X-CUT-Revision") != head.RevisionID {
		fail(w, 409, "Current protected workspace and revision required")
		return
	}
	// Bytes are selected by the user/client; an absolute/relative path,
	// URL, executable expression or alternate format is never accepted.
	if r.URL.RawQuery != "" || r.Header.Get("Content-Type") != "application/octet-stream" || r.Header.Get("X-CUT-LUT-Format") != "cube" || r.Header.Get("X-CUT-LUT-Bits") != "0" {
		fail(w, 400, "Only raw selected 1D .cube bytes accepted")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, streammedia.WindowsEffectsFixtureMaxLUTBytes)
	defer r.Body.Close()
	b, e := io.ReadAll(r.Body)
	if e != nil {
		fail(w, 400, "Selected LUT exceeds 64 KiB")
		return
	}
	l, e := streammedia.ParseWindowsEffectsFixtureLUT(b)
	if e != nil {
		fail(w, 400, "Unsupported selected 1D .cube")
		return
	}
	ref := highLUTRef(l)
	payload, e := json.Marshal(windowsEffectLUTRecord{Format: "cut.windows.effects.lut.1", Ref: ref, Cube: b})
	if e != nil || int64(len(payload)) > windowsEffectsMetadataMax {
		fail(w, 400, "Selected LUT receipt exceeds bound")
		return
	}
	s, e := p.readEffectsSelection(nil)
	if e == nil {
		same := bytes.Equal(s.receipt, payload)
		s.close()
		if !same {
			fail(w, 409, "The fixture's single immutable LUT slot is already occupied")
			return
		}
		jsonBody(w, 200, ref)
		return
	}
	if !errors.Is(e, os.ErrNotExist) {
		fail(w, 409, "Protected LUT receipt unavailable")
		return
	}
	used, e := p.Usage()
	free, fe := p.assets.AvailableBytes()
	if e != nil || fe != nil || int64(len(payload)) > highMaxProject-used || free < highReserveFloor+int64(len(payload)) || r.Context().Err() != nil {
		fail(w, 409, "Protected LUT quota or selection unavailable")
		return
	}
	if e = p.proj.PublishMetadata(windowsEffectsLeaf, payload); e != nil {
		fail(w, 409, "Protected LUT publish refused or needs review; no replacement attempted")
		return
	}
	readback, e := p.readEffectsSelection(&ref)
	if e != nil {
		fail(w, 409, "Protected LUT readback unavailable")
		return
	}
	defer readback.close()
	if !bytes.Equal(readback.receipt, payload) {
		fail(w, 409, "Protected LUT readback differs")
		return
	}
	jsonBody(w, 200, ref)
}
func (x *windowsEffectsHost) validateLUTEdit(h *highWorkspace, c timeline2.Command) error {
	edit := c.Video
	if c.Clip != nil {
		edit = c.Clip.Video
	}
	if edit == nil || edit.LUT == nil {
		return nil
	}
	p, ok := h.active.native.(*windowsHighProject)
	if !ok {
		return errors.New("protected LUT collection required")
	}
	l, e := p.readEffectsSelection(edit.LUT)
	if e != nil {
		return e
	}
	l.close()
	return nil
}
func (x *windowsEffectsHost) prepare(h *highWorkspace, d timeline2.Document, c highCaptionSummary) (*windowsHighProject, []timeline2.HighAssetFile, *windowsEffectsSelection, error) {
	p, m, e := windowsProtectedOriginal(h, d, c)
	if e != nil {
		return nil, nil, nil, e
	}
	if !p.effects || len(d.Tracks) != 1 || len(d.Tracks[0].Clips) != 1 || d.Tracks[0].Clips[0].Video == nil || d.Tracks[0].Clips[0].Video.LUT == nil {
		return nil, nil, nil, errors.New("one protected LUT clip required")
	}
	l, e := p.readEffectsSelection(d.Tracks[0].Clips[0].Video.LUT)
	if e != nil {
		return nil, nil, nil, e
	}
	if e = streammedia.AdmitWindowsProtectedEffects(d, l.cube); e != nil {
		l.close()
		return nil, nil, nil, e
	}
	return p, m, l, nil
}
func (x *windowsEffectsHost) profile(h *highWorkspace, d timeline2.Document, c highCaptionSummary) (string, error) {
	p, _, l, e := x.prepare(h, d, c)
	if e != nil {
		return "", e
	}
	defer l.close()
	if e = p.admitDirectBudget(); e != nil {
		return "", e
	}
	return streammedia.WindowsEffectsFixtureProfile, nil
}
func (x *windowsEffectsHost) start(h *highWorkspace, w http.ResponseWriter, req string, d timeline2.Document, c highCaptionPin) {
	p, m, l, e := x.prepare(h, d, c.Summary)
	if e != nil {
		fail(w, 409, "Native effects fixture refused this source, LUT, edit or caption scope")
		return
	}
	x.startPrepared(h, w, req, d, c, p, m, l)
}

// Return only the detached current selected bytes/receipt from the protected
// slot. No path or caller-provided digest is an input for room selection.
func (x *windowsEffectsHost) selectedEffectsLUT(h *highWorkspace) (*timeline2.LUTEdit, []byte, error) {
	if h == nil || h.active == nil {
		return nil, nil, errors.New("no current effects project")
	}
	p, ok := h.active.native.(*windowsHighProject)
	if !ok || !p.effects {
		return nil, nil, errors.New("not an effects collection")
	}
	l, e := p.readEffectsSelection(nil)
	if errors.Is(e, os.ErrNotExist) {
		return nil, nil, nil
	}
	if e != nil {
		return nil, nil, e
	}
	defer l.close()
	ref := l.ref
	return &ref, bytes.Clone(l.cube), nil
}
