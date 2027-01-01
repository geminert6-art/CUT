package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"github.com/geminert6-art/cut/stillmedia"
	"github.com/geminert6-art/cut/streammedia"
	"github.com/geminert6-art/cut/timeline2"
	"io"
	"os"
	"path/filepath"
	"reflect"
)

const highMaxAsset int64 = 8 << 30
const highMaxProject int64 = 32 << 30
const highReceiptFormat = "cut.high.source.2"

type highNormalized struct {
	SHA256            string                       `json:"sha256"`
	Bytes             int64                        `json:"bytes"`
	OriginalCodec     string                       `json:"originalCodec"`
	OriginalContainer string                       `json:"originalContainer"`
	VideoProof        *streammedia.NormalizedVideo `json:"videoProof,omitempty"`
}
type highReceipt struct {
	Format     string                   `json:"format"`
	Label      string                   `json:"label"`
	Source     timeline2.Source         `json:"source"`
	SHA256     string                   `json:"sha256"`
	Bytes      int64                    `json:"bytes"`
	PCM        *streammedia.PCMEvidence `json:"pcm,omitempty"`
	Normalized *highNormalized          `json:"normalized,omitempty"`
	StillProof *stillmedia.Info         `json:"stillProof,omitempty"`
}
type highRecord struct {
	Receipt         highReceipt
	Dir             string
	Info            os.FileInfo
	Proxy           *highProxyRecord
	NormalizedInfo  os.FileInfo
	nativeAvailable func() bool
}
type highSourceView struct {
	AssetID      string         `json:"assetId"`
	Label        string         `json:"label"`
	Kind         string         `json:"kind"`
	SHA256       string         `json:"sha256,omitempty"`
	Bytes        int64          `json:"bytes,omitempty"`
	Available    bool           `json:"available"`
	Proxy        *highProxyView `json:"proxy,omitempty"`
	RenderSHA256 string         `json:"renderSha256,omitempty"`
	Normalized   bool           `json:"normalized,omitempty"`
	Still        bool           `json:"still,omitempty"`
}

func highIdentity(a, b os.FileInfo) bool {
	return a != nil && b != nil && a.Mode().IsRegular() && b.Mode().IsRegular() && os.SameFile(a, b) && a.Size() == b.Size() && a.ModTime().Equal(b.ModTime())
}
func highHash(ctx context.Context, path string, max int64) (string, os.FileInfo, error) {
	if ctx == nil {
		return "", nil, errors.New("context required")
	}
	f, i, e := openOrdinary(path, max)
	if e != nil {
		return "", nil, e
	}
	defer f.Close()
	if i.Size() < 1 {
		return "", nil, errors.New("empty original")
	}
	h := sha256.New()
	buf := make([]byte, 1<<20)
	var n int64
	for {
		if e = ctx.Err(); e != nil {
			return "", nil, e
		}
		k, x := f.Read(buf)
		if k > 0 {
			n += int64(k)
			if n > i.Size() {
				return "", nil, errors.New("file grew")
			}
			h.Write(buf[:k])
		}
		if x == io.EOF {
			break
		}
		if x != nil {
			return "", nil, x
		}
	}
	after, e := f.Stat()
	at, x := os.Lstat(path)
	if e != nil || x != nil || n != i.Size() || !highIdentity(i, after) || !highIdentity(i, at) {
		return "", nil, errors.New("file changed")
	}
	return hex.EncodeToString(h.Sum(nil)), i, nil
}
func (a *highRecord) available(s timeline2.Source) bool {
	if a == nil || !reflect.DeepEqual(s, a.Receipt.Source) {
		return false
	}
	if a.nativeAvailable != nil {
		return a.nativeAvailable()
	}
	i, e := os.Lstat(filepath.Join(a.Dir, "original.mp4"))
	if e != nil || !highIdentity(a.Info, i) {
		return false
	}
	if a.Receipt.Normalized != nil {
		j, x := os.Lstat(filepath.Join(a.Dir, normalizedName(a.Receipt.Source)))
		return x == nil && highIdentity(a.NormalizedInfo, j)
	}
	return true
}

// Shared strict semantic receipt decoding. Platform handles provide the
// bounded bytes, followed by independent original file verification.
func decodeHighReceipt(b []byte, src timeline2.Source) (highReceipt, error) {
	return decodeHighReceiptProfile(b, src, false)
}
func decodeHighReceiptProfile(b []byte, src timeline2.Source, paired bool) (highReceipt, error) {
	var r highReceipt
	if e := strictStruct(b, &r); e != nil {
		return highReceipt{}, e
	}
	raw, e := json.Marshal(r)
	if e != nil || !bytes.Equal(raw, b) || r.Format != highReceiptFormat || label(r.Label) != r.Label || r.Bytes < 1 || r.Bytes > highMaxAsset || !hexDigest.MatchString(r.SHA256) || !reflect.DeepEqual(src, r.Source) {
		return highReceipt{}, errors.New("asset receipt mismatch")
	}
	if src.Still != nil {
		sp := r.StillProof
		if src.Video != nil || src.Audio != nil || r.PCM != nil || r.Normalized != nil || sp == nil || sp.SHA256 != r.SHA256 || sp.Bytes != r.Bytes || sp.Format != src.Still.Format || sp.Width != src.Still.Width || sp.Height != src.Still.Height || sp.HasAlpha != src.Still.HasAlpha || !hexDigest.MatchString(sp.RGBASHA256) {
			return highReceipt{}, errors.New("still receipt mismatch")
		}
	} else if r.StillProof != nil {
		return highReceipt{}, errors.New("unexpected still receipt")
	}
	if paired && (!timeline2.PairedPilotSource(src) || r.Normalized != nil || r.Bytes > streammedia.NativePairedSourceBytes) {
		return highReceipt{}, errors.New("unsupported linked original receipt")
	}
	if src.Audio != nil {
		if (!paired && src.Video != nil) || r.PCM == nil || r.PCM.Samples != src.Audio.DurationSamples || r.PCM.Bytes != r.PCM.Samples*4 || !hexDigest.MatchString(r.PCM.SHA256) {
			return highReceipt{}, errors.New("PCM receipt mismatch")
		}
	} else if r.PCM != nil {
		return highReceipt{}, errors.New("unexpected PCM receipt")
	}
	return r, nil
}
func loadHighRecord(ctx context.Context, dir string, src timeline2.Source) (*highRecord, error) {
	if !assetID.MatchString(src.AssetID) || ordinaryDir(dir) != nil {
		return nil, errors.New("Invalid asset directory")
	}
	b, e := readFileBounded(filepath.Join(dir, "receipt.json"), maxReceipt)
	if e != nil {
		return nil, e
	}
	r, e := decodeHighReceipt(b, src)
	if e != nil {
		return nil, e
	}
	sha, i, e := highHash(ctx, filepath.Join(dir, "original.mp4"), highMaxAsset)
	if e != nil || sha != r.SHA256 || i.Size() != r.Bytes {
		return nil, errors.New("original receipt differs")
	}
	record := &highRecord{Receipt: r, Dir: dir, Info: i}
	if src.Still != nil {
		if _, e := streammedia.DecodeSelectedStill(ctx, record.renderAsset(), *src.Still); e != nil {
			return nil, e
		}
		return record, nil
	}
	if r.Normalized != nil {
		n := r.Normalized
		if !hexDigest.MatchString(n.SHA256) || n.Bytes < 1 || n.Bytes > highMaxAsset || n.OriginalCodec == "" || n.OriginalContainer == "" {
			return nil, errors.New("normalized receipt mismatch")
		}
		if src.Audio != nil {
			if r.PCM == nil || n.VideoProof != nil || n.Bytes != r.PCM.Bytes+44 {
				return nil, errors.New("normalized PCM receipt mismatch")
			}
		} else if src.Video != nil {
			v := n.VideoProof
			if v == nil || v.OriginalSHA256 != r.SHA256 || v.NormalizedSHA256 != n.SHA256 || v.Bytes != n.Bytes || v.OriginalCodec != n.OriginalCodec || v.OriginalContainer != n.OriginalContainer || !reflect.DeepEqual(v.Video, *src.Video) || v.SourceFrames != src.Video.FrameCount || !hexDigest.MatchString(v.SourceYUVSHA256) || !hexDigest.MatchString(v.DecodedYUVSHA256) || v.ComparedSamples < 1 {
				return nil, errors.New("normalized video proof mismatch")
			}
		} else {
			return nil, errors.New("normalized source missing")
		}
		nh, ni, x := highHash(ctx, filepath.Join(dir, normalizedName(src)), highMaxAsset)
		if x != nil || nh != n.SHA256 || ni.Size() != n.Bytes {
			return nil, errors.New("normalized derivative changed")
		}
		record.NormalizedInfo = ni
	}

	record.Proxy, _ = loadHighProxy(ctx, record)
	return record, nil
}
func (p *highProject) views(d timeline2.Document) []highSourceView {
	out := []highSourceView{}
	for _, s := range d.Sources {
		kind := "video"
		if s.Audio != nil {
			kind = "audio"
			if s.Video != nil {
				kind = "paired-av"
			}
		}
		v := highSourceView{AssetID: s.AssetID, Kind: kind, Label: "Original unavailable", Still: s.Still != nil}
		if a := p.Records[s.AssetID]; a != nil {
			v.Label = a.Receipt.Label
			if a.available(s) {
				v.Available = true
				v.SHA256 = a.Receipt.SHA256
				v.Bytes = a.Receipt.Bytes
				v.Proxy = a.proxyView(s)
				v.Normalized = a.Receipt.Normalized != nil
				if v.Normalized {
					v.RenderSHA256 = a.Receipt.Normalized.SHA256
				}
			}
		}
		out = append(out, v)
	}
	return out
}

func normalizedName(s timeline2.Source) string {
	if s.Video != nil {
		return "normalized.mp4"
	}
	return "normalized.wav"
}

func (a *highRecord) renderAsset() streammedia.DirectAsset {
	if a.Receipt.Normalized != nil {
		return streammedia.DirectAsset{Path: filepath.Join(a.Dir, normalizedName(a.Receipt.Source)), SHA256: a.Receipt.Normalized.SHA256, Bytes: a.Receipt.Normalized.Bytes}
	}
	r := streammedia.DirectAsset{Path: filepath.Join(a.Dir, "original.mp4"), SHA256: a.Receipt.SHA256, Bytes: a.Receipt.Bytes}
	if a.Receipt.StillProof != nil {
		r.StillRGBASHA256 = a.Receipt.StillProof.RGBASHA256
	}
	return r
}
