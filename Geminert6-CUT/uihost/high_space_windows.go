//go:build windows && (amd64 || arm64) && go1.25

package main

import "github.com/geminert6-art/cut/timeline2"

// This implementation does not enable the experimental Windows host. It
// accepts only a verified application-private project directory on local NTFS.
func highFree(path string) (int64, error) {
	d, err := timeline2.OpenWindowsHighStorage(path)
	if err != nil {
		return 0, err
	}
	defer d.Close()
	return d.AvailableBytes()
}
