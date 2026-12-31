//go:build android && (amd64 || arm64) && go1.25

package timeline2

import (
	"errors"
	"os"
	"runtime"
	"syscall"
	"unsafe"
)

func (s *diskJournal) publishStage(stage, dest string) error {
	if !isV2Stage(stage) || !commitV2.MatchString(dest) {
		return bad("invalid publication leaf")
	}
	d, e := s.root.Open(".")
	if e != nil {
		return e
	}
	defer d.Close()
	i, e := d.Stat()
	if e != nil || !privateInfo(i, true) || !os.SameFile(i, s.identity) || s.check() != nil {
		return bad("Android directory identity changed")
	}
	var number uintptr
	switch runtime.GOARCH {
	case "amd64":
		number = 316
	case "arm64":
		number = 276
	default:
		return bad("unqualified Android ABI")
	}
	src, e := syscall.BytePtrFromString(stage)
	if e != nil {
		return e
	}
	dst, e := syscall.BytePtrFromString(dest)
	if e != nil {
		return e
	}
	_, _, errno := syscall.Syscall6(number, d.Fd(), uintptr(unsafe.Pointer(src)), d.Fd(), uintptr(unsafe.Pointer(dst)), 1, 0)
	runtime.KeepAlive(src)
	runtime.KeepAlive(dst)
	runtime.KeepAlive(d)
	if errno != 0 {
		return errno
	}
	if _, e = s.root.Lstat(stage); !errors.Is(e, os.ErrNotExist) {
		return ErrReopenJournal
	}
	if s.check() != nil {
		return ErrReopenJournal
	}
	return nil
}
