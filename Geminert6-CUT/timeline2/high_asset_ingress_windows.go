//go:build windows && (amd64 || arm64) && go1.25

package timeline2

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"hash"
	"io"
	"os"
	"path/filepath"
	"syscall"
)

// WindowsAssetIngress is a bounded append-only adapter for browser chunks.
// It captures the received digest independently from a later re-read.
type WindowsAssetIngress struct {
	tx              *WindowsAssetTransaction
	f               *os.File
	h               hash.Hash
	total, received int64
	synced, closed  bool
	id              syscall.ByHandleFileInformation
}

func (t *WindowsAssetTransaction) StartOriginalUpload(total int64) (*WindowsAssetIngress, error) {
	if err := t.check(); err != nil {
		return nil, err
	}
	if t.poisoned || t.ingress != nil || len(t.files) != 0 || total < 1 || total > HighAssetFileLimit {
		return nil, bad("invalid original upload")
	}
	sd, err := wPrivateDescriptor(t.stage.user, false)
	if err != nil {
		return nil, err
	}
	defer syscall.LocalFree(syscall.Handle(sd))
	f, err := wOpenRelative(t.stage.dir, "original.mp4", wGenericRead|wGenericWrite|wDelete, syscall.FILE_SHARE_READ, wCreateNew, false, sd)
	if err != nil {
		return nil, err
	}
	i, err := wInfo(f, false)
	if err != nil || i.VolumeSerialNumber != t.stage.id.VolumeSerialNumber || wPrivate(f, t.stage.user, true) != nil {
		f.Close()
		t.poisoned = true
		return nil, bad("unqualified upload file")
	}
	w := &WindowsAssetIngress{tx: t, f: f, h: sha256.New(), total: total, id: i}
	t.ingress = w
	return w, nil
}
func (w *WindowsAssetIngress) Write(p []byte) (int, error) {
	if w == nil || w.closed || w.tx.poisoned || w.synced || int64(len(p)) > w.total-w.received {
		return 0, bad("upload byte bound")
	}
	if err := w.tx.check(); err != nil {
		w.tx.poisoned = true
		return 0, err
	}
	n, err := w.f.Write(p)
	if err != nil || n != len(p) {
		w.tx.poisoned = true
		if err == nil {
			err = io.ErrShortWrite
		}
		return n, err
	}
	w.h.Write(p)
	w.received += int64(n)
	return n, nil
}
func (w *WindowsAssetIngress) Sync() error {
	if w == nil || w.closed || w.tx.poisoned || w.received != w.total {
		return bad("incomplete upload")
	}
	if err := w.f.Sync(); err != nil {
		w.tx.poisoned = true
		return err
	}
	w.synced = true
	return nil
}
func (w *WindowsAssetIngress) Close() error {
	if w == nil || w.closed {
		return nil
	}
	w.closed = true
	err := w.f.Close()
	if err != nil || !w.synced {
		w.tx.poisoned = true
	}
	return err
}

// SealUploadedOriginal independently proves the closed upload matches every
// received byte, then returns an ordinary read/share lock on the source. Keep
// the returned file open for ALL tool path reads; no path write is allowed.
func (t *WindowsAssetTransaction) SealUploadedOriginal(ctx context.Context) (HighAssetFile, *os.File, os.FileInfo, error) {
	if err := t.check(); err != nil {
		return HighAssetFile{}, nil, nil, err
	}
	u := t.ingress
	if t.poisoned || ctx == nil || u == nil || !u.synced || !u.closed || u.received != u.total || len(t.files) != 0 {
		return HighAssetFile{}, nil, nil, bad("original upload not fully sealed")
	}
	p := HighAssetFile{Name: "original.mp4", Bytes: u.total, SHA256: hex.EncodeToString(u.h.Sum(nil))}
	f, info, err := t.stage.OpenRegular(p.Name, p.Bytes)
	if err != nil {
		return HighAssetFile{}, nil, nil, err
	}
	before, err := wInfo(f, false)
	if err != nil || !wSame(before, u.id) || info.Size() != p.Bytes {
		f.Close()
		return HighAssetFile{}, nil, nil, bad("uploaded original size differs")
	}
	if err = copyHighAssetProof(ctx, io.Discard, f, p); err != nil {
		f.Close()
		t.poisoned = true
		return HighAssetFile{}, nil, nil, err
	}
	after, err := wInfo(f, false)
	if err != nil || !wRecordSame(before, after) || t.check() != nil || wPrivate(f, t.stage.user, true) != nil {
		f.Close()
		t.poisoned = true
		return HighAssetFile{}, nil, nil, bad("uploaded original changed")
	}
	if _, err = f.Seek(0, io.SeekStart); err != nil {
		f.Close()
		return HighAssetFile{}, nil, nil, err
	}
	t.files[p.Name] = p
	t.ids[p.Name] = after
	return p, f, info, nil
}

// QualifiedOriginalPath is for the restricted original-probe workflow only,
// while the caller still holds the read/share lock from SealUploadedOriginal.
// Keep the stage handle's no-delete lease throughout the probe. No outputs
// may be written to this pathname or by an external tool into the stage.
func (t *WindowsAssetTransaction) QualifiedOriginalPath() (string, error) {
	if err := t.check(); err != nil {
		return "", err
	}
	if t.files["original.mp4"].Bytes < 1 {
		return "", bad("no sealed original")
	}
	return filepath.Join(t.stage.path, "original.mp4"), nil
}

// ProjectIDs lists canonical project handles under a protected projects
// collection; the caller opens/checks each candidate before interpreting it.
func (d *WindowsHighStorage) ProjectIDs(limit int) ([]string, error) {
	if d == nil || filepath.Base(d.path) != "projects" || limit < 1 || limit > 128 {
		return nil, bad("project list scope")
	}
	if err := d.check(); err != nil {
		return nil, err
	}
	scan, err := wWalk(d.path, wDirUse)
	if err != nil {
		return nil, err
	}
	defer scan.Close()
	info, err := wInfo(scan, true)
	if err != nil || !wSame(info, d.id) || wPrivate(scan, d.user, true) != nil {
		return nil, bad("project list directory identity")
	}
	ls, err := scan.ReadDir(limit + 1)
	if err != nil && err != io.EOF {
		return nil, err
	}
	if len(ls) > limit {
		return nil, bad("project list bound")
	}
	out := []string{}
	for _, entry := range ls {
		if !entry.IsDir() || entry.Type()&os.ModeSymlink != 0 || !uuid.MatchString(entry.Name()) {
			return nil, bad("unexpected private project directory")
		}
		out = append(out, entry.Name())
	}
	return out, d.check()
}

// MeasureAssets bounds existing committed and private unfinished application
// assets, including partial files. It neither guesses sizes nor deletes.
func (d *WindowsHighStorage) MeasureAssets(limit int64) (int64, error) {
	if err := d.assetRoot(); err != nil {
		return 0, err
	}
	if limit < 1 || limit > HighAssetTotalLimit {
		return 0, bad("asset collection storage bound")
	}
	scan, err := wWalk(d.path, wDirUse)
	if err != nil {
		return 0, err
	}
	defer scan.Close()
	info, err := wInfo(scan, true)
	if err != nil || !wSame(info, d.id) || wPrivate(scan, d.user, true) != nil {
		return 0, bad("asset collection identity")
	}
	ls, err := scan.ReadDir(2*MaxSources + 1)
	if err != nil && err != io.EOF {
		return 0, err
	}
	if len(ls) > 2*MaxSources {
		return 0, bad("assets collection directory bound")
	}
	var total int64
	for _, entry := range ls {
		name := entry.Name()
		if !entry.IsDir() || entry.Type()&os.ModeSymlink != 0 || !(uuid.MatchString(name) || len(name) == len(highStagePrefix)+36 && name[:len(highStagePrefix)] == highStagePrefix && uuid.MatchString(name[len(highStagePrefix):])) {
			return 0, bad("unknown asset directory")
		}
		child, err := d.child(name, wDirUse, wShare, wOpen)
		if err != nil {
			return 0, err
		}
		members, err := highAssetNames(child)
		if err == nil {
			for _, leaf := range members {
				f, i, e := child.OpenRegular(leaf, highAssetLimit(leaf))
				if e != nil {
					err = e
					break
				}
				ce := f.Close()
				if ce != nil || i.Size() > limit-total {
					err = bad("asset bytes exceed collection bound")
					break
				}
				total += i.Size()
			}
		}
		child.Close()
		if err != nil {
			return 0, err
		}
	}
	return total, d.check()
}

// HoldOriginalProbeAncestors obtains no-delete-sharing traversal handles from
// the physical volume root through the assets parent. The transaction already
// pins its unique stage and SealUploadedOriginal pins the original bytes.
// Any unqualified share/identity/reparse/volume condition fails the probe.
func (t *WindowsAssetTransaction) HoldOriginalProbeAncestors() (func(), error) {
	if err := t.check(); err != nil {
		return nil, err
	}
	if t.files["original.mp4"].Bytes < 1 {
		return nil, bad("original not sealed")
	}
	path, parts, err := wPath(t.parent.path)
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
	if err != nil || !wSame(id, t.parent.id) || t.check() != nil {
		release()
		return nil, bad("original probe ancestry changed")
	}
	return release, nil
}
