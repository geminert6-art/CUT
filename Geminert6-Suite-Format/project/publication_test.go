package project

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// A Source callback runs in the caller's process. These benign substitution
// cases simulate accidental/malicious local changes during that callback;
// correctly verified bytes must never authorize a different pathname.
func TestWriteNewStageSubstitution(t *testing.T) {
	for _, kind := range []string{"payload", "directory", "symlink"} {
		t.Run(kind, func(t *testing.T) {
			meta, files := contents(t, fixture(t, "embedded"))
			td := t.TempDir()
			target := filepath.Join(td, "new.g6project")
			var foreign, renamed string
			var did bool
			src := func(c context.Context, x Resource) (io.ReadCloser, error) {
				if !did {
					entries, e := os.ReadDir(td)
					if e != nil {
						t.Fatal(e)
					}
					base := ""
					for _, v := range entries {
						if strings.HasPrefix(v.Name(), stagePrefix) {
							base = filepath.Join(td, v.Name())
							if !v.IsDir() {
								t.Fatal("not a private staging directory")
							}
						}
					}
					if base == "" {
						t.Fatal("missing private staging directory")
					}
					switch kind {
					case "payload":
						foreign = filepath.Join(base, stageLeaf)
						renamed = foreign + ".moved"
						if e = os.Rename(foreign, renamed); e != nil {
							t.Skipf("OS prevents rename of active staged handle: %v", e)
						}
						if e = os.WriteFile(foreign, []byte("unrelated caller-owned bytes"), 0600); e != nil {
							t.Fatal(e)
						}
					case "directory":
						renamed = base + ".moved"
						if e = os.Rename(base, renamed); e != nil {
							t.Skipf("OS prevents rename of active staged directory: %v", e)
						}
						if e = os.Mkdir(base, 0700); e != nil {
							t.Fatal(e)
						}
						foreign = filepath.Join(base, stageLeaf)
						if e = os.WriteFile(foreign, []byte("unrelated caller-owned bytes"), 0600); e != nil {
							t.Fatal(e)
						}
					case "symlink":
						foreign = filepath.Join(base, stageLeaf)
						renamed = foreign + ".moved"
						if e = os.Rename(foreign, renamed); e != nil {
							t.Skipf("OS prevents rename of active file: %v", e)
						}
						// A plain unrelated data file must not be read or removed via a replacement.
						outside := filepath.Join(td, "unrelated")
						if e = os.WriteFile(outside, []byte("unrelated caller-owned bytes"), 0600); e != nil {
							t.Fatal(e)
						}
						if e = os.Symlink(outside, foreign); e != nil {
							t.Skipf("symbolic links unavailable: %v", e)
						}
					}
					did = true
				}
				return source(files)(c, x)
			}
			got, e := WriteNew(ctx, target, meta, src)
			if e == nil || got.LogicalSHA256 != "" {
				t.Fatalf("false publication: %+v, %v", got, e)
			}
			if _, e = os.Lstat(target); !os.IsNotExist(e) {
				t.Fatal("unexpected destination publication")
			}
			b, e := os.ReadFile(foreign)
			if e != nil || string(b) != "unrelated caller-owned bytes" {
				t.Fatalf("cleanup removed or changed foreign entry: %v", e)
			}
			if _, e = os.Lstat(renamed); e != nil {
				t.Fatalf("must not search for renamed stage: %v", e)
			}
			if kind == "symlink" {
				if st, e := os.Lstat(foreign); e != nil || st.Mode()&os.ModeSymlink == 0 {
					t.Fatal("cleanup replaced symbolic link")
				}
			}
		})
	}
}
func TestWriteNewParentReplacement(t *testing.T) {
	meta, files := contents(t, fixture(t, "embedded"))
	td := t.TempDir()
	parent := filepath.Join(td, "selected")
	if e := os.Mkdir(parent, 0700); e != nil {
		t.Fatal(e)
	}
	moved := parent + ".moved"
	target := filepath.Join(parent, "new.g6project")
	var did bool
	src := func(c context.Context, x Resource) (io.ReadCloser, error) {
		if !did {
			if e := os.Rename(parent, moved); e != nil {
				t.Skipf("OS prevents rename of active destination directory: %v", e)
			}
			if e := os.Mkdir(parent, 0700); e != nil {
				t.Fatal(e)
			}
			if e := os.WriteFile(target, []byte("unrelated existing file"), 0600); e != nil {
				t.Fatal(e)
			}
			did = true
		}
		return source(files)(c, x)
	}
	if _, e := WriteNew(ctx, target, meta, src); e == nil {
		t.Fatal("returned success for replaced destination directory")
	}
	if string(read(t, target)) != "unrelated existing file" {
		t.Fatal("replacement destination changed")
	}
	if _, e := os.Lstat(filepath.Join(moved, filepath.Base(target))); !os.IsNotExist(e) {
		t.Fatal("published in a moved directory")
	}
}
func TestWriteNewDestinationAppears(t *testing.T) {
	meta, files := contents(t, fixture(t, "embedded"))
	td := t.TempDir()
	target := filepath.Join(td, "new.g6project")
	var did bool
	src := func(c context.Context, x Resource) (io.ReadCloser, error) {
		if !did {
			did = true
			if e := os.WriteFile(target, []byte("a distinct file"), 0600); e != nil {
				t.Fatal(e)
			}
		}
		return source(files)(c, x)
	}
	if _, e := WriteNew(ctx, target, meta, src); e == nil {
		t.Fatal("replaced destination")
	}
	if string(read(t, target)) != "a distinct file" {
		t.Fatal("foreign destination changed")
	}
	items, e := os.ReadDir(td)
	if e != nil || len(items) != 1 {
		t.Fatalf("owned staging not cleaned: %v, %v", items, e)
	}
}

func TestWriteNewConcurrentNoClobber(t *testing.T) {
	meta, files := contents(t, fixture(t, "embedded"))
	td := t.TempDir()
	target := filepath.Join(td, "new.g6project")
	// Both transactions must reach their source callbacks before publication.
	// Neither may silently overwrite the other. The losing private stage must
	// be cleaned, and only the verified winning ordinary file may remain.
	ready := make(chan struct{}, 2)
	release := make(chan struct{})
	released := false
	defer func() {
		if !released {
			close(release)
		}
	}()
	type outcome struct {
		catalog Catalog
		err     error
	}
	done := make(chan outcome, 2)
	for i := 0; i < 2; i++ {
		go func() {
			started := false
			src := func(c context.Context, r Resource) (io.ReadCloser, error) {
				if !started {
					started = true
					ready <- struct{}{}
					<-release
				}
				return source(files)(c, r)
			}
			out, err := WriteNew(ctx, target, meta, src)
			done <- outcome{out, err}
		}()
	}
	deadline := time.After(15 * time.Second)
	for i := 0; i < 2; i++ {
		select {
		case <-ready:
		case out := <-done:
			t.Fatalf("publisher exited early: %v", out.err)
		case <-deadline:
			t.Fatal("publisher callback timeout")
		}
	}
	close(release)
	released = true
	success := 0
	var winner Catalog
	for i := 0; i < 2; i++ {
		var out outcome
		select {
		case out = <-done:
		case <-deadline:
			t.Fatal("publisher outcome timeout")
		}
		if out.err == nil {
			success++
			winner = out.catalog
		} else if out.catalog.LogicalSHA256 != "" {
			t.Fatal("failed publisher reported an authenticated result")
		}
	}
	if success != 1 {
		t.Fatalf("expected exactly one publication; got %d", success)
	}
	f, err := os.Open(target)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		t.Fatal(err)
	}
	got, err := Verify(ctx, f, st.Size())
	if err != nil || winner.LogicalSHA256 == "" || winner.LogicalSHA256 != got.LogicalSHA256 {
		t.Fatalf("winning package could not be independently verified: %v", err)
	}
	items, err := os.ReadDir(td)
	if err != nil || len(items) != 1 || items[0].Name() != filepath.Base(target) {
		t.Fatalf("unexpected private publication leftovers: %v, %v", items, err)
	}
}
