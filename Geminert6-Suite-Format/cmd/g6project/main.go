// g6project verifies or inspects only the bundle explicitly named by its user.
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/geminert6-art/suite-format/project"
	"os"
	"os/signal"
)

func run(args []string) error {
	if len(args) > 0 && args[0] == "pack" {
		return pack(args)
	}
	if len(args) != 2 || (args[0] != "verify" && args[0] != "inspect") {
		return fmt.Errorf("usage: g6project {verify|inspect} SELECTED.g6project")
	}
	f, e := os.Open(args[1])
	if e != nil {
		return e
	}
	defer f.Close()
	st, e := f.Stat()
	if e != nil {
		return e
	}
	if !st.Mode().IsRegular() {
		return fmt.Errorf("select a regular file")
	}
	c, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	r, e := project.Verify(c, f, st.Size())
	if e != nil {
		return e
	}
	enc := json.NewEncoder(os.Stdout)
	if args[0] == "inspect" {
		return enc.Encode(struct {
			project.Summary
			Manifest json.RawMessage `json:"manifest"`
		}{r.Summary, json.RawMessage(r.Manifest)})
	}
	return enc.Encode(r.Summary)
}
func main() {
	if e := run(os.Args[1:]); e != nil {
		fmt.Fprintln(os.Stderr, e)
		os.Exit(1)
	}
}
