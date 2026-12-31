package main

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/geminert6-art/suite-format/project"
	"io"
	"os"
	"os/signal"
)

func chosen(p string) (*os.File, os.FileInfo, error) {
	before, e := os.Lstat(p)
	if e != nil {
		return nil, nil, e
	}
	if !before.Mode().IsRegular() {
		return nil, nil, fmt.Errorf("select an ordinary regular file, not a link or directory")
	}
	f, e := os.Open(p)
	if e != nil {
		return nil, nil, e
	}
	after, e := f.Stat()
	if e != nil || !after.Mode().IsRegular() || !os.SameFile(before, after) {
		f.Close()
		if e != nil {
			return nil, nil, e
		}
		return nil, nil, fmt.Errorf("selection changed")
	}
	return f, after, nil
}
func pack(a []string) error {
	if len(a) < 3 || (len(a)-3)%3 != 0 {
		return fmt.Errorf("usage: g6project pack MANIFEST.json NEW.g6project [--source UUID SELECTED-FILE]...")
	}
	paths := map[string]string{}
	for i := 3; i < len(a); i += 3 {
		if a[i] != "--source" || a[i+2] == "" {
			return fmt.Errorf("explicit --source UUID SELECTED-FILE required")
		}
		if _, ok := paths[a[i+1]]; ok {
			return fmt.Errorf("duplicate source ID")
		}
		paths[a[i+1]] = a[i+2]
	}
	f, st, e := chosen(a[1])
	if e != nil {
		return e
	}
	if st.Size() > project.MaxManifest {
		f.Close()
		return fmt.Errorf("manifest too large")
	}
	b, e := io.ReadAll(io.LimitReader(f, project.MaxManifest+1))
	ce := f.Close()
	if e != nil {
		return e
	}
	if ce != nil {
		return ce
	}
	need, e := project.PlanSources(b)
	if e != nil {
		return e
	}
	for _, r := range need {
		if _, exists := paths[r.ID]; !exists {
			return fmt.Errorf("select a source for %s", r.ID)
		}
	}
	if len(paths) != len(need) {
		return fmt.Errorf("unused source selection; nothing published")
	}
	c, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	s := func(c context.Context, x project.Resource) (io.ReadCloser, error) {
		if e := c.Err(); e != nil {
			return nil, e
		}
		in, stat, e := chosen(paths[x.ID])
		if e != nil {
			return nil, e
		}
		if stat.Size() != x.Bytes {
			in.Close()
			return nil, fmt.Errorf("selected source size differs for %s", x.ID)
		}
		return in, nil
	}
	out, e := project.WriteNew(c, a[2], b, s)
	if e != nil {
		return e
	}
	return json.NewEncoder(os.Stdout).Encode(out.Summary)
}
