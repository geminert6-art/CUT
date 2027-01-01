//go:build windows && (amd64 || arm64) && go1.25

package timeline2

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"hash"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/geminert6-art/cut/timeline"
)

const highMediaStagePrefix = ".media-"

// WindowsMediaEvidence is byte identity only. It is NOT an assertion about
// codec, clock, frame fidelity, receipt, or media semantics.
type WindowsMediaEvidence struct {
	Name   string
	Bytes  int64
	SHA256 string
}

func mediaLeafBound(name string) int64 {
	if n := captionScratchLeafBound(name); n > 0 {
		return n
	}
	switch name {
	case "normalized.wav", "normalized.mp4", "proxy.mp4", "proxy.wav", "output.mp4", "segments.h264":
		return HighAssetFileLimit
	}
	return 0
}
func qualifyMediaLeaf(name string) bool { return mediaLeafBound(name) > 0 }
func validMediaProof(p WindowsMediaEvidence) bool {
	return p.Bytes > 0 && p.Bytes <= mediaLeafBound(p.Name) && digestRE.MatchString(p.SHA256)
}

// WindowsMediaStage owns exactly one WRITE_THROUGH private media file in a
// unique same-volume atomic-directory staging slot. External encoders write
// to the bounded Go Writer (e.g. stdout), NOT to a pathname. It is deliberately
// not a wrapper for arbitrary seekable FFmpeg temporary files.
//
// Single-consumer; do not run Write/Seal/Commit/Abort concurrently. Keep
// the protected jobs/exports parent alive until after cleanup/publication.
type WindowsMediaStage struct {
	parent, stage          *WindowsHighStorage
	id, name, outputID     string
	max, written           int64
	writer                 *os.File
	h                      hash.Hash
	originalID, finalID    syscall.ByHandleFileInformation
	evidence               WindowsMediaEvidence
	activeProbe            *WindowsMediaProbe
	poisoned, sealed, done bool
}

func (d *WindowsHighStorage) mediaRoot(export bool) error {
	if d == nil {
		return bad("missing protected media parent")
	}
	want := "jobs"
	if export {
		want = "exports"
	}
	if filepath.Base(d.path) != want {
		return bad("protected private media collection required")
	}
	return d.check()
}
func (d *WindowsHighStorage) newMediaStage(name, outputID string, max int64) (*WindowsMediaStage, error) {
	export := outputID != ""
	if err := d.mediaRoot(export); err != nil {
		return nil, err
	}
	if max < 1 || max > mediaLeafBound(name) || (export && (!uuid.MatchString(outputID) || name != "output.mp4")) || (!export && name == "output.mp4") {
		return nil, bad("unqualified media stage type or bound")
	}
	free, err := d.AvailableBytes()
	if err != nil {
		return nil, err
	}
	if max > free-HighMetadataLimit {
		return nil, bad("insufficient media stage storage")
	}
	id, err := timeline.NewID()
	if err != nil {
		return nil, err
	}
	s, err := d.child(highMediaStagePrefix+id, wDirUse|wDelete, syscall.FILE_SHARE_READ|syscall.FILE_SHARE_WRITE, wCreateNew)
	if err != nil {
		return nil, err
	}
	stage := &WindowsMediaStage{parent: d, stage: s, id: id, name: name, outputID: outputID, max: max, h: sha256.New()}
	accepted := false
	defer func() {
		if !accepted {
			_ = stage.Abort()
		}
	}()
	sd, err := wPrivateDescriptor(s.user, false)
	if err != nil {
		return nil, err
	}
	defer syscall.LocalFree(syscall.Handle(sd))
	f, err := wOpenRelative(s.dir, name, wGenericRead|wGenericWrite|wDelete, syscall.FILE_SHARE_READ, wCreateNew, false, sd)
	if err != nil {
		return nil, err
	}
	stage.writer = f
	info, err := wInfo(f, false)
	if err != nil || info.VolumeSerialNumber != s.id.VolumeSerialNumber || wPrivate(f, s.user, true) != nil {
		return nil, bad("unqualified media stage file")
	}
	stage.originalID = info
	accepted = true
	return stage, nil
}

// BeginDerivativeStage accepts only the fixed derivative names in a
// protected jobs collection. A separately qualified original is untouched.
func (d *WindowsHighStorage) BeginDerivativeStage(name string, max int64) (*WindowsMediaStage, error) {
	if name == "segments.h264" {
		return nil, bad("use the dedicated protected Annex B spool")
	}
	if captionScratchLeafBound(name) > 0 {
		return nil, bad("caption scratch is a dedicated private lease, not a derivative")
	}
	return d.newMediaStage(name, "", max)
}

// BeginAnnexSpool allows a fixed internal video-only Annex B spool in the
// protected native jobs collection, not an externally writable path or a
// user-visible export/derivative.
func (d *WindowsHighStorage) BeginAnnexSpool(max int64) (*WindowsMediaStage, error) {
	return d.newMediaStage("segments.h264", "", max)
}

// BeginExportStage accepts only a fresh output UUID in protected exports.
// Existing outputs are never opened for writing, even on a collision.
func (d *WindowsHighStorage) BeginExportStage(id string, max int64) (*WindowsMediaStage, error) {
	if !uuid.MatchString(id) {
		return nil, bad("output UUID required")
	}
	return d.newMediaStage("output.mp4", id, max)
}
func (s *WindowsMediaStage) StageID() string {
	if s == nil {
		return ""
	}
	return s.id
}
func (s *WindowsMediaStage) check() error {
	if s == nil || s.done || s.parent == nil || s.stage == nil {
		return bad("inactive media stage")
	}
	if err := s.parent.mediaRoot(s.outputID != ""); err != nil {
		return err
	}
	return s.stage.check()
}

// Write implements bounded streaming output. Only the pinned private writer
// can be mutated. No path is exposed while writing. Caller handles upstream
// cancellation and process exit (this is not a subprocess runner).
func (s *WindowsMediaStage) Write(b []byte) (int, error) {
	if s == nil || s.done || s.poisoned || s.sealed || s.writer == nil {
		return 0, bad("inactive media stream")
	}
	if int64(len(b)) > s.max-s.written {
		s.poisoned = true
		return 0, bad("media output bound")
	}
	n, err := s.writer.Write(b)
	if err != nil || n != len(b) {
		s.poisoned = true
		if err == nil {
			err = io.ErrShortWrite
		}
		return n, err
	}
	s.h.Write(b)
	s.written += int64(n)
	return n, nil
}

func digestWindowsMedia(ctx context.Context, f *os.File, p WindowsMediaEvidence) error {
	if ctx == nil || f == nil || !validMediaProof(p) {
		return bad("invalid media identity proof")
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return err
	}
	h := sha256.New()
	b := make([]byte, 1<<20)
	var n int64
	for n < p.Bytes {
		k := int(min(int64(len(b)), p.Bytes-n))
		if err := readHighAssetBlock(ctx, f, b[:k]); err != nil {
			return err
		}
		h.Write(b[:k])
		n += int64(k)
	}
	var extra [1]byte
	k, err := f.Read(extra[:])
	if k != 0 || err != io.EOF || hex.EncodeToString(h.Sum(nil)) != p.SHA256 {
		return bad("media output readback differs")
	}
	if _, err = f.Seek(0, io.SeekStart); err != nil {
		return err
	}
	return ctx.Err()
}

// verifyWindowsMedia locks the named file against writers/deleters while
// checking its native identity and independent streamed digest.
func verifyWindowsMedia(ctx context.Context, d *WindowsHighStorage, p WindowsMediaEvidence, prior *syscall.ByHandleFileInformation) (*os.File, syscall.ByHandleFileInformation, error) {
	var z syscall.ByHandleFileInformation
	if !validMediaProof(p) {
		return nil, z, bad("invalid media proof")
	}
	f, i, err := d.OpenRegular(p.Name, p.Bytes)
	if err != nil {
		return nil, z, err
	}
	ok := false
	defer func() {
		if !ok {
			f.Close()
		}
	}()
	at, err := wInfo(f, false)
	if err != nil || i.Size() != p.Bytes || (prior != nil && !wRecordSame(at, *prior)) {
		return nil, z, bad("media file identity changed")
	}
	if err = digestWindowsMedia(ctx, f, p); err != nil {
		return nil, z, err
	}
	after, err := wInfo(f, false)
	if err != nil || !wRecordSame(at, after) || wPrivate(f, d.user, true) != nil || d.check() != nil {
		return nil, z, bad("media file changed during proof")
	}
	ok = true
	return f, after, nil
}

// Seal flushes and closes the writing handle, then reads the exact emitted
// bytes back independently. It accepts the transport identity only; the
// caller must still run the appropriate complete media verification.
func (s *WindowsMediaStage) Seal(ctx context.Context) (WindowsMediaEvidence, error) {
	if err := s.check(); err != nil {
		return WindowsMediaEvidence{}, err
	}
	if ctx == nil || s.sealed || s.poisoned || s.writer == nil || s.written < 1 {
		return WindowsMediaEvidence{}, bad("cannot seal failed or empty media stage")
	}
	if err := ctx.Err(); err != nil {
		return WindowsMediaEvidence{}, err
	}
	if err := s.writer.Sync(); err != nil {
		s.poisoned = true
		return WindowsMediaEvidence{}, err
	}
	err := s.writer.Close()
	s.writer = nil
	if err != nil {
		s.poisoned = true
		return WindowsMediaEvidence{}, err
	}
	p := WindowsMediaEvidence{Name: s.name, Bytes: s.written, SHA256: hex.EncodeToString(s.h.Sum(nil))}
	f, id, err := verifyWindowsMedia(ctx, s.stage, p, nil)
	if err != nil {
		s.poisoned = true
		return WindowsMediaEvidence{}, err
	}
	err = f.Close()
	if err != nil || !wSame(s.originalID, id) || s.check() != nil {
		s.poisoned = true
		return WindowsMediaEvidence{}, bad("sealed media identity changed")
	}
	s.sealed = true
	s.evidence = p
	s.finalID = id
	return p, nil
}

// WindowsMediaProbe is a read-only handle/path lease. While it remains open,
// no-write/delete sharing pins the verified file, and no-delete sharing pins
// its ancestors. Do not use Path after Close or write to any probe path.
// Do not expose it to a browser, plugin, or arbitrary unqualified tool.
type WindowsMediaProbe struct {
	stage   *WindowsMediaStage
	f       *os.File
	path    string
	release func()
	closed  bool
}

func (p *WindowsMediaProbe) Path() string {
	if p == nil || p.closed {
		return ""
	}
	return p.path
}
func (p *WindowsMediaProbe) Read(b []byte) (int, error) {
	if p == nil || p.closed {
		return 0, os.ErrClosed
	}
	return p.f.Read(b)
}
func (p *WindowsMediaProbe) Seek(n int64, whence int) (int64, error) {
	if p == nil || p.closed {
		return 0, os.ErrClosed
	}
	return p.f.Seek(n, whence)
}
func (p *WindowsMediaProbe) Close() error {
	if p == nil || p.closed {
		return nil
	}
	p.closed = true
	err := p.f.Close()
	if p.release != nil {
		p.release()
		p.release = nil
	}
	if p.stage != nil && p.stage.activeProbe == p {
		p.stage.activeProbe = nil
	}
	return err
}

// Pin the entire ordinary path to the media collection. Like the original
// probe this rejects share conflicts/reparse components and nonphysical
// volumes. It does not sandbox privileged or hostile same-account software.
func holdWindowsMediaAncestors(d *WindowsHighStorage) (func(), error) {
	if err := d.check(); err != nil {
		return nil, err
	}
	path, parts, err := wPath(d.path)
	if err != nil {
		return nil, err
	}
	root := path[:3]
	wide, err := syscall.UTF16PtrFromString(root)
	if err != nil {
		return nil, err
	}
	const share = syscall.FILE_SHARE_READ | syscall.FILE_SHARE_WRITE
	h, err := syscall.CreateFile(wide, wAttr|wTraverse|wSync, share, nil, syscall.OPEN_EXISTING, syscall.FILE_FLAG_BACKUP_SEMANTICS|syscall.FILE_FLAG_OPEN_REPARSE_POINT, 0)
	if err != nil {
		return nil, err
	}
	f := os.NewFile(uintptr(h), root)
	if f == nil {
		syscall.CloseHandle(h)
		return nil, os.ErrInvalid
	}
	handles := []*os.File{f}
	release := func() {
		for j := len(handles) - 1; j >= 0; j-- {
			_ = handles[j].Close()
		}
		handles = nil
	}
	if _, err = wInfo(f, true); err != nil {
		release()
		return nil, err
	}
	if err = wRootVolume(f, root); err != nil {
		release()
		return nil, err
	}
	for _, leaf := range parts {
		k, e := wOpenRelative(handles[len(handles)-1], leaf, wAttr|wTraverse, share, wOpen, true, 0)
		if e != nil {
			release()
			return nil, e
		}
		handles = append(handles, k)
		if _, e = wInfo(k, true); e != nil {
			release()
			return nil, e
		}
	}
	id, err := wInfo(handles[len(handles)-1], true)
	if err != nil || !wSame(id, d.id) || d.check() != nil {
		release()
		return nil, bad("media probe ancestry changed")
	}
	return release, nil
}

// OpenProbe permits only a sealed, verified private stream read. The caller
// must keep this lease open over actual semantic qualification and close it
// before publishing or copying via a new lease.
func (s *WindowsMediaStage) OpenProbe(ctx context.Context) (*WindowsMediaProbe, error) {
	if err := s.check(); err != nil {
		return nil, err
	}
	if !s.sealed || s.poisoned || s.activeProbe != nil {
		return nil, bad("media stage not ready for proof")
	}
	f, _, err := verifyWindowsMedia(ctx, s.stage, s.evidence, &s.finalID)
	if err != nil {
		return nil, err
	}
	release, err := holdWindowsMediaAncestors(s.parent)
	if err != nil {
		f.Close()
		return nil, err
	}
	if err = s.check(); err != nil {
		f.Close()
		release()
		return nil, err
	}
	p := &WindowsMediaProbe{stage: s, f: f, path: filepath.Join(s.stage.path, s.name), release: release}
	s.activeProbe = p
	return p, nil
}

// CopyQualifiedDerivative copies a caller independently media-qualified
// stream into the original asset's fresh transaction. The original asset
// receipt/proxy receipt and eventual complete asset publication remain the
// caller's responsibility. No completed asset is ever modified.
func (s *WindowsMediaStage) CopyQualifiedDerivative(ctx context.Context, t *WindowsAssetTransaction, qualified WindowsMediaEvidence) error {
	if err := s.check(); err != nil {
		return err
	}
	if t == nil || s.outputID != "" || captionScratchLeafBound(s.name) > 0 || !s.sealed || s.activeProbe != nil || qualified != s.evidence {
		return bad("derivative evidence or lease differs")
	}
	if err := t.check(); err != nil {
		return err
	}
	if t.files["original.mp4"].Bytes < 1 || filepath.Dir(s.parent.path) != filepath.Dir(t.parent.path) || s.parent.id.VolumeSerialNumber != t.parent.id.VolumeSerialNumber {
		return bad("derivative requires a sealed original in the same protected project and volume")
	}
	asset := HighAssetFile{Name: qualified.Name, Bytes: qualified.Bytes, SHA256: qualified.SHA256}
	// Existing native asset manifests do not yet admit normalized video.
	if err := asset.validate(); err != nil {
		return err
	}
	p, err := s.OpenProbe(ctx)
	if err != nil {
		return err
	}
	defer p.Close()
	return t.Put(ctx, asset, p)
}

func highMediaNames(d *WindowsHighStorage) ([]string, error) {
	if err := d.check(); err != nil {
		return nil, err
	}
	scan, err := wWalk(d.path, wDirUse)
	if err != nil {
		return nil, err
	}
	defer scan.Close()
	id, err := wInfo(scan, true)
	if err != nil || !wSame(d.id, id) || wPrivate(scan, d.user, true) != nil {
		return nil, bad("media directory identity")
	}
	ls, err := scan.ReadDir(3)
	if err != nil && err != io.EOF {
		return nil, err
	}
	if len(ls) > 2 {
		return nil, bad("media stage member bound")
	}
	names := []string{}
	for _, entry := range ls {
		if !qualifyMediaLeaf(entry.Name()) && entry.Name() != "receipt.json" || entry.IsDir() || entry.Type()&os.ModeSymlink != 0 {
			return nil, bad("unexpected media member")
		}
		names = append(names, entry.Name())
	}
	return names, d.check()
}

func readExactMediaReceipt(d *WindowsHighStorage, receipt []byte) (*os.File, syscall.ByHandleFileInformation, error) {
	var z syscall.ByHandleFileInformation
	if len(receipt) < 1 || int64(len(receipt)) > HighMetadataLimit {
		return nil, z, bad("output receipt size")
	}
	f, i, err := d.OpenRegular("receipt.json", int64(len(receipt)))
	if err != nil {
		return nil, z, err
	}
	before, err := wInfo(f, false)
	if err != nil {
		f.Close()
		return nil, z, err
	}
	b, err := io.ReadAll(io.LimitReader(f, int64(len(receipt))+1))
	if err != nil || i.Size() != int64(len(receipt)) || string(b) != string(receipt) {
		f.Close()
		return nil, z, bad("output receipt differs")
	}
	id, err := wInfo(f, false)
	if err != nil || !wRecordSame(before, id) || wPrivate(f, d.user, true) != nil || d.check() != nil {
		f.Close()
		return nil, z, bad("output receipt identity changed")
	}
	return f, id, nil
}

func verifyCommittedMedia(ctx context.Context, d *WindowsHighStorage, proof WindowsMediaEvidence, receipt []byte, mediaPrior, receiptPrior *syscall.ByHandleFileInformation) error {
	if proof.Name != "output.mp4" || !validMediaProof(proof) {
		return bad("invalid output media evidence")
	}
	names, err := highMediaNames(d)
	if err != nil || len(names) != 2 || !(names[0] == "output.mp4" && names[1] == "receipt.json" || names[1] == "output.mp4" && names[0] == "receipt.json") {
		return bad("output member manifest differs")
	}
	f, _, err := verifyWindowsMedia(ctx, d, proof, mediaPrior)
	if err != nil {
		return err
	}
	defer f.Close()
	r, id, err := readExactMediaReceipt(d, receipt)
	if err != nil {
		return err
	}
	defer r.Close()
	if receiptPrior != nil && !wRecordSame(id, *receiptPrior) {
		return bad("output receipt identity differs")
	}
	return d.check()
}

// CommitExport accepts only the same independently qualified byte evidence
// and exact receipt string. It closes proof handles before a same-volume
// no-replace directory rename, then reopens and verifies all bytes/identity.
func (s *WindowsMediaStage) CommitExport(ctx context.Context, qualified WindowsMediaEvidence, receipt []byte) (*WindowsHighStorage, error) {
	return s.commitExport(ctx, qualified, receipt, nil)
}
func (s *WindowsMediaStage) commitExport(ctx context.Context, qualified WindowsMediaEvidence, receipt []byte, checkpoint func(bool)) (*WindowsHighStorage, error) {
	if err := s.check(); err != nil {
		return nil, err
	}
	if ctx == nil || ctx.Err() != nil || s.outputID == "" || s.poisoned || !s.sealed || s.activeProbe != nil || s.evidence != qualified || len(receipt) < 1 || int64(len(receipt)) > HighMetadataLimit {
		return nil, bad("output qualification evidence or lease differs")
	}
	if err := s.stage.PublishMetadata("receipt.json", receipt); err != nil {
		s.poisoned = true
		return nil, err
	}
	r, rid, err := readExactMediaReceipt(s.stage, receipt)
	if err != nil {
		return nil, err
	}
	r.Close()
	if err = verifyCommittedMedia(ctx, s.stage, qualified, receipt, &s.finalID, &rid); err != nil {
		s.poisoned = true
		return nil, err
	}
	if err = s.check(); err != nil {
		return nil, err
	}
	if checkpoint != nil {
		checkpoint(false)
	}
	if err = ctx.Err(); err != nil {
		return nil, err
	}
	if err = highRenameAsset(s.stage.dir, s.parent.dir, s.outputID); err != nil {
		return nil, err
	}
	s.done = true // never Abort a published handle, even if verification fails
	if checkpoint != nil {
		checkpoint(true)
	}
	if err = s.stage.Close(); err != nil {
		return nil, errors.Join(ErrReopenJournal, err)
	}
	d, err := s.parent.OpenChild(s.outputID)
	if err != nil {
		return nil, errors.Join(ErrReopenJournal, err)
	}
	if !wSame(d.id, s.stage.id) || s.parent.check() != nil {
		d.Close()
		return nil, ErrReopenJournal
	}
	if err = verifyCommittedMedia(ctx, d, qualified, receipt, &s.finalID, &rid); err != nil {
		d.Close()
		return nil, errors.Join(ErrReopenJournal, err)
	}
	return d, nil
}

// OpenVerifiedMediaExport reopens only a known complete output with
// independently supplied media and receipt evidence. The returned protected
// handle supports immutable-in-use OpenRegular("output.mp4", bound).
func (d *WindowsHighStorage) OpenVerifiedMediaExport(ctx context.Context, id string, proof WindowsMediaEvidence, receipt []byte) (*WindowsHighStorage, error) {
	if err := d.mediaRoot(true); err != nil {
		return nil, err
	}
	if !uuid.MatchString(id) || proof.Name != "output.mp4" || !validMediaProof(proof) {
		return nil, bad("invalid output identity")
	}
	child, err := d.OpenChild(id)
	if err != nil {
		return nil, err
	}
	if err = verifyCommittedMedia(ctx, child, proof, receipt, nil, nil); err != nil {
		child.Close()
		return nil, err
	}
	if err = d.check(); err != nil {
		child.Close()
		return nil, err
	}
	return child, nil
}

// removeMediaStage is bounded and nonrecursive. Validate and pin all known
// files by DELETE handle before touching any, then delete only those handles.
func removeMediaStage(d, s *WindowsHighStorage) error {
	export := filepath.Base(d.path) == "exports"
	if err := d.mediaRoot(export); err != nil {
		return err
	}
	leaf := filepath.Base(s.path)
	if filepath.Dir(s.path) != d.path || !strings.HasPrefix(leaf, highMediaStagePrefix) || !uuid.MatchString(strings.TrimPrefix(leaf, highMediaStagePrefix)) {
		return bad("not a private media stage")
	}
	names, err := highMediaNames(s)
	if err != nil {
		return err
	}
	if !export && len(names) > 1 {
		return bad("derivative stage contains too many files")
	}
	for _, name := range names {
		if export && name != "output.mp4" && name != "receipt.json" || !export && (name == "output.mp4" || name == "receipt.json") {
			return bad("media stage type differs")
		}
	}
	handles := []*os.File{}
	defer func() {
		for _, f := range handles {
			if f != nil {
				_ = f.Close()
			}
		}
	}()
	for _, name := range names {
		f, e := wOpenRelative(s.dir, name, wGenericRead|wDelete, syscall.FILE_SHARE_READ, wOpen, false, 0)
		if e != nil {
			return e
		}
		handles = append(handles, f)
		bound := mediaLeafBound(name)
		if name == "receipt.json" {
			bound = HighMetadataLimit
		}
		i, e := wInfo(f, false)
		if e != nil || i.VolumeSerialNumber != s.id.VolumeSerialNumber || wSize(i) > uint64(bound) || wPrivate(f, s.user, true) != nil {
			return bad("unqualified media orphan; leave untouched")
		}
	}
	if err = s.check(); err != nil {
		return err
	}
	if err = d.check(); err != nil {
		return err
	}
	for j, f := range handles {
		if err = highDeleteHandle(f); err != nil {
			return err
		}
		if err = f.Close(); err != nil {
			return err
		}
		handles[j] = nil
	}
	remain, err := highMediaNames(s)
	if err != nil || len(remain) != 0 {
		return bad("media orphan not empty; retain for review")
	}
	if err = s.check(); err != nil {
		return err
	}
	if err = d.check(); err != nil {
		return err
	}
	return highDeleteHandle(s.dir)
}

// Abort releases this stage only; never delete a committed export.
func (s *WindowsMediaStage) Abort() error {
	if s == nil || s.done || s.stage == nil {
		return nil
	}
	s.done = true
	var closeErr error
	if s.activeProbe != nil {
		closeErr = s.activeProbe.Close()
	}
	if s.writer != nil {
		closeErr = errors.Join(closeErr, s.writer.Close())
		s.writer = nil
	}
	err := removeMediaStage(s.parent, s.stage)
	return errors.Join(closeErr, err, s.stage.Close())
}

// RecoverMediaStage is explicit recovery of a known generated private media
// stage ID after its writer lease is gone. Committed UUID directories,
// unexpected files, hard links, reparse points and active writers are refused.
func (d *WindowsHighStorage) RecoverMediaStage(id string) error {
	if d == nil || !uuid.MatchString(id) {
		return bad("stage UUID or scope required")
	}
	if err := d.mediaRoot(filepath.Base(d.path) == "exports"); err != nil {
		return err
	}
	s, err := d.child(highMediaStagePrefix+id, wDirUse|wDelete, syscall.FILE_SHARE_READ|syscall.FILE_SHARE_WRITE, wOpen)
	if err != nil {
		return err
	}
	err = removeMediaStage(d, s)
	return errors.Join(err, s.Close())
}

// MediaStages lists bounded generated uncommitted IDs for explicit recovery.
// A UUID-named published directory is not a recovery candidate. This is a
// dedicated all-native media collection, not the older renderer's scratch.
func (d *WindowsHighStorage) MediaStages(limit int) ([]string, error) {
	if d == nil || limit < 1 || limit > 1024 {
		return nil, bad("media stage enumeration bound")
	}
	export := filepath.Base(d.path) == "exports"
	if err := d.mediaRoot(export); err != nil {
		return nil, err
	}
	scan, err := wWalk(d.path, wDirUse)
	if err != nil {
		return nil, err
	}
	defer scan.Close()
	info, err := wInfo(scan, true)
	if err != nil || !wSame(info, d.id) || wPrivate(scan, d.user, true) != nil {
		return nil, bad("media collection identity")
	}
	ls, err := scan.ReadDir(limit + 1)
	if err != nil && err != io.EOF {
		return nil, err
	}
	if len(ls) > limit {
		return nil, bad("media collection exceeds listing bound")
	}
	out := []string{}
	for _, entry := range ls {
		name := entry.Name()
		if !entry.IsDir() || entry.Type()&os.ModeSymlink != 0 {
			return nil, bad("unexpected media collection member")
		}
		if export && uuid.MatchString(name) {
			continue
		}
		if !strings.HasPrefix(name, highMediaStagePrefix) || !uuid.MatchString(strings.TrimPrefix(name, highMediaStagePrefix)) {
			return nil, bad("unknown media collection name")
		}
		out = append(out, strings.TrimPrefix(name, highMediaStagePrefix))
	}
	return out, d.check()
}
