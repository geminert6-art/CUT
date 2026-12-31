package streammedia

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/geminert6-art/cut/timeline2"
)

func cwAudio(n int64) timeline2.Audio {
	return timeline2.Audio{Codec: "pcm_s16le", Channels: 2, SampleRate: 48000, StartOffset: timeline2.Time{Denominator: 1}, DurationSamples: n}
}
func cwHash(b []byte) string { h := sha256.Sum256(b); return hex.EncodeToString(h[:]) }
func cwAsset(t *testing.T, path string) DirectAsset {
	t.Helper()
	h, i, e := digestOrdinary(context.Background(), path, timeline2.MaxSamples*4+44)
	if e != nil {
		t.Fatal(e)
	}
	return DirectAsset{Path: path, SHA256: h, Bytes: i.Size()}
}
func cwWrite(t *testing.T, path string, pcm []byte) DirectAsset {
	t.Helper()
	h, e := wavHeader(int64(len(pcm) / 4))
	if e != nil {
		t.Fatal(e)
	}
	if e = os.WriteFile(path, append(h, pcm...), 0600); e != nil {
		t.Fatal(e)
	}
	return cwAsset(t, path)
}
func cwTools(t *testing.T) DirectTools {
	t.Helper()
	if testing.Short() {
		t.Skip("actual independent PCM tools")
	}
	ff, fp := os.Getenv("CUT_TEST_FFMPEG"), os.Getenv("CUT_TEST_FFPROBE")
	if ff == "" || fp == "" {
		t.Skip("explicit local FFmpeg and ffprobe paths needed")
	}
	return DirectTools{FFmpeg: ff, FFprobe: fp}
}
func cwRange(start, end int64) timeline2.AudioInterval {
	return timeline2.AudioInterval{SourceStartSample: start, SourceEndSample: end}
}
func cwSlice(t *testing.T, p CanonicalPCM, s, e int64) []byte {
	t.Helper()
	r, x := p.Slice(context.Background(), cwRange(s, e))
	if x != nil {
		t.Fatal(x)
	}
	defer r.Close()
	out, x := io.ReadAll(r)
	if x != nil {
		t.Fatal(x)
	}
	if int64(len(out)) != (e-s)*4 {
		t.Fatal("exact slice size")
	}
	if n, x := r.Read(make([]byte, 1)); n != 0 || x != io.EOF {
		t.Fatal("selected tail not EOF")
	}
	if x = r.Close(); x != nil {
		t.Fatal(x)
	}
	return out
}
func TestCanonicalPCMHeaderAndLargeRangeArithmetic(t *testing.T) {
	const limit = timeline2.MaxSamples
	for _, n := range []int64{1, 2, 65535, 65536, 65537, limit - 1, limit} {
		h, e := wavHeader(n)
		if e != nil {
			t.Fatal(e)
		}
		size := n*4 + 44
		if e = canonicalWAVHeader(h, size, n); e != nil {
			t.Fatalf("header %d error %v", n, e)
		}
		data := size - 44
		last := (data - 1) / canonicalPCMPageBytes
		if off, k, ok := canonicalPageAt(data, last); !ok || off+k != data || k < 4 || k > canonicalPCMPageBytes || off%4 != 0 {
			t.Fatalf("invalid terminal page %d: %d %d %v", n, off, k, ok)
		}
		if _, _, ok := canonicalPageAt(data, last+1); ok {
			t.Fatal("off-end page admitted")
		}
	}
	h, _ := wavHeader(20)
	for _, bad := range []struct {
		name        string
		mutate      func([]byte)
		unsupported bool
	}{
		{"rf64", func(b []byte) { copy(b, "RF64") }, true},
		{"mov", func(b []byte) { copy(b, "ftyp") }, true},
		{"extended fmt", func(b []byte) { binary.LittleEndian.PutUint32(b[16:], 18) }, true},
		{"extra chunk", func(b []byte) { copy(b[36:], "LIST") }, true},
		{"bad audio size", func(b []byte) { binary.LittleEndian.PutUint32(b[40:], 79) }, false},
		{"wrong RIFF size", func(b []byte) { b[4]++ }, false},
		{"wrong alignment", func(b []byte) { b[32] = 2 }, false},
		{"wrong channels", func(b []byte) { b[22] = 1 }, false},
		{"wrong sample rate", func(b []byte) { b[24]++ }, false},
		{"wrong byte rate", func(b []byte) { b[28]++ }, false},
		{"wrong bit depth", func(b []byte) { b[34] = 8 }, false},
	} {
		v := append([]byte{}, h...)
		bad.mutate(v)
		e := canonicalWAVHeader(v, 124, 20)
		if e == nil || errors.Is(e, ErrNotCanonicalPCM) != bad.unsupported {
			t.Fatalf("%s: %v", bad.name, e)
		}
	}
	for _, size := range []int64{43, 123, 125, 128} {
		if e := canonicalWAVHeader(h, size, 20); e == nil || errors.Is(e, ErrNotCanonicalPCM) {
			t.Fatalf("wrong physical size %d: %v", size, e)
		}
	}
	if e := canonicalWAVHeader(h[:30], 30, 20); e == nil || errors.Is(e, ErrNotCanonicalPCM) {
		t.Fatalf("short canonical: %v", e)
	}
	t.Logf("four-hour RIFF size %d bytes; last-page geometry checked with no large allocation", limit*4+44)
}

func TestCanonicalPCMWindowActual(t *testing.T) {
	tools := cwTools(t)
	ctx := context.Background()
	dir := t.TempDir()
	const samples = 200000
	path := filepath.Join(dir, "source.bin")
	src := recoveryTone(samples, 773, 9000)
	// Independent real FFmpeg writer emits the strict 44-byte WAV when
	// bitexact mode prevents optional encoder LIST metadata.
	c := exec.Command(tools.FFmpeg, "-v", "error", "-f", "s16le", "-ar", "48000", "-ac", "2", "-i", "pipe:0", "-fflags", "+bitexact", "-flags:a", "+bitexact", "-map_metadata", "-1", "-c:a", "pcm_s16le", "-f", "wav", path)
	c.Stdin = bytes.NewReader(src)
	if b, e := c.CombinedOutput(); e != nil {
		t.Fatal(e, string(b))
	}
	asset := cwAsset(t, path)
	if asset.Bytes != int64(len(src))+44 {
		t.Fatalf("real canonical WAV writer size %d", asset.Bytes)
	}
	proof := PCMEvidence{Samples: samples, Bytes: int64(len(src)), SHA256: cwHash(src)}
	p, e := VerifyCanonicalPCM(ctx, tools, asset, cwAudio(samples), asset.Bytes, &proof)
	if e != nil || p.Evidence() != proof {
		t.Fatal(e, p.Evidence())
	}
	pageSamples := canonicalPCMPageBytes / 4
	for _, r := range [][2]int64{{0, 1}, {0, samples}, {9, 73}, {pageSamples - 7, pageSamples + 11}, {pageSamples, pageSamples * 2}, {samples - 1, samples}} {
		got := cwSlice(t, p, r[0], r[1])
		if !bytes.Equal(got, src[r[0]*4:r[1]*4]) {
			t.Fatalf("selected bytes differ %v", r)
		}
	}
	for _, r := range []timeline2.AudioInterval{cwRange(-1, 1), cwRange(1, 1), cwRange(2, 1), cwRange(samples, samples+1), {SourceStartSample: 1, SourceEndSample: 2, Stream: 1}} {
		if out, e := p.Slice(ctx, r); e == nil {
			out.Close()
			t.Fatal("invalid range passed")
		}
	}
	bad := proof
	bad.SHA256 = cwHash([]byte("wrong digest"))
	if _, e := VerifyCanonicalPCM(ctx, tools, asset, cwAudio(samples), asset.Bytes, &bad); e == nil || errors.Is(e, ErrNotCanonicalPCM) {
		t.Fatal("wrong PCM digest did not hard-fail")
	}
	other := asset
	other.SHA256 = cwHash([]byte("wrong original"))
	if _, e := VerifyCanonicalPCM(ctx, tools, other, cwAudio(samples), asset.Bytes, nil); e == nil || errors.Is(e, ErrNotCanonicalPCM) {
		t.Fatal("wrong file digest did not hard-fail")
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if _, e := VerifyCanonicalPCM(cancelled, tools, asset, cwAudio(samples), asset.Bytes, nil); !errors.Is(e, context.Canceled) {
		t.Fatal("cancelled verification", e)
	}
	child, stop := context.WithCancel(ctx)
	window, e := p.Slice(child, cwRange(0, 10))
	if e != nil {
		t.Fatal(e)
	}
	stop()
	if n, e := window.Read(make([]byte, 4)); n != 0 || !errors.Is(e, context.Canceled) {
		t.Fatal("cancelled slice", n, e)
	}
	window.Close()
	entries, e := os.ReadDir(dir)
	if e != nil || len(entries) != 1 {
		t.Fatalf("unexpected spool/out file: %v %v", entries, e)
	}
	t.Logf("%d decoded PCM pairs, exact whole SHA %s, %d authenticated pages, no duplicate source spool", samples, proof.SHA256, len(p.pages))
}

func TestCanonicalPCMWindowIdentityAndPageTamper(t *testing.T) {
	tools := cwTools(t)
	ctx := context.Background()
	dir := t.TempDir()
	const samples = 140000
	path := filepath.Join(dir, "source.wav")
	src := recoveryTone(samples, 521, 5000)
	asset := cwWrite(t, path, src)
	p, e := VerifyCanonicalPCM(ctx, tools, asset, cwAudio(samples), asset.Bytes, nil)
	if e != nil {
		t.Fatal(e)
	}
	// Both windows open on the same verified handle identity; only one has
	// already loaded page 0, neither has authenticated page 1 yet.
	read, e := p.Slice(ctx, cwRange(0, samples))
	if e != nil {
		t.Fatal(e)
	}
	defer read.Close()
	first := make([]byte, 4)
	if n, e := io.ReadFull(read, first); e != nil || n != 4 || !bytes.Equal(first, src[:4]) {
		t.Fatal("first sample")
	}
	other, e := p.Slice(ctx, cwRange(canonicalPCMPageBytes/4, canonicalPCMPageBytes/4+1))
	if e != nil {
		t.Fatal(e)
	}
	defer other.Close()
	originalTime := p.identity.ModTime()
	f, e := os.OpenFile(path, os.O_WRONLY, 0)
	if e != nil {
		t.Fatal(e)
	}
	tampered := []byte{0x11, 0x22, 0x33, 0x44}
	// Explicitly mutate only one page the live readers have not loaded.
	if _, e = f.WriteAt(tampered, 44+canonicalPCMPageBytes); e != nil {
		t.Fatal(e)
	}
	if e = f.Close(); e != nil {
		t.Fatal(e)
	}
	if e = os.Chtimes(path, originalTime, originalTime); e != nil {
		t.Fatal(e)
	}
	changed, e := os.Lstat(path)
	if e != nil {
		t.Fatal(e)
	}
	if !sameFile(changed, p.identity) {
		t.Skip("filesystem timestamp restoration precision differs")
	}
	// If the old inode and timestamp can be restored, the per-page digest
	// must still reject the tampered bytes. No output buffer mutation.
	sentinel := []byte{1, 2, 3, 4}
	before := append([]byte{}, sentinel...)
	if n, e := other.Read(sentinel); n != 0 || e == nil || !bytes.Equal(sentinel, before) {
		t.Fatal("same-identity PCM page tamper escaped", n, e, sentinel)
	}
	prefix := make([]byte, canonicalPCMPageBytes-4)
	if n, e := io.ReadFull(read, prefix); e != nil || n != len(prefix) || !bytes.Equal(prefix, src[4:canonicalPCMPageBytes]) {
		t.Fatal("already authenticated page lost prior bytes")
	}
	if n, e := read.Read(sentinel); n != 0 || e == nil || !bytes.Equal(sentinel, before) {
		t.Fatal("next-page tamper escaped", n, e)
	}
	// Replace path with exact same original content but a new inode. Neither
	// a new nor a previously opened slice may ignore identity substitution.
	read.Close()
	other.Close()
	replacement := filepath.Join(dir, "replacement.wav")
	cwWrite(t, replacement, src)
	if e = os.Rename(path, filepath.Join(dir, "previous.wav")); e != nil {
		t.Fatal(e)
	}
	if e = os.Rename(replacement, path); e != nil {
		t.Fatal(e)
	}
	if s, e := p.Slice(ctx, cwRange(0, 1)); e == nil {
		s.Close()
		t.Fatal("replaced canonical source accepted")
	}
	if _, e := VerifyCanonicalPCM(ctx, tools, asset, cwAudio(samples), asset.Bytes, nil); e != nil {
		// Requalification of the same bytes and fresh identity is legal.
		t.Fatal("can requalify restored content", e)
	}
	t.Log("post-proof in-place mutation with restored mtime blocked by page digest; replacement inode blocked")
}
func TestCanonicalPCMRejectsUnsupportedAndBadLength(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	path := filepath.Join(dir, "source.wav")
	tools := DirectTools{FFmpeg: filepath.Join(dir, "not-a-tool"), FFprobe: filepath.Join(dir, "not-a-tool")}
	src := make([]byte, 40)
	asset := cwWrite(t, path, src)
	raw, e := os.ReadFile(path)
	if e != nil {
		t.Fatal(e)
	}
	mutate := func(b []byte) DirectAsset {
		if e = os.WriteFile(path, b, 0600); e != nil {
			t.Fatal(e)
		}
		return cwAsset(t, path)
	}
	// A valid chunked WAV is outside the exact-layout fast path, not a
	// license to bypass ordinary spool validation.
	h := append([]byte{}, raw[:36]...)
	h = append(h, []byte("JUNK\x04\x00\x00\x00\x00\x00\x00\x00")...)
	h = append(h, raw[36:]...)
	binary.LittleEndian.PutUint32(h[4:], uint32(len(h)-8))
	chunked := mutate(h)
	if _, e := VerifyCanonicalPCM(ctx, tools, chunked, cwAudio(10), chunked.Bytes, nil); !errors.Is(e, ErrNotCanonicalPCM) {
		t.Fatalf("chunked RIFF layout: %v", e)
	}
	for _, b := range [][]byte{raw[:30], raw[:len(raw)-1], append(append([]byte{}, raw...), 0, 0), {0x52, 0x49, 0x46, 0x46, 0, 0, 0, 0, 0x57, 0x41, 0x56, 0x45}} {
		a := mutate(b)
		if _, e := VerifyCanonicalPCM(ctx, tools, a, cwAudio(10), a.Bytes, nil); e == nil || errors.Is(e, ErrNotCanonicalPCM) {
			t.Fatal("malformed fixed RIFF did not hard fail", e)
		}
	}
	asset = mutate(raw)
	if _, e := VerifyCanonicalPCM(ctx, tools, asset, cwAudio(10), asset.Bytes, nil); e == nil || errors.Is(e, ErrNotCanonicalPCM) {
		t.Fatal("real verification tools are required", e)
	}
	link := filepath.Join(dir, "alias.wav")
	if e = os.Symlink(path, link); e == nil {
		bad := asset
		bad.Path = link
		if _, e = VerifyCanonicalPCM(ctx, tools, bad, cwAudio(10), bad.Bytes, nil); e == nil || errors.Is(e, ErrNotCanonicalPCM) {
			t.Fatal("symlink did not hard fail")
		}
	}
	var zero CanonicalPCM
	if s, e := zero.Slice(ctx, cwRange(0, 1)); e == nil {
		s.Close()
		t.Fatal("unverified zero object accepted")
	}
}

func TestCanonicalPCMFourHourSparseProof(t *testing.T) {
	if os.Getenv("CUT_TEST_LONG_CANONICAL") != "1" {
		t.Skip("opt-in actual four-hour sparse file; CUT_TEST_LONG_CANONICAL=1")
	}
	if runtime.GOOS != "linux" {
		t.Skip("known sparse file semantics required")
	}
	tools := cwTools(t)
	ctx := context.Background()
	dir := t.TempDir()
	const samples = timeline2.MaxSamples
	path := filepath.Join(dir, "long-canonical.wav")
	h, e := wavHeader(samples)
	if e != nil {
		t.Fatal(e)
	}
	tail := []byte{0x12, 0x13, 0x14, 0x15, 0x22, 0x23, 0x24, 0x25}
	f, e := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_RDWR, 0600)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = f.Write(h); e != nil {
		f.Close()
		t.Fatal(e)
	}
	if e = f.Truncate(samples*4 + 44); e != nil {
		f.Close()
		t.Fatal(e)
	}
	if _, e = f.WriteAt(tail, samples*4+44-int64(len(tail))); e != nil {
		f.Close()
		t.Fatal(e)
	}
	if e = f.Close(); e != nil {
		t.Fatal(e)
	}
	// Independent synthesized byte hash, not a duplicate read of the WAV.
	proofHash := sha256.New()
	zeros := make([]byte, 1<<20)
	for left := samples*4 - int64(len(tail)); left > 0; {
		n := min(left, int64(len(zeros)))
		proofHash.Write(zeros[:n])
		left -= n
	}
	proofHash.Write(tail)
	proof := PCMEvidence{Samples: samples, Bytes: samples * 4, SHA256: hex.EncodeToString(proofHash.Sum(nil))}
	asset := cwAsset(t, path)
	p, e := VerifyCanonicalPCM(ctx, tools, asset, cwAudio(samples), asset.Bytes, &proof)
	if e != nil || p.Evidence() != proof {
		t.Fatal("four-hour qualification", e, p.Evidence())
	}
	if got := cwSlice(t, p, 0, 2); !bytes.Equal(got, make([]byte, 8)) {
		t.Fatal("first selected samples")
	}
	if got := cwSlice(t, p, samples-2, samples); !bytes.Equal(got, tail) {
		t.Fatal("last selected samples")
	}
	entries, e := os.ReadDir(dir)
	if e != nil || len(entries) != 1 {
		t.Fatal("unwanted duplicate spool", e)
	}
	t.Logf("actually revalidated %d PCM bytes and %d precise stereo pairs with dual independent proofs, SHA %s, only %d x 32-byte page receipts; no duplicate file", proof.Bytes, samples, proof.SHA256, len(p.pages))
}
