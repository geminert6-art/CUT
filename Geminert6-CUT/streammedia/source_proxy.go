package streammedia

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"github.com/geminert6-art/cut/timeline2"
	"io"
	"os"
	"path/filepath"
	"runtime"
)

type SourceProxyEvidence struct {
	AssetID         string          `json:"assetId"`
	SourceSHA256    string          `json:"sourceSha256"`
	SHA256          string          `json:"sha256"`
	Bytes           int64           `json:"bytes"`
	Kind            string          `json:"kind"`
	MIME            string          `json:"mime"`
	Width           int             `json:"width,omitempty"`
	Height          int             `json:"height,omitempty"`
	SourceFrames    int64           `json:"sourceFrames,omitempty"`
	Frames          int64           `json:"frames,omitempty"`
	SourceFrameRate *timeline2.Time `json:"sourceFrameRate,omitempty"`
	FrameRate       *timeline2.Time `json:"frameRate,omitempty"`
	OrdinalStep     int64           `json:"ordinalStep,omitempty"`
	SourceSamples   int64           `json:"sourceSamples,omitempty"`
	SampleRate      int             `json:"sampleRate,omitempty"`
	Channels        int             `json:"channels,omitempty"`
	PCMSHA256       string          `json:"pcmSha256,omitempty"`
}
type SourceProxyOptions struct {
	MaxAssetBytes, MaxProxyBytes, MaxDecodedFrames, MaxPCMDecodeSamples int64
	TargetLongSide                                                      int
	ExpectedPCM                                                         *PCMEvidence
}

func proxyClock(source int64) (int64, int64) {
	if !QualifiedDirectRate(source) {
		return 0, 0
	}
	for _, rate := range []int64{30, 25, 24} {
		if source >= rate && source%rate == 0 {
			return rate, source / rate
		}
	}
	return 0, 0
}
func (e SourceProxyEvidence) ValidFor(src timeline2.Source, hash string) bool {
	if src.AssetID != e.AssetID || hash != e.SourceSHA256 || !validDigest(hash) || !validDigest(e.SHA256) || e.Bytes < 1 {
		return false
	}
	if src.Video != nil && src.Audio == nil {
		v := src.Video
		if v.FrameRate == nil || v.FrameRate.Denominator != 1 || !QualifiedDirectRate(v.FrameRate.Numerator) || e.SourceFrameRate == nil || *e.SourceFrameRate != *v.FrameRate || e.FrameRate == nil {
			return false
		}
		fps, step := proxyClock(v.FrameRate.Numerator)
		if step == 0 || *e.FrameRate != (timeline2.Time{Numerator: fps, Denominator: 1}) {
			return false
		}
		w960, h960, _ := proxyGeometry(*v, 960)
		w1280, h1280, _ := proxyGeometry(*v, 1280)
		if !((e.Width == w960 && e.Height == h960) || (e.Width == w1280 && e.Height == h1280)) || v.PixelAspect != (timeline2.Time{Numerator: 1, Denominator: 1}) {
			return false
		}
		return e.Kind == "video" && e.MIME == "video/mp4" && e.SourceFrames == v.FrameCount && e.OrdinalStep == step && e.Frames == (v.FrameCount+step-1)/step && e.Width > 0 && e.Height > 0 && e.Width%2 == 0 && e.Height%2 == 0 && e.Width <= v.Width && e.Height <= v.Height && max(e.Width, e.Height) <= 1280 && e.SourceSamples == 0 && e.PCMSHA256 == ""
	}
	if src.Video == nil && src.Audio != nil {
		a := src.Audio
		return e.Kind == "audio" && e.MIME == "audio/wav" && e.SourceSamples == a.DurationSamples && e.SampleRate == 48000 && e.Channels == 2 && e.Bytes == 44+4*e.SourceSamples && validDigest(e.PCMSHA256) && e.Frames == 0 && e.Width == 0 && e.Height == 0
	}
	return false
}
func proxyGeometry(v timeline2.Video, long int) (int, int, error) {
	if (long != 960 && long != 1280) || v.Width < 2 || v.Height < 2 || v.Width%2 != 0 || v.Height%2 != 0 {
		return 0, 0, directFail("invalid proxy geometry")
	}
	if max(v.Width, v.Height) <= long {
		return v.Width, v.Height, nil
	}
	if v.Width >= v.Height {
		return long, max(2, (v.Height*long/v.Width)/2*2), nil
	}
	return max(2, (v.Width*long/v.Height)/2*2), long, nil
}
func encodeVideoProxy(ctx context.Context, t DirectTools, a DirectAsset, v timeline2.Video, w, h int, step, fps int64, dst io.Writer) error {
	args := append(directBase(), localMOVArgs(a.Path, false)...)
	filter := fmt.Sprintf("select=not(mod(n\\,%d)),setpts=N/(%d*TB),scale=%d:%d:flags=area,setsar=1,format=yuv420p", step, fps, w, h)
	args = append(args, "-map", "0:v:0", "-an", "-sn", "-dn", "-vf", filter, "-r", fmt.Sprint(fps), "-fps_mode", "cfr", "-enc_time_base:v", fmt.Sprintf("1/%d", fps), "-c:v", "libx264", "-preset", "veryfast", "-threads", "2", "-crf", "21", "-bf", "0", "-g", "60", "-color_range", "tv", "-colorspace", "bt709", "-color_primaries", "bt709", "-color_trc", "bt709", "-x264-params", "colorprim=bt709:transfer=bt709:colormatrix=bt709:range=tv", "-video_track_timescale", fmt.Sprint(fps*1000), "-map_metadata", "-1", "-map_chapters", "-1", "-movflags", "+frag_keyframe+delay_moov+default_base_moof", "-f", "mp4", "pipe:1")
	return directRun(ctx, t.FFmpeg, dst, args)
}
func verifyVideoProxy(ctx context.Context, t DirectTools, a DirectAsset, v timeline2.Video, path string, w, h int, step, n, fps int64) error {
	rate := timeline2.Time{Numerator: fps, Denominator: 1}
	pv := timeline2.Video{Stream: 0, Width: w, Height: h, FrameRate: &rate, TimeBase: timeline2.Time{Numerator: 1, Denominator: fps * 1000}, FrameCount: n}
	const size = 64 * 36 * 3
	filter := fmt.Sprintf("scale=%d:%d:flags=area,scale=64:36:flags=area", w, h)
	for _, raw := range []bool{false, true} {
		if e := t.verify(ctx, path, pv, raw); e != nil {
			return e
		}
		e := func() error {
			src, e := openFrames(ctx, t, a.Path, 0, filter, false)
			if e != nil {
				return e
			}
			defer src.abort()
			dst, e := openFrames(ctx, t, path, 0, "scale=64:36:flags=area", raw)
			if e != nil {
				return e
			}
			defer dst.abort()
			x, y := make([]byte, size), make([]byte, size)
			var count int64
			for ord := int64(0); ord < v.FrameCount; ord++ {
				if e = ctx.Err(); e != nil {
					return e
				}
				if _, e = io.ReadFull(src.rd, x); e != nil {
					return directFail("original proxy frame missing")
				}
				if ord%step != 0 {
					continue
				}
				if _, e = io.ReadFull(dst.rd, y); e != nil {
					return directFail("proxy frame missing")
				}
				sum := 0
				for i, b := range x {
					d := int(b) - int(y[i])
					if d < 0 {
						d = -d
					}
					sum += d
				}
				if sum > 18*size {
					return directFail("proxy sampled ordinal fidelity differs")
				}
				count++
			}
			if count != n {
				return directFail("proxy frame count differs")
			}
			if e = src.finish(); e != nil {
				return e
			}
			return dst.finish()
		}()
		if e != nil {
			return e
		}
	}
	return nil
}
func wavHeader(n int64) ([]byte, error) {
	if n < 1 || n > (1<<32-37)/4 {
		return nil, audioFail("WAV sample count outside RIFF")
	}
	b := make([]byte, 44)
	copy(b, "RIFF")
	binary.LittleEndian.PutUint32(b[4:], uint32(36+n*4))
	copy(b[8:], "WAVEfmt ")
	binary.LittleEndian.PutUint32(b[16:], 16)
	binary.LittleEndian.PutUint16(b[20:], 1)
	binary.LittleEndian.PutUint16(b[22:], 2)
	binary.LittleEndian.PutUint32(b[24:], 48000)
	binary.LittleEndian.PutUint32(b[28:], 192000)
	binary.LittleEndian.PutUint16(b[32:], 4)
	binary.LittleEndian.PutUint16(b[34:], 16)
	copy(b[36:], "data")
	binary.LittleEndian.PutUint32(b[40:], uint32(n*4))
	return b, nil
}
func encodePCMProxy(ctx context.Context, t DirectTools, a DirectAsset, s timeline2.Audio, o SourceProxyOptions, dst io.Writer) (PCMEvidence, error) {
	var z PCMEvidence
	if o.ExpectedPCM == nil || o.ExpectedPCM.Samples != s.DurationSamples || o.ExpectedPCM.Bytes != s.DurationSamples*4 || !validDigest(o.ExpectedPCM.SHA256) || o.MaxPCMDecodeSamples < 5*s.DurationSamples {
		return z, audioFail("verified PCM proxy receipt and bounds required")
	}
	found, proof, e := DiscoverDirectPCM(ctx, t, a, o.MaxAssetBytes, s.DurationSamples)
	if e != nil || found != s || proof != *o.ExpectedPCM {
		return z, audioFail("original PCM differs from receipt")
	}
	head, e := wavHeader(s.DurationSamples)
	if e != nil {
		return z, e
	}
	if n, e := dst.Write(head); e != nil || n != len(head) {
		return z, audioFail("WAV header write failed")
	}
	h := sha256.New()
	w := &cappedWriter{w: io.MultiWriter(dst, h), left: proof.Bytes}
	if e = decodeSelectedPCM(ctx, t, a.Path, false, w); e != nil || w.n != proof.Bytes || hex.EncodeToString(h.Sum(nil)) != proof.SHA256 {
		return z, audioFail("WAV proxy PCM bytes differ")
	}
	return proof, nil
}
func verifyPCMProxy(ctx context.Context, t DirectTools, path string, p PCMEvidence) error {
	f, e := os.Open(path)
	if e != nil {
		return e
	}
	defer f.Close()
	head, e := wavHeader(p.Samples)
	if e != nil {
		return e
	}
	b := make([]byte, 44)
	if _, e = io.ReadFull(f, b); e != nil || string(b) != string(head) {
		return audioFail("WAV header differs")
	}
	h := sha256.New()
	n, e := io.Copy(h, io.LimitReader(f, p.Bytes+1))
	if e != nil || n != p.Bytes || hex.EncodeToString(h.Sum(nil)) != p.SHA256 {
		return audioFail("WAV bytes differ")
	}
	args := []string{"-v", "error", "-show_entries", "stream=index,codec_type,codec_name,sample_rate,channels,time_base,start_pts,duration_ts", "-of", "json", "-protocol_whitelist", "file,pipe", "-format_whitelist", "wav", "-f", "wav", "-i", path}
	out := limitedCapture{limit: 64 << 10}
	if e = directRun(ctx, t.FFprobe, &out, args); e != nil {
		return e
	}
	var doc struct {
		Streams []struct {
			Index    *int   `json:"index"`
			Type     string `json:"codec_type"`
			Codec    string `json:"codec_name"`
			Rate     string `json:"sample_rate"`
			Channels int    `json:"channels"`
			TimeBase string `json:"time_base"`
			Duration *int64 `json:"duration_ts"`
		} `json:"streams"`
	}
	if e = json.Unmarshal(out.Bytes(), &doc); e != nil || len(doc.Streams) != 1 {
		return audioFail("WAV stream inventory differs")
	}
	s := doc.Streams[0]
	if s.Index == nil || *s.Index != 0 || s.Type != "audio" || s.Codec != "pcm_s16le" || s.Rate != "48000" || s.Channels != 2 || s.TimeBase != "1/48000" || s.Duration == nil || *s.Duration != p.Samples {
		return audioFail("WAV sample profile differs")
	}
	args = append(directBase(), "-protocol_whitelist", "file,pipe", "-format_whitelist", "wav", "-f", "wav", "-i", path, "-map", "0:a:0", "-c:a", "pcm_s16le", "-f", "s16le", "pipe:1")
	h.Reset()
	w := &cappedWriter{w: h, left: p.Bytes}
	if e = directRun(ctx, t.FFmpeg, w, args); e != nil || w.n != p.Bytes || hex.EncodeToString(h.Sum(nil)) != p.SHA256 {
		return audioFail("independent WAV decode differs")
	}
	return nil
}
func BuildSourceProxy(ctx context.Context, t DirectTools, asset DirectAsset, src timeline2.Source, dest string, o SourceProxyOptions) (SourceProxyEvidence, error) {
	var z SourceProxyEvidence
	if ctx == nil || !filepath.IsAbs(t.FFmpeg) || !filepath.IsAbs(t.FFprobe) || !filepath.IsAbs(dest) || filepath.Clean(dest) != dest || o.MaxAssetBytes < 1 || o.MaxProxyBytes < 1 || asset.Bytes < 1 || asset.Bytes > o.MaxAssetBytes {
		return z, directFail("explicit source proxy bounds required")
	}
	parent, e := os.Lstat(filepath.Dir(dest))
	if e != nil || !parent.IsDir() || parent.Mode()&os.ModeSymlink != 0 || (runtime.GOOS != "windows" && parent.Mode().Perm()&0077 != 0) {
		return z, directFail("private proxy stage required")
	}
	sha, prior, e := digestOrdinary(ctx, asset.Path, o.MaxAssetBytes)
	if e != nil || sha != asset.SHA256 || prior.Size() != asset.Bytes {
		return z, directFail("selected original receipt differs")
	}
	ev := SourceProxyEvidence{AssetID: src.AssetID, SourceSHA256: sha}
	var w, h int
	var step, count, fps int64
	if src.Video != nil && src.Audio == nil {
		v := *src.Video
		if v.FrameRate == nil || v.FrameRate.Denominator != 1 || !QualifiedDirectRate(v.FrameRate.Numerator) || v.Stream != 0 || v.Codec != "h264" || v.Color != "bt709" || v.BitDepth != 8 || v.Rotation != 0 || v.FirstPTSTicks != 0 || v.Timing != "cfr" || v.PTSIndex != nil || v.FrameCount < 1 || v.FrameCount > timeline2.MaxFrames {
			return z, directFail("unsupported video proxy profile")
		}
		fps, step = proxyClock(v.FrameRate.Numerator)
		if step == 0 {
			return z, directFail("unqualified source proxy clock")
		}
		count = (v.FrameCount + step - 1) / step
		if o.MaxDecodedFrames < 1 || 5*v.FrameCount+4*count > o.MaxDecodedFrames {
			return z, directFail("source proxy decode budget exceeded")
		}
		w, h, e = proxyGeometry(v, o.TargetLongSide)
		if e != nil {
			return z, e
		}
		for _, raw := range []bool{false, true} {
			if e = t.verify(ctx, asset.Path, v, raw); e != nil {
				return z, e
			}
		}
		sr, pr := *v.FrameRate, timeline2.Time{Numerator: fps, Denominator: 1}
		ev.Kind = "video"
		ev.MIME = "video/mp4"
		ev.Width = w
		ev.Height = h
		ev.SourceFrames = v.FrameCount
		ev.SourceFrameRate = &sr
		ev.Frames = count
		ev.FrameRate = &pr
		ev.OrdinalStep = step
	} else if src.Video == nil && src.Audio != nil {
		ev.Kind = "audio"
		ev.MIME = "audio/wav"
	} else {
		return z, directFail("pure selected source required")
	}
	if e = ctx.Err(); e != nil {
		return z, e
	}
	f, e := os.OpenFile(dest, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if e != nil {
		return z, e
	}
	created, e := f.Stat()
	if e != nil {
		f.Close()
		return z, e
	}
	ok := false
	defer func() {
		_ = f.Close()
		if !ok {
			if i, e := os.Lstat(dest); e == nil && i.Mode().IsRegular() && os.SameFile(i, created) {
				_ = os.Remove(dest)
			}
		}
	}()
	cw := &cappedWriter{w: f, left: o.MaxProxyBytes}
	var pcm PCMEvidence
	if ev.Kind == "video" {
		e = encodeVideoProxy(ctx, t, asset, *src.Video, w, h, step, fps, cw)
	} else {
		pcm, e = encodePCMProxy(ctx, t, asset, *src.Audio, o, cw)
		if e == nil {
			ev.SourceSamples = pcm.Samples
			ev.SampleRate = 48000
			ev.Channels = 2
			ev.PCMSHA256 = pcm.SHA256
		}
	}
	if e != nil || cw.n < 1 {
		return z, directFail("source proxy encoding failed or exceeded bound")
	}
	if e = f.Sync(); e != nil {
		return z, e
	}
	if e = f.Close(); e != nil {
		return z, e
	}
	out, i, e := digestOrdinary(ctx, dest, o.MaxProxyBytes)
	if e != nil || i.Size() != cw.n || !os.SameFile(i, created) {
		return z, directFail("proxy identity differs")
	}
	if ev.Kind == "video" {
		e = verifyVideoProxy(ctx, t, asset, *src.Video, dest, w, h, step, count, fps)
	} else {
		e = verifyPCMProxy(ctx, t, dest, pcm)
	}
	if e != nil {
		return z, e
	}
	now, after, e := digestOrdinary(ctx, asset.Path, o.MaxAssetBytes)
	if e != nil || now != sha || !sameFile(prior, after) {
		return z, directFail("selected original changed during proxy")
	}
	sum, final, e := digestOrdinary(ctx, dest, o.MaxProxyBytes)
	if e != nil || sum != out || !sameFile(i, final) {
		return z, directFail("verified proxy changed")
	}
	if e = ctx.Err(); e != nil {
		return z, e
	}
	ev.Bytes = final.Size()
	ev.SHA256 = sum
	if !ev.ValidFor(src, sha) {
		return z, directFail("proxy receipt inconsistent")
	}
	ok = true
	return ev, nil
}
