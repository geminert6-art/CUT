//go:build windows && amd64 && go1.25

package main

import (
	"bytes"
	"context"
	"errors"
	"github.com/geminert6-art/cut/timeline2"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestWindowsStyledLinkedRoomRestrictedHostActual(t *testing.T) {
	if testing.Short() {
		t.Skip("actual protected styled linked host")
	}
	tools := mediaTools{FFmpeg: os.Getenv("CUT_TEST_FFMPEG"), FFprobe: os.Getenv("CUT_TEST_FFPROBE")}
	if !filepath.IsAbs(tools.FFmpeg) || !filepath.IsAbs(tools.FFprobe) {
		t.Skip("explicit qualified native media tools")
	}
	parent, e := timeline2.MakeWindowsHighQualificationParent(t.TempDir())
	must(t, e)
	x, e := newWindowsStyledLinkedWorkspaceForTests(filepath.Join(parent, "styled-linked-profile"), tools)
	must(t, e)
	reached, stop := make(chan struct{}), make(chan struct{})
	defer close(stop)
	x.nativeDirect.(*windowsStyledLinkedHost).beforePublish = func(ctx context.Context, id string) error {
		if id != linkedID(33) {
			return nil
		}
		close(reached)
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-stop:
			return errors.New("fixture stopping")
		}
	}
	r := styledRoomFixtureHost(t, x, tools)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	src := pairedHTTPFixture(t, ctx, tools)
	ev := runStyledRoomHTTP(t, r, tools, src, reached)
	x.mu.Lock()
	p := x.active.native.(*windowsHighProject)
	d, e := x.active.J.Document()
	x.mu.Unlock()
	must(t, e)
	jobs, e := p.proj.OpenChild("jobs")
	must(t, e)
	defer jobs.Close()
	exports, e := p.proj.OpenChild("exports")
	must(t, e)
	defer exports.Close()
	count, _, e := exports.DirectExportUsage(32, 4<<20)
	must(t, e)
	if count != 2 {
		t.Fatal("actual prior outputs not retained")
	}
	for _, f := range []*timeline2.WindowsHighStorage{jobs, exports} {
		stages, e := f.MediaStages(32)
		must(t, e)
		if len(stages) != 0 {
			t.Fatal("protected stages retained")
		}
	}
	for _, r := range []struct {
		id, sha string
		size    int64
	}{{ev.firstID, ev.first.SHA256, ev.first.Bytes}, {ev.secondID, ev.second.SHA256, ev.second.Bytes}} {
		dir, e := exports.OpenChild(r.id)
		must(t, e)
		f, _, e := dir.OpenRegular("output.mp4", r.size)
		must(t, e)
		b, e := io.ReadAll(f)
		must(t, e)
		must(t, f.Close())
		must(t, dir.Close())
		if digestBytes(b) != r.sha || int64(len(b)) != r.size {
			t.Fatal("retained proof differs")
		}
	}
	asset, e := p.assets.OpenChild(d.Sources[0].AssetID)
	must(t, e)
	defer asset.Close()
	f, _, e := asset.OpenRegular("original.mp4", int64(len(src)))
	must(t, e)
	b, e := io.ReadAll(f)
	must(t, e)
	must(t, f.Close())
	if !bytes.Equal(src, b) {
		t.Fatal("native original changed")
	}
	t.Log("actual Windows styled linked restricted backend only, no standard-user launcher or installed UI claim")
}

// Separate actual NTFS fixture for the existing explicit neutral-v2 and
// retained positive LUT + cue-v1 routes. This is not an installed launcher,
// new native entry, or ordinary/default renderer qualification.
func TestWindowsStyledLinkedOptionalRestrictedHostActual(t *testing.T) {
	if testing.Short() {
		t.Skip("actual protected styled linked optional host")
	}
	tools := mediaTools{FFmpeg: os.Getenv("CUT_TEST_FFMPEG"), FFprobe: os.Getenv("CUT_TEST_FFPROBE")}
	if !filepath.IsAbs(tools.FFmpeg) || !filepath.IsAbs(tools.FFprobe) {
		t.Skip("explicit qualified native media tools")
	}
	parent, e := timeline2.MakeWindowsHighQualificationParent(t.TempDir())
	must(t, e)
	x, e := newWindowsStyledLinkedWorkspaceForTests(filepath.Join(parent, "styled-linked-profile"), tools)
	must(t, e)
	r := styledRoomFixtureHost(t, x, tools)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	src := pairedHTTPFixture(t, ctx, tools)
	ev := runStyledOptionalHTTP(t, r, tools, src)

	// The real authenticated workflow left the same saved neutral pair after
	// clearing the visible cue and explicitly switching grade off. Verify
	// that neither the original nor the immutable earlier outputs was replaced.
	x.mu.Lock()
	p := x.active.native.(*windowsHighProject)
	d, e := x.active.J.Document()
	x.mu.Unlock()
	must(t, e)
	if !timeline2.PairedPilotShape(d) || len(d.Tracks) != 2 || ev.firstID == ev.secondID || ev.first.SHA256 == ev.second.SHA256 || len(ev.second.LUTs) != 1 {
		t.Fatal("optional-neutral saved shape or retained output identities differ")
	}
	selected, e := p.readEffectsSelection(&ev.second.LUTs[0])
	must(t, e)
	selected.close()
	jobs, e := p.proj.OpenChild("jobs")
	must(t, e)
	defer jobs.Close()
	exports, e := p.proj.OpenChild("exports")
	must(t, e)
	defer exports.Close()
	count, _, e := exports.DirectExportUsage(32, 4<<20)
	must(t, e)
	if count != 2 {
		t.Fatal("optional protected outputs not both retained")
	}
	for _, dir := range []*timeline2.WindowsHighStorage{jobs, exports} {
		stages, e := dir.MediaStages(32)
		must(t, e)
		if len(stages) != 0 {
			t.Fatal("optional protected stages retained")
		}
	}
	for _, expected := range []struct {
		id, sha string
		size    int64
	}{{ev.firstID, ev.first.SHA256, ev.first.Bytes}, {ev.secondID, ev.second.SHA256, ev.second.Bytes}} {
		dir, e := exports.OpenChild(expected.id)
		must(t, e)
		f, _, e := dir.OpenRegular("output.mp4", expected.size)
		must(t, e)
		b, e := io.ReadAll(f)
		must(t, e)
		must(t, f.Close())
		must(t, dir.Close())
		if digestBytes(b) != expected.sha || int64(len(b)) != expected.size {
			t.Fatal("optional retained proof differs")
		}
	}
	asset, e := p.assets.OpenChild(d.Sources[0].AssetID)
	must(t, e)
	defer asset.Close()
	f, _, e := asset.OpenRegular("original.mp4", int64(len(src)))
	must(t, e)
	b, e := io.ReadAll(f)
	must(t, e)
	must(t, f.Close())
	if !bytes.Equal(src, b) {
		t.Fatal("optional native original changed")
	}
	t.Log("actual Windows protected optional linked host: neutral pair and retained full styled pair only; two independent 12-frame/19,200-stereo-pair outputs, eight visible cue frames, protected original/LUT and both published bytes retained, no staged residue. No standard-user launcher, installed/browser, hardware or release claim")
}
