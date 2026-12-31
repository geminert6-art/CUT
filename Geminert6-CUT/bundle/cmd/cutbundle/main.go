package main

import (
	"context"
	"encoding/json"
	"fmt"
	bundle "github.com/geminert6-art/cut/bundle"
	"github.com/geminert6-art/cut/timeline"
	format "github.com/geminert6-art/suite-format/project"
	"os"
	"os/signal"
)

const usage = `CUT project handoff (development CLI, not a player or encoder)
cutbundle inspect SELECTED.g6project
cutbundle import SELECTED.g6project NEW_PRIVATE_WORKSPACE
cutbundle status PRIVATE_WORKSPACE
cutbundle trim PRIVATE_WORKSPACE CLIP_ID START END
cutbundle pack PRIVATE_WORKSPACE APPROVED_NEW.g6project
Use exact rational edit times, e.g. 1/2. Missing declarations persist; no ambient file search.`

func run(c context.Context, a []string) error {
	output := func(v any) error { return json.NewEncoder(os.Stdout).Encode(v) }
	show := func(v format.Catalog) error {
		return output(struct {
			format.Summary
			Manifest json.RawMessage `json:"manifest"`
		}{v.Summary, json.RawMessage(v.Manifest)})
	}
	if len(a) < 2 {
		return fmt.Errorf("%s", usage)
	}
	switch a[0] {
	case "inspect":
		if len(a) != 2 {
			return fmt.Errorf("%s", usage)
		}
		r, e := bundle.Inspect(c, a[1])
		if e != nil {
			return e
		}
		return show(r)
	case "import":
		if len(a) != 3 {
			return fmt.Errorf("%s", usage)
		}
		w, e := bundle.Import(c, a[1], a[2])
		if e != nil {
			return e
		}
		defer w.Close()
		v, e := w.Status(c)
		if e != nil {
			return e
		}
		return output(v)
	case "status", "trim", "pack":
		expected := map[string]int{"status": 2, "trim": 5, "pack": 3}
		if len(a) != expected[a[0]] {
			return fmt.Errorf("%s", usage)
		}
		w, e := bundle.Open(c, a[1])
		if e != nil {
			return e
		}
		defer w.Close()
		if a[0] == "trim" {
			start, e := timeline.ParseTime(a[3])
			if e != nil {
				return e
			}
			stop, e := timeline.ParseTime(a[4])
			if e != nil {
				return e
			}
			if e = w.Apply(func(d *timeline.Document) error { return d.Trim(a[2], start, stop) }); e != nil {
				return e
			}
		}
		if a[0] == "pack" {
			v, e := w.Pack(c, a[2])
			if e != nil {
				return e
			}
			return show(v)
		}
		v, e := w.Status(c)
		if e != nil {
			return e
		}
		return output(v)
	}
	return fmt.Errorf("%s", usage)
}
func main() {
	c, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	if e := run(c, os.Args[1:]); e != nil {
		fmt.Fprintln(os.Stderr, e)
		os.Exit(1)
	}
}
