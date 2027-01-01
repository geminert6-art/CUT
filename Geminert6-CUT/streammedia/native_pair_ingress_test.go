package streammedia

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/geminert6-art/cut/timeline2"
)

func TestProtectedPairedOriginalDiscoveryActual(t *testing.T) {
	tools := effectsTestTools(t)
	ctx, stop := context.WithTimeout(context.Background(), 2*time.Minute)
	defer stop()
	path := pairFixtureOriginal(t, ctx, tools)
	f, e := os.Open(path)
	if e != nil {
		t.Fatal(e)
	}
	defer f.Close()
	info, e := f.Stat()
	if e != nil {
		t.Fatal(e)
	}
	s, pcm, e := DiscoverProtectedPairedOriginal(ctx, tools, path, recID(893), f, info.Size())
	if e != nil || !timeline2.PairedPilotSource(s) || s.Video.FrameCount != 48 || pcm.Samples != 76800 || pcm.Bytes != 307200 {
		t.Fatal(s, pcm, e)
	}
	p, e := openAACDecode(ctx, tools, path, false)
	if e != nil {
		t.Fatal(e)
	}
	defer p.abort()
	// Entire presentation is read directly independently of the importer's
	// pairPCM trim, and no AAC decoder padding enters the receipt.
	all := make([]byte, pcm.Bytes)
	if _, e = io.ReadFull(p.rd, all); e != nil {
		t.Fatal(e)
	}
	h := sha256.Sum256(all)
	if hex.EncodeToString(h[:]) != pcm.SHA256 {
		t.Fatal("imported canonical PCM differs")
	}
	var extra [1]byte
	if n, e := p.rd.Read(extra[:]); n != 0 || e != io.EOF {
		t.Fatal("unexpected trailing PCM", n, e)
	}
	if e = p.finish(); e != nil {
		t.Fatal(e)
	}
	silent := filepath.Join(t.TempDir(), "silent.mp4")
	b := effectsTestSource(t, ctx, tools.FFmpeg)
	if e = os.WriteFile(silent, b, 0600); e != nil {
		t.Fatal(e)
	}
	for _, r := range []struct {
		path string
		r    *bytes.Reader
		n    int64
	}{{silent, bytes.NewReader(b), int64(len(b))}, {path, bytes.NewReader([]byte("wrong media")), info.Size()}} {
		if got, _, e := DiscoverProtectedPairedOriginal(ctx, tools, r.path, s.AssetID, r.r, r.n); e == nil || got.AssetID != "" {
			t.Fatal("refused source acquired descriptor", r.path, e)
		}
	}
}
