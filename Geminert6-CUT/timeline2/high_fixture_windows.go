//go:build windows && (amd64 || arm64) && go1.25

package timeline2

import (
	"io"
	"path/filepath"
	"syscall"
)

// MakeWindowsHighQualificationParent bootstraps one CREATE_NEW private child
// in an explicitly supplied, newly allocated EMPTY test-harness directory.
// Windows can give Go's t.TempDir() the elevated token's default group owner
// (e.g. Administrators), so the harness parent is NOT an application data
// directory and must never be treated as one or have its ACL rewritten.
//
// This fixture-only helper is used by the internal Windows qualification
// tests, not the installed app or runtime host. All application directories
// created beneath its return value still require the unchanged protected
// current-account ownership/ACL policy. Unlike the production
// CreatePrivateJournalParent, it does not require the harness parent's owner
// SID, and it never opens any existing child for writing.
func MakeWindowsHighQualificationParent(raw string) (string, error) {
	path, parts, err := wPath(raw)
	if err != nil || len(parts) == 0 {
		return "", bad("absolute disposable qualification parent required")
	}
	user, err := wCurrentSID()
	if err != nil {
		return "", err
	}
	parent, err := wWalk(path, wDirUse)
	if err != nil {
		return "", err
	}
	defer parent.Close()
	before, err := wInfo(parent, true)
	if err != nil {
		return "", err
	}
	entries, err := parent.ReadDir(1)
	if err != nil && err != io.EOF {
		return "", err
	}
	if len(entries) != 0 || err != io.EOF {
		return "", bad("qualification harness parent must be empty")
	}
	// Exactly one fixed fresh child under the verified ordinary NTFS handle;
	// its owner and protected ACL are set in the creation call, not inherited
	// from the elevated token's default owner or fixed afterwards.
	sd, err := wPrivateDescriptor(user, true)
	if err != nil {
		return "", err
	}
	defer syscall.LocalFree(syscall.Handle(sd))
	const leaf = "private"
	child, err := wOpenRelative(parent, leaf, wDirUse, wShare, wCreateNew, true, sd)
	if err != nil {
		return "", err
	}
	defer child.Close()
	created, err := wInfo(child, true)
	if err != nil || created.VolumeSerialNumber != before.VolumeSerialNumber {
		return "", bad("qualification private child identity")
	}
	if err = wPrivate(child, user, true); err != nil {
		return "", err
	}
	held, err := wInfo(parent, true)
	if err != nil || !wSame(before, held) {
		return "", bad("qualification parent identity changed")
	}
	// Verify the original parent pathname still names the pinned parent and
	// that the freshly created child can be opened under its verified name.
	named, err := wWalk(path, wDirUse)
	if err != nil {
		return "", err
	}
	defer named.Close()
	after, err := wInfo(named, true)
	if err != nil || !wSame(before, after) {
		return "", bad("named qualification parent identity changed")
	}
	again, err := wOpenRelative(named, leaf, wDirUse, wShare, wOpen, true, 0)
	if err != nil {
		return "", err
	}
	defer again.Close()
	at, err := wInfo(again, true)
	if err != nil || !wSame(created, at) {
		return "", bad("named qualification private child changed")
	}
	if err = wPrivate(again, user, true); err != nil {
		return "", err
	}
	return filepath.Join(path, leaf), nil
}
