package streammedia

import (
	"context"
	"errors"
	"fmt"
	"github.com/geminert6-art/cut/timeline"
	"github.com/geminert6-art/cut/timeline2"
	"io"
	"math"
	"os"
	"path/filepath"
	"runtime"
)

// MaxDirectAVSamples is the legacy default presentation cap. Longer renders
// require an explicit MaxPresentationSamples opt-in and all existing budgets.
const MaxDirectAVSamples int64 = 300 * 48000
const MinAVMuxReserve int64 = 128 << 20

type DirectAVOptions struct {
	DirectOptions
	MaxPCMSpoolBytes, MaxPCMDecodeSamples, MuxReserveBytes int64
	// Zero retains the previously qualified 300-second profile. Explicit
	// nonzero limits may be at most the exact four-hour editorial sample
	// ceiling; this is admission arithmetic, not native or long-render proof.
	MaxPresentationSamples int64
	// CanonicalPCMOnly explicitly admits zero copied source PCM bytes, and
	// requires every selected source to pass the fixed-header WAV proof.
	// The default reserves raw fallback space even if a canonical source is used.
	CanonicalPCMOnly bool
	// Explicit no-mixed-PCM-spool path; canonical-only and two deterministic
	// mix passes are mandatory. Legacy callers retain the previous renderer.
	StreamMixedPCM  bool
	MaxMixWorkPairs int64
}
type DirectAVResult struct {
	*DirectResult
	DirectAVProof
	Mix         *MixEvidence
	StreamedPCM bool
}
type DirectAVAdmission struct {
	Plan                                                             timeline2.Plan
	Video                                                            timeline2.Document
	AudioSources                                                     []timeline2.Source
	PCMSpoolBytes, PCMDecodeSamples, VideoDecodeFrames, ReserveBytes int64
	VideoReserveBytes                                                int64
	Composite                                                        bool
	MixWorkPairs                                                     int64
}

func AdmitDirectAV(d timeline2.Document, o DirectAVOptions) (DirectAVAdmission, error) {
	var z DirectAVAdmission
	presentationLimit := o.MaxPresentationSamples
	if presentationLimit == 0 {
		presentationLimit = MaxDirectAVSamples
	}
	if presentationLimit < 1 || presentationLimit > timeline2.MaxSamples {
		return z, audioFail("explicit presentation sample ceiling outside editorial bounds")
	}
	if o.MaxAssetBytes < 1 || o.MaxSpoolBytes < 1 || o.MaxOutputBytes < 1 || o.MaxFrames < 1 || o.MaxFrames > timeline2.MaxFrames || o.MaxClips < 1 || o.MaxClips > 64 || o.MaxDecodedFrames < 1 || o.MaxDecodedFrames > 12*timeline2.MaxFrames || o.MaxPCMSpoolBytes < 1 || o.MaxPCMDecodeSamples < 1 || o.MaxPCMDecodeSamples > 12*timeline2.MaxSamples || o.MuxReserveBytes < MinAVMuxReserve || o.MuxReserveBytes > 1<<30 {
		return z, audioFail("explicit bounded A/V budget required")
	}
	p, e := d.AudioMixPlan()
	if e != nil {
		return z, e
	}
	if p.Frames > o.MaxFrames || p.Samples < 1 || p.Samples > presentationLimit || len(p.Placements) > o.MaxClips || p.FrameRate.Denominator != 1 || !QualifiedDirectAVRate(p.FrameRate.Numerator) || p.Samples != p.Frames*48000/p.FrameRate.Numerator {
		return z, audioFail("A/V project outside exact presentation/frame budget")
	}
	exact, e := timeline.Frames(p.Frames, p.FrameRate)
	if e != nil || exact != d.Duration {
		return z, audioFail("A/V duration not exact frame grid")
	}
	if _, e = AdmitMixPCM(p); e != nil {
		return z, e
	}
	src := map[string]timeline2.Source{}
	for _, s := range d.Sources {
		src[s.AssetID] = s
	}
	vd := d
	vd.Tracks = []timeline2.Track{}
	vd.Sources = []timeline2.Source{}
	vs, as := map[string]bool{}, map[string]bool{}
	audioClips := 0
	for _, tr := range d.Tracks {
		if tr.Kind == "video" {
			vd.Tracks = append(vd.Tracks, tr)
			for _, c := range tr.Clips {
				v := src[c.AssetID]
				if v.Audio != nil || (v.Video == nil && v.Still == nil) || (v.Video != nil && v.Video.Stream != 0) {
					return z, audioFail("video-only selected source required")
				}
				vs[c.AssetID] = true
			}
		} else {
			audioClips += len(tr.Clips)
		}
	}
	if len(vd.Tracks) == 0 || len(p.Visuals) == 0 || audioClips == 0 {
		return z, audioFail("explicit video and audio clips required")
	}
	pcmBytes := p.Samples * 4
	var mixWork int64
	if o.StreamMixedPCM {
		if !o.CanonicalPCMOnly {
			return z, audioFail("streamed mix requires explicit canonical-only audio sources")
		}
		m, e := AdmitStreamedAVPCM(p, StreamedAVPCMOptions{MaxOutputBytes: o.MaxOutputBytes, MaxMixWorkPairs: o.MaxMixWorkPairs})
		if e != nil {
			return z, e
		}
		mixWork = m.MixWorkPairs
		pcmBytes = 0
	}
	pad := (1024 - p.Samples%1024) % 1024
	pcmWork := 2*(p.Samples+pad) + 1024
	for _, a := range p.Audio {
		if a.Muted {
			continue
		}
		s := src[a.AssetID]
		if !as[a.AssetID] {
			as[a.AssetID] = true
			if !o.CanonicalPCMOnly {
				pcmBytes += s.Audio.DurationSamples * 4
			}
			pcmWork += 4 * s.Audio.DurationSamples
		}
	}
	if pcmBytes > o.MaxPCMSpoolBytes || pcmWork > o.MaxPCMDecodeSamples {
		return z, audioFail("A/V PCM spool or decode budget exceeded")
	}
	asList := []timeline2.Source{}
	for _, s := range d.Sources {
		if vs[s.AssetID] {
			vd.Sources = append(vd.Sources, s)
		}
		if as[s.AssetID] {
			asList = append(asList, s)
		}
	}
	composite := false
	var work, videoReserve int64
	vo := o.DirectOptions
	vo.MaxDecodedFrames -= 2 * p.Frames
	if vo.MaxDecodedFrames < 1 {
		return z, audioFail("A/V final proof decode budget")
	}
	if _, e = vd.DirectCutPlan(); e != nil || len(vd.Tracks) != 1 || len(vd.Tracks[0].Clips) != len(p.Visuals) {
		ca, x := AdmitConfiguredComposite(vd, vo)
		if x != nil {
			return z, x
		}
		composite = true
		work = ca.DecodeFrames + 2*p.Frames
		videoReserve = ca.ReservedBytes
	} else {
		for i, c := range vd.Tracks[0].Clips {
			at, x := timeline.Frames(p.Visuals[i].OutputFirstFrame, p.FrameRate)
			if x != nil || at != c.At || !c.Enabled || c.ID != p.Visuals[i].ClipID {
				return z, audioFail("video clip placement differs from exact frame grid")
			}
		}
		work = p.Frames * 6
		seen := map[string]bool{}
		for _, s := range p.Visuals {
			n := src[s.AssetID].Video.FrameCount
			work += 3 * n
			if !seen[s.AssetID] {
				work += 2 * n
				seen[s.AssetID] = true
			}
			if work > o.MaxDecodedFrames {
				return z, audioFail("A/V decoded-frame work exceeds budget")
			}
		}
		styled, x := admitStyled(vd, p, o.StyledCaptions)
		if x != nil {
			return z, x
		}
		if o.MaxSpoolBytes > math.MaxInt64-o.MaxOutputBytes {
			return z, audioFail("video reservation overflow")
		}
		videoReserve = o.MaxSpoolBytes + o.MaxOutputBytes
		if styled != nil {
			if videoReserve > math.MaxInt64-StyledCaptionScratch {
				return z, audioFail("styled reservation overflow")
			}
			videoReserve += StyledCaptionScratch
		}
	}
	var reserved int64
	for _, n := range []int64{videoReserve, o.MaxOutputBytes, pcmBytes, o.MuxReserveBytes} {
		if n < 0 || reserved > math.MaxInt64-n {
			return z, audioFail("A/V reservation arithmetic overflow")
		}
		reserved += n
	}
	return DirectAVAdmission{Plan: p, Video: vd, AudioSources: asList, PCMSpoolBytes: pcmBytes, PCMDecodeSamples: pcmWork, VideoDecodeFrames: work, ReserveBytes: reserved, VideoReserveBytes: videoReserve, Composite: composite, MixWorkPairs: mixWork}, nil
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
		want := a.VideoReserveBytes
		if path != r.dir || n != want {
			return nil, audioFail("unexpected nested video reservation")
		}
		return func() {}, nil
	}
	vo.OnOrphan = func(*DirectResult) {}
	vo.Progress = progress
	var video *DirectResult
	if a.Composite {
		video, e = RenderConfiguredComposite(ctx, t, a.Video, selected, vo)
	} else {
		video, e = RenderDirectVideo(ctx, t, a.Video, selected, vo)
	}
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
	type pcmReader interface {
		Slice(context.Context, timeline2.AudioInterval) (io.ReadCloser, error)
	}
	spools := map[string]pcmReader{}
	for i, s := range a.AudioSources {
		if e = ctx.Err(); e != nil {
			return nil, e
		}
		x, e := VerifyCanonicalPCM(ctx, t, selected[s.AssetID], *s.Audio, o.MaxAssetBytes, nil)
		if e == nil {
			spools[s.AssetID] = x
		} else if !o.CanonicalPCMOnly && errors.Is(e, ErrNotCanonicalPCM) {
			y, e := SpoolSelectedPCM(ctx, t, selected[s.AssetID], *s.Audio, filepath.Join(r.dir, fmt.Sprintf("pcm-%03d.raw", i)), o.MaxAssetBytes, s.Audio.DurationSamples*4)
			if e != nil {
				return nil, e
			}
			spools[s.AssetID] = y
		} else {
			return nil, e
		}
		progress("verify-selected-audio", int64(i+1), int64(len(a.AudioSources)))
	}
	if e = ctx.Err(); e != nil {
		return nil, e
	}
	if e = stable(); e != nil {
		return nil, e
	}
	mix := filepath.Join(r.dir, "mixed.pcm")
	var mixEvidence MixEvidence
	var pcm PCMEvidence
	var proof DirectAVProof
	var h string
	var info, mi os.FileInfo
	if o.StreamMixedPCM {
		r.Path = filepath.Join(r.dir, "verified.mp4")
		progress("stream-encode-replay-audio", 0, p.Samples)
		candidate, e := RenderStreamedAVPCM(ctx, t, p, video, func(c context.Context, s timeline2.AudioInterval) (io.ReadCloser, error) {
			x, ok := spools[s.AssetID]
			if !ok {
				return nil, audioFail("canonical source unavailable")
			}
			return x.Slice(c, s)
		}, r.Path, StreamedAVPCMOptions{MaxOutputBytes: o.MaxOutputBytes, MaxMixWorkPairs: o.MaxMixWorkPairs})
		if e != nil || candidate == nil {
			return nil, e
		}
		mixEvidence, proof, h, info = candidate.Mix, candidate.Proof, candidate.SHA256, candidate.Identity
		pcm = mixEvidence.PCMEvidence
		progress("stream-encode-replay-audio", p.Samples, p.Samples)
	} else {
		f, e := os.OpenFile(mix, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
		if e != nil {
			return nil, e
		}
		defer f.Close()
		cw := &cappedWriter{w: f, left: p.Samples * 4}
		mixEvidence, e = MixPCM(ctx, p, func(c context.Context, s timeline2.AudioInterval) (io.ReadCloser, error) {
			x, ok := spools[s.AssetID]
			if !ok {
				return nil, audioFail("verified selected PCM unavailable")
			}
			return x.Slice(c, s)
		}, cw)
		pcm = mixEvidence.PCMEvidence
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
		var mh string
		mh, mi, e = digestOrdinary(ctx, mix, p.Samples*4)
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
		proof, h, info, e = verifyFinalDirectAV(ctx, t, p, video, mix, pcm, r.Path, o.MaxOutputBytes, p.Samples*4)
		if e != nil {
			return nil, e
		}
	}
	for id, old := range prior {
		x := selected[id]
		sha, i, e := digestOrdinary(ctx, x.Path, o.MaxAssetBytes)
		if e != nil || sha != x.SHA256 || !sameFile(old, i) {
			return nil, audioFail("original changed during A/V render")
		}
	}
	for _, reader := range spools {
		s, ok := reader.(PCMSpool)
		if !ok {
			// The original canonical WAV was independently rehashed above.
			// It is selected source material, never disposable staging.
			if _, ok := reader.(CanonicalPCM); ok {
				continue
			}
			return nil, audioFail("unexpected verified PCM reader")
		}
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
	if !o.StreamMixedPCM {
		sha, i, e := digestOrdinary(ctx, mix, pcm.Bytes)
		if e != nil || sha != pcm.SHA256 || !sameFile(i, mi) {
			return nil, audioFail("mixed staging PCM changed")
		}
		if e = os.Remove(mix); e != nil {
			return nil, e
		}
	}
	progress("verify-final-av", 1, 1)
	if e = ctx.Err(); e != nil {
		return nil, e
	}
	if e = stable(); e != nil {
		return nil, e
	}
	sha, i, e := digestOrdinary(ctx, r.Path, o.MaxOutputBytes)
	if e != nil || sha != h || !sameFile(i, info) {
		return nil, audioFail("final A/V receipt changed")
	}
	if e = ctx.Err(); e != nil {
		return nil, e
	}
	r.Styled = video.Styled
	r.Stream = video.Stream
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
	return &DirectAVResult{DirectResult: r, DirectAVProof: proof, Mix: &mixEvidence, StreamedPCM: o.StreamMixedPCM}, nil
}
