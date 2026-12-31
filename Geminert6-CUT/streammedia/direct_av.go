package streammedia

import (
	"context"
	"fmt"
	"github.com/geminert6-art/cut/timeline"
	"github.com/geminert6-art/cut/timeline2"
	"io"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"sort"
)

const MaxDirectAVSamples int64 = 300 * 48000
const MinAVMuxReserve int64 = 128 << 20

type DirectAVOptions struct {
	DirectOptions
	MaxPCMSpoolBytes, MaxPCMDecodeSamples, MuxReserveBytes int64
}
type DirectAVResult struct {
	*DirectResult
	DirectAVProof
}
type DirectAVAdmission struct {
	Plan                                                             timeline2.Plan
	Video                                                            timeline2.Document
	AudioSources                                                     []timeline2.Source
	PCMSpoolBytes, PCMDecodeSamples, VideoDecodeFrames, ReserveBytes int64
}

func AdmitDirectAV(d timeline2.Document, o DirectAVOptions) (DirectAVAdmission, error) {
	var z DirectAVAdmission
	if o.MaxAssetBytes < 1 || o.MaxSpoolBytes < 1 || o.MaxOutputBytes < 1 || o.MaxFrames < 1 || o.MaxFrames > timeline2.MaxFrames || o.MaxClips < 1 || o.MaxClips > 64 || o.MaxDecodedFrames < 1 || o.MaxDecodedFrames > 12*timeline2.MaxFrames || o.MaxPCMSpoolBytes < 1 || o.MaxPCMDecodeSamples < 1 || o.MaxPCMDecodeSamples > 12*timeline2.MaxSamples || o.MuxReserveBytes < MinAVMuxReserve || o.MuxReserveBytes > 1<<30 {
		return z, audioFail("explicit bounded A/V budget required")
	}
	p, e := d.DirectCutPlan()
	if e != nil {
		return z, e
	}
	if p.Frames > o.MaxFrames || p.Samples < 1 || p.Samples > MaxDirectAVSamples || len(p.Placements) > o.MaxClips || p.FrameRate.Denominator != 1 || !QualifiedDirectAVRate(p.FrameRate.Numerator) || p.Samples != p.Frames*48000/p.FrameRate.Numerator {
		return z, audioFail("A/V project outside qualified exact short profile")
	}
	exact, e := timeline.Frames(p.Frames, p.FrameRate)
	if e != nil || exact != d.Duration {
		return z, audioFail("A/V duration not exact frame grid")
	}
	var vt timeline2.Track
	vc, ac := 0, 0
	for _, tr := range d.Tracks {
		if tr.Kind == "video" {
			vt = tr
			vc++
		} else {
			ac += len(tr.Clips)
		}
	}
	if vc != 1 || !vt.Enabled || len(vt.Clips) != len(p.Visuals) || ac == 0 {
		return z, audioFail("one complete enabled video track and explicit audio clips required")
	}
	for i, c := range vt.Clips {
		at, e := timeline.Frames(p.Visuals[i].OutputFirstFrame, p.FrameRate)
		if e != nil || at != c.At || !c.Enabled || c.ID != p.Visuals[i].ClipID {
			return z, audioFail("video clip placement differs from exact frame grid")
		}
	}
	src := map[string]timeline2.Source{}
	for _, s := range d.Sources {
		src[s.AssetID] = s
	}
	vs, as := map[string]bool{}, map[string]bool{}
	work := p.Frames * 6
	for _, s := range p.Visuals {
		v := src[s.AssetID]
		if v.Video == nil || v.Audio != nil || v.Video.Stream != 0 {
			return z, audioFail("video-only selected source required")
		}
		n := v.Video.FrameCount
		work += 3 * n
		if !vs[s.AssetID] {
			work += 2 * n
			vs[s.AssetID] = true
		}
		if work > o.MaxDecodedFrames {
			return z, audioFail("A/V decoded-frame work exceeds budget")
		}
	}
	audio := append([]timeline2.AudioInterval{}, p.Audio...)
	sort.Slice(audio, func(i, j int) bool { return audio[i].OutputStartSample < audio[j].OutputStartSample })
	var until int64
	pcmBytes := p.Samples * 4
	pad := (1024 - p.Samples%1024) % 1024
	pcmWork := 2*(p.Samples+pad) + 1024
	for _, a := range audio {
		if a.Muted {
			continue
		}
		s := src[a.AssetID]
		if s.Video != nil || s.Audio == nil || s.Audio.Stream != 0 || a.Stream != 0 || s.Audio.Codec != "pcm_s16le" || s.Audio.Channels != 2 || s.Audio.SampleRate != 48000 || s.Audio.StartOffset != (timeline2.Time{Numerator: 0, Denominator: 1}) || a.GainMilliDB != 0 || a.OutputStartSample < until {
			return z, audioFail("audio requires non-overlap unit-gain separate verified PCM originals")
		}
		until = a.OutputEndSample
		if !as[a.AssetID] {
			as[a.AssetID] = true
			pcmBytes += s.Audio.DurationSamples * 4
			pcmWork += 4 * s.Audio.DurationSamples
		}
	}
	if pcmBytes > o.MaxPCMSpoolBytes || pcmWork > o.MaxPCMDecodeSamples {
		return z, audioFail("A/V PCM spool or decode budget exceeded")
	}
	vd := d
	vd.Tracks = []timeline2.Track{vt}
	vd.Sources = []timeline2.Source{}
	asList := []timeline2.Source{}
	for _, s := range d.Sources {
		if vs[s.AssetID] {
			vd.Sources = append(vd.Sources, s)
		}
		if as[s.AssetID] {
			asList = append(asList, s)
		}
	}
	if _, e = vd.DirectCutPlan(); e != nil {
		return z, e
	}
	styled, e := admitStyled(d, p, o.StyledCaptions)
	if e != nil {
		return z, e
	}
	var reserved int64
	for _, n := range []int64{o.MaxSpoolBytes, o.MaxOutputBytes, o.MaxOutputBytes, pcmBytes, o.MuxReserveBytes} {
		if n < 1 || reserved > math.MaxInt64-n {
			return z, audioFail("A/V reservation arithmetic overflow")
		}
		reserved += n
	}
	if styled != nil {
		if reserved > math.MaxInt64-StyledCaptionScratch {
			return z, audioFail("styled reservation overflow")
		}
		reserved += StyledCaptionScratch
	}
	return DirectAVAdmission{p, vd, asList, pcmBytes, pcmWork, work, reserved}, nil
}
func RenderDirectAV(ctx context.Context, t DirectTools, d timeline2.Document, records map[string]DirectAsset, o DirectAVOptions) (*DirectAVResult, error) {
	if ctx == nil || !filepath.IsAbs(t.FFmpeg) || !filepath.IsAbs(t.FFprobe) || !filepath.IsAbs(o.JobRoot) || filepath.Clean(o.JobRoot) != o.JobRoot || o.Reserve == nil || o.OnOrphan == nil {
		return nil, audioFail("explicit private A/V job ownership required")
	}
	if e := ctx.Err(); e != nil {
		return nil, e
	}
	a, e := AdmitDirectAV(d, o)
	if e != nil {
		return nil, e
	}
	p := a.Plan
	root, e := os.Lstat(o.JobRoot)
	if e != nil || !root.IsDir() || root.Mode()&os.ModeSymlink != 0 || (runtime.GOOS != "windows" && root.Mode().Perm()&0077 != 0) {
		return nil, audioFail("ordinary app-private job root required")
	}
	release, e := o.Reserve(ctx, o.JobRoot, a.ReserveBytes)
	if e != nil || release == nil {
		return nil, audioFail("A/V working disk reservation unavailable")
	}
	r := &DirectResult{release: release}
	ok := false
	defer func() {
		if !ok {
			if e := r.Cleanup(); e != nil {
				o.OnOrphan(r)
			}
		}
	}()
	sameDir := func(path string, old os.FileInfo) bool {
		i, e := os.Lstat(path)
		return e == nil && old != nil && i.IsDir() && i.Mode()&os.ModeSymlink == 0 && os.SameFile(i, old)
	}
	if e = ctx.Err(); e != nil {
		return nil, e
	}
	if !sameDir(o.JobRoot, root) {
		return nil, audioFail("job root changed")
	}
	r.dir, e = os.MkdirTemp(o.JobRoot, "direct-av-")
	if e != nil {
		return nil, e
	}
	r.dirInfo, e = os.Lstat(r.dir)
	if e != nil {
		return nil, audioFail("private job identity unavailable")
	}
	stable := func() error {
		if !sameDir(o.JobRoot, root) || !sameDir(r.dir, r.dirInfo) {
			return audioFail("private A/V job directory changed")
		}
		return nil
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	progress := func(phase string, n, total int64) {
		if o.Progress != nil {
			o.Progress(phase, n, total)
		}
		if stable() != nil {
			cancel()
		}
	}
	selected := map[string]DirectAsset{}
	prior := map[string]os.FileInfo{}
	wanted := append(append([]timeline2.Source{}, a.Video.Sources...), a.AudioSources...)
	for _, s := range wanted {
		x, ok := records[s.AssetID]
		if !ok || x.Bytes < 1 || x.Bytes > o.MaxAssetBytes {
			return nil, audioFail("selected original receipt unavailable")
		}
		h, i, e := digestOrdinary(ctx, x.Path, o.MaxAssetBytes)
		if e != nil || h != x.SHA256 || i.Size() != x.Bytes {
			return nil, audioFail("selected original changed")
		}
		selected[s.AssetID] = x
		prior[s.AssetID] = i
	}
	vo := o.DirectOptions
	vo.JobRoot = r.dir
	vo.MaxDecodedFrames = o.MaxDecodedFrames - 2*p.Frames
	vo.Reserve = func(c context.Context, path string, n int64) (func(), error) {
		if e := c.Err(); e != nil {
			return nil, e
		}
		if e := stable(); e != nil {
			return nil, e
		}
		want := o.MaxSpoolBytes + o.MaxOutputBytes
		if o.StyledCaptions != nil {
			want += StyledCaptionScratch
		}
		if path != r.dir || n != want {
			return nil, audioFail("unexpected nested video reservation")
		}
		return func() {}, nil
	}
	vo.OnOrphan = func(*DirectResult) {}
	vo.Progress = progress
	video, e := RenderDirectVideo(ctx, t, a.Video, selected, vo)
	if e != nil {
		return nil, e
	}
	defer video.Cleanup()
	if e = ctx.Err(); e != nil {
		return nil, e
	}
	if e = stable(); e != nil {
		return nil, e
	}
	spools := map[string]PCMSpool{}
	for i, s := range a.AudioSources {
		if e = ctx.Err(); e != nil {
			return nil, e
		}
		x, e := SpoolSelectedPCM(ctx, t, selected[s.AssetID], *s.Audio, filepath.Join(r.dir, fmt.Sprintf("pcm-%03d.raw", i)), o.MaxAssetBytes, s.Audio.DurationSamples*4)
		if e != nil {
			return nil, e
		}
		spools[s.AssetID] = x
		progress("verify-selected-audio", int64(i+1), int64(len(a.AudioSources)))
	}
	if e = ctx.Err(); e != nil {
		return nil, e
	}
	if e = stable(); e != nil {
		return nil, e
	}
	mix := filepath.Join(r.dir, "mixed.pcm")
	f, e := os.OpenFile(mix, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if e != nil {
		return nil, e
	}
	defer f.Close()
	cw := &cappedWriter{w: f, left: p.Samples * 4}
	pcm, e := SplicePCM(ctx, p, func(c context.Context, s timeline2.AudioInterval) (io.ReadCloser, error) {
		x, ok := spools[s.AssetID]
		if !ok {
			return nil, audioFail("verified selected PCM unavailable")
		}
		return x.Slice(c, s)
	}, cw)
	if e != nil {
		return nil, e
	}
	if cw.n != pcm.Bytes || pcm.Bytes != p.Samples*4 {
		return nil, audioFail("mixed PCM count differs")
	}
	if e = f.Sync(); e != nil {
		return nil, e
	}
	if e = f.Close(); e != nil {
		return nil, e
	}
	mh, mi, e := digestOrdinary(ctx, mix, p.Samples*4)
	if e != nil || mh != pcm.SHA256 || mi.Size() != pcm.Bytes {
		return nil, audioFail("mixed PCM receipt differs")
	}
	progress("splice-audio", p.Samples, p.Samples)
	if e = ctx.Err(); e != nil {
		return nil, e
	}
	if e = stable(); e != nil {
		return nil, e
	}
	r.Path = filepath.Join(r.dir, "verified.mp4")
	if e = muxDirectPCM(ctx, t, video.Path, mix, r.Path, p.FrameRate.Numerator, o.MaxOutputBytes); e != nil {
		return nil, e
	}
	i, e := os.Lstat(r.Path)
	if e != nil || !i.Mode().IsRegular() || i.Size() < 1 || i.Size() > o.MaxOutputBytes {
		return nil, audioFail("final candidate byte ceiling exceeded")
	}
	of, e := os.OpenFile(r.Path, os.O_RDWR, 0)
	if e != nil {
		return nil, e
	}
	oi, e := of.Stat()
	if e != nil || !sameFile(oi, i) {
		of.Close()
		return nil, audioFail("candidate identity changed")
	}
	e = of.Sync()
	ce := of.Close()
	if e != nil {
		return nil, e
	}
	if ce != nil {
		return nil, ce
	}
	progress("verify-final-av", 0, 1)
	if e = ctx.Err(); e != nil {
		return nil, e
	}
	if e = stable(); e != nil {
		return nil, e
	}
	proof, h, info, e := verifyFinalDirectAV(ctx, t, p, video, mix, pcm, r.Path, o.MaxOutputBytes, p.Samples*4)
	if e != nil {
		return nil, e
	}
	for id, old := range prior {
		x := selected[id]
		sha, i, e := digestOrdinary(ctx, x.Path, o.MaxAssetBytes)
		if e != nil || sha != x.SHA256 || !sameFile(old, i) {
			return nil, audioFail("original changed during A/V render")
		}
	}
	for _, s := range spools {
		sha, i, e := digestOrdinary(ctx, s.Path, s.Evidence.Bytes)
		if e != nil || sha != s.Evidence.SHA256 || !sameFile(i, s.identity) {
			return nil, audioFail("selected audio spool changed")
		}
		if e = os.Remove(s.Path); e != nil {
			return nil, e
		}
	}
	if e = video.Cleanup(); e != nil {
		return nil, e
	}
	sha, i, e := digestOrdinary(ctx, mix, pcm.Bytes)
	if e != nil || sha != pcm.SHA256 || !sameFile(i, mi) {
		return nil, audioFail("mixed staging PCM changed")
	}
	if e = os.Remove(mix); e != nil {
		return nil, e
	}
	progress("verify-final-av", 1, 1)
	if e = ctx.Err(); e != nil {
		return nil, e
	}
	if e = stable(); e != nil {
		return nil, e
	}
	sha, i, e = digestOrdinary(ctx, r.Path, o.MaxOutputBytes)
	if e != nil || sha != h || !sameFile(i, info) {
		return nil, audioFail("final A/V receipt changed")
	}
	if e = ctx.Err(); e != nil {
		return nil, e
	}
	r.Styled = video.Styled
	if o.StyledCaptions != nil && r.Styled == nil {
		return nil, audioFail("missing styled proof")
	}
	r.SHA256 = h
	r.Bytes = i.Size()
	r.Frames = p.Frames
	r.Width = p.Width
	r.Height = p.Height
	r.Rate = p.FrameRate
	ok = true
	return &DirectAVResult{r, proof}, nil
}
