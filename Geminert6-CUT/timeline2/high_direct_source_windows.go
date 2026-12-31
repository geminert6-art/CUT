//go:build windows && (amd64 || arm64) && go1.25

package timeline2

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"syscall"
)

// QualifyWindowsDirectRoots requires precisely the protected assets, jobs and
// exports children of the SAME current-account-owned private project on the
// same physical NTFS volume. No caller-supplied output path is accepted.
func QualifyWindowsDirectRoots(assets, jobs, exports *WindowsHighStorage) error {
	if assets == nil || jobs == nil || exports == nil {
		return bad("protected native direct project collections required")
	}
	if err := assets.assetRoot(); err != nil {
		return err
	}
	if err := jobs.mediaRoot(false); err != nil {
		return err
	}
	if err := exports.mediaRoot(true); err != nil {
		return err
	}
	project := filepath.Dir(assets.path)
	if filepath.Dir(jobs.path) != project || filepath.Dir(exports.path) != project || assets.id.VolumeSerialNumber != jobs.id.VolumeSerialNumber || assets.id.VolumeSerialNumber != exports.id.VolumeSerialNumber {
		return bad("native direct collections do not share a protected project")
	}
	p, err := OpenWindowsHighStorage(project)
	if err != nil {
		return err
	}
	defer p.Close()
	if p.id.VolumeSerialNumber != assets.id.VolumeSerialNumber {
		return bad("native direct root volume differs")
	}
	return p.check()
}

// WindowsOriginalRenderLease pins both independently expected original and
// receipt files to their verified native asset directory and no-delete
// ancestor chain. It is strictly read-only and must remain open during ALL
// external read-only probing/encoding/reference comparison. Do not pass its
// path to a writable tool argument. No decoder/media semantics are asserted
// by this storage lease.
type WindowsOriginalRenderLease struct {
	assets, asset     *WindowsHighStorage
	original, receipt *os.File
	op, rp            HighAssetFile
	oid, rid          syscall.ByHandleFileInformation
	id                string
	release           func()
	closed            bool
}

func (d *WindowsHighStorage) OpenVerifiedOriginalRenderLease(ctx context.Context, id string, proofs []HighAssetFile) (*WindowsOriginalRenderLease, error) {
	if err := d.assetRoot(); err != nil {
		return nil, err
	}
	m, err := highAssetManifest(proofs)
	if err != nil {
		return nil, err
	}
	if len(m) != 2 {
		return nil, bad("native direct original-only proof requires just original and receipt")
	}
	if ctx == nil || ctx.Err() != nil {
		return nil, bad("active native original proof context required")
	}
	child, err := d.OpenVerifiedAsset(ctx, id, proofs)
	if err != nil {
		return nil, err
	}
	l := &WindowsOriginalRenderLease{assets: d, asset: child, id: id, op: m["original.mp4"], rp: m["receipt.json"]}
	ok := false
	defer func() {
		if !ok {
			_ = l.Close()
		}
	}()
	l.original, _, err = child.OpenRegular(l.op.Name, l.op.Bytes)
	if err != nil {
		return nil, err
	}
	l.receipt, _, err = child.OpenRegular(l.rp.Name, l.rp.Bytes)
	if err != nil {
		return nil, err
	}
	l.oid, err = wInfo(l.original, false)
	if err != nil {
		return nil, err
	}
	l.rid, err = wInfo(l.receipt, false)
	if err != nil {
		return nil, err
	}
	l.release, err = holdWindowsMediaAncestors(child)
	if err != nil {
		return nil, err
	}
	if err = l.Verify(ctx); err != nil {
		return nil, err
	}
	ok = true
	return l, nil
}
func (l *WindowsOriginalRenderLease) Path() string {
	if l == nil || l.closed {
		return ""
	}
	return filepath.Join(l.asset.path, "original.mp4")
}
func (l *WindowsOriginalRenderLease) OriginalEvidence() HighAssetFile {
	if l == nil || l.closed {
		return HighAssetFile{}
	}
	return l.op
}
func (l *WindowsOriginalRenderLease) ReceiptEvidence() HighAssetFile {
	if l == nil || l.closed {
		return HighAssetFile{}
	}
	return l.rp
}
func (l *WindowsOriginalRenderLease) Verify(ctx context.Context) error {
	if l == nil || l.closed || l.original == nil || l.receipt == nil || ctx == nil {
		return bad("inactive native direct source lease")
	}
	if err := l.assets.assetRoot(); err != nil {
		return err
	}
	if err := l.asset.check(); err != nil {
		return err
	}
	names, err := highAssetNames(l.asset)
	if err != nil || len(names) != 2 || !(names[0] == "original.mp4" && names[1] == "receipt.json" || names[1] == "original.mp4" && names[0] == "receipt.json") {
		return bad("native direct source manifest changed")
	}
	for _, one := range []struct {
		f  *os.File
		p  HighAssetFile
		id syscall.ByHandleFileInformation
	}{{l.original, l.op, l.oid}, {l.receipt, l.rp, l.rid}} {
		before, e := wInfo(one.f, false)
		if e != nil || !wRecordSame(before, one.id) || wSize(before) != uint64(one.p.Bytes) || wPrivate(one.f, l.asset.user, true) != nil {
			return bad("native direct pinned source identity differs")
		}
		if _, e = one.f.Seek(0, io.SeekStart); e != nil {
			return e
		}
		if e = copyHighAssetProof(ctx, io.Discard, one.f, one.p); e != nil {
			return e
		}
		after, e := wInfo(one.f, false)
		if e != nil || !wRecordSame(before, after) {
			return bad("native direct pinned source changed")
		}
		named, _, e := l.asset.OpenRegular(one.p.Name, one.p.Bytes)
		if e != nil {
			return e
		}
		ni, e := wInfo(named, false)
		ce := named.Close()
		if e != nil || ce != nil || !wRecordSame(one.id, ni) {
			return bad("native direct source name changed")
		}
		if _, e = one.f.Seek(0, io.SeekStart); e != nil {
			return e
		}
	}
	if err = l.assets.check(); err != nil {
		return err
	}
	return l.asset.check()
}
func (l *WindowsOriginalRenderLease) Close() error {
	if l == nil || l.closed {
		return nil
	}
	l.closed = true
	var e error
	if l.original != nil {
		e = l.original.Close()
	}
	if l.receipt != nil {
		e = errors.Join(e, l.receipt.Close())
	}
	if l.release != nil {
		l.release()
		l.release = nil
	}
	if l.asset != nil {
		e = errors.Join(e, l.asset.Close())
	}
	return e
}
