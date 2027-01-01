//go:build windows && amd64 && go1.25

package main

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/geminert6-art/cut/internal/trimtools"
	"github.com/geminert6-art/cut/timeline2"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"time"
)

func startWindowsTrimPilot(args []string) error    { return startWindowsPrivatePilot(args, "trim") }
func startWindowsEffectsPilot(args []string) error { return startWindowsPrivatePilot(args, "effects") }
func startWindowsLinkedPilot(args []string) error  { return startWindowsPrivatePilot(args, "linked") }
func startWindowsStyledLinkedPilot(args []string) error {
	return startWindowsPrivatePilot(args, "styled-linked")
}
func startWindowsPrivatePilot(args []string, mode string) error {
	archive, ff, fp, e := trimtools.Arguments(args)
	if e != nil {
		return e
	}
	openEnvironment := timeline2.OpenWindowsTrimEnvironment
	marker, scope := "CUT qualified Windows trim private collection v1\n", trimtools.Scope
	switch mode {
	case "trim":
	case "effects":
		openEnvironment = timeline2.OpenWindowsEffectsEnvironment
		marker = windowsEffectsRoomMarker
		scope = trimtools.EffectsScope
	case "linked":
		openEnvironment = timeline2.OpenWindowsLinkedEnvironment
		marker = windowsLinkedRoomMarker
		scope = trimtools.LinkedScope
	case "styled-linked":
		openEnvironment = timeline2.OpenWindowsStyledLinkedEnvironment
		marker = windowsStyledLinkedRoomMarker
		scope = trimtools.StyledLinkedScope
	default:
		return errors.New("unknown private pilot")
	}
	env, e := openEnvironment(archive, ff, fp)
	if e != nil {
		return e
	}
	defer env.Close()
	if !strings.EqualFold(filepath.Base(env.System32), "System32") {
		return errors.New("verified Windows system directory required")
	}
	// This is a separate host process. Do not inherit loader PATH, FFREPORT or
	// plugin/environment overrides from the launching shell. No fallback search.
	if e = os.Chdir(env.System32); e != nil {
		return e
	}
	os.Clearenv()
	for k, v := range map[string]string{"SystemRoot": filepath.Dir(env.System32), "windir": filepath.Dir(env.System32), "PATH": env.System32} {
		if e = os.Setenv(k, v); e != nil {
			return e
		}
	}
	t := mediaTools{FFmpeg: env.FFmpeg, FFprobe: env.FFprobe}
	root := env.Root
	env.Root = nil // collection owns and closes this handle
	x, e := initWindowsHighCollection(root, env.Collection, t, env.Fresh, marker)
	if e != nil {
		return e
	}
	x.nativeDirect = &windowsDirectHost{}
	x.trimPilot = mode == "trim"
	x.effectsPilot = mode == "effects"
	x.linkedPilot = mode == "linked"
	x.styledLinkedPilot = mode == "styled-linked"
	defer x.close()
	ui := trimStatic
	switch mode {
	case "effects":
		x.nativeDirect = &windowsEffectsHost{windowsDirectHost: &windowsDirectHost{}}
		ui = effectsRoomStatic
	case "linked":
		x.nativeDirect = &windowsPairedHost{windowsDirectHost: &windowsDirectHost{paired: true}}
		ui = linkedRoomStatic
	case "styled-linked":
		x.nativeDirect = newWindowsStyledLinkedHost()
		ui = styledLinkedStatic
	}
	static, e := ui()
	if e != nil {
		return e
	}
	l, e := net.Listen("tcp4", "127.0.0.1:0")
	if e != nil {
		return e
	}
	defer l.Close()
	app, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	h, e := newHost(nil, nil, t, l.Addr().String(), static)
	if e != nil {
		return e
	}
	h.High = x
	h.trimOnly = true
	h.Stop = stop
	server := &http.Server{Handler: h, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 90 * time.Second, WriteTimeout: 3 * time.Minute, IdleTimeout: 45 * time.Second, MaxHeaderBytes: 8192, BaseContext: func(net.Listener) context.Context { return app }}
	if e = json.NewEncoder(os.Stdout).Encode(map[string]string{"url": h.origin + "/?open=" + h.bootstrap, "origin": h.origin, "scope": scope}); e != nil {
		return e
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		<-app.Done()
		ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		defer cancel()
		if server.Shutdown(ctx) != nil {
			server.Close()
		}
	}()
	e = server.Serve(l)
	stop()
	<-done
	if errors.Is(e, http.ErrServerClosed) {
		return nil
	}
	return e
}
