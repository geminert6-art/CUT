//go:build windows && (amd64 || arm64) && go1.25

package timeline2

import "os"

// ReadAt permits the bounded ISO-BMFF inspector to verify the *pinned* original
// rather than opening a second name. It cannot extend, seek or mutate the file.
func (l *WindowsOriginalRenderLease) ReadAt(b []byte, off int64) (int, error) {
	if l == nil || l.closed || l.original == nil {
		return 0, os.ErrClosed
	}
	return l.original.ReadAt(b, off)
}

// ReadAt reads the existing sealed proof handle, not an independently reopened path.
func (p *WindowsMediaProbe) ReadAt(b []byte, off int64) (int, error) {
	if p == nil || p.closed || p.f == nil {
		return 0, os.ErrClosed
	}
	return p.f.ReadAt(b, off)
}
