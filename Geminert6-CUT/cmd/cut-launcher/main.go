// CUT desktop launcher starts the separately built local editor and opens
// its one-use loopback address. No cloud service or browser account needed.
package main

import (
	"bufio"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"github.com/geminert6-art/cut/internal/trimtools"
	"io"
	"net/url"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"
)

type trimReady struct {
	Scope   string `json:"scope"`
	Problem string `json:"problem"`
}

type ready struct {
	URL    string `json:"url"`
	Origin string `json:"origin"`
	Scope  string `json:"scope"`
}

func readyURL(line []byte) (string, error) {
	var r ready
	if len(line) > 4096 || json.Unmarshal(line, &r) != nil {
		return "", errors.New("editor did not return a valid startup address")
	}
	u, e := url.Parse(r.URL)
	if e != nil || u.Scheme != "http" || u.Hostname() != "127.0.0.1" || u.User != nil || u.Path != "/" || u.Fragment != "" || r.Origin != "http://"+u.Host {
		return "", errors.New("editor did not return a local address")
	}
	port, e := strconv.Atoi(u.Port())
	if e != nil || port < 1 || port > 65535 {
		return "", errors.New("invalid editor port")
	}
	q, e := url.ParseQuery(u.RawQuery)
	if e != nil || len(q) != 1 || len(q["open"]) != 1 {
		return "", errors.New("invalid editor startup receipt")
	}
	b, e := base64.RawURLEncoding.DecodeString(q["open"][0])
	if e != nil || len(b) != 32 {
		return "", errors.New("invalid startup receipt")
	}
	return u.String(), nil
}
func installedPaths() (string, string, error) {
	p, e := os.Executable()
	if e != nil {
		return "", "", e
	}
	base := filepath.Dir(p)
	name := "cutdesk"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	return filepath.Join(base, name), filepath.Join(base, "ui"), nil
}
func defaultWorkspace() (string, error) {
	var base string
	if runtime.GOOS == "windows" {
		base = os.Getenv("LOCALAPPDATA")
	}
	if base == "" {
		p, e := os.UserConfigDir()
		if e != nil {
			return "", e
		}
		base = p
	}
	if !filepath.IsAbs(base) {
		return "", errors.New("local application data directory is unavailable")
	}
	return filepath.Join(base, "Geminert6", "CUT", "projects"), nil
}
func regular(p string) bool   { i, e := os.Stat(p); return e == nil && i.Mode().IsRegular() }
func directory(p string) bool { i, e := os.Stat(p); return e == nil && i.IsDir() }

// Launch takes a readiness line from the specific child, opens the editor in
// the normal OS browser/app window, then stays until the host shuts down.
// No raw startup URL is printed, written to disk, or sent elsewhere.
func launch(ctx context.Context, host, ui, workspace, ffmpeg, ffprobe string, open func(string) error) error {
	if !filepath.IsAbs(host) || !regular(host) || !filepath.IsAbs(ui) || !directory(ui) || !regular(filepath.Join(ui, "index.html")) || !filepath.IsAbs(workspace) {
		return errors.New("missing installed CUT host, UI, or local workspace")
	}
	if ffmpeg != "" && !filepath.IsAbs(ffmpeg) || ffprobe != "" && !filepath.IsAbs(ffprobe) {
		return errors.New("media tool override must be an absolute local executable")
	}
	if e := os.MkdirAll(filepath.Dir(workspace), 0700); e != nil {
		return fmt.Errorf("create local project folder: %w", e)
	}
	args := []string{"--workspace", workspace, "--ui-dir", ui, "--port", "0"}
	if ffmpeg != "" {
		args = append(args, "--ffmpeg", ffmpeg)
	}
	if ffprobe != "" {
		args = append(args, "--ffprobe", ffprobe)
	}
	return launchHost(ctx, host, args, open, "")
}

func launchHost(ctx context.Context, host string, args []string, open func(string) error, scope string) error {
	c := exec.Command(host, args...)
	configureHost(c)
	c.Stdin = nil
	c.Stderr = io.Discard
	stdout, e := c.StdoutPipe()
	if e != nil {
		return e
	}
	if e = c.Start(); e != nil {
		return fmt.Errorf("start CUT host: %w", e)
	}
	// First line is bounded. Drain any later host stdout instead of logging it.
	type lineResult struct {
		line []byte
		err  error
	}
	lines := make(chan lineResult, 1)
	stopped := make(chan error, 1)
	go func() {
		s := bufio.NewScanner(stdout)
		s.Buffer(make([]byte, 4096), 4096)
		if s.Scan() {
			lines <- lineResult{append([]byte(nil), s.Bytes()...), nil}
		} else {
			lines <- lineResult{nil, errors.New("editor exited before readiness")}
		}
		_, _ = io.Copy(io.Discard, stdout)
		stopped <- c.Wait()
	}()
	stop := func() { _ = c.Process.Kill(); <-stopped }
	startup := time.NewTimer(2 * time.Minute)
	defer startup.Stop()
	select {
	case <-ctx.Done():
		stop()
		return ctx.Err()
	case <-startup.C:
		stop()
		return errors.New("CUT could not start within two minutes; check local FFmpeg installation")
	case e = <-stopped:
		if scope != "" {
			result := <-lines
			var got trimReady
			if result.err == nil && json.Unmarshal(result.line, &got) == nil && got.Scope == scope && got.Problem != "" {
				return errors.New(trimtools.MessageFor(scope, got.Problem))
			}
		}
		if e == nil {
			return errors.New("CUT host stopped before opening the editor")
		}
		return errors.New("CUT host startup failed; ensure FFmpeg and ffprobe are installed and the project directory is available")
	case result := <-lines:
		if result.err != nil {
			stop()
			return errors.New("CUT host could not start; check FFmpeg and ffprobe, or use the development terminal for diagnostics")
		}
		if scope != "" {
			var got trimReady
			if json.Unmarshal(result.line, &got) != nil || got.Scope != scope {
				stop()
				return errors.New("unexpected trim host readiness")
			}
			if got.Problem != "" {
				stop()
				return errors.New(trimtools.MessageFor(scope, got.Problem))
			}
		}
		address, err := readyURL(result.line)
		if err != nil {
			stop()
			return err
		}
		if err = open(address); err != nil {
			stop()
			return errors.New("CUT could not open a local browser window")
		}
	}
	select {
	case e = <-stopped:
		if e != nil {
			return errors.New("CUT host stopped unexpectedly")
		}
		return nil
	case <-ctx.Done():
		return shutdownHost(c, stopped)
	}
}
func run() error {
	if len(os.Args) > 1 && os.Args[1] == "--windows-trim-pilot" {
		return runWindowsTrimPilot(os.Args[2:])
	}
	if len(os.Args) > 1 && os.Args[1] == "--windows-effects-pilot" {
		return runWindowsEffectsPilot(os.Args[2:])
	}
	if len(os.Args) > 1 && os.Args[1] == "--windows-linked-pilot" {
		return runWindowsLinkedPilot(os.Args[2:])
	}
	if len(os.Args) > 1 && os.Args[1] == "--windows-styled-linked-pilot" {
		return runWindowsStyledLinkedPilot(os.Args[2:])
	}
	hostDefault, uiDefault, e := installedPaths()
	if e != nil {
		return e
	}
	wsDefault, e := defaultWorkspace()
	if e != nil {
		return e
	}
	host := flag.String("host", hostDefault, "installed CUT host executable")
	ui := flag.String("ui-dir", uiDefault, "installed editor UI directory")
	ws := flag.String("workspace", wsDefault, "local private project collection")
	ff := flag.String("ffmpeg", "", "optional explicit local FFmpeg executable")
	fp := flag.String("ffprobe", "", "optional explicit local ffprobe executable")
	flag.Parse()
	if flag.NArg() != 0 {
		return errors.New("unexpected launcher argument")
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	return launch(ctx, *host, *ui, *ws, *ff, *fp, openEditor)
}
func main() {
	if e := run(); e != nil && !errors.Is(e, context.Canceled) {
		showLaunchError(strings.TrimSpace(e.Error()))
		os.Exit(1)
	}
}
