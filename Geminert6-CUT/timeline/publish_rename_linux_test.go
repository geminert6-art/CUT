//go:build (linux || android) && (amd64 || arm64)

package timeline

import (
	"bytes"
	"os"
	"path/filepath"
	"sync"
	"testing"
)

func newRenameTestStage(t *testing.T, dir string, b []byte) (string, os.FileInfo) {
	t.Helper()
	f, e := os.CreateTemp(dir, ".cut-stage-")
	must(t, e)
	i, e := f.Stat()
	must(t, e)
	_, e = f.Write(b)
	must(t, e)
	must(t, f.Sync())
	must(t, f.Close())
	return f.Name(), i
}
func TestNativeRenameNoReplaceVerified(t *testing.T) {
	td := t.TempDir()
	must(t, os.Chmod(td, 0700))
	dir, i, e := root(td)
	must(t, e)
	j := &Journal{dir: dir, identity: i}
	b := []byte("genuine staged test bytes")
	temp, st := newRenameTestStage(t, dir, b)
	dst := filepath.Join(dir, name(1))
	ok, e := publishRenameGeneration(j, temp, dst, st, b)
	must(t, e)
	if !ok {
		t.Fatal("unverified success")
	}
	actual, e := os.ReadFile(dst)
	must(t, e)
	if !bytes.Equal(actual, b) {
		t.Fatal("published bytes mismatch")
	}
	if _, e = os.Lstat(temp); !os.IsNotExist(e) {
		t.Fatal("source stage not consumed")
	}
	loser, li := newRenameTestStage(t, dir, []byte("other"))
	ok, e = publishRenameGeneration(j, loser, dst, li, []byte("other"))
	if ok || e == nil {
		t.Fatal("existing generation replaced")
	}
	actual, e = os.ReadFile(dst)
	must(t, e)
	if !bytes.Equal(actual, b) {
		t.Fatal("winner changed")
	}
	cleanupRenameGeneration(j, loser, li)
	linked := filepath.Join(dir, name(2))
	must(t, os.Symlink(dst, linked))
	loser, li = newRenameTestStage(t, dir, b)
	ok, e = publishRenameGeneration(j, loser, linked, li, b)
	if ok || e == nil {
		t.Fatal("symlink replaced")
	}
	if p, e := os.Readlink(linked); e != nil || p != dst {
		t.Fatal("existing symlink changed")
	}
	cleanupRenameGeneration(j, loser, li)
	blocked := filepath.Join(dir, name(3))
	must(t, os.Mkdir(blocked, 0700))
	loser, li = newRenameTestStage(t, dir, b)
	ok, e = publishRenameGeneration(j, loser, blocked, li, b)
	if ok || e == nil {
		t.Fatal("directory replaced")
	}
	if q, e := os.Lstat(blocked); e != nil || !q.IsDir() {
		t.Fatal("directory changed")
	}
	cleanupRenameGeneration(j, loser, li)
	replaced, ri := newRenameTestStage(t, dir, b)
	must(t, os.Rename(replaced, replaced+".old"))
	must(t, os.WriteFile(replaced, b, 0600))
	target := filepath.Join(dir, name(4))
	ok, e = publishRenameGeneration(j, replaced, target, ri, b)
	if ok || e == nil {
		t.Fatal("substituted stage accepted")
	}
	cleanupRenameGeneration(j, replaced, ri)
	if _, e = os.Lstat(replaced); e != nil {
		t.Fatal("cleanup removed different inode")
	}
	if _, e = os.Lstat(target); !os.IsNotExist(e) {
		t.Fatal("substituted stage published")
	}
	mutated, mi := newRenameTestStage(t, dir, b)
	must(t, os.WriteFile(mutated, []byte("mutated"), 0600))
	ok, e = publishRenameGeneration(j, mutated, target, mi, b)
	if ok || e == nil {
		t.Fatal("mutated bytes accepted")
	}
	cleanupRenameGeneration(j, mutated, mi)
	a, ai := newRenameTestStage(t, dir, []byte("a"))
	c, ci := newRenameTestStage(t, dir, []byte("c"))
	type result struct {
		ok  bool
		err error
	}
	ch := make(chan result, 2)
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		o, e := publishRenameGeneration(j, a, target, ai, []byte("a"))
		ch <- result{o, e}
	}()
	go func() {
		defer wg.Done()
		o, e := publishRenameGeneration(j, c, target, ci, []byte("c"))
		ch <- result{o, e}
	}()
	wg.Wait()
	close(ch)
	wins := 0
	for r := range ch {
		if r.ok {
			if r.err != nil {
				t.Fatal(r.err)
			}
			wins++
		} else if r.err == nil {
			t.Fatal("missing collision error")
		}
	}
	if wins != 1 {
		t.Fatalf("atomic race winners=%d", wins)
	}
	actual, e = os.ReadFile(target)
	must(t, e)
	if !bytes.Equal(actual, []byte("a")) && !bytes.Equal(actual, []byte("c")) {
		t.Fatal("race winner corrupted")
	}
	cleanupRenameGeneration(j, a, ai)
	cleanupRenameGeneration(j, c, ci)
}
