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
	"time"

	"github.com/geminert6-art/cut/streammedia"
	"github.com/geminert6-art/cut/timeline2"
)

// Actual native restricted Linked Room backend gate (not an installed
// standard-user startup, browser file picker, or full Windows release).
// Uses the isolated existing qualification collection, not the public flag.
func TestWindowsLinkedRoomRestrictedHostActual(t *testing.T) {
	if testing.Short() {
		t.Skip("actual Windows linked Room")
	}
	tools := mediaTools{FFmpeg: os.Getenv("CUT_TEST_FFMPEG"), FFprobe: os.Getenv("CUT_TEST_FFPROBE")}
	if !filepath.IsAbs(tools.FFmpeg) || !filepath.IsAbs(tools.FFprobe) {
		t.Skip("explicit qualified local media tools required")
	}
	parent, e := timeline2.MakeWindowsHighQualificationParent(t.TempDir())
	must(t, e)
	x, e := newWindowsPairedWorkspaceForTests(filepath.Join(parent, "paired-profile"), tools)
	must(t, e)
	x.linkedPilot = true
	reached, stop := make(chan struct{}), make(chan struct{})
	defer close(stop)
	x.nativeDirect.(*windowsPairedHost).beforePublish = func(ctx context.Context, id string) error {
		if id != linkedID(6) {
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
	r := startLinkedRoomFixtureHost(t, x, tools)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	src := pairedHTTPFixture(t, ctx, tools)
	proof := runLinkedRoomHTTP(t, r, tools, src, reached)
	x.mu.Lock()
	p := x.active.native.(*windowsHighProject)
	d, e := x.active.J.Document()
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
		t.Fatal("native linked cancel/scope changed previous exports", count)
	}
	for _, which := range []struct {
		id string
		v  highExportView
	}{{proof.firstID, proof.first}, {proof.secondID, proof.second}} {
		folder, e := exports.OpenChild(which.id)
		must(t, e)
		f, _, e := folder.OpenRegular("output.mp4", which.v.Bytes)
		must(t, e)
		b, e := io.ReadAll(f)
		must(t, e)
		must(t, f.Close())
		rec, e := readNativeHighMetadata(folder, "receipt.json", maxReceipt)
		must(t, e)
		must(t, folder.Close())
		var typed struct {
			Format   string
			OutputID string
			Proof    streammedia.NativePairedProof
		}
		must(t, json.Unmarshal(rec, &typed))
		if int64(len(b)) != which.v.Bytes || digestBytes(b) != which.v.SHA256 || typed.Format != streammedia.WindowsPairedFixtureProfile || typed.OutputID != which.id || typed.Proof.OutputSHA256 != which.v.SHA256 || typed.Proof.SelectedPCM.Samples != which.v.PresentedSamples || typed.Proof.Frames != which.v.Frames {
			t.Fatal("retained paired output receipt differs")
		}
	}
	for _, folder := range []*timeline2.WindowsHighStorage{jobs, exports} {
		stages, e := folder.MediaStages(32)
		must(t, e)
		if len(stages) != 0 {
			t.Fatal("leftover native stages")
		}
	}
	asset, e := p.assets.OpenChild(d.Sources[0].AssetID)
	must(t, e)
	defer asset.Close()
	f, _, e := asset.OpenRegular("original.mp4", int64(len(src)))
	must(t, e)
	original, e := io.ReadAll(f)
	must(t, e)
	must(t, f.Close())
	if !bytes.Equal(src, original) {
		t.Fatal("native linked original changed")
	}
	t.Log("actual native Windows restricted linked Room backend only; standard-user installed launcher/browser and hardware/4K remain separate")
}
