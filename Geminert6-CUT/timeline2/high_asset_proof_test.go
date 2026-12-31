package timeline2

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"strings"
	"testing"
)

func highProofFor(name string, b []byte) HighAssetFile {
	h := sha256.Sum256(b)
	return HighAssetFile{Name: name, Bytes: int64(len(b)), SHA256: hex.EncodeToString(h[:])}
}
func TestHighAssetProofManifest(t *testing.T) {
	v := []HighAssetFile{highProofFor("original.mp4", []byte("original")), highProofFor("receipt.json", []byte("{}"))}
	for _, suffix := range [][]HighAssetFile{nil, {highProofFor("normalized.wav", []byte("PCM"))}, {highProofFor("proxy.mp4", []byte("p")), highProofFor("proxy.json", []byte("{}"))}, {highProofFor("normalized.wav", []byte("PCM")), highProofFor("proxy.wav", []byte("p")), highProofFor("proxy.json", []byte("{}"))}} {
		got, e := highAssetManifest(append(append([]HighAssetFile(nil), v...), suffix...))
		if e != nil || len(got) != len(v)+len(suffix) {
			t.Fatal(got, e)
		}
	}
	for _, bad := range [][]HighAssetFile{nil, v[:1], append(append([]HighAssetFile(nil), v...), v[0]), append(append([]HighAssetFile(nil), v...), highProofFor("proxy.mp4", []byte("p"))), append(append([]HighAssetFile(nil), v...), highProofFor("proxy.json", []byte("p"))), append(append([]HighAssetFile(nil), v...), highProofFor("user-original.txt", []byte("p"))), append(append([]HighAssetFile(nil), v...), highProofFor("proxy.wav", []byte("p")), highProofFor("proxy.mp4", []byte("p")), highProofFor("proxy.json", []byte("{}"))), {{Name: "original.mp4", Bytes: HighAssetFileLimit + 1, SHA256: strings.Repeat("a", 64)}, v[1]}, {v[0], {Name: "receipt.json", Bytes: HighMetadataLimit + 1, SHA256: strings.Repeat("a", 64)}}} {
		if _, e := highAssetManifest(bad); e == nil {
			t.Fatal("invalid manifest accepted", bad)
		}
	}
}

type highBoundWriter struct {
	max, total int
	short      bool
}

func (w *highBoundWriter) Write(b []byte) (int, error) {
	if len(b) > w.max {
		return 0, errors.New("too-large write")
	}
	if w.short {
		return len(b) - 1, nil
	}
	w.total += len(b)
	return len(b), nil
}
func TestHighAssetProofStream(t *testing.T) {
	src := bytes.Repeat([]byte{31, 62, 5, 0}, (1<<19)+17)
	p := highProofFor("original.mp4", src)
	dst := &highBoundWriter{max: 1 << 20}
	if e := copyHighAssetProof(context.Background(), dst, bytes.NewReader(src), p); e != nil || dst.total != len(src) {
		t.Fatal(dst, e)
	}
	for _, s := range [][]byte{src[:len(src)-1], append(append([]byte(nil), src...), 1), append([]byte{9}, src[1:]...)} {
		if e := copyHighAssetProof(context.Background(), io.Discard, bytes.NewReader(s), p); e == nil {
			t.Fatal("short/long/corrupt stream accepted")
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if e := copyHighAssetProof(ctx, io.Discard, bytes.NewReader(src), p); !errors.Is(e, context.Canceled) {
		t.Fatal(e)
	}
	if e := copyHighAssetProof(context.Background(), &highBoundWriter{max: 1 << 20, short: true}, bytes.NewReader(src), p); !errors.Is(e, io.ErrShortWrite) {
		t.Fatal(e)
	}
}
