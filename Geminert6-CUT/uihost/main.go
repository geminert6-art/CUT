package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"reflect"
	"syscall"
	"time"

	"github.com/geminert6-art/cut/internal/trimtools"
	"github.com/geminert6-art/cut/timeline"
)

func copyLocalFixture(src, dst string) error {
	f, i, e := openOrdinary(src, maxUpload)
	if e != nil {
		return e
	}
	defer f.Close()
	o, e := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if e != nil {
		return e
	}
	defer o.Close()
	n, e := io.Copy(o, io.LimitReader(f, maxUpload+1))
	if e != nil || n != i.Size() || n > maxUpload {
		return errors.New("fixture copy failed")
	}
	if e = o.Sync(); e != nil {
		return e
	}
	return o.Close()
}
func seedFixture(ctx context.Context, t mediaTools, p *project, dir string) error {
	source := timeline.AcceptanceFixture()
	records := []receipt{}
	stages := []string{}
	defer func() {
		for _, s := range stages {
			_ = os.RemoveAll(s)
		}
	}()
	for i, s := range source.Sources {
		file := filepath.Join(dir, string(rune('A'+i))+".mov")
		sha, _, e := hashFile(file, maxUpload)
		if e != nil || sha != knownFixtureHashes[i] {
			return mediaError("demo requires exact previously verified original A/B/C fixtures")
		}
		stage, e := os.MkdirTemp(p.assetsDir(), ".fixture-")
		if e != nil {
			return e
		}
		stages = append(stages, stage)
		if e = copyLocalFixture(file, filepath.Join(stage, "original.media")); e != nil {
			return e
		}
		r, e := t.prepare(ctx, stage, s.AssetID, []string{"A · blue slate", "B · green slate", "C · amber slate"}[i])
		if e != nil {
			return e
		}
		if !reflect.DeepEqual(r.Source, s) {
			return mediaError("demo source decoder differs from verified document")
		}
		records = append(records, r)
	}
	for i, r := range records {
		if _, e := p.publishAsset(stages[i], r); e != nil {
			return e
		}
	}
	before := p.J.Head().Sequence
	e := p.J.Apply(func(d *timeline.Document) error { *d = source; return nil })
	p.after(before, "edit")
	return e
}
func startup() error {
	if len(os.Args) > 1 && os.Args[1] == "--windows-trim-pilot" {
		return startWindowsTrimPilot(os.Args[2:])
	}
	if len(os.Args) > 1 && os.Args[1] == "--windows-effects-pilot" {
		return startWindowsEffectsPilot(os.Args[2:])
	}
	if len(os.Args) > 1 && os.Args[1] == "--windows-linked-pilot" {
		return startWindowsLinkedPilot(os.Args[2:])
	}
	if len(os.Args) > 1 && os.Args[1] == "--windows-styled-linked-pilot" {
		return startWindowsStyledLinkedPilot(os.Args[2:])
	}
	workspace := flag.String("workspace", "", "new/existing CUT app-private project collection")
	ui := flag.String("ui-dir", "ui", "explicit installed local UI source directory")
	fixtureDir := flag.String("fixture-dir", "", "optional exact demo A.mov/B.mov/C.mov (fresh workspace only)")
	port := flag.Int("port", 0, "IPv4 loopback port; zero chooses ephemeral")
	ffmpeg := flag.String("ffmpeg", "", "explicit local FFmpeg executable (otherwise installed PATH)")
	ffprobe := flag.String("ffprobe", "", "explicit local ffprobe executable (otherwise installed PATH)")
	highDev := flag.Bool("high-profile-dev", false, "Opt-in separate experimental high-profile editor")
	flag.Parse()
	if *workspace == "" || *port < 0 || *port > 65535 || flag.NArg() != 0 {
		return errors.New("use --workspace NEW_OR_EXISTING_DIR [--ui-dir ui] [--fixture-dir verified-demo] [--port 0]")
	}
	static, e := loadStatic(*ui)
	if e != nil {
		return fmt.Errorf("UI unavailable: %w", e)
	}
	app, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	initCtx, done := context.WithTimeout(app, 2*time.Minute)
	defer done()
	tools, e := newMediaTools(initCtx, *ffmpeg, *ffprobe)
	if e != nil {
		return e
	}
	st, fresh, e := openStore(*workspace)
	if e != nil {
		return e
	}
	defer st.close()
	var p *project
	if fresh && *fixtureDir != "" {
		p, e = st.create("CUT · alignment study")
		if e == nil {
			e = seedFixture(initCtx, tools, p, *fixtureDir)
		}
	} else {
		p, e = st.active()
	}
	if e != nil {
		return e
	}
	if e = st.selectProject(p); e != nil {
		return e
	}
	done()
	listener, e := net.Listen("tcp4", fmt.Sprintf("127.0.0.1:%d", *port))
	if e != nil {
		return e
	}
	defer listener.Close()
	h, e := newHost(st, p, tools, listener.Addr().String(), static)
	if e != nil {
		return e
	}
	if *highDev {
		h.High, e = newHighWorkspace(filepath.Join(st.Root, "high-profile"), tools)
		if e != nil {
			return e
		}
	}
	h.Stop = cancel
	defer h.close()
	server := &http.Server{Handler: h, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 2 * time.Minute, WriteTimeout: 12 * time.Minute, IdleTimeout: 45 * time.Second, MaxHeaderBytes: 8192, BaseContext: func(net.Listener) context.Context { return app }}
	ready := map[string]string{"url": h.origin + "/?open=" + h.bootstrap, "origin": h.origin, "scope": "authenticated local CUT development editor"}
	if e = json.NewEncoder(os.Stdout).Encode(ready); e != nil {
		return e
	}
	shutdownDone := make(chan struct{})
	go func() {
		defer close(shutdownDone)
		<-app.Done()
		ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		defer cancel()
		if server.Shutdown(ctx) != nil {
			_ = server.Close()
		}
	}()
	e = server.Serve(listener)
	cancel()
	<-shutdownDone
	if errors.Is(e, http.ErrServerClosed) {
		return nil
	}
	return e
}
func main() {
	if e := startup(); e != nil {
		if len(os.Args) > 1 {
			scope := ""
			switch os.Args[1] {
			case "--windows-trim-pilot":
				scope = trimtools.Scope
			case "--windows-effects-pilot":
				scope = trimtools.EffectsScope
			case "--windows-linked-pilot":
				scope = trimtools.LinkedScope
			case "--windows-styled-linked-pilot":
				scope = trimtools.StyledLinkedScope
			}
			if scope != "" {
				_ = json.NewEncoder(os.Stdout).Encode(map[string]string{"scope": scope, "problem": trimtools.Problem(e)})
			}
		}
		fmt.Fprintln(os.Stderr, e)
		os.Exit(1)
	}
}
