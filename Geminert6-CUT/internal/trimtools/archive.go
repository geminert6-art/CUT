// Package trimtools verifies two already-installed local media tools against
// the exact publisher archive used in CUT's native Windows CI. It never
// fetches, extracts, writes, or executes anything.
package trimtools

import (
	"archive/zip"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
)

const PublisherSHA256 = "d760e1b3574402ed18b4865851f87d87e73965a982e6453212df8621fed1c508"
const MaxArchive int64 = 512 << 20
const MaxTool int64 = 512 << 20
const bin = "ffmpeg-7.1.1-full_build/bin/"

type File struct {
	Size   int64
	SHA256 [32]byte
}
type Pair struct{ FFmpeg, FFprobe File }

// The caller holds archive, ffmpeg and ffprobe against modification while in use.
func Approved(r io.ReaderAt, size int64) (Pair, error) { return approved(r, size, PublisherSHA256) }
func approved(r io.ReaderAt, size int64, expected string) (Pair, error) {
	var p Pair
	if r == nil || size < 1 || size > MaxArchive {
		return p, errors.New("media archive outside size limit")
	}
	h := sha256.New()
	n, e := io.Copy(h, io.NewSectionReader(r, 0, size))
	if e != nil || n != size || hex.EncodeToString(h.Sum(nil)) != expected {
		return p, errors.New("archive differs from approved Gyan 7.1.1 full-build ZIP")
	}
	z, e := zip.NewReader(r, size)
	if e != nil {
		return p, e
	}
	for _, f := range z.File {
		var dest *File
		switch f.Name {
		case bin + "ffmpeg.exe":
			dest = &p.FFmpeg
		case bin + "ffprobe.exe":
			dest = &p.FFprobe
		default:
			continue
		}
		if dest.Size != 0 || !f.Mode().IsRegular() || f.UncompressedSize64 < 1 || f.UncompressedSize64 > uint64(MaxTool) {
			return Pair{}, errors.New("unexpected tool member")
		}
		in, e := f.Open()
		if e != nil {
			return Pair{}, e
		}
		hash := sha256.New()
		n, e := io.Copy(hash, io.LimitReader(in, int64(f.UncompressedSize64)+1))
		ce := in.Close()
		if e != nil || ce != nil || uint64(n) != f.UncompressedSize64 {
			return Pair{}, errors.New("incomplete tool member")
		}
		dest.Size = n
		copy(dest.SHA256[:], hash.Sum(nil))
	}
	if p.FFmpeg.Size == 0 || p.FFprobe.Size == 0 {
		return Pair{}, errors.New("approved tool pair missing")
	}
	return p, nil
}
func (f File) Matches(r io.Reader, size int64) bool {
	if r == nil || size < 1 || size > MaxTool || size != f.Size {
		return false
	}
	h := sha256.New()
	n, e := io.Copy(h, io.LimitReader(r, size+1))
	var actual [32]byte
	copy(actual[:], h.Sum(nil))
	return e == nil && n == size && actual == f.SHA256
}
