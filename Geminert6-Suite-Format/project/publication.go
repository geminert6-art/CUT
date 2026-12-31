package project

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
)

const stageLeaf = "payload.g6project"
const stagePrefix = ".g6project-stage-"

// entryIs checks an ordinary directory/file without following a substituted final
// symbolic link. os.Root keeps all subsequent lookups within the pinned directory.
func entryIs(r *os.Root, name string, want fs.FileInfo, dir bool) bool {
	got, e := r.Lstat(name)
	return e == nil && want != nil && ((dir && got.IsDir()) || (!dir && got.Mode().IsRegular())) && os.SameFile(want, got)
}

type stage struct {
	parent, root  *os.Root
	name          string
	dirID, fileID fs.FileInfo
	file          *os.File
}

func newStage(parent *os.Root) (*stage, error) {
	var entropy [16]byte
	if _, e := rand.Read(entropy[:]); e != nil {
		return nil, e
	}
	name := stagePrefix + hex.EncodeToString(entropy[:])
	s := &stage{parent: parent, name: name}
	if e := parent.Mkdir(name, 0700); e != nil {
		return nil, e
	}
	var e error
	// Cleanup uses recorded identities only; an unresolved identity is left untouched.
	s.dirID, e = parent.Lstat(name)
	if e != nil {
		return nil, e
	}
	if !s.dirID.IsDir() {
		return nil, fail("stage directory changed")
	}
	s.root, e = parent.OpenRoot(name)
	if e != nil {
		s.close()
		return nil, e
	}
	d, e := s.root.Stat(".")
	if e != nil || !os.SameFile(s.dirID, d) || !entryIs(parent, name, d, true) {
		s.close()
		return nil, fail("stage directory changed")
	}
	s.file, e = s.root.OpenFile(stageLeaf, os.O_RDWR|os.O_CREATE|os.O_EXCL, 0600)
	if e != nil {
		s.close()
		return nil, e
	}
	s.fileID, e = s.file.Stat()
	if e != nil || !s.fileID.Mode().IsRegular() {
		s.close()
		return nil, fail("stage file identity unavailable")
	}
	if !s.matches() {
		s.close()
		return nil, fail("stage identity changed")
	}
	return s, nil
}
func (s *stage) matches() bool {
	if !entryIs(s.parent, s.name, s.dirID, true) || s.root == nil || !entryIs(s.root, stageLeaf, s.fileID, false) {
		return false
	}
	return entryIs(s.parent, filepath.Join(s.name, stageLeaf), s.fileID, false)
}
func (s *stage) close() {
	if s.file != nil {
		_ = s.file.Close()
	}
	// Never recursively clean up, and never remove a different leaf or replacement
	// directory. If a local writer moved an object, leave the ambiguous names alone.
	if s.root != nil {
		if entryIs(s.parent, s.name, s.dirID, true) && entryIs(s.root, stageLeaf, s.fileID, false) {
			_ = s.root.Remove(stageLeaf)
		}
		_ = s.root.Close()
	}
	if entryIs(s.parent, s.name, s.dirID, true) {
		_ = s.parent.Remove(s.name)
	}
}

// WriteNew publishes a new regular file without ever replacing an existing file.
// The caller supplies a directory it has authorized for writing. No member
// supplies a filesystem path. Publication and cleanup use pinned parent and
// private stage directory roots. A fresh destination handle is verified before
// success. An ordinary source callback cannot substitute the staging pathname.
// As with local file operations generally, simultaneous hostile same-principal
// filesystem mutation is not a sandbox boundary; keep output directories under
// your control. Unsupported roots or filesystems without atomic no-replace
// publication fail closed. Android also requires an app-owned private parent.
func WriteNew(c context.Context, destination string, manifest []byte, source Source) (result Catalog, err error) {
	var zero Catalog
	if e := c.Err(); e != nil {
		return zero, e
	}
	switch runtime.GOOS {
	case "linux", "windows", "darwin", "android", "ios", "freebsd", "openbsd", "netbsd", "dragonfly":
	default:
		return zero, fail("stable filesystem publication unavailable")
	}
	p, e := parseManifest(manifest)
	if e != nil {
		return zero, e
	}
	if destination == "" {
		return zero, fail("explicit destination required")
	}
	absolute, e := filepath.Abs(destination)
	if e != nil {
		return zero, e
	}
	directory, name := filepath.Dir(absolute), filepath.Base(absolute)
	if name == "." || name == ".." || name == string(filepath.Separator) || name == "" {
		return zero, fail("new ordinary file required")
	}
	parent, e := os.OpenRoot(directory)
	if e != nil {
		return zero, e
	}
	defer parent.Close()
	parentID, e := parent.Stat(".")
	if e != nil {
		return zero, e
	}
	sameParent := func() bool {
		got, e := os.Stat(directory)
		return e == nil && got.IsDir() && os.SameFile(parentID, got)
	}
	if !sameParent() {
		return zero, fail("destination parent changed")
	}
	if _, e = parent.Lstat(name); !errors.Is(e, fs.ErrNotExist) {
		if e == nil {
			return zero, fail("destination already exists")
		}
		return zero, e
	}
	s, e := newStage(parent)
	if e != nil {
		return zero, e
	}
	defer s.close()
	n, e := create(c, s.file, p, source)
	if e != nil {
		return zero, e
	}
	if e = s.file.Sync(); e != nil {
		return zero, e
	}
	actual, e := s.file.Stat()
	if e != nil {
		return zero, e
	}
	if actual.Size() != n || !os.SameFile(actual, s.fileID) || !s.matches() || !sameParent() {
		return zero, fail("stage or destination identity changed")
	}
	first, e := Verify(c, s.file, n)
	if e != nil {
		return zero, e
	}
	if first.LogicalSHA256 != p.logical || !bytes.Equal(first.Manifest, p.data) {
		return zero, fail("staging manifest changed")
	}
	if e = c.Err(); e != nil {
		return zero, e
	}
	// The platform publication primitive is atomic and no-clobber. Keep the
	// verified file descriptor held; stage/parent substitutions cannot report success.
	if !sameParent() || !s.matches() {
		return zero, fail("stage or destination identity changed")
	}
	if e = s.publishNew(name); e != nil {
		return zero, fmt.Errorf("new destination not published: %w", e)
	}
	committed := false
	defer func() {
		if committed {
			return
		}
		if entryIs(parent, name, s.fileID, false) {
			if cleanupErr := parent.Remove(name); cleanupErr != nil {
				err = errors.Join(err, fmt.Errorf("could not clean up this publication: %w", cleanupErr))
			}
		}
		if _, lookupErr := parent.Lstat(name); !errors.Is(lookupErr, fs.ErrNotExist) {
			err = errors.Join(err, fail("publication uncertain; another entry may remain; inspect the selected directory"))
		}
	}()
	// Confirm the newly published directory entry refers to the original inode,
	// and open under the still-pinned parent. Never open an unrelated destination.
	if !sameParent() || !s.matchesPublished() || !entryIs(parent, name, s.fileID, false) {
		return zero, fail("new destination identity uncertain; inspect the selected directory")
	}
	published, e := parent.Open(name)
	if e != nil {
		return zero, e
	}
	defer published.Close()
	st, e := published.Stat()
	if e != nil {
		return zero, e
	}
	if st.Size() != n || !st.Mode().IsRegular() || !os.SameFile(st, s.fileID) {
		return zero, fail("new destination identity uncertain")
	}
	second, e := Verify(c, published, n)
	if e != nil {
		return zero, e
	}
	if first.Summary != second.Summary || !bytes.Equal(first.Manifest, second.Manifest) {
		return zero, fail("published content differs from verified staging")
	}
	if e = s.syncPublished(); e != nil {
		return zero, fmt.Errorf("new destination durability unconfirmed: %w", e)
	}
	st, e = published.Stat()
	if e != nil {
		return zero, e
	}
	if st.Size() != n || !os.SameFile(st, s.fileID) || !sameParent() || !s.matchesPublished() || !entryIs(parent, name, s.fileID, false) {
		return zero, fail("new destination identity changed")
	}
	if e = c.Err(); e != nil {
		return zero, e
	}
	committed = true
	return second, nil
}
