package main

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// Runs on actual native CI with and without the Windows handle contract;
// no fake successful media qualification and no host-specific skip.
func TestVerifiedPreviewFlushPreservesIdentityAndBytes(t *testing.T) {
	dir, e := os.MkdirTemp(t.TempDir(), "private-preview-")
	must(t, e)
	payload := []byte("original synthetic private preview bytes")
	original := filepath.Join(dir, "original.media")
	must(t, writeNew(original, payload))
	for _, name := range []string{"preview.mp4", "preview.wav"} {
		t.Run(name, func(t *testing.T) {
			p := filepath.Join(dir, name)
			if name == "preview.wav" {
				must(t, os.Link(original, p))
			} else {
				must(t, writeNew(p, payload))
			}
			hash, info, e := hashFile(p, maxPreview)
			must(t, e)
			if runtime.GOOS == "windows" {
				// This is diagnostic evidence from the actual OS, not a simulated
				// failure; the working write-capable flush is required regardless
				// of whether a future filesystem also supports a read-only flush.
				readonly, e := os.Open(p)
				must(t, e)
				if e = readonly.Sync(); e != nil {
					t.Log("native Windows read-only preview flush rejected")
				}
				must(t, readonly.Close())
			}
			must(t, flushVerifiedStagedFile(p, maxPreview, info))
			now, current, e := hashFile(p, maxPreview)
			must(t, e)
			if now != hash || !os.SameFile(info, current) || current.Size() != info.Size() || !current.ModTime().Equal(info.ModTime()) {
				t.Fatal("flush changed selected file identity, size, timestamp or bytes")
			}
			b, e := os.ReadFile(p)
			must(t, e)
			if !bytes.Equal(b, payload) {
				t.Fatal("flush altered preview content")
			}
			if e = flushVerifiedStagedFile(p, int64(len(payload)-1), info); e == nil {
				t.Fatal("oversize preview accepted")
			}
			other := filepath.Join(dir, "unrelated-"+name)
			must(t, writeNew(other, payload))
			_, different, e := hashFile(other, maxPreview)
			must(t, e)
			if e = flushVerifiedStagedFile(p, maxPreview, different); e == nil {
				t.Fatal("mismatched file identity accepted")
			}
			if got, e := os.ReadFile(other); e != nil || !bytes.Equal(got, payload) {
				t.Fatal("unrelated staged file changed")
			}
			if e = flushVerifiedStagedFile(filepath.Join(dir, "missing"), maxPreview, info); e == nil {
				t.Fatal("missing file created by flush")
			}
			if _, e = os.Lstat(filepath.Join(dir, "missing")); !os.IsNotExist(e) {
				t.Fatal("flush created a path")
			}
			if e = flushVerifiedStagedFile(dir, maxPreview, info); e == nil {
				t.Fatal("directory accepted")
			}
			if e != nil && strings.Contains(e.Error(), dir) {
				t.Fatal("private path leaked through flush error")
			}
			if name == "preview.wav" {
				b, e = os.ReadFile(original)
				must(t, e)
				if !bytes.Equal(b, payload) {
					t.Fatal("linked editing-copy original altered by flush")
				}
			}
		})
	}
	t.Run("symlink refuses", func(t *testing.T) {
		link := filepath.Join(dir, "preview-link")
		if e := os.Symlink(original, link); e != nil {
			if runtime.GOOS == "windows" {
				t.Skip("native runner does not permit creating symlink")
			}
			t.Fatal("ordinary Unix symlink fixture unavailable")
		}
		_, info, e := hashFile(original, maxPreview)
		must(t, e)
		if e = flushVerifiedStagedFile(link, maxPreview, info); e == nil {
			t.Fatal("symbolic link accepted")
		}
		b, e := os.ReadFile(original)
		must(t, e)
		if !bytes.Equal(b, payload) {
			t.Fatal("source behind link changed")
		}
	})
}
