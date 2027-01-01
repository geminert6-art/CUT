//go:build windows && (amd64 || arm64) && go1.25

package timeline2

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"runtime"
	"syscall"
	"unsafe"

	"github.com/geminert6-art/cut/timeline"
)

var wHighSpace = wK32.NewProc("GetDiskFreeSpaceExW")

// WindowsHighStorage pins one verified application-private directory on a
// fixed local NTFS volume. Do not call Close concurrently with its operations.
// This is not a grant to read or create arbitrary user paths.
type WindowsHighStorage struct {
	path, user string
	dir        *os.File
	id         syscall.ByHandleFileInformation
}

// OpenWindowsHighStorage requires the protected ACL created by
// CreatePrivateJournalParent. Reject inherited/broad ACLs rather than silently
// changing a user-owned directory. Every path component is opened without
// following a reparse point by the same V2 native adapter as the journal.
func OpenWindowsHighStorage(raw string) (*WindowsHighStorage, error) {
	p, parts, err := wPath(raw)
	if err != nil || len(parts) == 0 {
		return nil, bad("ordinary private application directory required")
	}
	user, err := wCurrentSID()
	if err != nil {
		return nil, err
	}
	f, err := wWalk(p, wDirUse)
	if err != nil {
		return nil, err
	}
	id, err := wInfo(f, true)
	if err != nil || wPrivate(f, user, true) != nil {
		f.Close()
		return nil, bad("protected application directory required")
	}
	return &WindowsHighStorage{path: p, user: user, dir: f, id: id}, nil
}

func (d *WindowsHighStorage) Close() error {
	if d == nil || d.dir == nil {
		return os.ErrInvalid
	}
	return d.dir.Close()
}

func (d *WindowsHighStorage) check() error {
	if d == nil || d.dir == nil {
		return os.ErrInvalid
	}
	held, err := wInfo(d.dir, true)
	if err != nil || !wSame(held, d.id) || wPrivate(d.dir, d.user, true) != nil {
		return bad("held storage identity or policy changed")
	}
	f, err := wWalk(d.path, wDirUse)
	if err != nil {
		return err
	}
	defer f.Close()
	i, err := wInfo(f, true)
	if err != nil || !wSame(i, d.id) || wPrivate(f, d.user, true) != nil {
		return bad("named storage identity or policy changed")
	}
	return nil
}

// AvailableBytes returns only the quota-limited bytes available to this
// account on the physical volume of the pinned handle. It is an instantaneous
// advisory measurement, not a reservation and not a promise about a later IO.
func (d *WindowsHighStorage) AvailableBytes() (int64, error) {
	if err := d.check(); err != nil {
		return 0, err
	}
	const volumeNameGUID = 1 // VOLUME_NAME_GUID | FILE_NAME_NORMALIZED
	n, _, err := wFinal.Call(d.dir.Fd(), 0, 0, volumeNameGUID)
	if n == 0 {
		return 0, fmt.Errorf("volume identity length unavailable: %w", err)
	}
	if n > 32768 {
		return 0, bad("volume identity length outside bound")
	}
	name := make([]uint16, int(n))
	k, _, err := wFinal.Call(d.dir.Fd(), uintptr(unsafe.Pointer(&name[0])), n, volumeNameGUID)
	runtime.KeepAlive(d.dir)
	if k == 0 {
		return 0, fmt.Errorf("physical volume identity unavailable: %w", err)
	}
	if k >= n {
		return 0, bad("volume identity length changed")
	}
	root, e := highWindowsVolumeRoot(syscall.UTF16ToString(name[:int(k)]))
	if e != nil {
		return 0, e
	}
	wide, e := syscall.UTF16PtrFromString(root)
	if e != nil {
		return 0, e
	}
	var avail, total, free uint64
	ok, _, callErr := wHighSpace.Call(uintptr(unsafe.Pointer(wide)), uintptr(unsafe.Pointer(&avail)), uintptr(unsafe.Pointer(&total)), uintptr(unsafe.Pointer(&free)))
	runtime.KeepAlive(wide)
	if ok == 0 {
		return 0, fmt.Errorf("local storage capacity unavailable: %w", callErr)
	}
	if e = d.check(); e != nil {
		return 0, e
	}
	return highWindowsAvailable(avail, total, free)
}

func windowsHighMetadata(leaf string) bool {
	switch leaf {
	case "FORMAT", "project.json", "receipt.json", "proxy.json":
		return true
	}
	return false
}

func windowsHighReadable(leaf string) bool {
	switch leaf {
	case "original.mp4", "normalized.wav", "normalized.mp4", "proxy.mp4", "proxy.wav", "output.mp4", "segments.h264":
		return true
	}
	return windowsHighMetadata(leaf)
}

// OpenRegular returns an immutable-in-use handle to a bounded, private,
// single-link, ordinary named application artifact. The caller must Close it.
// No other write/delete handle may coexist; never reopen the path for reads.
func (d *WindowsHighStorage) OpenRegular(leaf string, maxBytes int64) (*os.File, os.FileInfo, error) {
	if (!windowsHighReadable(leaf) && !captionScratchReadAllowed(d, leaf, maxBytes)) || maxBytes < 0 {
		return nil, nil, bad("unknown storage leaf or limit")
	}
	if err := d.check(); err != nil {
		return nil, nil, err
	}
	f, err := wOpenRelative(d.dir, leaf, wGenericRead, syscall.FILE_SHARE_READ, wOpen, false, 0)
	if err != nil {
		return nil, nil, err
	}
	i, err := wInfo(f, false)
	fi, statErr := f.Stat()
	if err != nil || statErr != nil || !fi.Mode().IsRegular() || fi.Size() < 0 || wSize(i) != uint64(fi.Size()) || fi.Size() > maxBytes || i.VolumeSerialNumber != d.id.VolumeSerialNumber || wPrivate(f, d.user, true) != nil || d.check() != nil {
		f.Close()
		return nil, nil, bad("protected ordinary storage file outside limit or policy")
	}
	return f, fi, nil
}

// PublishMetadata atomically installs one small, fixed-name application
// record without replacement. A crash may leave an orphaned staging record;
// after any error following publication the caller must reopen and compare
// the exact named contents. Never delete or overwrite existing records.
func (d *WindowsHighStorage) PublishMetadata(leaf string, contents []byte) error {
	return d.publishMetadata(leaf, contents, nil)
}

// checkpoint is used only by native subprocess qualification. Production
// calls do not install callbacks or read test environment variables.
func (d *WindowsHighStorage) publishMetadata(leaf string, contents []byte, checkpoint func(renamed bool)) error {
	if !windowsHighMetadata(leaf) || len(contents) == 0 || len(contents) > 1<<20 {
		return bad("unsupported metadata name or size")
	}
	if err := d.check(); err != nil {
		return err
	}
	id, err := timeline.NewID()
	if err != nil {
		return err
	}
	sd, err := wPrivateDescriptor(d.user, false)
	if err != nil {
		return err
	}
	defer syscall.LocalFree(syscall.Handle(sd))
	f, err := wOpenRelative(d.dir, ".cut-high-stage-"+id, wGenericRead|wGenericWrite|wDelete, syscall.FILE_SHARE_READ, wCreateNew, false, sd)
	if err != nil {
		return err
	}
	defer f.Close()
	installed := false
	defer func() {
		if !installed {
			// Best effort, tied to our CREATE_NEW handle, never to a path.
			// A failure here only leaves a private ignored staging record.
			var ios wIO
			drop := byte(1)
			wRename.Call(f.Fd(), uintptr(unsafe.Pointer(&ios)), uintptr(unsafe.Pointer(&drop)), 1, 13) // FileDispositionInformation
			runtime.KeepAlive(f)
		}
	}()
	created, err := wInfo(f, false)
	if err != nil || created.VolumeSerialNumber != d.id.VolumeSerialNumber || wPrivate(f, d.user, true) != nil {
		return bad("selected metadata stage outside policy")
	}
	n, err := f.Write(contents)
	if err != nil {
		return err
	}
	if n != len(contents) {
		return io.ErrShortWrite
	}
	if err = f.Sync(); err != nil {
		return err
	}
	probe := make([]byte, len(contents))
	if n, err = f.ReadAt(probe, 0); err != nil || n != len(contents) || !bytes.Equal(contents, probe) {
		return bad("staged metadata readback differs")
	}
	if err = d.check(); err != nil {
		return err
	}
	if checkpoint != nil {
		checkpoint(false)
	}
	// Same journal NT primitive, but a fixed metadata allowlist rather than
	// journal commit filenames. ReplaceIfExists remains zero.
	wide, err := syscall.UTF16FromString(leaf)
	if err != nil {
		return err
	}
	info := wName{Directory: syscall.Handle(d.dir.Fd()), Length: uint32((len(wide) - 1) * 2)}
	copy(info.Name[:], wide)
	var ios wIO
	st, _, _ := wRename.Call(f.Fd(), uintptr(unsafe.Pointer(&ios)), uintptr(unsafe.Pointer(&info)), unsafe.Sizeof(info), 10) // FileRenameInformation
	runtime.KeepAlive(&info)
	runtime.KeepAlive(d.dir)
	if err = wNTError(st); err != nil {
		return fmt.Errorf("metadata publication refused: %w", err)
	}
	installed = true
	if checkpoint != nil {
		checkpoint(true)
	}
	if err = f.Sync(); err != nil {
		return errors.Join(ErrReopenJournal, err)
	}
	if err = f.Close(); err != nil {
		return errors.Join(ErrReopenJournal, err)
	}
	r, stat, err := d.OpenRegular(leaf, int64(len(probe)))
	if err != nil {
		return errors.Join(ErrReopenJournal, err)
	}
	defer r.Close()
	i, err := wInfo(r, false)
	if err != nil || !wSame(created, i) || stat.Size() != int64(len(probe)) {
		return ErrReopenJournal
	}
	if _, err = io.ReadFull(r, probe); err != nil || !bytes.Equal(contents, probe) || d.check() != nil {
		return ErrReopenJournal
	}
	return nil
}
