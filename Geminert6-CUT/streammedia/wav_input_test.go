package streammedia

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"github.com/geminert6-art/cut/timeline2"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestActualPCMInputWAV(t *testing.T) {
	if testing.Short() {
		t.Skip("actual decoder")
	}
	ff, fp := os.Getenv("CUT_TEST_FFMPEG"), os.Getenv("CUT_TEST_FFPROBE")
	if ff == "" || fp == "" {
		t.Skip("explicit media tools")
	}
	ctx := context.Background()
	tools := DirectTools{ff, fp}
	dir := t.TempDir()
	if e := os.Chmod(dir, 0700); e != nil {
		t.Fatal(e)
	}
	path := filepath.Join(dir, "original.mp4")
	tone := recoveryTone(2400, 997, 9000)
	c := exec.Command(ff, "-v", "error", "-f", "s16le", "-ar", "48000", "-ac", "2", "-i", "pipe:0", "-c:a", "pcm_s16le", "-f", "wav", path)
	c.Stdin = bytes.NewReader(tone)
	if b, e := c.CombinedOutput(); e != nil {
		t.Fatal(e, string(b))
	}
	h, i, e := digestOrdinary(ctx, path, 1<<20)
	if e != nil {
		t.Fatal(e)
	}
	asset := DirectAsset{Path: path, SHA256: h, Bytes: i.Size()}
	a, p, e := DiscoverDirectPCM(ctx, tools, asset, 1<<20, 10000)
	if e != nil {
		t.Fatal(e)
	}
	sum := sha256.Sum256(tone)
	if a.DurationSamples != 2400 || p.Samples != 2400 || p.SHA256 != hex.EncodeToString(sum[:]) {
		t.Fatal(a, p)
	}
	sp, e := SpoolSelectedPCM(ctx, tools, asset, a, filepath.Join(dir, "source.pcm"), 1<<20, 1<<20)
	if e != nil || sp.Evidence != p {
		t.Fatal(e, sp.Evidence)
	}
	ev, e := BuildSourceProxy(ctx, tools, asset, timeline2.Source{AssetID: recID(1), Audio: &a}, filepath.Join(dir, "proxy.wav"), SourceProxyOptions{MaxAssetBytes: 1 << 20, MaxProxyBytes: 1 << 20, MaxPCMDecodeSamples: 12000, ExpectedPCM: &p})
	if e != nil || ev.PCMSHA256 != p.SHA256 || ev.Bytes != 9644 {
		t.Fatal(ev, e)
	}
	t.Log("verified WAV input, exact sample clock, lossless spool & proxy despite extension-neutral snapshot")
}
