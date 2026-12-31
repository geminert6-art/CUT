package streammedia

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"github.com/geminert6-art/cut/colorlut"
	"github.com/geminert6-art/cut/timeline"
	"github.com/geminert6-art/cut/timeline2"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"time"
)

type DirectTools struct{ FFmpeg, FFprobe string }
type DirectAsset struct {
	Path, SHA256    string
	Bytes           int64
	StillRGBASHA256 string
}
type DirectOptions struct {
	JobRoot                                                 string
	MaxAssetBytes, MaxSpoolBytes, MaxOutputBytes, MaxFrames int64
	MaxClips                                                int
	MaxDecodedFrames                                        int64
	Reserve                                                 func(context.Context, string, int64) (func(), error)
	Progress                                                func(string, int64, int64)
	OnOrphan                                                func(*DirectResult)
	StyledCaptions                                          *DirectCaptionSpec
	LUTs                                                    map[string]*colorlut.LUT
	StreamComposite                                         bool
}
type DirectResult struct {
	Path, SHA256  string
	Bytes, Frames int64
	Width, Height int
	Rate          timeline2.Time
	Styled        *DirectCaptionEvidence
	Stream        *CompositeStreamEvidence
	dir           string
	dirInfo       os.FileInfo
	release       func()
}

func (r *DirectResult) Close() { _ = r.Cleanup() }
func (r *DirectResult) Cleanup() error {
	if r == nil {
		return nil
	}
	if r.dir != "" {
		i, e := os.Lstat(r.dir)
		if !os.IsNotExist(e) {
			if e != nil || !i.IsDir() || i.Mode()&os.ModeSymlink != 0 || !os.SameFile(i, r.dirInfo) {
				return directFail("private cleanup identity unconfirmed")
			}
			if e = os.RemoveAll(r.dir); e != nil {
				return directFail("private cleanup blocked")
			}
			if _, e = os.Lstat(r.dir); !os.IsNotExist(e) {
				return directFail("private cleanup unconfirmed")
			}
		}
		r.dir = ""
	}
	if r.release != nil {
		r.release()
		r.release = nil
	}
	return nil
}
func directFail(s string) error { return errors.New("direct video: " + s) }
func sameFile(a, b os.FileInfo) bool {
	return a != nil && b != nil && os.SameFile(a, b) && a.Size() == b.Size() && a.ModTime().Equal(b.ModTime())
}
func digestOrdinary(ctx context.Context, path string, limit int64) (string, os.FileInfo, error) {
	if !filepath.IsAbs(path) || filepath.Clean(path) != path || limit < 1 {
		return "", nil, directFail("private absolute path required")
	}
	i, e := os.Lstat(path)
	if e != nil || !i.Mode().IsRegular() || i.Size() < 1 || i.Size() > limit {
		return "", nil, directFail("ordinary bounded file required")
	}
	f, e := os.Open(path)
	if e != nil {
		return "", nil, directFail("open failed")
	}
	defer f.Close()
	before, e := f.Stat()
	if e != nil || !sameFile(i, before) {
		return "", nil, directFail("source identity changed")
	}
	h := sha256.New()
	buf := make([]byte, 1<<20)
	var count int64
	for {
		if e = ctx.Err(); e != nil {
			return "", nil, e
		}
		n, x := f.Read(buf)
		count += int64(n)
		if count > i.Size() {
			return "", nil, directFail("file length changed")
		}
		if n > 0 {
			_, _ = h.Write(buf[:n])
		}
		if x == io.EOF {
			break
		}
		if x != nil {
			return "", nil, directFail("file read failed")
		}
	}
	after, e := f.Stat()
	at, x := os.Lstat(path)
	if e != nil || x != nil || count != i.Size() || !sameFile(i, after) || !sameFile(i, at) {
		return "", nil, directFail("file changed during digest")
	}
	return hex.EncodeToString(h.Sum(nil)), i, nil
}
func directBase() []string {
	return []string{"-hide_banner", "-loglevel", "error", "-nostdin", "-n", "-max_alloc", "134217728", "-threads", "2", "-filter_threads", "1"}
}
func directMOV(path string, raw bool) []string { return localMOVArgs(path, raw) }

type cappedWriter struct {
	w       io.Writer
	left, n int64
}

func (w *cappedWriter) Write(b []byte) (int, error) {
	if int64(len(b)) > w.left {
		return 0, directFail("private output budget exceeded")
	}
	n, e := w.w.Write(b)
	w.left -= int64(n)
	w.n += int64(n)
	if e == nil && n != len(b) {
		e = io.ErrShortWrite
	}
	return n, e
}
func directRun(ctx context.Context, exe string, w io.Writer, args []string) error {
	c := exec.CommandContext(ctx, exe, args...)
	c.WaitDelay = 2 * time.Second
	c.Stdout = w
	var errs errorCounter
	c.Stderr = &errs
	if e := c.Run(); e != nil || errs.observed {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return directFail("local media process failed or exceeded budget")
	}
	return ctx.Err()
}
func encodeInterval(ctx context.Context, t DirectTools, w io.Writer, f string, s timeline2.VisualInterval, fps int64) error {
	a := append(directBase(), directMOV(f, false)...)
	a = append(a, "-map", fmt.Sprintf("0:%d", s.VideoStream), "-an", "-sn", "-dn", "-vf", fmt.Sprintf("trim=start_frame=%d:end_frame=%d,setpts=PTS-STARTPTS,setsar=1,format=yuv420p", s.SourceFirstFrame, s.SourceEndFrame), "-fps_mode", "passthrough", "-enc_time_base:v", fmt.Sprintf("1/%d", fps), "-c:v", "libx264", "-preset", "veryfast", "-threads", "2", "-crf", "16", "-bf", "0", "-g", fmt.Sprint(fps*2), "-pix_fmt", "yuv420p", "-color_range", "tv", "-colorspace", "bt709", "-color_primaries", "bt709", "-color_trc", "bt709", "-x264-params", "repeat-headers=1:aud=1:open-gop=0:scenecut=0:rc-lookahead=10:ref=2:colorprim=bt709:transfer=bt709:colormatrix=bt709:range=tv", "-f", "h264", "pipe:1")
	return directRun(ctx, t.FFmpeg, w, a)
}
func muxDirect(ctx context.Context, t DirectTools, source string, w io.Writer, fps int64) error {
	a := append(directBase(), "-protocol_whitelist", "file,pipe", "-format_whitelist", "h264", "-f", "h264", "-framerate", fmt.Sprint(fps), "-i", source, "-map", "0:v:0", "-an", "-sn", "-dn", "-c:v", "copy", "-bsf:v", fmt.Sprintf("setts=pts=N*1000:dts=N*1000:duration=1000:time_base=1/%d", fps*1000), "-video_track_timescale", fmt.Sprint(fps*1000), "-map_metadata", "-1", "-map_chapters", "-1", "-movflags", "+frag_keyframe+delay_moov+default_base_moof", "-f", "mp4", "pipe:1")
	return directRun(ctx, t.FFmpeg, w, a)
}

type framePipe struct {
	cmd  *exec.Cmd
	rd   io.ReadCloser
	errs *errorCounter
}

func (f *framePipe) abort() {
	if f != nil && f.cmd != nil && f.cmd.ProcessState == nil {
		_ = f.rd.Close()
		_ = f.cmd.Process.Kill()
		_ = f.cmd.Wait()
	}
}
func (f *framePipe) finish() error {
	var x [1]byte
	n, e := f.rd.Read(x[:])
	if n != 0 || e != io.EOF {
		f.abort()
		return directFail("extra or incomplete decoded frame bytes")
	}
	if e = f.cmd.Wait(); e != nil || f.errs.observed {
		return directFail("decoder failed")
	}
	return nil
}
func openFrames(ctx context.Context, t DirectTools, path string, stream int, filter string, raw bool) (*framePipe, error) {
	a := append(directBase(), directMOV(path, raw)...)
	a = append(a, "-map", fmt.Sprintf("0:%d", stream), "-an", "-sn", "-dn", "-vf", filter, "-pix_fmt", "rgb24", "-fps_mode", "passthrough", "-threads", "1", "-f", "rawvideo", "pipe:1")
	c := exec.CommandContext(ctx, t.FFmpeg, a...)
	c.WaitDelay = 2 * time.Second
	er := &errorCounter{}
	c.Stderr = er
	r, e := c.StdoutPipe()
	if e != nil {
		return nil, directFail("decoder pipe failed")
	}
	if e = c.Start(); e != nil {
		r.Close()
		return nil, directFail("decoder start failed")
	}
	return &framePipe{c, r, er}, nil
}
func fidelityDirect(ctx context.Context, t DirectTools, p timeline2.Plan, records map[string]DirectAsset, output string, raw bool, progress func(string, int64, int64)) error {
	const filter = "scale=64:36:flags=area"
	const size = 64 * 36 * 3
	got, e := openFrames(ctx, t, output, 0, filter, raw)
	if e != nil {
		return e
	}
	defer got.abort()
	a, b := make([]byte, size), make([]byte, size)
	var done int64
	for _, s := range p.Visuals {
		e = func() error {
			expect, e := openFrames(ctx, t, records[s.AssetID].Path, s.VideoStream, fmt.Sprintf("trim=start_frame=%d:end_frame=%d,%s", s.SourceFirstFrame, s.SourceEndFrame, filter), false)
			if e != nil {
				return e
			}
			defer expect.abort()
			for j := s.SourceFirstFrame; j < s.SourceEndFrame; j++ {
				if e = ctx.Err(); e != nil {
					return e
				}
				if _, e = io.ReadFull(expect.rd, a); e != nil {
					return directFail("selected source frame missing")
				}
				if _, e = io.ReadFull(got.rd, b); e != nil {
					return directFail("output frame missing")
				}
				sum := 0
				for k, x := range a {
					z := int(x) - int(b[k])
					if z < 0 {
						z = -z
					}
					sum += z
				}
				if sum > 14*size {
					return directFail("independent selected frame fidelity differs")
				}
				done++
				if progress != nil && (done%4096 == 0 || done == p.Frames) {
					phase := "verify-presented-frames"
					if raw {
						phase = "verify-stored-frames"
					}
					progress(phase, done, p.Frames)
				}
			}
			return expect.finish()
		}()
		if e != nil {
			return e
		}
	}
	if done != p.Frames {
		return directFail("decoded plan frame count differs")
	}
	return got.finish()
}
func (t DirectTools) verify(ctx context.Context, path string, v timeline2.Video, raw bool) error {
	if e := VerifySingleVideoStream(ctx, t.FFprobe, path); e != nil {
		return e
	}
	_, e := VerifySelectedFileCFRMode(ctx, t.FFprobe, path, SelectedVideo{Stream: v.Stream, Width: v.Width, Height: v.Height, Clock: Clock{Rate: *v.FrameRate, TimeBase: v.TimeBase, FirstPTS: v.FirstPTSTicks, ExpectedFrames: v.FrameCount}}, raw)
	return e
}
func RenderDirectVideo(ctx context.Context, t DirectTools, d timeline2.Document, records map[string]DirectAsset, o DirectOptions) (*DirectResult, error) {
	if ctx == nil || !filepath.IsAbs(t.FFmpeg) || !filepath.IsAbs(t.FFprobe) || o.Reserve == nil || !filepath.IsAbs(o.JobRoot) || filepath.Clean(o.JobRoot) != o.JobRoot || o.MaxAssetBytes < 1 || o.MaxSpoolBytes < 1 || o.MaxOutputBytes < 1 || o.MaxSpoolBytes > math.MaxInt64-o.MaxOutputBytes || o.MaxFrames < 1 || o.MaxFrames > timeline2.MaxFrames || o.MaxClips < 1 || o.MaxClips > 64 || o.MaxDecodedFrames < 1 || o.MaxDecodedFrames > 12*timeline2.MaxFrames {
		return nil, directFail("explicit qualified local limits required")
	}
	if e := ctx.Err(); e != nil {
		return nil, e
	}
	root, e := os.Lstat(o.JobRoot)
	if e != nil || !root.IsDir() || root.Mode()&os.ModeSymlink != 0 || (runtime.GOOS != "windows" && root.Mode().Perm()&0077 != 0) {
		return nil, directFail("app-private ordinary job root required")
	}
	p, e := d.DirectCutPlan()
	if e != nil {
		return nil, e
	}
	if p.Frames > o.MaxFrames || len(p.Visuals) > o.MaxClips || len(p.Audio) != 0 || len(d.Tracks) != 1 || d.Tracks[0].Kind != "video" || !d.Tracks[0].Enabled || p.FrameRate.Denominator != 1 {
		return nil, directFail("only one enabled same-profile video-only track supported")
	}
	fps := p.FrameRate.Numerator
	if !QualifiedDirectRate(fps) {
		return nil, directFail("unqualified output rate")
	}
	exact, e := timeline.Frames(p.Frames, p.FrameRate)
	if e != nil || exact != d.Duration || len(d.Tracks[0].Clips) != len(p.Visuals) {
		return nil, directFail("direct renderer requires exact editorial frame grid")
	}
	for index, c := range d.Tracks[0].Clips {
		at, e := timeline.Frames(p.Visuals[index].OutputFirstFrame, p.FrameRate)
		if e != nil || at != c.At || c.ID != p.Visuals[index].ClipID {
			return nil, directFail("direct clip placement off frame grid")
		}
		if !c.Enabled {
			return nil, directFail("disabled edits unsupported in direct adapter")
		}
	}
	src := map[string]timeline2.Video{}
	for _, s := range d.Sources {
		if s.Video == nil || s.Audio != nil {
			return nil, directFail("video-only source catalog required")
		}
		src[s.AssetID] = *s.Video
	}
	work := p.Frames * 4
	seen := map[string]bool{}
	for _, s := range p.Visuals {
		n := src[s.AssetID].FrameCount
		work += 3 * n
		if !seen[s.AssetID] {
			work += 2 * n
			seen[s.AssetID] = true
		}
		if work > o.MaxDecodedFrames {
			return nil, directFail("source decode work exceeds current job budget")
		}
	}
	used := map[string]os.FileInfo{}
	selected := map[string]DirectAsset{}
	styled, e := admitStyled(d, p, o.StyledCaptions)
	if e != nil {
		return nil, e
	}
	reserve := o.MaxSpoolBytes + o.MaxOutputBytes
	if styled != nil {
		if reserve > math.MaxInt64-StyledCaptionScratch {
			return nil, directFail("styled storage reservation overflow")
		}
		reserve += StyledCaptionScratch
	}
	release, e := o.Reserve(ctx, o.JobRoot, reserve)
	if e != nil || release == nil {
		return nil, directFail("working disk reservation unavailable")
	}
	r := &DirectResult{release: release}
	ok := false
	defer func() {
		if !ok {
			if e := r.Cleanup(); e != nil && o.OnOrphan != nil {
				o.OnOrphan(r)
			}
		}
	}()
	progress := func(phase string, done, total int64) {
		if o.Progress != nil {
			o.Progress(phase, done, total)
		}
	}
	for _, s := range p.Visuals {
		if used[s.AssetID] != nil {
			continue
		}
		a, exists := records[s.AssetID]
		if !exists || a.Bytes < 1 || a.Bytes > o.MaxAssetBytes {
			return nil, directFail("selected asset receipt unavailable")
		}
		sha, i, e := digestOrdinary(ctx, a.Path, o.MaxAssetBytes)
		if e != nil || sha != a.SHA256 || i.Size() != a.Bytes {
			return nil, directFail("selected original changed")
		}
		v := src[s.AssetID]
		for _, raw := range []bool{false, true} {
			if e = t.verify(ctx, a.Path, v, raw); e != nil {
				return nil, fmt.Errorf("selected original decoder profile differs: %w", e)
			}
		}
		used[s.AssetID] = i
		selected[s.AssetID] = a
	}
	progress("source-verification", int64(len(used)), int64(len(used)))
	if e = ctx.Err(); e != nil {
		return nil, e
	}
	r.dir, e = os.MkdirTemp(o.JobRoot, "direct-video-")
	if e != nil {
		return nil, directFail("private job creation failed")
	}
	r.dirInfo, e = os.Lstat(r.dir)
	if e != nil {
		_ = os.Remove(r.dir)
		r.dir = ""
		return nil, directFail("private job identity unavailable")
	}
	spool := filepath.Join(r.dir, "segments.h264")
	f, e := os.OpenFile(spool, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if e != nil {
		return nil, directFail("spool creation failed")
	}
	defer f.Close()
	bw := &cappedWriter{w: f, left: o.MaxSpoolBytes}
	var profile annexProfile
	var painter *captionPainter
	var rgbaFrame []byte
	if styled != nil {
		painter = newPainter(ctx, t, p, styled)
		rgbaFrame = make([]byte, styled.bytes)
	}
	for i, s := range p.Visuals {
		if e = ctx.Err(); e != nil {
			return nil, e
		}
		before := bw.n
		guard := &annexGuard{w: bw, p: &profile, expected: s.SourceEndFrame - s.SourceFirstFrame}
		if styled != nil {
			e = encodeStyledInterval(ctx, t, guard, selected[s.AssetID].Path, s, p, painter, rgbaFrame)
		} else {
			e = encodeInterval(ctx, t, guard, selected[s.AssetID].Path, s, fps)
		}
		if e != nil {
			return nil, e
		}
		if e = guard.finish(); e != nil {
			return nil, e
		}
		if bw.n <= before {
			return nil, directFail("empty encoded segment")
		}
		progress("encode-clips", int64(i+1), int64(len(p.Visuals)))
	}
	if e = f.Sync(); e != nil {
		return nil, directFail("spool flush failed")
	}
	if e = f.Close(); e != nil {
		return nil, directFail("spool close failed")
	}
	r.Path = filepath.Join(r.dir, "verified.mp4")
	out, e := os.OpenFile(r.Path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if e != nil {
		return nil, directFail("output creation failed")
	}
	defer out.Close()
	writer := &cappedWriter{w: out, left: o.MaxOutputBytes}
	if e = muxDirect(ctx, t, spool, writer, fps); e != nil {
		return nil, e
	}
	if writer.n < 1 {
		return nil, directFail("empty muxed output")
	}
	if e = out.Sync(); e != nil {
		return nil, directFail("output flush failed")
	}
	if e = out.Close(); e != nil {
		return nil, directFail("output close failed")
	}
	if e = os.Remove(spool); e != nil {
		return nil, directFail("private spool cleanup failed")
	}
	progress("mux", 1, 1)
	sha, info, e := digestOrdinary(ctx, r.Path, o.MaxOutputBytes)
	if e != nil || info.Size() != writer.n {
		return nil, directFail("output identity/size changed")
	}
	rate := p.FrameRate
	want := timeline2.Video{Stream: 0, Codec: "h264", Width: p.Width, Height: p.Height, Rotation: 0, Color: "bt709", BitDepth: 8, PixelAspect: timeline2.Time{Numerator: 1, Denominator: 1}, TimeBase: timeline2.Time{Numerator: 1, Denominator: fps * 1000}, FirstPTSTicks: 0, DurationTicks: p.Frames * 1000, FrameCount: p.Frames, Timing: "cfr", FrameRate: &rate}
	for _, raw := range []bool{false, true} {
		if e = t.verify(ctx, r.Path, want, raw); e != nil {
			return nil, fmt.Errorf("output exact decoder evidence differs: %w", e)
		}
		if styled != nil {
			proof, x := fidelityStyled(ctx, t, p, selected, r.Path, styled, raw, o.Progress)
			if x != nil {
				return nil, x
			}
			if r.Styled == nil {
				r.Styled = &proof
			} else if *r.Styled != proof {
				return nil, directFail("raw/presented styled proof differs")
			}
		} else if e = fidelityDirect(ctx, t, p, selected, r.Path, raw, o.Progress); e != nil {
			return nil, e
		}
	}
	for id, prior := range used {
		a := selected[id]
		h, i, e := digestOrdinary(ctx, a.Path, o.MaxAssetBytes)
		if e != nil || h != a.SHA256 || !sameFile(i, prior) {
			return nil, directFail("selected original changed during render")
		}
	}
	h, i, e := digestOrdinary(ctx, r.Path, o.MaxOutputBytes)
	if e != nil || h != sha || !sameFile(i, info) {
		return nil, directFail("verified output changed")
	}
	if e = ctx.Err(); e != nil {
		return nil, e
	}
	r.SHA256 = h
	r.Bytes = i.Size()
	r.Frames = p.Frames
	r.Width = p.Width
	r.Height = p.Height
	r.Rate = rate
	ok = true
	return r, nil
}
