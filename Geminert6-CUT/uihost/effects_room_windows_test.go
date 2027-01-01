//go:build windows && amd64 && go1.25

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/geminert6-art/cut/timeline2"
)

// Actual restricted-room HTTP/renderer qualification in a disposable native
// protected fixture, not the standard-user installed launcher/Edge gate.
// This does not call or relax the Effects Room standard-token startup; it
// shares exactly the package-internal qualification collection constructor
// from the previously passed native effects HTTP test.
func TestWindowsEffectsRoomRestrictedHostActual(t *testing.T) {
	if testing.Short() {
		t.Skip("actual Windows protected room")
	}
	tools := mediaTools{FFmpeg: os.Getenv("CUT_TEST_FFMPEG"), FFprobe: os.Getenv("CUT_TEST_FFPROBE")}
	if !filepath.IsAbs(tools.FFmpeg) || !filepath.IsAbs(tools.FFprobe) {
		t.Skip("explicit qualified local media tools")
	}
	parent, e := timeline2.MakeWindowsHighQualificationParent(t.TempDir())
	must(t, e)
	x, e := newWindowsEffectsWorkspaceForTests(filepath.Join(parent, "effects-profile"), tools)
	must(t, e)
	x.effectsPilot = true
	reached, stop := make(chan struct{}), make(chan struct{})
	defer close(stop)
	x.nativeDirect.(*windowsEffectsHost).beforePublish = func(ctx context.Context, id string) error {
		if id != roomID(5) {
			return nil
		}
		close(reached)
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-stop:
			return errors.New("fixture closed")
		}
	}
	r := startRoomFixtureHost(t, x, tools)
	proof := runEffectsRoomHTTP(t, r, tools, reached)
	// Closing the winning ticket/switching projects never deletes either
	// native committed output. Reopen fresh protected handles and compare
	// both actual previous downloads, receipts, original and empty stages.
	x.mu.Lock()
	p := x.active.native.(*windowsHighProject)
	doc, e := x.active.J.Document()
	x.mu.Unlock()
	must(t, e)
	exports, e := p.proj.OpenChild("exports")
	must(t, e)
	defer exports.Close()
	jobs, e := p.proj.OpenChild("jobs")
	must(t, e)
	defer jobs.Close()
	count, _, e := exports.DirectExportUsage(32, 4<<20)
	must(t, e)
	if count != 2 {
		t.Fatal("cancel/scope change published extra export or deleted prior one", count)
	}
	for _, which := range []struct {
		id string
		v  highExportView
	}{{proof.firstID, proof.first}, {proof.secondID, proof.second}} {
		d, e := exports.OpenChild(which.id)
		must(t, e)
		f, _, e := d.OpenRegular("output.mp4", which.v.Bytes)
		must(t, e)
		b, e := io.ReadAll(f)
		must(t, e)
		must(t, f.Close())
		rec, e := readNativeHighMetadata(d, "receipt.json", maxReceipt)
		must(t, e)
		must(t, d.Close())
		var typed struct {
			Format   string
			OutputID string
			Proof    struct {
				OutputSHA256 string
				LUT          timeline2.LUTEdit
			}
		}
		must(t, json.Unmarshal(rec, &typed))
		if int64(len(b)) != which.v.Bytes || digestBytes(b) != which.v.SHA256 || typed.Format != "cut.windows.protected.effects.1" || typed.OutputID != which.id || typed.Proof.OutputSHA256 != which.v.SHA256 || typed.Proof.LUT != which.v.LUTs[0] {
			t.Fatal("protected retained output/receipt differs")
		}
	}
	for _, d := range []*timeline2.WindowsHighStorage{jobs, exports} {
		stage, e := d.MediaStages(32)
		must(t, e)
		if len(stage) != 0 {
			t.Fatal("unfinished room media stage")
		}
	}
	if len(doc.Sources) != 1 {
		t.Fatal("source count changed")
	}
	asset, e := p.assets.OpenChild(doc.Sources[0].AssetID)
	must(t, e)
	defer asset.Close()
	f, _, e := asset.OpenRegular("original.mp4", int64(len(proof.source)))
	must(t, e)
	b, e := io.ReadAll(f)
	must(t, e)
	must(t, f.Close())
	if !bytes.Equal(b, proof.source) {
		t.Fatal("original changed by room workflow")
	}
	t.Log("native Windows restricted Room backend only; no standard-user startup, installed UI, file-picker, or hardware claim")
}
