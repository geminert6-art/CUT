//go:build android

package project

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"syscall"
	"unsafe"
)

// Android SELinux deliberately forbids untrusted applications from creating
// hard links, even in their own private directories. The Android adapter may
// publish only in its app-owned private store, with a regular, already verified
// stage. The kernel's supported atomic no-replace rename preserves that inode
// and does not create a hard link. No overwriting fallback is permitted.
func (s *stage) publishNew(name string) error {
	from, err := s.root.Open(".")
	if err != nil {
		return err
	}
	defer from.Close()
	to, err := s.parent.Open(".")
	if err != nil {
		return err
	}
	defer to.Close()
	for _, f := range []*os.File{from, to} {
		st, err := f.Stat()
		if err != nil {
			return err
		}
		sys, ok := st.Sys().(*syscall.Stat_t)
		if !st.IsDir() || st.Mode().Perm()&0077 != 0 || !ok || sys.Uid != uint32(os.Geteuid()) {
			return fail("Android publication requires app-owned private directories")
		}
	}
	st, err := s.file.Stat()
	if err != nil {
		return err
	}
	sys, ok := st.Sys().(*syscall.Stat_t)
	if !st.Mode().IsRegular() || st.Mode().Perm()&0077 != 0 || !os.SameFile(st, s.fileID) || !ok || sys.Uid != uint32(os.Geteuid()) || !s.matches() {
		return fail("Android publication stage identity or ownership changed")
	}
	// Keep the source and destination directories pinned. No project member
	// determines either leaf; reject invalid names before the syscall.
	if err = renameNewAndroid(from, stageLeaf, to, name); err != nil {
		return &os.LinkError{Op: "rename-no-replace", Old: stageLeaf, New: name, Err: err}
	}
	return nil
}

func renameNewAndroid(from *os.File, old string, to *os.File, name string) error {
	if !validPublicationLeaf(old) || !validPublicationLeaf(name) {
		return fail("ordinary publication leaf required")
	}
	// NDK Linux UAPI: asm/unistd_64.h (x86_64 and aarch64) and
	// linux/fs.h (RENAME_NOREPLACE). The kernel operation is permitted by
	// Android app seccomp; the bionic wrapper was added only at API 30,
	// whereas CUT supports API 28. Support only the two built APK ABIs.
	var number uintptr
	switch runtime.GOARCH {
	case "amd64":
		number = 316
	case "arm64":
		number = 276
	default:
		return fail("atomic no-replace publication unavailable for Android ABI")
	}
	const renameNoReplace = 1
	a, err := syscall.BytePtrFromString(old)
	if err != nil {
		return err
	}
	b, err := syscall.BytePtrFromString(name)
	if err != nil {
		return err
	}
	_, _, errno := syscall.Syscall6(number, uintptr(from.Fd()), uintptr(unsafe.Pointer(a)),
		uintptr(to.Fd()), uintptr(unsafe.Pointer(b)), renameNoReplace, 0)
	runtime.KeepAlive(from)
	runtime.KeepAlive(to)
	runtime.KeepAlive(a)
	runtime.KeepAlive(b)
	if errno != 0 {
		return errno
	}
	return nil
}

func validPublicationLeaf(name string) bool {
	return name != "" && name != "." && name != ".." && filepath.Base(name) == name && name != string(filepath.Separator)
}

func (s *stage) matchesPublished() bool {
	// A successful no-replace rename removes the staging entry, not its open
	// file descriptor. Keep checking the pinned directory and verify both
	// lookups of the former payload name are absent.
	if !entryIs(s.parent, s.name, s.dirID, true) || s.root == nil {
		return false
	}
	actual, err := s.root.Stat(".")
	if err != nil || !actual.IsDir() || !os.SameFile(actual, s.dirID) {
		return false
	}
	_, err = s.root.Lstat(stageLeaf)
	if !errors.Is(err, fs.ErrNotExist) {
		return false
	}
	_, err = s.parent.Lstat(filepath.Join(s.name, stageLeaf))
	return errors.Is(err, fs.ErrNotExist)
}

func (s *stage) syncPublished() error {
	// Payload bytes were flushed before rename. Persist both modified
	// directories before reporting success, including destination visibility.
	// A filesystem lacking this guarantee fails closed.
	for _, root := range []*os.Root{s.root, s.parent} {
		f, err := root.Open(".")
		if err != nil {
			return err
		}
		err = errors.Join(f.Sync(), f.Close())
		if err != nil {
			return err
		}
	}
	return nil
}
