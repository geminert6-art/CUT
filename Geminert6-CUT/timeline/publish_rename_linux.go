//go:build (linux || android) && (amd64 || arm64)

package timeline

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"unsafe"
)

func ownedPrivateRecord(i os.FileInfo, dir bool) bool {
	if i == nil {
		return false
	}
	st, ok := i.Sys().(*syscall.Stat_t)
	return ok && int(st.Uid) == os.Geteuid() && i.Mode().Perm()&0077 == 0 && ((dir && i.IsDir()) || (!dir && i.Mode().IsRegular()))
}
func verifiedRenameDirectory(j *Journal) (*os.File, error) {
	fd, e := syscall.Open(j.dir, syscall.O_RDONLY|syscall.O_DIRECTORY|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, 0)
	if e != nil {
		return nil, e
	}
	d := os.NewFile(uintptr(fd), j.dir)
	if d == nil {
		_ = syscall.Close(fd)
		return nil, bad("journal directory handle unavailable")
	}
	i, e := d.Stat()
	if e != nil || !ownedPrivateRecord(i, true) || !os.SameFile(j.identity, i) || j.checkRoot() != nil {
		_ = d.Close()
		return nil, bad("journal directory identity or ownership changed")
	}
	return d, nil
}
func openRenameLeaf(d *os.File, leaf string) (*os.File, error) {
	fd, e := syscall.Openat(int(d.Fd()), leaf, syscall.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK|syscall.O_CLOEXEC, 0)
	if e != nil {
		return nil, e
	}
	f := os.NewFile(uintptr(fd), leaf)
	if f == nil {
		_ = syscall.Close(fd)
		return nil, bad("record handle unavailable")
	}
	return f, nil
}
func verifyRenameRecord(d *os.File, leaf string, want os.FileInfo, b []byte) error {
	f, e := openRenameLeaf(d, leaf)
	if e != nil {
		return e
	}
	defer f.Close()
	st, e := f.Stat()
	if e != nil || !ownedPrivateRecord(st, false) || want == nil || !os.SameFile(want, st) || st.Size() != int64(len(b)) {
		return bad("record identity or size changed")
	}
	actual, e := io.ReadAll(io.LimitReader(f, int64(len(b))+1))
	if e != nil {
		return e
	}
	after, e := f.Stat()
	if e != nil || !ownedPrivateRecord(after, false) || !os.SameFile(st, after) || after.Size() != int64(len(b)) || !bytes.Equal(actual, b) {
		return bad("record bytes or identity changed")
	}
	return nil
}
func nativeRenameNoReplace(d *os.File, src, dst string) error {
	// Android/Linux UAPI: renameat2 AMD64=316, AArch64=276;
	// RENAME_NOREPLACE=1. No libc API30 dependency on minSdk28.
	// Kernel and SELinux enforce ordinary permissions; no fallback.
	var number uintptr
	switch runtime.GOARCH {
	case "amd64":
		number = 316
	case "arm64":
		number = 276
	default:
		return bad("unsupported native rename ABI")
	}
	old, e := syscall.BytePtrFromString(src)
	if e != nil {
		return e
	}
	newp, e := syscall.BytePtrFromString(dst)
	if e != nil {
		return e
	}
	_, _, errno := syscall.Syscall6(number, d.Fd(), uintptr(unsafe.Pointer(old)), d.Fd(), uintptr(unsafe.Pointer(newp)), 1, 0)
	runtime.KeepAlive(old)
	runtime.KeepAlive(newp)
	runtime.KeepAlive(d)
	if errno != 0 {
		return errno
	}
	return nil
}
func publishRenameGeneration(j *Journal, temp, dest string, stageID os.FileInfo, b []byte) (bool, error) {
	src, dst := filepath.Base(temp), filepath.Base(dest)
	if filepath.Dir(temp) != j.dir || filepath.Dir(dest) != j.dir || !strings.HasPrefix(src, ".cut-stage-") || len(src) <= len(".cut-stage-") || !commitName.MatchString(dst) || !ownedPrivateRecord(stageID, false) || len(b) < 1 || len(b) > maxRecord {
		return false, bad("invalid private publication inputs")
	}
	d, e := verifiedRenameDirectory(j)
	if e != nil {
		return false, e
	}
	defer d.Close()
	if e = verifyRenameRecord(d, src, stageID, b); e != nil {
		return false, e
	}
	if e = j.checkRoot(); e != nil {
		return false, e
	}
	if e = nativeRenameNoReplace(d, src, dst); e != nil {
		return false, fmt.Errorf("new generation was not published (no existing file replaced): %w", e)
	}
	// Publication occurred. Retain uncertain destination and require reopen.
	if f, e := openRenameLeaf(d, src); e != syscall.ENOENT {
		if f != nil {
			_ = f.Close()
		}
		return false, ErrPublicationUnconfirmed
	}
	if verifyRenameRecord(d, dst, stageID, b) != nil || j.checkRoot() != nil {
		return false, ErrPublicationUnconfirmed
	}
	syncErr := d.Sync()
	if j.checkRoot() != nil {
		return false, ErrPublicationUnconfirmed
	}
	closeErr := d.Close()
	if syncErr != nil || closeErr != nil {
		return true, ErrDurabilityUnconfirmed
	}
	return true, nil
}
func cleanupRenameGeneration(j *Journal, temp string, stageID os.FileInfo) {
	if stageID == nil || filepath.Dir(temp) != j.dir || !strings.HasPrefix(filepath.Base(temp), ".cut-stage-") {
		return
	}
	d, e := verifiedRenameDirectory(j)
	if e != nil {
		return
	}
	defer d.Close()
	leaf := filepath.Base(temp)
	f, e := openRenameLeaf(d, leaf)
	if e != nil {
		return
	}
	st, e := f.Stat()
	_ = f.Close()
	if e == nil && ownedPrivateRecord(st, false) && os.SameFile(stageID, st) {
		_ = syscall.Unlinkat(int(d.Fd()), leaf)
		runtime.KeepAlive(d)
	}
}
