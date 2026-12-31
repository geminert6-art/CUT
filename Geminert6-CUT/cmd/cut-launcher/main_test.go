package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestReadyURL(t *testing.T) {
	token := base64.RawURLEncoding.EncodeToString(make([]byte, 32))
	origin := "http://127.0.0.1:45678"
	valid := origin + "/?open=" + token
	for _, x := range []struct {
		address, base string
		ok            bool
	}{{valid, origin, true}, {"http://example.com/?open=" + token, origin, false}, {"http://127.0.0.1:45678.evil.test/?open=" + token, origin, false}, {valid + "&extra=1", origin, false}, {valid + "#x", origin, false}, {origin + "/?open=wrong", origin, false}, {valid, "http://127.0.0.1:1", false}, {strings.Replace(valid, "127.0.0.1", "localhost", 1), origin, false}} {
		b, _ := json.Marshal(ready{x.address, x.base, "test"})
		out, e := readyURL(b)
		if (e == nil) != x.ok || x.ok && out != x.address {
			t.Fatalf("unexpected readiness result for test case %v", x.ok)
		}
	}
}

// Optional actual built local editor integration. It uses a new temporary
// workspace and does not touch any existing user project.
func TestRealHostLauncher(t *testing.T) {
	host, ui := os.Getenv("CUT_TEST_HOST"), os.Getenv("CUT_TEST_UI")
	if host == "" || ui == "" {
		t.Skip("set CUT_TEST_HOST and CUT_TEST_UI to real development build")
	}
	if runtime.GOOS == "windows" {
		t.Skip("Windows launcher shutdown requires separately qualified runtime")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	opened := false
	callback := func(address string) error {
		jar, e := cookiejar.New(nil)
		if e != nil {
			return e
		}
		client := http.Client{Jar: jar, Timeout: 10 * time.Second}
		r, e := client.Get(address)
		if e != nil {
			return e
		}
		defer r.Body.Close()
		b, e := io.ReadAll(io.LimitReader(r.Body, 1<<20))
		if e != nil {
			return e
		}
		if r.StatusCode != 200 || !strings.Contains(string(b), "CUT") {
			t.Errorf("actual host did not serve CUT UI: %d", r.StatusCode)
		}
		root := r.Request.URL.Scheme + "://" + r.Request.URL.Host
		script, e := client.Get(root + "/app.js")
		if e != nil {
			return e
		}
		defer script.Body.Close()
		if script.StatusCode != 200 {
			t.Errorf("actual host app.js unavailable: %d", script.StatusCode)
		}
		opened = true
		cancel()
		return nil
	}
	e := launch(ctx, host, ui, filepath.Join(t.TempDir(), "project-workspace"), "", "", callback)
	if e != nil {
		t.Fatal(e)
	}
	if !opened {
		t.Fatal("actual host open callback did not run")
	}
}

func TestRealHostLauncherQuit(t *testing.T) {
	host, ui := os.Getenv("CUT_TEST_HOST"), os.Getenv("CUT_TEST_UI")
	if host == "" || ui == "" {
		t.Skip("set exact host and UI build")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	quit := false
	callback := func(address string) error {
		jar, e := cookiejar.New(nil)
		if e != nil {
			return e
		}
		client := http.Client{Jar: jar, Timeout: 10 * time.Second}
		r, e := client.Get(address)
		if e != nil {
			return e
		}
		root := r.Request.URL.Scheme + "://" + r.Request.URL.Host
		r.Body.Close()
		if r.StatusCode != 200 {
			return fmt.Errorf("actual editor load: %d", r.StatusCode)
		}
		r, e = client.Get(root + "/api/state")
		if e != nil {
			return e
		}
		var state struct {
			Snapshot struct {
				RevisionID string `json:"revisionId"`
			} `json:"snapshot"`
			Capabilities map[string]bool `json:"capabilities"`
		}
		e = json.NewDecoder(r.Body).Decode(&state)
		r.Body.Close()
		if e != nil {
			return e
		}
		if !state.Capabilities["quit"] || state.Snapshot.RevisionID == "" {
			return fmt.Errorf("actual editor Quit not supported")
		}
		b, _ := json.Marshal(map[string]string{"revisionId": state.Snapshot.RevisionID})
		q, e := http.NewRequest(http.MethodPost, root+"/api/quit", strings.NewReader(string(b)))
		if e != nil {
			return e
		}
		q.Header.Set("Content-Type", "application/json")
		q.Header.Set("Origin", root)
		r, e = client.Do(q)
		if e != nil {
			return e
		}
		defer r.Body.Close()
		if r.StatusCode != 200 {
			return fmt.Errorf("actual editor quit: %d", r.StatusCode)
		}
		quit = true
		return nil
	}
	if e := launch(ctx, host, ui, filepath.Join(t.TempDir(), "project-workspace"), "", "", callback); e != nil {
		t.Fatal(e)
	}
	if !quit {
		t.Fatal("actual editor did not close via Quit")
	}
}
