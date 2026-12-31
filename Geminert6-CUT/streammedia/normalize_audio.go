package streammedia

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/geminert6-art/cut/timeline"
	"github.com/geminert6-art/cut/timeline2"
	"io"
	"math/big"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

type NormalizedAudio struct {
	OriginalSHA256, NormalizedSHA256 string
	Bytes                            int64
	Audio                            timeline2.Audio
	PCM                              PCMEvidence
	OriginalCodec, OriginalContainer string
}
type AudioNormalizeOptions struct{ MaxOriginalBytes, MaxNormalizedBytes, MaxSamples int64 }
type audioInventory struct {
	Streams []struct {
		Index    *int   `json:"index"`
		Type     string `json:"codec_type"`
		Codec    string `json:"codec_name"`
		Rate     string `json:"sample_rate"`
		Channels int    `json:"channels"`
		Start    *int64 `json:"start_pts"`
		Duration *int64 `json:"duration_ts"`
		TimeBase string `json:"time_base"`
	} `json:"streams"`
	Format struct {
		Name string `json:"format_name"`
	} `json:"format"`
}

func normalizedInput(path string) ([]string, string, error) {
	f, e := os.Open(path)
	if e != nil {
		return nil, "", e
	}
	defer f.Close()
	var h [16]byte
	if _, e = io.ReadFull(f, h[:]); e != nil {
		return nil, "", e
	}
	kind := ""
	switch {
	case bytes.Equal(h[:4], []byte("RIFF")) && bytes.Equal(h[8:12], []byte("WAVE")):
		kind = "wav"
	case bytes.Equal(h[:4], []byte("fLaC")):
		kind = "flac"
	case bytes.Equal(h[:4], []byte("OggS")):
		kind = "ogg"
	case bytes.Equal(h[4:8], []byte("ftyp")):
		kind = "mov"
	case bytes.Equal(h[:3], []byte("ID3")) || h[0] == 0xff && h[1]&0xe0 == 0xe0:
		kind = "mpeg-audio"
	default:
		return nil, "", audioFail("unsupported selected audio container")
	}
	if kind == "mov" {
		return localMOVArgs(path, false), kind, nil
	}
	if kind == "mpeg-audio" {
		return []string{"-protocol_whitelist", "file,pipe", "-format_whitelist", "mp3,aac,flac", "-i", path}, kind, nil
	}
	return []string{"-protocol_whitelist", "file,pipe", "-format_whitelist", kind, "-f", kind, "-i", path}, kind, nil
}
func NormalizeSelectedAudio(ctx context.Context, t DirectTools, asset DirectAsset, dest string, o AudioNormalizeOptions) (NormalizedAudio, error) {
	var z NormalizedAudio
	if ctx == nil || !filepath.IsAbs(t.FFmpeg) || !filepath.IsAbs(t.FFprobe) || !filepath.IsAbs(dest) || filepath.Clean(dest) != dest || o.MaxOriginalBytes < 1 || o.MaxNormalizedBytes < 1 || o.MaxSamples < 1 || o.MaxSamples > timeline2.MaxSamples {
		return z, audioFail("explicit private normalization limits required")
	}
	// Caller must own the fresh private staging directory. An existing final
	// filename is never overwritten by FFmpeg or by our cleanup.
	if _, e := os.Lstat(dest); !os.IsNotExist(e) {
		return z, audioFail("normalized destination already exists")
	}
	parent, e := os.Lstat(filepath.Dir(dest))
	if e != nil || !parent.IsDir() || parent.Mode()&os.ModeSymlink != 0 || (runtime.GOOS != "windows" && parent.Mode().Perm()&0077 != 0) {
		return z, audioFail("private normalizer directory required")
	}
	h, prior, e := digestOrdinary(ctx, asset.Path, o.MaxOriginalBytes)
	if e != nil || h != asset.SHA256 || prior.Size() != asset.Bytes {
		return z, audioFail("selected original receipt differs")
	}
	args, kind, e := normalizedInput(asset.Path)
	if e != nil {
		return z, e
	}
	probe := append([]string{"-v", "error", "-show_entries", "stream=index,codec_type,codec_name,sample_rate,channels,start_pts,duration_ts,time_base:format=format_name", "-of", "json"}, args...)
	out := limitedCapture{limit: 64 << 10}
	if e = directRun(ctx, t.FFprobe, &out, probe); e != nil {
		return z, e
	}
	var inventory audioInventory
	if e = json.Unmarshal(out.Bytes(), &inventory); e != nil || len(inventory.Streams) != 1 {
		return z, audioFail("normalizer requires exactly one audio-only stream")
	}
	s := inventory.Streams[0]
	if s.Index == nil || *s.Index != 0 || s.Type != "audio" || (s.Channels != 1 && s.Channels != 2) {
		return z, audioFail("only mono/stereo audio-only normalization qualified")
	}
	switch s.Codec {
	case "pcm_s16le", "pcm_s24le", "pcm_f32le", "mp3", "aac", "flac", "vorbis", "opus":
	default:
		return z, audioFail("audio codec not qualified")
	}
	if kind == "mpeg-audio" && !strings.Contains(" mp3 aac flac ", " "+s.Codec+" ") {
		return z, audioFail("unexpected compressed audio codec")
	}
	decode := append(directBase(), args...)
	decode = append(decode, "-map", "0:a:0", "-vn", "-sn", "-dn")
	var presented int64
	if kind == "mov" && s.Codec == "aac" {
		if s.Start == nil || *s.Start != 0 || s.Duration == nil || *s.Duration < 1 {
			return z, audioFail("AAC MOV presentation clock not qualified")
		}
		base, e := timeline.ParseTime(s.TimeBase)
		if e != nil || !base.Valid() || base.Numerator < 1 {
			return z, audioFail("invalid AAC media time base")
		}
		r := new(big.Rat).Mul(base.Rat(), new(big.Rat).SetInt64(*s.Duration))
		r.Mul(r, new(big.Rat).SetInt64(48000))
		q, rem := new(big.Int), new(big.Int)
		q.QuoRem(r.Num(), r.Denom(), rem)
		if rem.Lsh(rem, 1).Cmp(r.Denom()) >= 0 {
			q.Add(q, big.NewInt(1))
		}
		if !q.IsInt64() || q.Sign() <= 0 || q.Int64() > o.MaxSamples {
			return z, audioFail("AAC presentation bound exceeded")
		}
		presented = q.Int64()
		decode = append(decode, "-af", fmt.Sprintf("aresample=48000,atrim=end_sample=%d,asetpts=N/SR/TB", presented))
	}
	decode = append(decode, "-ar", "48000", "-ac", "2", "-c:a", "pcm_s16le", "-f", "s16le", "pipe:1")
	reference := sha256.New()
	w := &cappedWriter{w: reference, left: o.MaxSamples * 4}
	if e = directRun(ctx, t.FFmpeg, w, decode); e != nil || w.n < 4 || w.n%4 != 0 {
		return z, audioFail("selected audio decode exceeded bounds or failed")
	}
	n := w.n / 4
	if presented > 0 && n != presented {
		return z, audioFail("normalized AAC presentation sample count differs")
	}
	pcm := PCMEvidence{Samples: n, Bytes: w.n, SHA256: hex.EncodeToString(reference.Sum(nil))}
	if pcm.Bytes > o.MaxNormalizedBytes-65536 {
		return z, audioFail("normalized PCM exceeds working byte ceiling")
	}
	// Canonical PCM WAV is written directly into an exclusive, app-owned file.
	// The second independent decode must exactly match the first PCM proof.
	f, e := os.OpenFile(dest, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if e != nil {
		return z, e
	}
	identity, e := f.Stat()
	if e != nil {
		f.Close()
		return z, e
	}
	ok := false
	defer func() {
		_ = f.Close()
		if !ok {
			if at, x := os.Lstat(dest); x == nil && at.Mode().IsRegular() && os.SameFile(at, identity) {
				_ = os.Remove(dest)
			}
		}
	}()
	head, e := wavHeader(n)
	if e != nil {
		return z, e
	}
	if k, x := f.Write(head); x != nil || k != len(head) {
		return z, audioFail("normalized WAV header write failed")
	}
	second := sha256.New()
	outPCM := &cappedWriter{w: io.MultiWriter(f, second), left: pcm.Bytes}
	if e = directRun(ctx, t.FFmpeg, outPCM, decode); e != nil || outPCM.n != pcm.Bytes || hex.EncodeToString(second.Sum(nil)) != pcm.SHA256 {
		return z, audioFail("independent normalized PCM differs")
	}
	if e = f.Sync(); e != nil {
		return z, e
	}
	if e = f.Close(); e != nil {
		return z, e
	}
	normalized, i, e := digestOrdinary(ctx, dest, o.MaxNormalizedBytes)
	if e != nil || !os.SameFile(i, identity) || i.Size() != pcm.Bytes+44 {
		return z, audioFail("normalized candidate identity differs")
	}
	a, proof, e := DiscoverDirectPCM(ctx, t, DirectAsset{Path: dest, SHA256: normalized, Bytes: i.Size()}, o.MaxNormalizedBytes, n)
	if e != nil || proof != pcm {
		return z, audioFail("normalized audio does not preserve exact reference PCM")
	}
	after, final, e := digestOrdinary(ctx, asset.Path, o.MaxOriginalBytes)
	if e != nil || after != h || !sameFile(prior, final) {
		return z, audioFail("selected original changed")
	}
	p, e := os.OpenFile(dest, os.O_RDWR, 0)
	if e != nil {
		return z, e
	}
	info, e := p.Stat()
	if e != nil || !sameFile(i, info) {
		p.Close()
		return z, audioFail("normalized candidate changed")
	}
	e = p.Sync()
	ce := p.Close()
	if e != nil || ce != nil {
		return z, errors.Join(e, ce)
	}
	if e = ctx.Err(); e != nil {
		return z, e
	}
	ok = true
	return NormalizedAudio{OriginalSHA256: h, NormalizedSHA256: normalized, Bytes: i.Size(), Audio: a, PCM: proof, OriginalCodec: s.Codec, OriginalContainer: inventory.Format.Name}, nil
}
