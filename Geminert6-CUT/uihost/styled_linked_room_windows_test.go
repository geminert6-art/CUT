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
