package project

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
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
