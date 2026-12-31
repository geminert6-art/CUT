package streammedia

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"time"

	"github.com/geminert6-art/cut/timeline"
	"github.com/geminert6-art/cut/timeline2"
)

// StreamedAVPCMOptions limits the independent streaming audio stage. The
// caller must also retain ordinary video, decoder-work, disk-output and mux
// reservations. MaxMixWorkPairs charges both complete MixPCM executions:
// every presentation pair plus every active layered contribution per pass.
type StreamedAVPCMOptions struct {
	MaxOutputBytes, MaxMixWorkPairs int64
}

type StreamedAVPCMAdmission struct {
	Mix          MixAdmission
	MixPasses    int
	MixWorkPairs int64
}

func AdmitStreamedAVPCM(p timeline2.Plan, o StreamedAVPCMOptions) (StreamedAVPCMAdmission, error) {
	var z StreamedAVPCMAdmission
	if o.MaxOutputBytes < 1 || o.MaxMixWorkPairs < 1 || o.MaxMixWorkPairs > 10*timeline2.MaxSamples ||
		p.SampleRate != 48000 || p.Frames < 1 || p.Frames > timeline2.MaxFrames || p.Samples < 1 || p.Samples > timeline2.MaxSamples ||
		p.FrameRate.Denominator != 1 || !QualifiedDirectAVRate(p.FrameRate.Numerator) || p.Frames*48000 != p.Samples*p.FrameRate.Numerator ||
		p.Width < 2 || p.Height < 2 || p.Width > 3840 || p.Height > 3840 || p.Width%2 != 0 || p.Height%2 != 0 || p.Width*p.Height > 3840*2160 {
		return z, audioFail("explicit bounded streamed A/V audio profile required")
	}
	exact, e := timeline.Frames(p.Frames, p.FrameRate)
	if e != nil || exact != p.Duration {
		return z, audioFail("streamed A/V duration not exact frame grid")
	}
	a, e := AdmitMixPCM(p)
	if e != nil {
		return z, e
	}
	work := 2 * (p.Samples + a.Contributions)
	if work > o.MaxMixWorkPairs {
		return z, audioFail("two-pass streamed PCM mix work exceeds budget")
	}
	return StreamedAVPCMAdmission{Mix: a, MixPasses: 2, MixWorkPairs: work}, nil
}

type StreamedAVPCMCandidate struct {
	Proof    DirectAVProof
	Mix      MixEvidence
	SHA256   string
	Bytes    int64
	Identity os.FileInfo
}

func muxStreamedPCM(ctx context.Context, t DirectTools, videoPath, outputPath string, input *os.File, fps, maxOutputBytes int64) error {
	// Exactly the legacy muxDirectPCM codec, packet copy, timebase,
	// edit-list, bitrate and faststart command; only PCM input is pipe:0.
	a := append(directBase(), localMOVArgs(videoPath, false)...)
	a = append(a, "-protocol_whitelist", "file,pipe", "-format_whitelist", "s16le", "-f", "s16le", "-ar", "48000", "-ac", "2", "-i", "pipe:0",
		"-map", "0:v:0", "-map", "1:a:0", "-sn", "-dn", "-c:v", "copy", "-c:a", "aac", "-profile:a", "aac_low", "-b:a", "192k", "-ar", "48000", "-ac", "2",
		"-movie_timescale", "240000", "-video_track_timescale", fmt.Sprint(fps*1000), "-use_editlist", "1", "-map_metadata", "-1", "-map_chapters", "-1",
		"-movflags", "+faststart", "-fs", fmt.Sprint(maxOutputBytes), "-f", "mp4", outputPath)
	c := exec.CommandContext(ctx, t.FFmpeg, a...)
	c.WaitDelay = 2 * time.Second
	// Direct inherited kernel handle, not an os/exec copier goroutine.
	c.Stdin = input
	c.Stdout = io.Discard
	var errs errorCounter
	c.Stderr = &errs
	if e := c.Run(); e != nil || errs.observed {
		if x := ctx.Err(); x != nil {
			return x
		}
		return audioFail("streamed A/V mux failed or exceeded budget")
	}
	return ctx.Err()
}

func mixStreamedAVPass(ctx context.Context, p timeline2.Plan, open PCMSlice, out io.Writer, a StreamedAVPCMAdmission) (MixEvidence, error) {
	var z MixEvidence
	count := &cappedWriter{w: out, left: p.Samples * 4}
	m, e := MixPCM(ctx, p, open, count)
	if e != nil {
		return z, e
	}
	if m.Samples != p.Samples || m.Bytes != p.Samples*4 || count.n != m.Bytes || !validDigest(m.SHA256) || m.Contributions != a.Mix.Contributions || m.PeakActive != a.Mix.PeakActive {
		return z, audioFail("streamed mix receipt differs from admitted plan")
	}
	return m, nil
}

func sameStreamedAVDir(path string, prior os.FileInfo) error {
	i, e := os.Lstat(path)
	if e != nil || prior == nil || !i.IsDir() || i.Mode()&os.ModeSymlink != 0 || !os.SameFile(i, prior) || (runtime.GOOS != "windows" && i.Mode().Perm()&0077 != 0) {
		return audioFail("private streamed A/V output directory changed")
	}
	return nil
}

// RenderStreamedAVPCM renders one exact PCM plan directly into an H264-copy,
// AAC-LC MP4 mux and then performs a separate deterministic PCM replay for the
// independent decoder proof. It never creates a raw mixed PCM file or source
// copy. The caller owns outputPath's fresh private job directory, all
// resource reservations, verified source providers (prefer CanonicalPCM.Slice),
// post-render source receipt checks and candidate discard on any error.
// The provider opens exact local selected ranges and must honor context; this
// is not an arbitrary interactive/network reader API. Failed output is never
// returned as a candidate, and caller must discard any partial private file.
func RenderStreamedAVPCM(ctx context.Context, t DirectTools, p timeline2.Plan, video *DirectResult, open PCMSlice, outputPath string, o StreamedAVPCMOptions) (*StreamedAVPCMCandidate, error) {
	if ctx == nil || !filepath.IsAbs(t.FFmpeg) || !filepath.IsAbs(t.FFprobe) || !filepath.IsAbs(outputPath) || filepath.Clean(outputPath) != outputPath ||
		video == nil || video.Frames != p.Frames || video.Width != p.Width || video.Height != p.Height || video.Rate != p.FrameRate || !validDigest(video.SHA256) ||
		video.Bytes < 1 || video.Bytes > o.MaxOutputBytes || video.Path == outputPath {
		return nil, audioFail("explicit verified streamed audio mux inputs required")
	}
	a, e := AdmitStreamedAVPCM(p, o)
	if e != nil {
		return nil, e
	}
	if a.Mix.Intervals > 0 && open == nil {
		return nil, audioFail("streamed PCM source provider unavailable")
	}
	if e = ctx.Err(); e != nil {
		return nil, e
	}
	dir := filepath.Dir(outputPath)
	dirIdentity, e := os.Lstat(dir)
	if e != nil {
		return nil, e
	}
	if e = sameStreamedAVDir(dir, dirIdentity); e != nil {
		return nil, e
	}
	if _, e = os.Lstat(outputPath); !os.IsNotExist(e) {
		return nil, audioFail("streamed mux destination already exists or unavailable")
	}
	vh, vi, e := digestOrdinary(ctx, video.Path, o.MaxOutputBytes)
	if e != nil {
		return nil, e
	}
	if vh != video.SHA256 || vi.Size() != video.Bytes {
		return nil, audioFail("intermediate video receipt differs")
	}

	var mix MixEvidence
	e = runCompositePipe(ctx, func(c context.Context, w io.Writer) error {
		var x error
		mix, x = mixStreamedAVPass(c, p, open, w, a)
		return x
	}, func(c context.Context, r *os.File) error {
		if x := sameStreamedAVDir(dir, dirIdentity); x != nil {
			return x
		}
		return muxStreamedPCM(c, t, video.Path, outputPath, r, p.FrameRate.Numerator, o.MaxOutputBytes)
	})
	if e != nil {
		return nil, e
	}
	if e = sameStreamedAVDir(dir, dirIdentity); e != nil {
		return nil, e
	}
	i, e := os.Lstat(outputPath)
	if e != nil || !i.Mode().IsRegular() || i.Size() < 1 || i.Size() > o.MaxOutputBytes {
		return nil, audioFail("streamed candidate byte ceiling or identity differs")
	}
	f, e := os.OpenFile(outputPath, os.O_RDWR, 0)
	if e != nil {
		return nil, e
	}
	fi, e := f.Stat()
	if e != nil || !sameFile(fi, i) {
		f.Close()
		return nil, audioFail("streamed candidate open identity changed")
	}
	e = f.Sync()
	ce := f.Close()
	if e != nil {
		return nil, e
	}
	if ce != nil {
		return nil, ce
	}
	h, prior, e := digestOrdinary(ctx, outputPath, o.MaxOutputBytes)
	if e != nil {
		return nil, e
	}
	if !sameFile(i, prior) {
		return nil, audioFail("streamed candidate changed before proof")
	}
	f, e = os.Open(outputPath)
	if e != nil {
		return nil, e
	}
	defer f.Close()
	fi, e = f.Stat()
	if e != nil || !sameFile(fi, prior) {
		return nil, audioFail("streamed candidate proof identity changed")
	}
	edit, e := VerifyAACEditList(f, fi.Size(), p.Samples)
	if e != nil {
		return nil, e
	}
	sel := SelectedVideo{Stream: 0, Width: p.Width, Height: p.Height, Clock: Clock{Rate: p.FrameRate, TimeBase: timeline2.Time{Numerator: 1, Denominator: p.FrameRate.Numerator * 1000}, ExpectedFrames: p.Frames}}
	var videoFP string
	for _, raw := range []bool{false, true} {
		if e = sameStreamedAVDir(dir, dirIdentity); e != nil {
			return nil, e
		}
		if e = verifyAVInventory(ctx, t, outputPath, p, raw); e != nil {
			return nil, e
		}
		if _, e = VerifySelectedFileCFRMode(ctx, t.FFprobe, outputPath, sel, raw); e != nil {
			return nil, e
		}
		before, x := videoFingerprint(ctx, t, video.Path, p.Frames, raw)
		if x != nil {
			return nil, x
		}
		after, x := videoFingerprint(ctx, t, outputPath, p.Frames, raw)
		if x != nil {
			return nil, x
		}
		if before != after || (videoFP != "" && before != videoFP) {
			return nil, audioFail("streamed A/V mux changed verified video payload/clock")
		}
		videoFP = before
		if e = verifyAACPacketsFile(ctx, t, outputPath, p.Samples, raw); e != nil {
			return nil, e
		}
	}
	var replay MixEvidence
	var decoded AACDecodedEvidence
	e = runCompositePipe(ctx, func(c context.Context, w io.Writer) error {
		var x error
		replay, x = mixStreamedAVPass(c, p, open, w, a)
		return x
	}, func(c context.Context, reference *os.File) error {
		n, x := openAACDecode(c, t, outputPath, false)
		if x != nil {
			return x
		}
		defer n.abort()
		r, x := openAACDecode(c, t, outputPath, true)
		if x != nil {
			return x
		}
		defer r.abort()
		decoded, x = VerifyAACDecoded(c, reference, n.rd, r.rd, p.Samples)
		if x != nil {
			return x
		}
		if x = n.finish(); x != nil {
			return x
		}
		return r.finish()
	})
	if e != nil {
		return nil, e
	}
	// The complete deterministic reference replay must match *all* mixer
	// evidence: sample count, total byte count, SHA, peaks, contribution
	// count and spatial contribution count. Lossy decode correlation alone
	// could accept a subtle source change, so it is not sufficient.
	if replay != mix || decoded.SourcePCMSHA256 != mix.SHA256 || decoded.PrimingSamples != edit.PrimingSamples || decoded.PresentedSamples != edit.PresentedSamples || decoded.TerminalPaddingSamples != edit.TerminalPaddingSamples {
		return nil, audioFail("streamed A/V replay, decode and edit proofs disagree")
	}
	for _, x := range []struct {
		path, hash string
		info       os.FileInfo
	}{{video.Path, vh, vi}, {outputPath, h, prior}} {
		s, at, xerr := digestOrdinary(ctx, x.path, o.MaxOutputBytes)
		if xerr != nil {
			return nil, xerr
		}
		if s != x.hash || !sameFile(at, x.info) {
			return nil, audioFail("streamed multipass mux proof file changed")
		}
	}
	last, e := f.Stat()
	if e != nil || !sameFile(prior, last) {
		return nil, audioFail("streamed final proof handle changed")
	}
	if e = sameStreamedAVDir(dir, dirIdentity); e != nil {
		return nil, e
	}
	if e = ctx.Err(); e != nil {
		return nil, e
	}
	return &StreamedAVPCMCandidate{Proof: DirectAVProof{PCM: mix.PCMEvidence, Edit: edit, Audio: decoded, VideoPacketSHA256: videoFP}, Mix: mix, SHA256: h, Bytes: prior.Size(), Identity: prior}, nil
}
