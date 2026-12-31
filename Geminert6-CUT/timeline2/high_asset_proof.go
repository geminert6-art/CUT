package timeline2

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
)

const (
	HighAssetFileLimit  int64 = 8 << 30
	HighAssetTotalLimit int64 = 32 << 30
	HighMetadataLimit   int64 = 1 << 20
)

// HighAssetFile is identity evidence, not media or receipt validation. The
// host supplies independently qualified byte counts and SHA-256 digests.
type HighAssetFile struct {
	Name   string
	Bytes  int64
	SHA256 string
}

func highAssetLimit(name string) int64 {
	switch name {
	case "original.mp4", "normalized.wav", "proxy.mp4", "proxy.wav":
		return HighAssetFileLimit
	case "receipt.json", "proxy.json":
		return HighMetadataLimit
	}
	return 0
}

func (p HighAssetFile) validate() error {
	if p.Bytes < 1 || p.Bytes > highAssetLimit(p.Name) || !digestRE.MatchString(p.SHA256) {
		return errors.New("invalid fixed-name asset file evidence")
	}
	return nil
}

func highAssetManifest(files []HighAssetFile) (map[string]HighAssetFile, error) {
	if len(files) < 2 || len(files) > 5 {
		return nil, errors.New("asset manifest file count")
	}
	m := make(map[string]HighAssetFile, len(files))
	var total int64
	for _, f := range files {
		if err := f.validate(); err != nil {
			return nil, err
		}
		if _, known := m[f.Name]; known {
			return nil, errors.New("duplicate asset file")
		}
		m[f.Name] = f
		total += f.Bytes
	}
	has := func(name string) bool { _, ok := m[name]; return ok }
	if total > HighAssetTotalLimit || !has("original.mp4") || !has("receipt.json") || (has("proxy.mp4") && has("proxy.wav")) || ((has("proxy.mp4") || has("proxy.wav")) != has("proxy.json")) {
		return nil, errors.New("incomplete or oversized asset manifest")
	}
	return m, nil
}

// Unlike an unbounded io.ReadFull loop, this helper rejects a reader
// that repeatedly returns no data and no error, and checks cancellation
// at each successful partial read.
func readHighAssetBlock(ctx context.Context, src io.Reader, b []byte) error {
	for n := 0; n < len(b); {
		if err := ctx.Err(); err != nil {
			return err
		}
		k, e := src.Read(b[n:])
		if k < 0 || k > len(b)-n {
			return errors.New("invalid source read count")
		}
		n += k
		if e != nil {
			if e == io.EOF && n == len(b) {
				return nil
			}
			return e
		}
		if k == 0 {
			return io.ErrNoProgress
		}
	}
	return nil
}

// copyHighAssetProof consumes precisely the independently declared byte count
// plus a one-byte EOF probe. A context-aware or closable upstream reader is
// still required to interrupt a reader blocked inside Read.
func copyHighAssetProof(ctx context.Context, dst io.Writer, src io.Reader, p HighAssetFile) error {
	if ctx == nil || dst == nil || src == nil {
		return errors.New("asset stream, destination and context required")
	}
	if err := p.validate(); err != nil {
		return err
	}
	h := sha256.New()
	buf := make([]byte, 1<<20)
	var n int64
	for n < p.Bytes {
		if err := ctx.Err(); err != nil {
			return err
		}
		k := int(min(int64(len(buf)), p.Bytes-n))
		e := readHighAssetBlock(ctx, src, buf[:k])
		// A short, partial or failed source is never accepted.
		if e != nil {
			return e
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		m, e := dst.Write(buf[:k])
		if e != nil {
			return e
		}
		if m != k {
			return io.ErrShortWrite
		}
		h.Write(buf[:k])
		n += int64(k)
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	var tail [1]byte
	k, e := src.Read(tail[:])
	if k != 0 || e != io.EOF {
		return errors.New("asset stream does not end at its declared byte count")
	}
	if hex.EncodeToString(h.Sum(nil)) != p.SHA256 {
		return errors.New("asset stream checksum differs")
	}
	return ctx.Err()
}
