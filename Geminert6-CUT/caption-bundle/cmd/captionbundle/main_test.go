package main

import (
	"context"
	"encoding/json"
	"github.com/geminert6-art/cut/captions"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func call(t *testing.T, args ...string) []byte {
	t.Helper()
	r, w, e := os.Pipe()
	if e != nil {
		t.Fatal(e)
	}
	old := os.Stdout
	os.Stdout = w
	err := run(context.Background(), args)
	os.Stdout = old
	w.Close()
	b, _ := io.ReadAll(r)
	r.Close()
	if err != nil {
		t.Fatal(err)
	}
	return b
}
func TestCLI(t *testing.T) {
	p := "../../../../Geminert6-Suite-Format-Demo/cut-12s.g6project"
	d := t.TempDir()
	side := filepath.Join(d, "lane.g6caption.json")
	var st map[string]any
	if e := json.Unmarshal(call(t, "inspect", p), &st); e != nil || st["captionState"] != "not-selected" {
		t.Fatal(st, e)
	}
	st = nil
	if e := json.Unmarshal(call(t, "bind", p, "srt", "../../fixtures/lantern.srt", side), &st); e != nil || st["captionState"] != "available" || st["cueCount"] != float64(3) {
		t.Fatal(st, e)
	}
	a := filepath.Join(d, "caption.srt")
	v := filepath.Join(d, "caption.vtt")
	call(t, "export", p, side, "srt", a)
	call(t, "export", p, side, "vtt", v)
	x, _ := os.ReadFile(a)
	y, _ := os.ReadFile(v)
	one, e := captions.ParseSidecar(x, "srt", 12000)
	if e != nil {
		t.Fatal(e)
	}
	two, e := captions.ParseSidecar(y, "vtt", 12000)
	if e != nil || !reflect.DeepEqual(one, two) {
		t.Fatal("CLI differs by format", e)
	}
	if e = run(context.Background(), []string{"export", p, side, "srt", a}); e == nil {
		t.Fatal("overwrote caption export")
	}
}
