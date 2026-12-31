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
	"path/filepath"

	"github.com/geminert6-art/cut/timeline2"
)

// ErrNotCanonicalPCM means that the fast path does not recognize this layout.
// It makes no statement about source integrity or decodability. A caller may
// use the existing fully verified decoder/spool path for such a source. A
// malformed canonical layout, failed receipt or media proof is a hard error.
var ErrNotCanonicalPCM = errors.New("stream audio: not canonical fixed-header PCM WAV")

const (
	canonicalHeaderBytes        = 44
	canonicalPCMPageBytes int64 = 256 << 10
)

// CanonicalPCM refers to a receipt-verified canonical WAV source, without a
// duplicate raw spool. Its backing path was supplied by the trusted private
// source-receipt layer, never a UI path. Evidence and per-page hashes are
// immutable after construction. Every read authenticates the PCM page from
// which it copies, so even a same-inode content change with restored size and
// modification time cannot silently alter selected bytes.
//
// A value can be copied and used to open independent concurrent slices. Each
// live slice holds at most a single independently verified PCM page in memory.
type CanonicalPCM struct {
	path     string
	identity os.FileInfo
	proof    PCMEvidence
	pages    [][sha256.Size]byte
}

func (p CanonicalPCM) Evidence() PCMEvidence { return p.proof }

func canonicalWAVHeader(h []byte, size, samples int64) error {
	if len(h) < 12 || !bytes.Equal(h[:4], []byte("RIFF")) || !bytes.Equal(h[8:12], []byte("WAVE")) {
		return ErrNotCanonicalPCM
	}
	if len(h) < canonicalHeaderBytes {
		return audioFail("truncated canonical WAV header")
	}
	// Strictly the layout written by wavHeader. RF64 is deliberately outside
	// this path; even a four-hour timeline fits ordinary RIFF at this profile.
	// Ancillary chunks, extended fmt chunks and multistream containers are
	// not interpreted or skipped by this reader.
	if string(h[12:16]) != "fmt " || binary.LittleEndian.Uint32(h[16:20]) != 16 || string(h[36:40]) != "data" {
		return ErrNotCanonicalPCM
	}
	if samples < 1 || samples > timeline2.MaxSamples {
		return audioFail("canonical WAV sample count outside limits")
	}
	want, e := wavHeader(samples)
	if e != nil {
		return e
	}
	// The full equality binds the byte-rate/block-size/bit-depth/RIFF sizes,
	// channel count and rate. Extra trailing bytes are never silently ignored.
	if !bytes.Equal(h, want) || size != canonicalHeaderBytes+samples*pcmPairBytes {
		return audioFail("canonical WAV header, duration or size differs")
	}
	return nil
}

func canonicalPageAt(total, index int64) (offset, count int64, ok bool) {
	if total < pcmPairBytes || total > timeline2.MaxSamples*pcmPairBytes || total%pcmPairBytes != 0 || index < 0 || index > (total-1)/canonicalPCMPageBytes {
		return 0, 0, false
	}
	offset = index * canonicalPCMPageBytes
	return offset, min(total-offset, canonicalPCMPageBytes), true
}

func (p CanonicalPCM) identityAt(f *os.File) error {
	at, e := os.Lstat(p.path)
	if e != nil || !at.Mode().IsRegular() || !sameFile(p.identity, at) {
		return audioFail("canonical PCM source identity changed")
	}
	if f != nil {
		st, e := f.Stat()
		if e != nil || !st.Mode().IsRegular() || !sameFile(p.identity, st) {
			return audioFail("canonical PCM handle identity changed")
		}
	}
	return nil
}

// VerifyCanonicalPCM qualifies an ordinary PCM-only source with the same
// independent stream inventory, frame clock, presentation and raw decode
// proofs used by SpoolSelectedPCM. It also hashes the header and every byte of
// the bounded PCM data section, comparing both decoder digests against the
// independently calculated on-disk PCM digest. If supplied, expected must
// equal the previous canonical PCM receipt. The return value owns no open
// descriptor; verification and later slice opens independently check identity.
func VerifyCanonicalPCM(ctx context.Context, t DirectTools, asset DirectAsset, a timeline2.Audio, maxAsset int64, expected *PCMEvidence) (CanonicalPCM, error) {
	var z CanonicalPCM
	if ctx == nil || !filepath.IsAbs(asset.Path) || filepath.Clean(asset.Path) != asset.Path || !filepath.IsAbs(t.FFmpeg) || !filepath.IsAbs(t.FFprobe) || maxAsset < 1 || asset.Bytes < 1 || asset.Bytes > maxAsset || !validDigest(asset.SHA256) ||
		a.Stream != 0 || a.Codec != "pcm_s16le" || a.Channels != 2 || a.SampleRate != 48000 || a.StartOffset != (timeline2.Time{Numerator: 0, Denominator: 1}) || a.DurationSamples < 1 || a.DurationSamples > timeline2.MaxSamples {
		return z, audioFail("verified canonical PCM input/profile required")
	}
	if e := ctx.Err(); e != nil {
		return z, e
	}
	if expected != nil && (expected.Samples != a.DurationSamples || expected.Bytes != a.DurationSamples*pcmPairBytes || !validDigest(expected.SHA256)) {
		return z, audioFail("expected PCM receipt shape differs")
	}
	prior, e := os.Lstat(asset.Path)
	if e != nil || !prior.Mode().IsRegular() || prior.Size() != asset.Bytes {
		return z, audioFail("canonical PCM original receipt size or type differs")
	}
	f, e := os.Open(asset.Path)
	if e != nil {
		return z, e
	}
	defer f.Close()
	p := CanonicalPCM{path: asset.Path, identity: prior}
	if e = p.identityAt(f); e != nil {
		return z, e
	}
	var h [canonicalHeaderBytes]byte
	n, e := io.ReadFull(f, h[:])
	if e != nil && e != io.EOF && e != io.ErrUnexpectedEOF {
		return z, e
	}
	if e = canonicalWAVHeader(h[:n], prior.Size(), a.DurationSamples); e != nil {
		return z, e
	}
	total := a.DurationSamples * pcmPairBytes
	p.pages = make([][sha256.Size]byte, (total+canonicalPCMPageBytes-1)/canonicalPCMPageBytes)
	original, pcm := sha256.New(), sha256.New()
	original.Write(h[:])
	buf := make([]byte, min(total, canonicalPCMPageBytes))
	for i := range p.pages {
		if e = ctx.Err(); e != nil {
			return z, e
		}
		off, count, ok := canonicalPageAt(total, int64(i))
		if !ok {
			return z, audioFail("canonical PCM page geometry invalid")
		}
		b := buf[:count]
		read, x := f.ReadAt(b, canonicalHeaderBytes+off)
		if x != nil || int64(read) != count {
			return z, audioFail("canonical PCM page was truncated")
		}
		p.pages[i] = sha256.Sum256(b)
		original.Write(b)
		pcm.Write(b)
	}
	if e = p.identityAt(f); e != nil {
		return z, e
	}
	wholeHash := hex.EncodeToString(original.Sum(nil))
	if wholeHash != asset.SHA256 {
		return z, audioFail("canonical WAV original SHA differs")
	}
	p.proof = PCMEvidence{Samples: a.DurationSamples, Bytes: total, SHA256: hex.EncodeToString(pcm.Sum(nil))}
	if expected != nil && p.proof != *expected {
		return z, audioFail("canonical PCM digest differs from expected receipt")
	}

	for _, raw := range []bool{false, true} {
		if e = ctx.Err(); e != nil {
			return z, e
		}
		if e = p.identityAt(f); e != nil {
			return z, e
		}
		if e = probeSelectedPCM(ctx, t, asset.Path, a, raw); e != nil {
			return z, e
		}
		if e = verifyPCMFrames(ctx, t, asset.Path, a.DurationSamples, raw); e != nil {
			return z, e
		}
		ref := sha256.New()
		w := &cappedWriter{w: ref, left: total}
		if e = decodeSelectedPCM(ctx, t, asset.Path, raw, w); e != nil {
			return z, e
		}
		if w.n != total || hex.EncodeToString(ref.Sum(nil)) != p.proof.SHA256 {
			return z, audioFail("canonical PCM independent decode differs")
		}
	}
	after, st, e := digestOrdinary(ctx, asset.Path, maxAsset)
	if e != nil {
		return z, e
	}
	if after != wholeHash || !sameFile(prior, st) {
		return z, audioFail("canonical PCM original changed during proof")
	}
	if e = p.identityAt(f); e != nil {
		return z, e
	}
	if e = ctx.Err(); e != nil {
		return z, e
	}
	return p, nil
}

type canonicalPCMReader struct {
	parent             CanonicalPCM
	ctx                context.Context
	f                  *os.File
	start, end, cursor int64
	page               int64
	cache              []byte
}

// Slice opens exactly [SourceStartSample, SourceEndSample) on the unchanged
// underlying verified source. It implements PCMSlice conventions: each read
// returns selected bytes only; no header, prefix, suffix, silent padding or
// read-ahead visible to callers.
func (p CanonicalPCM) Slice(ctx context.Context, a timeline2.AudioInterval) (io.ReadCloser, error) {
	if ctx == nil || p.identity == nil || p.proof.Samples < 1 || p.proof.Bytes != p.proof.Samples*pcmPairBytes || len(p.pages) == 0 || a.Stream != 0 || a.SourceStartSample < 0 || a.SourceEndSample <= a.SourceStartSample || a.SourceEndSample > p.proof.Samples {
		return nil, audioFail("invalid canonical PCM selected range")
	}
	if e := ctx.Err(); e != nil {
		return nil, e
	}
	if e := p.identityAt(nil); e != nil {
		return nil, e
	}
	f, e := os.Open(p.path)
	if e != nil {
		return nil, e
	}
	if e = p.identityAt(f); e != nil {
		f.Close()
		return nil, e
	}
	start, end := a.SourceStartSample*pcmPairBytes, a.SourceEndSample*pcmPairBytes
	return &canonicalPCMReader{parent: p, ctx: ctx, f: f, start: start, end: end, cursor: start, page: -1}, nil
}

func (r *canonicalPCMReader) Read(b []byte) (int, error) {
	if r.f == nil {
		return 0, os.ErrClosed
	}
	if e := r.ctx.Err(); e != nil {
		return 0, e
	}
	if e := r.parent.identityAt(r.f); e != nil {
		return 0, e
	}
	if r.cursor == r.end {
		return 0, io.EOF
	}
	if len(b) == 0 {
		return 0, nil
	}
	page := r.cursor / canonicalPCMPageBytes
	off, count, ok := canonicalPageAt(r.parent.proof.Bytes, page)
	if !ok || page >= int64(len(r.parent.pages)) {
		return 0, audioFail("canonical PCM page outside proof")
	}
	if page != r.page {
		// Authenticate the page before returning even one byte. A single-page
		// cache avoids repeating hash work for the mixer's small read blocks.
		r.page = -1
		if cap(r.cache) < int(count) {
			r.cache = make([]byte, count)
		} else {
			r.cache = r.cache[:count]
		}
		n, e := r.f.ReadAt(r.cache, canonicalHeaderBytes+off)
		if e != nil || int64(n) != count {
			return 0, audioFail("canonical PCM slice truncated")
		}
		if sha256.Sum256(r.cache) != r.parent.pages[page] {
			return 0, audioFail("canonical PCM selected page digest differs")
		}
		r.page = page
	}
	if e := r.parent.identityAt(r.f); e != nil {
		return 0, e
	}
	if e := r.ctx.Err(); e != nil {
		return 0, e
	}
	within := r.cursor - off
	n := min(int64(len(b)), count-within, r.end-r.cursor)
	copy(b, r.cache[within:within+n])
	r.cursor += n
	return int(n), nil
}
func (r *canonicalPCMReader) Close() error {
	if r.f == nil {
		return nil
	}
	e := r.f.Close()
	r.f = nil
	r.cache = nil
	return e
}
