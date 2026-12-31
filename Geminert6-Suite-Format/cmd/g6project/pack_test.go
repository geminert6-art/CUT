package main

import (
	"archive/zip"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPackSelected(t *testing.T) {
	d := t.TempDir()
	f, e := zip.OpenReader("../../fixtures/embedded.g6project")
	if e != nil {
		t.Fatal(e)
	}
	defer f.Close()
	for _, v := range f.File {
		r, e := v.Open()
		if e != nil {
			t.Fatal(e)
		}
		b, e := io.ReadAll(r)
		r.Close()
		if e != nil {
			t.Fatal(e)
		}
		name := "manifest"
		if strings.HasPrefix(v.Name, "media/") {
			name = "movie"
		} else if strings.HasPrefix(v.Name, "docs/") {
			name = "timeline"
		}
		if e = os.WriteFile(filepath.Join(d, name), b, 0600); e != nil {
			t.Fatal(e)
		}
	}
	a := []string{"pack", filepath.Join(d, "manifest"), filepath.Join(d, "new"), "--source", "00000000-0000-4000-8000-000000000003", filepath.Join(d, "timeline"), "--source", "00000000-0000-4000-8000-000000000004", filepath.Join(d, "movie")}
	for _, bad := range [][]string{a[:6], a[:8], append(append([]string{}, a...), "--source", a[4], "unused"), append(append([]string{}, a...), "--source", "bad", "never-open-this")} {
		if e := run(bad); e == nil {
			t.Fatal("invalid selection accepted")
		}
		if _, e := os.Stat(a[2]); !os.IsNotExist(e) {
			t.Fatal("published invalid selection")
		}
	}
	if e = run(a); e != nil {
		t.Fatal(e)
	}
	if e = run(a); e == nil {
		t.Fatal("existing destination overwritten")
	}
	if e = run([]string{"verify", a[2]}); e != nil {
		t.Fatal(e)
	}
	symbolic := filepath.Join(d, "link")
	if e = os.Symlink(a[8], symbolic); e == nil {
		a[2] += ".rejected"
		a[8] = symbolic
		if e = run(a); e == nil {
			t.Fatal("followed symlink rather than explicit ordinary file")
		}
	}
}
