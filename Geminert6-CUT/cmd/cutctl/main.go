package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"github.com/geminert6-art/cut/timeline"
	"io"
	"os"
	"strconv"
)

const usage = `cutctl: private CUT timeline reference CLI (not a player or exporter)
  fixture [ntsc]
  validate DOCUMENT
  plan DOCUMENT
  init NEW_JOURNAL DOCUMENT
  head JOURNAL       # complete local snapshot
  document JOURNAL   # canonical editable document only
  trim JOURNAL CLIP START END
  split JOURNAL CLIP AT NEW_CLIP_ID
  reorder JOURNAL CLIP ZERO_BASED_INDEX
  audio JOURNAL CLIP true|false GAIN_MILLI_DB
  voiceover JOURNAL ASSET START END AT true|false GAIN_MILLI_DB
  clear-voiceover JOURNAL
  undo JOURNAL
  redo JOURNAL
Times: exact seconds as numerator/denominator, e.g. 1001/30000.`

func emit(v any) error { return json.NewEncoder(os.Stdout).Encode(v) }
func load(path string) (timeline.Document, error) {
	f, e := os.Open(path)
	if e != nil {
		return timeline.Document{}, e
	}
	defer f.Close()
	i, e := f.Stat()
	if e != nil || !i.Mode().IsRegular() || i.Size() > timeline.MaxDocument {
		return timeline.Document{}, errors.New("expected bounded ordinary document")
	}
	b, e := io.ReadAll(io.LimitReader(f, timeline.MaxDocument+1))
	if e != nil {
		return timeline.Document{}, e
	}
	return timeline.Parse(b)
}
func run(a []string) error {
	if len(a) == 0 {
		return errors.New(usage)
	}
	cmd := a[0]
	a = a[1:]
	want := func(n int) error {
		if len(a) != n {
			return errors.New(usage)
		}
		return nil
	}
	switch cmd {
	case "fixture":
		var d timeline.Document
		if len(a) == 0 {
			d = timeline.AcceptanceFixture()
		} else if len(a) == 1 && a[0] == "ntsc" {
			d = timeline.FractionalFixture()
		} else {
			return errors.New(usage)
		}
		b, e := d.Bytes()
		if e == nil {
			_, e = fmt.Println(string(b))
		}
		return e
	case "validate", "plan":
		if e := want(1); e != nil {
			return e
		}
		d, e := load(a[0])
		if e != nil {
			return e
		}
		if cmd == "validate" {
			return emit(map[string]any{"valid": true, "profile": d.Profile, "clips": len(d.Clips)})
		}
		p, e := d.Plan()
		if e != nil {
			return e
		}
		return emit(p)
	case "init":
		if e := want(2); e != nil {
			return e
		}
		d, e := load(a[1])
		if e != nil {
			return e
		}
		j, e := timeline.Init(a[0], "", d)
		if e != nil {
			return e
		}
		return emit(j.Head())
	}
	if len(a) < 1 {
		return errors.New(usage)
	}
	expected, ok := map[string]int{"head": 1, "document": 1, "trim": 4, "split": 4, "reorder": 3, "audio": 4, "undo": 1, "redo": 1, "voiceover": 7, "clear-voiceover": 1}[cmd]
	if !ok || len(a) != expected {
		return errors.New(usage)
	}
	j, e := timeline.Open(a[0])
	if e != nil {
		return e
	}
	switch cmd {
	case "head":
		return emit(j.Head())
	case "document":
		fmt.Println(string(j.Head().Timeline))
		return nil
	case "trim":
		x, err := timeline.ParseTime(a[2])
		if err != nil {
			return err
		}
		y, err := timeline.ParseTime(a[3])
		if err != nil {
			return err
		}
		e = j.Apply(func(d *timeline.Document) error { return d.Trim(a[1], x, y) })
	case "split":
		x, err := timeline.ParseTime(a[2])
		if err != nil {
			return err
		}
		e = j.Apply(func(d *timeline.Document) error { return d.Split(a[1], x, a[3]) })
	case "reorder":
		i, err := strconv.Atoi(a[2])
		if err != nil {
			return err
		}
		e = j.Apply(func(d *timeline.Document) error { return d.Reorder(a[1], i) })
	case "audio":
		m, err := strictBool(a[2])
		if err != nil {
			return err
		}
		g, err := strconv.Atoi(a[3])
		if err != nil {
			return err
		}
		e = j.Apply(func(d *timeline.Document) error { return d.Audio(a[1], m, g) })
	case "voiceover":
		x, err := timeline.ParseTime(a[2])
		if err != nil {
			return err
		}
		y, err := timeline.ParseTime(a[3])
		if err != nil {
			return err
		}
		at, err := timeline.ParseTime(a[4])
		if err != nil {
			return err
		}
		m, err := strictBool(a[5])
		if err != nil {
			return err
		}
		g, err := strconv.Atoi(a[6])
		if err != nil {
			return err
		}
		e = j.Apply(func(d *timeline.Document) error {
			return d.SetVoiceover(&timeline.Voiceover{AssetID: a[1], Start: x, End: y, At: at, Muted: m, GainMilliDB: g})
		})
	case "clear-voiceover":
		e = j.Apply(func(d *timeline.Document) error { return d.SetVoiceover(nil) })
	case "undo":
		e = j.Undo()
	case "redo":
		e = j.Redo()
	}
	if e != nil {
		return e
	}
	return emit(j.Head())
}
func strictBool(v string) (bool, error) {
	switch v {
	case "true":
		return true, nil
	case "false":
		return false, nil
	default:
		return false, errors.New("use true or false")
	}
}
func main() {
	if e := run(os.Args[1:]); e != nil {
		fmt.Fprintln(os.Stderr, e)
		os.Exit(1)
	}
}
