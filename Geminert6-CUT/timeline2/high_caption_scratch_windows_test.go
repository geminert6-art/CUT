//go:build windows && (amd64 || arm64) && go1.25

package timeline2

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestWindowsCaptionScratchProtectedLeases(t *testing.T) {
	ctx := context.Background()
	base, e := MakeWindowsHighQualificationParent(t.TempDir())
	if e != nil {
		t.Fatal(e)
	}
	root, e := OpenWindowsHighStorage(base)
	if e != nil {
		t.Fatal(e)
	}
	defer root.Close()
	jobs, e := root.CreateChild("jobs")
	if e != nil {
		t.Fatal(e)
	}
	defer jobs.Close()
	font := bytes.Repeat([]byte{34}, int(windowsCaptionFontBytes))
	text := []byte("private synthetic caption %{not expanded}")
	clear := func() {
		t.Helper()
		ls, e := jobs.MediaStages(8)
		if e != nil || len(ls) != 0 {
			t.Fatal("caption scratch leaked", ls, e)
		}
	}
	for _, name := range []string{"face.ttf", "line.txt"} {
		if x, e := jobs.BeginDerivativeStage(name, 1); e == nil {
			if x != nil {
				x.Abort()
			}
			t.Fatal("caption scratch exposed as derivative")
		}
		if f, _, e := jobs.OpenRegular(name, 4096); e == nil {
			f.Close()
			t.Fatal("scratch name accepted outside protected stage")
		}
	}
	count := 0
	check := func(dir, frel, trel string) error {
		count++
		if dir != jobs.path || frel == trel {
			t.Fatal("caption generated scope differs")
		}
		for _, p := range []struct {
			rel, name string
			data      []byte
		}{{frel, "face.ttf", font}, {trel, "line.txt", text}} {
			path := filepath.Join(dir, filepath.FromSlash(p.rel))
			if filepath.Base(path) != p.name || filepath.Dir(filepath.Dir(path)) != jobs.path {
				t.Fatal("unsafe generated scratch path", p.name)
			}
			b, e := os.ReadFile(path)
			if e != nil || !bytes.Equal(b, p.data) {
				t.Fatal("held scratch bytes differ", e)
			}
			if f, e := os.OpenFile(path, os.O_WRONLY, 0600); e == nil {
				f.Close()
				t.Fatal("sealed caption admitted writer")
			}
			if e = os.Rename(path, path+".rename"); e == nil {
				t.Fatal("held caption admitted rename")
			}
		}
		return nil
	}
	if e = jobs.WithWindowsCaptionFiles(ctx, font, text, check); e != nil || count != 1 {
		t.Fatal("protected scratch", e, count)
	}
	clear()
	refused := errors.New("fixture callback refuses")
	if e = jobs.WithWindowsCaptionFiles(ctx, font, text, func(dir, f, l string) error {
		if e := check(dir, f, l); e != nil {
			return e
		}
		return refused
	}); !errors.Is(e, refused) {
		t.Fatal("callback refusal lost", e)
	}
	clear()
	c, cancel := context.WithCancel(ctx)
	if e = jobs.WithWindowsCaptionFiles(c, font, text, func(dir, f, l string) error {
		if e := check(dir, f, l); e != nil {
			return e
		}
		cancel()
		return nil
	}); e == nil {
		t.Fatal("cancelled caption scratch accepted")
	}
	clear()
	for _, bad := range [][]byte{nil, make([]byte, windowsCaptionLineBytes+1), {0}} {
		if e = jobs.WithWindowsCaptionFiles(ctx, font, bad, func(string, string, string) error { t.Fatal("invalid scratch invoked callback"); return nil }); e == nil {
			t.Fatal("invalid scratch accepted")
		}
		clear()
	}
	// Exact typed scratch orphan recovery, never recursive TEMP deletion.
	s, e := jobs.newMediaStage("line.txt", "", int64(len(text)))
	if e != nil {
		t.Fatal(e)
	}
	if _, e = s.Write(text); e != nil {
		t.Fatal(e)
	}
	if _, e = s.Seal(ctx); e != nil {
		t.Fatal(e)
	}
	id := s.StageID()
	if e = s.stage.Close(); e != nil {
		t.Fatal(e)
	}
	if e = jobs.RecoverMediaStage(id); e != nil {
		t.Fatal("known caption orphan recovery", e)
	}
	clear()
}
