package ingest

import (
	"context"
	"encoding/binary"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestPrepareRealAudio(t *testing.T) {
	tools := installed(t)
	dir := t.TempDir()
	source := filepath.Join(dir, "click.flac")
	dest := filepath.Join(dir, "click.wav")
	b, e := exec.Command(tools.FFmpeg, "-v", "error", "-f", "lavfi", "-i", "aevalsrc=exprs='if(between(t,0.4,0.403),0.7,0)':s=44100:d=1.2", "-c:a", "flac", source).CombinedOutput()
	if e != nil {
		t.Fatalf("fixture failed %v %s", e, b)
	}
	r, e := NormalizeAudio(context.Background(), tools, source, dest)
	if e != nil {
		t.Fatal(e)
	}
	if r.SampleRate != 48000 || r.Channels != 1 || r.Samples != 57600 {
		t.Fatalf("unexpected real PCM result %+v", r)
	}
	raw, e := exec.Command(tools.FFmpeg, "-v", "error", "-i", dest, "-f", "s16le", "-").Output()
	if e != nil || len(raw) != 57600*2 {
		t.Fatal("independent decoded sample count failed", e, len(raw))
	}
	first := -1
	for i := 0; i < len(raw)/2; i++ {
		if int16(binary.LittleEndian.Uint16(raw[i*2:i*2+2])) > 5000 {
			first = i
			break
		}
	}
	if first < 19180 || first > 19220 {
		t.Fatalf("audio timing pulse moved to %d", first)
	}
	s, _ := digest(source)
	d, _ := digest(dest)
	if s != r.OriginalSHA256 || d != r.NormalizedSHA256 || s == d {
		t.Fatal("digests mismatch")
	}
	if _, e = NormalizeAudio(context.Background(), tools, source, dest); e == nil {
		t.Fatal("existing PCM output overwritten")
	}
	t.Logf("real FLAC 44.1kHz -> mono PCM 48kHz, %d samples; timing pulse sample %d", r.Samples, first)
}
func TestPrepareAudioRejectsVideoAndCancellation(t *testing.T) {
	tools := installed(t)
	video := generate(t, tools, "v.mov", "30", "bt709", true)
	dest := filepath.Join(t.TempDir(), "out.wav")
	if _, e := NormalizeAudio(context.Background(), tools, video, dest); e == nil {
		t.Fatal("video to audio conversion silently accepted")
	}
	if _, e := os.Stat(dest); !os.IsNotExist(e) {
		t.Fatal("output created on rejection")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, e := NormalizeAudio(ctx, tools, video, dest); e == nil {
		t.Fatal("cancel ignored")
	}
}

func TestBoundedAudioPolicy(t *testing.T) {
	tools := installed(t)
	dir := t.TempDir()
	src := filepath.Join(dir, "selected.wav")
	b, e := exec.Command(tools.FFmpeg, "-v", "error", "-f", "lavfi", "-i", "anullsrc=r=48000:cl=stereo:d=1.2", "-c:a", "pcm_s16le", src).CombinedOutput()
	if e != nil {
		t.Fatalf("fixture %v %s", e, b)
	}
	dst := filepath.Join(dir, "prepared.wav")
	if _, e = NormalizeAudioBounded(context.Background(), tools, src, dst, 1, 1<<20); e == nil {
		t.Fatal("oversized duration accepted")
	}
	if _, e = NormalizeAudioBounded(context.Background(), tools, src, dst, 2, 128<<10); e == nil {
		t.Fatal("oversized projected PCM accepted")
	}
	if _, e = os.Stat(dst); !os.IsNotExist(e) {
		t.Fatal("rejected file published")
	}
	r, e := NormalizeAudioBounded(context.Background(), tools, src, dst, 2, 1<<20)
	if e != nil || r.Samples != 57600 || r.Channels != 2 {
		t.Fatal(r, e)
	}
	st, e := os.Stat(dst)
	if e != nil || st.Size() > 1<<20 {
		t.Fatal("output bound")
	}
}
