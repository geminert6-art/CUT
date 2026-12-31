package main

import (
	"context"
	"encoding/json"
	"fmt"
	c "github.com/geminert6-art/cut/caption-bundle"
	"os"
	"os/signal"
)

const usage = `CUT caption companion (separate from .g6project v1)
captionbundle inspect PROJECT.g6project [SELECTED.g6caption.json]
captionbundle bind PROJECT.g6project json|srt|vtt SELECTED_CAPTION APPROVED_NEW.g6caption.json
captionbundle export PROJECT.g6project SELECTED.g6caption.json json|srt|vtt APPROVED_NEW_CAPTION
No automatic sibling search. Caption companion and rendered subtitles are separate files.`

func run(ctx context.Context, a []string) error {
	emit := func(v any) error { return json.NewEncoder(os.Stdout).Encode(v) }
	if len(a) < 2 {
		return fmt.Errorf("%s", usage)
	}
	switch a[0] {
	case "inspect":
		if len(a) != 2 && len(a) != 3 {
			return fmt.Errorf("%s", usage)
		}
		chosen := ""
		if len(a) == 3 {
			chosen = a[2]
		}
		s, _, e := c.Inspect(ctx, a[1], chosen)
		if e != nil {
			return e
		}
		return emit(s)
	case "bind":
		if len(a) != 5 {
			return fmt.Errorf("%s", usage)
		}
		x, e := c.Bind(ctx, a[1], a[2], a[3])
		if e != nil {
			return e
		}
		if e = c.WriteCompanion(ctx, a[4], x); e != nil {
			return e
		}
		s, _, e := c.Inspect(ctx, a[1], a[4])
		if e != nil {
			return e
		}
		return emit(s)
	case "export":
		if len(a) != 5 {
			return fmt.Errorf("%s", usage)
		}
		return c.Export(ctx, a[1], a[2], a[3], a[4])
	}
	return fmt.Errorf("%s", usage)
}
func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	if e := run(ctx, os.Args[1:]); e != nil {
		fmt.Fprintln(os.Stderr, e)
		os.Exit(1)
	}
}
