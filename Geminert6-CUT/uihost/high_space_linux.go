//go:build linux && !android

package main

import (
	"errors"
	"math"
	"syscall"
)

func highFree(path string) (int64, error) {
	var s syscall.Statfs_t
	if e := syscall.Statfs(path, &s); e != nil {
		return 0, e
	}
	if s.Bsize <= 0 || uint64(s.Bavail) > uint64(math.MaxInt64)/uint64(s.Bsize) {
		return 0, errors.New("storage bound unavailable")
	}
	return int64(s.Bavail) * int64(s.Bsize), nil
}
