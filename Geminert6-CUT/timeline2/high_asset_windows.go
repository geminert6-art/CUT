//go:build windows && (amd64 || arm64) && go1.25

package timeline2

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"unsafe"

	"github.com/geminert6-art/cut/timeline"
)

// These methods are intentionally scoped to high-profile application
// storage. They do not expose a general filesystem mutation interface.
func highChildLeaf(leaf string) bool {
	switch leaf {
	case "projects", "assets", "exports", "jobs":
		return true
	}
	return uuid.MatchString(leaf)
}

func (d *WindowsHighStorage) child(leaf string, access, share, disp uint32) (*WindowsHighStorage, error) {
	if !wLeaf(leaf) {
		return nil, bad("ordinary child name required")
	}
	if err := d.check(); err != nil {
		return nil, err
	}
	var sd uintptr
	if disp == wCreateNew {
		var err error
		sd, err = wPrivateDescriptor(d.user, true)
		if err != nil {
			return nil, err
		}
		defer syscall.LocalFree(syscall.Handle(sd))
	}
	f, err := wOpenRelative(d.dir, leaf, access, share, disp, true, sd)
	if err != nil {
		return nil, err
	}
	id, err := wInfo(f, true)
	if err != nil || id.VolumeSerialNumber != d.id.VolumeSerialNumber || wPrivate(f, d.user, true) != nil {
		f.Close()
		return nil, bad("protected ordinary same-volume child required")
	}
	child := &WindowsHighStorage{path: filepath.Join(d.path, leaf), user: d.user, dir: f, id: id}
	if err = child.check(); err != nil {
		child.Close()
		return nil, err
	}
	if err = d.check(); err != nil {
		child.Close()
		return nil, err
	}
	return child, nil
}

// CreateChild makes a new protected directory through the pinned parent.
// It never changes an existing directory or its ACL.
func (d *WindowsHighStorage) CreateChild(leaf string) (*WindowsHighStorage, error) {
	if !highChildLeaf(leaf) {
		return nil, bad("unknown high storage child name")
	}
	return d.child(leaf, wDirUse, wShare, wCreateNew)
}

// OpenChild validates the immediate protected child under the pinned parent.
func (d *WindowsHighStorage) OpenChild(leaf string) (*WindowsHighStorage, error) {
	if !highChildLeaf(leaf) {
		return nil, bad("unknown high storage child name")
	}
	return d.child(leaf, wDirUse, wShare, wOpen)
}

// Check confirms the currently named directory still identifies the private
// handle. This is a point-in-time guard, not permission to use arbitrary paths.
func (d *WindowsHighStorage) Check() error { return d.check() }

func (d *WindowsHighStorage) assetRoot() error {
	if d == nil || filepath.Base(d.path) != "assets" {
		return bad("private assets collection required")
	}
	return d.check()
}

const highStagePrefix = ".selected-"

// WindowsAssetTransaction is a single-consumer private staging transaction.
// Keep the assets parent open for its lifetime. No concurrent operations.
type WindowsAssetTransaction struct {
	parent, stage    *WindowsHighStorage
	assetID, stageID string
	files            map[string]HighAssetFile
	ids              map[string]syscall.ByHandleFileInformation
	poisoned, done   bool
	ingress          *WindowsAssetIngress
}

// BeginAsset rejects malformed IDs and creates an exclusive-delete lease on a
// unique private directory. An interrupted process leaves only the generated
// stage leaf, not a partially published asset directory.
func (d *WindowsHighStorage) BeginAsset(assetID string) (*WindowsAssetTransaction, error) {
	if !uuid.MatchString(assetID) {
		return nil, bad("asset UUID required")
	}
	if err := d.assetRoot(); err != nil {
		return nil, err
	}
	id, err := timeline.NewID()
	if err != nil {
		return nil, err
	}
	// Deny another delete-access open for the life of this transaction.
	// NtSetInformationFile on this original DELETE-capable handle is used
	// for both publication and a bounded rollback.
	s, err := d.child(highStagePrefix+id, wDirUse|wDelete, syscall.FILE_SHARE_READ|syscall.FILE_SHARE_WRITE, wCreateNew)
	if err != nil {
		return nil, err
	}
	return &WindowsAssetTransaction{parent: d, stage: s, assetID: assetID, stageID: id, files: map[string]HighAssetFile{}, ids: map[string]syscall.ByHandleFileInformation{}}, nil
}

// StageID identifies only a private transaction for explicit recovery.
func (t *WindowsAssetTransaction) StageID() string {
	if t == nil {
		return ""
	}
	return t.stageID
}

func (t *WindowsAssetTransaction) check() error {
	if t == nil || t.done || t.parent == nil || t.stage == nil {
		return bad("inactive asset transaction")
	}
	if err := t.parent.assetRoot(); err != nil {
		return err
	}
	return t.stage.check()
}

func highDeleteHandle(f *os.File) error {
	var ios wIO
	drop := byte(1)
	st, _, _ := wRename.Call(f.Fd(), uintptr(unsafe.Pointer(&ios)), uintptr(unsafe.Pointer(&drop)), 1, 13)
	runtime.KeepAlive(f)
	return wNTError(st)
}

func highRenameAsset(f, dir *os.File, id string) error {
	if f == nil || dir == nil || !uuid.MatchString(id) {
		return bad("asset directory publication name")
	}
	wide, e := syscall.UTF16FromString(id)
	if e != nil {
		return e
	}
	info := wName{Directory: syscall.Handle(dir.Fd()), Length: uint32((len(wide) - 1) * 2)}
	copy(info.Name[:], wide)
	var ios wIO
	st, _, _ := wRename.Call(f.Fd(), uintptr(unsafe.Pointer(&ios)), uintptr(unsafe.Pointer(&info)), unsafe.Sizeof(info), 10)
	runtime.KeepAlive(&info)
	runtime.KeepAlive(f)
	runtime.KeepAlive(dir)
	return wNTError(st)
}

// Put copies an independently verified bounded stream into a new private
// staging file. It neither opens nor changes the source path. Stream SHA and
// exact length are checked before and after actual write-through/flush. A
// failed physical write poisons this stage; Abort or explicitly recover it.
func (t *WindowsAssetTransaction) Put(ctx context.Context, p HighAssetFile, src io.Reader) error {
	if err := t.check(); err != nil {
		return err
	}
	if t.poisoned || ctx == nil || src == nil || (t.ingress != nil && t.files["original.mp4"].Bytes == 0) {
		return bad("invalid or poisoned transaction")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := p.validate(); err != nil {
		return err
	}
	if _, exists := t.files[p.Name]; exists {
		return bad("duplicate transaction member")
	}
	total := p.Bytes
	for _, f := range t.files {
		total += f.Bytes
	}
	if total > HighAssetTotalLimit || len(t.files) >= 5 {
		return bad("stage file count or total size bound")
	}
	if (p.Name == "proxy.mp4" && t.files["proxy.wav"].Bytes > 0) || (p.Name == "proxy.wav" && t.files["proxy.mp4"].Bytes > 0) {
		return bad("choose exactly one proxy")
	}
	avail, err := t.parent.AvailableBytes()
	if err != nil {
		return err
	}
	if p.Bytes > avail {
		return bad("insufficient account storage for staged copy")
	}
	sd, err := wPrivateDescriptor(t.stage.user, false)
	if err != nil {
		return err
	}
	defer syscall.LocalFree(syscall.Handle(sd))
	f, err := wOpenRelative(t.stage.dir, p.Name, wGenericRead|wGenericWrite|wDelete, syscall.FILE_SHARE_READ, wCreateNew, false, sd)
	if err != nil {
		t.poisoned = true
		return err
	}
	accepted, closed := false, false
	defer func() {
		if !accepted {
			t.poisoned = true
			if !closed {
				_ = highDeleteHandle(f)
			} // only this private newly created handle
		}
		if !closed {
			_ = f.Close()
		}
	}()
	created, err := wInfo(f, false)
	if err != nil || created.VolumeSerialNumber != t.stage.id.VolumeSerialNumber || wPrivate(f, t.stage.user, true) != nil {
		return bad("invalid stage file identity/policy")
	}
	if err = copyHighAssetProof(ctx, f, src, p); err != nil {
		return err
	}
	if err = f.Sync(); err != nil {
		return err
	}
	if _, err = f.Seek(0, io.SeekStart); err != nil {
		return err
	}
	if err = copyHighAssetProof(ctx, io.Discard, f, p); err != nil {
		return err
	}
	at, err := wInfo(f, false)
	if err != nil || !wSame(created, at) || wSize(at) != uint64(p.Bytes) || wPrivate(f, t.stage.user, true) != nil || t.check() != nil {
		return bad("stage changed during verification")
	}
	// NTFS can materialize LastWriteTime on the final writing handle's
	// close. Capture the durable named identity only after that boundary.
	err = f.Close()
	closed = true
	if err != nil {
		return err
	}
	check, _, err := t.stage.OpenRegular(p.Name, p.Bytes)
	if err != nil {
		return err
	}
	final, err := wInfo(check, false)
	ce := check.Close()
	if err != nil || ce != nil || !wSame(created, final) || wSize(final) != uint64(p.Bytes) || t.check() != nil {
		return bad("flushed stage identity changed after close")
	}
	t.files[p.Name] = p
	t.ids[p.Name] = final
	accepted = true
	return nil
}

// Enumerate from a fresh handle to this same directory rather than relying on
// a previously advanced ReadDir cursor. At most 5 entries are accepted.
func highAssetNames(d *WindowsHighStorage) ([]string, error) {
	if err := d.check(); err != nil {
		return nil, err
	}
	scan, err := wWalk(d.path, wDirUse)
	if err != nil {
		return nil, err
	}
	defer scan.Close()
	id, err := wInfo(scan, true)
	if err != nil || !wSame(id, d.id) || wPrivate(scan, d.user, true) != nil {
		return nil, bad("asset directory scan identity")
	}
	ls, err := scan.ReadDir(6)
	if err != nil && err != io.EOF {
		return nil, err
	}
	if len(ls) > 5 {
		return nil, bad("asset directory contains unexpected entries")
	}
	out := make([]string, 0, len(ls))
	for _, e := range ls {
		if highAssetLimit(e.Name()) == 0 || e.IsDir() || e.Type()&os.ModeSymlink != 0 {
			return nil, bad("unknown or non-file asset member")
		}
		out = append(out, e.Name())
	}
	return out, d.check()
}

func verifyHighAsset(ctx context.Context, d *WindowsHighStorage, files map[string]HighAssetFile, identities map[string]syscall.ByHandleFileInformation) error {
	if ctx == nil {
		return bad("context required")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	ls, err := highAssetNames(d)
	if err != nil {
		return err
	}
	if len(ls) != len(files) {
		return bad("asset member count mismatch")
	}
	handles := make(map[string]*os.File, len(files))
	observed := make(map[string]syscall.ByHandleFileInformation, len(files))
	defer func() {
		for _, f := range handles {
			_ = f.Close()
		}
	}()
	for _, name := range ls {
		p, ok := files[name]
		if !ok {
			return bad("asset member not in manifest")
		}
		f, fi, err := d.OpenRegular(name, p.Bytes)
		if err != nil {
			return err
		}
		handles[name] = f
		if fi.Size() != p.Bytes {
			return bad("asset member length mismatch")
		}
		before, err := wInfo(f, false)
		if err == nil && identities != nil && !wRecordSame(identities[name], before) {
			err = bad("asset member identity changed")
		}
		if err == nil {
			err = copyHighAssetProof(ctx, io.Discard, f, p)
		}
		after, afterErr := wInfo(f, false)
		if err == nil && (afterErr != nil || !wRecordSame(before, after) || wPrivate(f, d.user, true) != nil) {
			err = bad("asset member changed during proof")
		}
		if err != nil {
			return err
		}
		observed[name] = after
	}
	// Keep read/share locks across the entire proof. Recheck the names and
	// native identities while all verified file handles still remain open.
	after, err := highAssetNames(d)
	if err != nil || len(after) != len(ls) {
		return bad("asset directory changed during proof")
	}
	for _, name := range after {
		p, ok := files[name]
		if !ok {
			return bad("asset member changed")
		}
		f, _, e := d.OpenRegular(name, p.Bytes)
		if e != nil {
			return e
		}
		id, e := wInfo(f, false)
		ce := f.Close()
		if e != nil || ce != nil || !wRecordSame(observed[name], id) {
			return bad("named asset member changed")
		}
	}
	if err = d.check(); err != nil {
		return err
	}
	for name, f := range handles {
		if err := f.Close(); err != nil {
			return err
		}
		delete(handles, name)
	}
	return ctx.Err()
}

func (t *WindowsAssetTransaction) manifest() ([]HighAssetFile, error) {
	ps := make([]HighAssetFile, 0, len(t.files))
	for _, p := range t.files {
		ps = append(ps, p)
	}
	_, err := highAssetManifest(ps)
	return ps, err
}

// Commit verifies the complete staged asset and publishes its directory by
// handle in a single no-replace rename. On success, the caller owns the
// returned private handle. On uncertain publication, reopen and verify the
// destination against the independently saved manifest; never overwrite it.
func (t *WindowsAssetTransaction) Commit(ctx context.Context) (*WindowsHighStorage, error) {
	return t.commit(ctx, nil)
}

func (t *WindowsAssetTransaction) commit(ctx context.Context, checkpoint func(renamed bool)) (*WindowsHighStorage, error) {
	if err := t.check(); err != nil {
		return nil, err
	}
	if t.poisoned {
		return nil, bad("refuse poisoned asset transaction")
	}
	if _, err := t.manifest(); err != nil {
		return nil, err
	}
	if err := verifyHighAsset(ctx, t.stage, t.files, t.ids); err != nil {
		t.poisoned = true
		return nil, err
	}
	if err := t.check(); err != nil {
		return nil, err
	}
	if checkpoint != nil {
		checkpoint(false)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := highRenameAsset(t.stage.dir, t.parent.dir, t.assetID); err != nil {
		return nil, fmt.Errorf("asset directory publication refused: %w", err)
	}
	// After this boundary Abort must never delete the now-published handle.
	t.done = true
	if checkpoint != nil {
		checkpoint(true)
	}
	closeErr := t.stage.Close()
	if closeErr != nil {
		return nil, errors.Join(ErrReopenJournal, closeErr)
	}
	dest, err := t.parent.OpenChild(t.assetID)
	if err != nil {
		return nil, errors.Join(ErrReopenJournal, err)
	}
	if !wSame(dest.id, t.stage.id) || t.parent.check() != nil {
		dest.Close()
		return nil, ErrReopenJournal
	}
	if err = verifyHighAsset(ctx, dest, t.files, t.ids); err != nil {
		dest.Close()
		return nil, errors.Join(ErrReopenJournal, err)
	}
	// Do not claim directory FlushFileBuffers support. Each artifact was
	// created write-through and flushed; atomic namespace and restart
	// semantics still require native tests, not a physical power-cut claim.
	if err = t.parent.check(); err != nil {
		dest.Close()
		return nil, errors.Join(ErrReopenJournal, err)
	}
	return dest, nil
}

// OpenVerifiedAsset independently reopens a complete asset from its expected
// manifest after publication, process exit or an uncertain commit result.
func (d *WindowsHighStorage) OpenVerifiedAsset(ctx context.Context, id string, files []HighAssetFile) (*WindowsHighStorage, error) {
	if err := d.assetRoot(); err != nil {
		return nil, err
	}
	if !uuid.MatchString(id) {
		return nil, bad("asset UUID required")
	}
	ps, err := highAssetManifest(files)
	if err != nil {
		return nil, err
	}
	child, err := d.OpenChild(id)
	if err != nil {
		return nil, err
	}
	if err = verifyHighAsset(ctx, child, ps, nil); err != nil {
		child.Close()
		return nil, err
	}
	if err = d.check(); err != nil {
		child.Close()
		return nil, err
	}
	return child, nil
}

// Enumerate only valid private stage names, bounded by the application assets
// collection. The caller must explicitly choose which orphan to recover, and
// recovery will separately require a no-reparse DELETE-access lease.
func (d *WindowsHighStorage) AssetStages() ([]string, error) {
	if err := d.assetRoot(); err != nil {
		return nil, err
	}
	scan, err := wWalk(d.path, wDirUse)
	if err != nil {
		return nil, err
	}
	defer scan.Close()
	id, err := wInfo(scan, true)
	if err != nil || !wSame(id, d.id) || wPrivate(scan, d.user, true) != nil {
		return nil, bad("assets scan identity")
	}
	ls, err := scan.ReadDir(2*MaxSources + 1)
	if err != nil && err != io.EOF {
		return nil, err
	}
	if len(ls) > 2*MaxSources {
		return nil, bad("assets directory bound")
	}
	out := []string{}
	for _, e := range ls {
		if !e.IsDir() || e.Type()&os.ModeSymlink != 0 {
			return nil, bad("unexpected assets member")
		}
		name := e.Name()
		if uuid.MatchString(name) {
			continue
		}
		if !strings.HasPrefix(name, highStagePrefix) || !uuid.MatchString(strings.TrimPrefix(name, highStagePrefix)) {
			return nil, bad("unexpected assets directory name")
		}
		out = append(out, strings.TrimPrefix(name, highStagePrefix))
	}
	return out, d.check()
}

// removeHighStage is bounded and nonrecursive. It validates and obtains
// delete leases for ALL children before deleting any. Never use RemoveAll,
// follow a link, or retry deletion by a newly resolved filename.
func removeHighStage(d, stage *WindowsHighStorage) error {
	if err := d.assetRoot(); err != nil {
		return err
	}
	if !strings.HasPrefix(filepath.Base(stage.path), highStagePrefix) || !uuid.MatchString(strings.TrimPrefix(filepath.Base(stage.path), highStagePrefix)) || filepath.Dir(stage.path) != d.path {
		return bad("not an application transaction stage")
	}
	ls, err := highAssetNames(stage)
	if err != nil {
		return err
	}
	handles := []*os.File{}
	defer func() {
		for _, f := range handles {
			if f != nil {
				_ = f.Close()
			}
		}
	}()
	for _, name := range ls {
		f, err := wOpenRelative(stage.dir, name, wGenericRead|wDelete, syscall.FILE_SHARE_READ, wOpen, false, 0)
		if err != nil {
			return err
		}
		handles = append(handles, f)
		i, err := wInfo(f, false)
		if err != nil || i.VolumeSerialNumber != stage.id.VolumeSerialNumber || wSize(i) > uint64(highAssetLimit(name)) || wPrivate(f, stage.user, true) != nil {
			return bad("unqualified orphan member; leave untouched")
		}
	}
	if err = stage.check(); err != nil {
		return err
	}
	if err = d.check(); err != nil {
		return err
	}
	// All observed direct children have been pinned by handle. A newly
	// inserted child can cause final directory deletion to fail, never be
	// recursively deleted.
	for n, f := range handles {
		if err = highDeleteHandle(f); err != nil {
			return err
		}
		if err = f.Close(); err != nil {
			return err
		}
		handles[n] = nil
	}
	remain, err := highAssetNames(stage)
	if err != nil || len(remain) != 0 {
		return bad("orphan not empty; stop recovery")
	}
	if err = d.check(); err != nil {
		return err
	}
	if err = stage.check(); err != nil {
		return err
	}
	return highDeleteHandle(stage.dir)
}

// Abort clears only this transaction's own stage. After any failure the
// transaction handle is closed and the remainder may be explicitly recovered.
func (t *WindowsAssetTransaction) Abort() error {
	if t == nil || t.done || t.stage == nil {
		return nil
	}
	if t.ingress != nil {
		_ = t.ingress.Close()
	}
	t.done = true
	err := removeHighStage(t.parent, t.stage)
	closeErr := t.stage.Close()
	return errors.Join(err, closeErr)
}

// RecoverAssetStage deletes ONLY a named uncommitted transaction under an
// already verified assets collection. The stage must be protected, ordinary,
// on the same volume, and have no active transaction delete-lease. Unexpected
// members/policy/reparse/hardlinks are rejected, not followed or repaired.
func (d *WindowsHighStorage) RecoverAssetStage(id string) error {
	if !uuid.MatchString(id) {
		return bad("stage UUID required")
	}
	if err := d.assetRoot(); err != nil {
		return err
	}
	stage, err := d.child(highStagePrefix+id, wDirUse|wDelete, syscall.FILE_SHARE_READ|syscall.FILE_SHARE_WRITE, wOpen)
	if err != nil {
		return err
	}
	err = removeHighStage(d, stage)
	closeErr := stage.Close()
	return errors.Join(err, closeErr)
}
