package main

import (
	"os"
	"path/filepath"
)

// flushVerifiedStagedFile flushes an app-created, already verified media
// staging file. On Windows Go implements Sync via FlushFileBuffers, whose
// handle requires GENERIC_WRITE. os.Open (read-only) cannot satisfy it.
// Open the existing file read/write WITHOUT O_CREATE or O_TRUNC; do not write
// any bytes. Only the verified ordinary private staging inode is flushed.
func flushVerifiedStagedFile(path string, limit int64, expected os.FileInfo) error {
	same := func(i os.FileInfo) bool {
		return i != nil && expected != nil && i.Mode().IsRegular() && expected.Mode().IsRegular() &&
			i.Size() > 0 && i.Size() <= limit && i.Size() == expected.Size() &&
			i.ModTime().Equal(expected.ModTime()) && os.SameFile(i, expected)
	}
	if !filepath.IsAbs(path) || ordinaryDir(filepath.Dir(path)) != nil {
		return mediaError("verified preview staging directory unavailable")
	}
	before, e := os.Lstat(path)
	if e != nil || !same(before) {
		return mediaError("verified preview file identity changed before flush")
	}
	f, e := os.OpenFile(path, os.O_RDWR, 0)
	if e != nil {
		return mediaError("verified preview file cannot be opened for durable flush")
	}
	defer f.Close()
	// A link or replacement between lstat/open cannot redirect the flush:
	// compare both the opened handle and current named ordinary file first.
	check := func() bool {
		i, x := f.Stat()
		n, y := os.Lstat(path)
		return x == nil && y == nil && same(i) && same(n)
	}
	if !check() {
		return mediaError("verified preview file identity changed at flush")
	}
	if e = f.Sync(); e != nil {
		return mediaError("verified preview file durable flush failed")
	}
	if !check() {
		return mediaError("verified preview file identity changed during flush")
	}
	if e = f.Close(); e != nil {
		return mediaError("verified preview file close after flush failed")
	}
	return nil
}
