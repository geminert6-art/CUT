package main

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"testing"
)

func TestCommands(t *testing.T) {
	for _, op := range []string{"verify", "inspect"} {
		t.Run(op, func(t *testing.T) {
			r, w, e := os.Pipe()
			if e != nil {
				t.Fatal(e)
			}
			original := os.Stdout
			os.Stdout = w
			e = run([]string{op, "../../fixtures/missing.g6project"})
			os.Stdout = original
			w.Close()
			b, _ := io.ReadAll(r)
			r.Close()
			if e != nil {
				t.Fatal(e)
			}
			var v map[string]any
			if e = json.Unmarshal(b, &v); e != nil || v["missing"] != float64(1) || v["embeddedMedia"] != float64(0) {
				t.Fatalf("bad CLI JSON %s: %v", b, e)
			}
			if (v["manifest"] != nil) != (op == "inspect") {
				t.Fatal("incorrect command detail")
			}
		})
	}
	for _, args := range [][]string{{}, {"run", "x"}, {"verify", t.TempDir()}, {"inspect", "../../fixtures/incorrect-file-name"}, {"verify", "../../fixtures/wrong-media-hash.g6project"}, {"verify", filepath.Join(t.TempDir(), "..")}} {
		if e := run(args); e == nil {
			t.Fatal("command should fail", args)
		}
	}
}
