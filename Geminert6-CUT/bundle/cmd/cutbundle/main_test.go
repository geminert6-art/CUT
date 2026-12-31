package main

import (
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"testing"
)

func call(t *testing.T, a ...string) map[string]any {
	t.Helper()
	r, w, e := os.Pipe()
	if e != nil {
		t.Fatal(e)
	}
	old := os.Stdout
	os.Stdout = w
	e = run(context.Background(), a)
	os.Stdout = old
	w.Close()
	b, _ := io.ReadAll(r)
	r.Close()
	if e != nil {
		t.Fatal(e)
	}
	var out map[string]any
	if e = json.Unmarshal(b, &out); e != nil {
		t.Fatal(e)
	}
	return out
}
func TestCLI(t *testing.T) {
	root := t.TempDir()
	p := "../../../../Geminert6-Suite-Format-Demo/cut-12s-missing-c.g6project"
	initial := call(t, "inspect", p)
	work := filepath.Join(root, "copy")
	st := call(t, "import", p, work)
	if st["revisionId"] != initial["revisionId"] || st["fullExportBlocked"] != true {
		t.Fatal(st)
	}
	st = call(t, "trim", work, "00000000-0000-4000-8000-000000000101", "1/1", "3/1")
	out := filepath.Join(root, "out.g6project")
	got := call(t, "pack", work, out)
	if got["revisionId"] != st["revisionId"] || got["revisionId"] == initial["revisionId"] || got["missing"] != float64(1) {
		t.Fatal(got)
	}
	if call(t, "status", work)["revisionId"] != got["revisionId"] {
		t.Fatal("status differs")
	}
	if run(context.Background(), []string{"pack", work, out}) == nil {
		t.Fatal("existing output accepted")
	}
}
