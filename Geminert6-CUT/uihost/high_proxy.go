package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"github.com/geminert6-art/cut/streammedia"
	"github.com/geminert6-art/cut/timeline2"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const highProxyVersion = "cut.high.proxy.1"
const highMaxProxy int64 = 256 << 20

type highProxyReceipt struct {
	Format   string                          `json:"format"`
	Evidence streammedia.SourceProxyEvidence `json:"evidence"`
}
type highProxyRecord struct {
	Receipt highProxyReceipt
	Info    os.FileInfo
}
type highProxyView struct {
	streammedia.SourceProxyEvidence
	URL string `json:"url"`
}

func proxyName(kind string) string {
	if kind == "audio" {
		return "proxy.wav"
	}
	return "proxy.mp4"
}
func (a *highRecord) proxyValid(p highProxyReceipt) bool {
	if a == nil || p.Format != highProxyVersion || p.Evidence.Bytes > highMaxProxy || !p.Evidence.ValidFor(a.Receipt.Source, a.renderAsset().SHA256) {
		return false
	}
	if p.Evidence.Kind == "audio" {
		return a.Receipt.PCM != nil && p.Evidence.PCMSHA256 == a.Receipt.PCM.SHA256 && p.Evidence.SourceSamples == a.Receipt.PCM.Samples && p.Evidence.Bytes == a.Receipt.PCM.Bytes+44
	}
	return true
}
func loadHighProxy(ctx context.Context, a *highRecord) (*highProxyRecord, error) {
	b, e := readFileBounded(filepath.Join(a.Dir, "proxy.json"), maxReceipt)
	if e != nil {
		return nil, e
	}
	var p highProxyReceipt
	if e = strictStruct(b, &p); e != nil || !a.proxyValid(p) {
		return nil, errors.New("proxy receipt mismatch")
	}
	raw, e := json.Marshal(p)
	if e != nil || !bytes.Equal(raw, b) {
		return nil, errors.New("noncanonical proxy receipt")
	}
	sha, i, e := highHash(ctx, filepath.Join(a.Dir, proxyName(p.Evidence.Kind)), highMaxProxy)
	if e != nil || sha != p.Evidence.SHA256 || i.Size() != p.Evidence.Bytes {
		return nil, errors.New("proxy bytes differ")
	}
	return &highProxyRecord{p, i}, nil
}
func (a *highRecord) proxyView(src timeline2.Source) *highProxyView {
	if !a.available(src) || a.Proxy == nil || !a.proxyValid(a.Proxy.Receipt) {
		return nil
	}
	p := a.Proxy.Receipt.Evidence
	i, e := os.Lstat(filepath.Join(a.Dir, proxyName(p.Kind)))
	if e != nil || !highIdentity(i, a.Proxy.Info) {
		return nil
	}
	return &highProxyView{p, "/high/media/" + src.AssetID}
}
func (h *highWorkspace) prepareProxy(j *highImport, src timeline2.Source, pcm *streammedia.PCMEvidence, sha string, norm *highNormalized) ([]string, error) {
	if j.Ctx.Err() != nil {
		return nil, nil
	}
	opts := streammedia.SourceProxyOptions{MaxAssetBytes: highMaxAsset, MaxProxyBytes: highMaxProxy, MaxDecodedFrames: 100000, MaxPCMDecodeSamples: 12 * timeline2.MaxSamples, TargetLongSide: 960, ExpectedPCM: pcm}
	kind := "video"
	if src.Audio != nil {
		kind = "audio"
		if pcm == nil || pcm.Bytes > highMaxProxy-44 {
			return nil, nil
		}
		opts.MaxProxyBytes = pcm.Bytes + 44
	}
	used, e := highUsage(j.Project)
	free, x := highFree(j.Project.Dir)
	if e != nil || x != nil || opts.MaxProxyBytes > free-highReserveFloor || opts.MaxProxyBytes > highMaxProject-used-maxReceipt {
		return nil, nil
	}
	ctx, cancel := context.WithTimeout(j.Ctx, 90*time.Second)
	defer cancel()
	name := proxyName(kind)
	path := filepath.Join(j.Stage, name)
	asset := streammedia.DirectAsset{Path: filepath.Join(j.Stage, "original.mp4"), SHA256: sha, Bytes: j.Total}
	if norm != nil {
		asset = streammedia.DirectAsset{Path: filepath.Join(j.Stage, normalizedName(src)), SHA256: norm.SHA256, Bytes: norm.Bytes}
	}
	ev, e := streammedia.BuildSourceProxy(ctx, streammedia.DirectTools{FFmpeg: h.tools.FFmpeg, FFprobe: h.tools.FFprobe}, asset, src, path, opts)
	if e != nil {
		return nil, nil
	}
	p := highProxyReceipt{highProxyVersion, ev}
	b, e := json.Marshal(p)
	if e != nil {
		return nil, e
	}
	if e = writeNew(filepath.Join(j.Stage, "proxy.json"), b); e != nil {
		return nil, e
	}
	return []string{name, "proxy.json"}, nil
}
func (h *highWorkspace) serveProxy(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimPrefix(r.URL.Path, "/high/media/")
	if !assetID.MatchString(id) {
		fail(w, 404, "Verified source preview unavailable")
		return
	}
	h.mu.Lock()
	if h.closing || h.active == nil {
		h.mu.Unlock()
		fail(w, 404, "Verified source preview unavailable")
		return
	}
	d, e := h.active.J.Document()
	var src timeline2.Source
	found := false
	if e == nil {
		for _, s := range d.Sources {
			if s.AssetID == id {
				src = s
				found = true
				break
			}
		}
	}
	a := h.active.Records[id]
	if !found || a == nil {
		h.mu.Unlock()
		fail(w, 404, "Verified source preview unavailable")
		return
	}
	v := a.proxyView(src)
	if v == nil {
		h.mu.Unlock()
		fail(w, 404, "Verified source preview unavailable")
		return
	}
	f, i, e := openOrdinary(filepath.Join(a.Dir, proxyName(v.Kind)), highMaxProxy)
	if e != nil || !highIdentity(i, a.Proxy.Info) || i.Size() != v.Bytes {
		if f != nil {
			f.Close()
		}
		h.mu.Unlock()
		fail(w, 404, "Verified proxy changed")
		return
	}
	h.wg.Add(1)
	h.mu.Unlock()
	defer h.wg.Done()
	defer f.Close()
	w.Header().Set("Content-Type", v.MIME)
	w.Header().Set("Content-Disposition", "inline")
	_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(time.Minute))
	http.ServeContent(w, r, proxyName(v.Kind), i.ModTime(), f)
}
