package streammedia

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"github.com/geminert6-art/cut/captions/raster"
	"github.com/geminert6-art/cut/captions/stylev2"
	"github.com/geminert6-art/cut/timeline2"
	"image"
	"io"
	"os/exec"
	"time"
)

const StyledCaptionScratch int64 = 64 << 20

type DirectCaptionSpec struct {
	Track        stylev2.Track
	Face         raster.Face
	MaxCues      int
	MaxPixelWork int64
}
type DirectCaptionEvidence struct {
	TrackSHA256, FontSHA256                                  string
	Frames, ActiveFrames, VisibleFrames, StrongChangedPixels int64
	ReferenceRGBA, DecodedRGBA                               string
}
type styledAdmission struct {
	track   stylev2.Track
	face    raster.Face
	hash    string
	bytes   int
	prepare func(context.Context, string, raster.Face, stylev2.Cue, int, int) (*raster.Layer, error)
}

func admitStyled(d timeline2.Document, p timeline2.Plan, s *DirectCaptionSpec) (*styledAdmission, error) {
	if s == nil {
		return nil, nil
	}
	if s.MaxCues < 1 || s.MaxCues > 1024 || len(s.Track.Cues) > s.MaxCues || len(s.Track.Cues) == 0 || s.MaxPixelWork < 1 || s.MaxPixelWork > 30_000_000_000 || p.Frames < 1 {
		return nil, directFail("bounded styled subtitle track required")
	}
	pixels := int64(p.Width) * int64(p.Height)
	if pixels < 1 || pixels > 9_437_184 || p.Frames > s.MaxPixelWork/(3*pixels) {
		return nil, directFail("styled caption pixel-work budget exceeded")
	}
	b, e := s.Track.CanonicalBytes(d.Duration)
	if e != nil {
		return nil, e
	}
	track, e := stylev2.Decode(b, d.Duration)
	if e != nil {
		return nil, e
	}
	for _, cue := range track.Cues {
		a, b, x := cue.FrameRange(p.FrameRate, p.Frames)
		if x != nil || a >= b {
			return nil, directFail("caption cue has no output frame")
		}
	}
	if e = track.RequireQualifiedFonts(map[string]stylev2.FontReceipt{s.Face.ID: s.Face.Receipt}); e != nil {
		return nil, e
	}
	if len(s.Face.Bytes) != 759720 || s.Face.Receipt.SHA256 != raster.DejaVuSHA || s.Face.Receipt.License != raster.DejaVuLicense || hex.EncodeToString(sha256Bytes(s.Face.Bytes)) != raster.DejaVuSHA {
		return nil, directFail("explicit verified licensed face required")
	}
	face := s.Face
	face.Bytes = append([]byte(nil), face.Bytes...)
	return &styledAdmission{track: track, face: face, hash: hex.EncodeToString(sha256Bytes(b)), bytes: int(pixels * 4)}, nil
}
func sha256Bytes(b []byte) []byte { v := sha256.Sum256(b); return v[:] }

type captionPainter struct {
	ctx        context.Context
	t          DirectTools
	p          timeline2.Plan
	s          *styledAdmission
	next       int
	layer      *raster.Layer
	first, end int64
	active     bool
}

func newPainter(ctx context.Context, t DirectTools, p timeline2.Plan, s *styledAdmission) *captionPainter {
	return &captionPainter{ctx: ctx, t: t, p: p, s: s}
}
func (c *captionPainter) paint(frame int64, b []byte) (bool, error) {
	if c.ctx.Err() != nil {
		return false, c.ctx.Err()
	}
	if len(b) != c.s.bytes {
		return false, directFail("caption frame geometry differs")
	}
	for c.next < len(c.s.track.Cues) {
		cue := c.s.track.Cues[c.next]
		lo, hi, e := cue.FrameRange(c.p.FrameRate, c.p.Frames)
		if e != nil {
			return false, e
		}
		if frame < lo {
			return false, nil
		}
		if frame >= hi {
			c.next++
			c.layer = nil
			continue
		}
		if c.layer == nil {
			prepare := c.s.prepare
			if prepare == nil {
				prepare = raster.Prepare
			}
			c.layer, e = prepare(c.ctx, c.t.FFmpeg, c.s.face, cue, c.p.Width, c.p.Height)
			if e != nil {
				return false, e
			}
			c.first, c.end = lo, hi
		}
		img := &image.RGBA{Pix: b, Stride: c.p.Width * 4, Rect: image.Rect(0, 0, c.p.Width, c.p.Height)}
		if _, e = c.layer.PaintFrame(img, frame, c.p.FrameRate); e != nil {
			return false, e
		}
		return true, nil
	}
	return false, nil
}
func openRGBAFrames(ctx context.Context, t DirectTools, path string, stream int, filter string, raw bool) (*framePipe, error) {
	a := append(directBase(), localMOVArgs(path, raw)...)
	if filter != "" {
		filter += ","
	}
	filter += "scale=in_color_matrix=bt709:in_range=tv:out_range=pc,format=rgba"
	a = append(a, "-map", fmt.Sprintf("0:%d", stream), "-an", "-sn", "-dn", "-vf", filter, "-pix_fmt", "rgba", "-fps_mode", "passthrough", "-threads", "1", "-f", "rawvideo", "pipe:1")
	return openAVProof(ctx, t.FFmpeg, a)
}
func encodeStyledInterval(ctx context.Context, t DirectTools, out io.Writer, path string, s timeline2.VisualInterval, p timeline2.Plan, painter *captionPainter, frame []byte) error {
	src, e := openRGBAFrames(ctx, t, path, s.VideoStream, fmt.Sprintf("trim=start_frame=%d:end_frame=%d", s.SourceFirstFrame, s.SourceEndFrame), false)
	if e != nil {
		return e
	}
	defer src.abort()
	fps := p.FrameRate.Numerator
	args := append(directBase(), "-protocol_whitelist", "file,pipe", "-format_whitelist", "rawvideo", "-f", "rawvideo", "-pix_fmt", "rgba", "-video_size", fmt.Sprintf("%dx%d", p.Width, p.Height), "-framerate", fmt.Sprint(fps), "-i", "pipe:0", "-an", "-sn", "-dn", "-vf", "scale=in_range=pc:out_color_matrix=bt709:out_range=tv,format=yuv420p,setsar=1", "-fps_mode", "passthrough", "-enc_time_base:v", fmt.Sprintf("1/%d", fps), "-c:v", "libx264", "-preset", "veryfast", "-threads", "2", "-crf", "16", "-bf", "0", "-g", fmt.Sprint(fps*2), "-pix_fmt", "yuv420p", "-color_range", "tv", "-colorspace", "bt709", "-color_primaries", "bt709", "-color_trc", "bt709", "-x264-params", "repeat-headers=1:aud=1:open-gop=0:scenecut=0:rc-lookahead=10:ref=2:colorprim=bt709:transfer=bt709:colormatrix=bt709:range=tv", "-f", "h264", "pipe:1")
	cmd := exec.CommandContext(ctx, t.FFmpeg, args...)
	cmd.WaitDelay = 2 * time.Second
	cmd.Stdout = out
	var errOut errorCounter
	cmd.Stderr = &errOut
	in, e := cmd.StdinPipe()
	if e != nil {
		return e
	}
	if e = cmd.Start(); e != nil {
		in.Close()
		return e
	}
	defer func() {
		if cmd.ProcessState == nil {
			_ = in.Close()
			_ = cmd.Process.Kill()
			_ = cmd.Wait()
		}
	}()
	for n := s.OutputFirstFrame; n < s.OutputEndFrame; n++ {
		if e = ctx.Err(); e != nil {
			return e
		}
		if _, e = io.ReadFull(src.rd, frame); e != nil {
			return directFail("styled source frame missing")
		}
		if _, e = painter.paint(n, frame); e != nil {
			return e
		}
		k, e := in.Write(frame)
		if e != nil || k != len(frame) {
			return directFail("styled encoder input failed")
		}
	}
	if e = src.finish(); e != nil {
		return e
	}
	if e = in.Close(); e != nil {
		return e
	}
	if e = cmd.Wait(); e != nil || errOut.observed {
		return directFail("styled encoder failed")
	}
	return ctx.Err()
}
func absInt(v int) int {
	if v < 0 {
		return -v
	}
	return v
}
func compareStyledFrame(source, expected, actual []byte, active bool) (int64, bool, error) {
	if len(source) != len(expected) || len(expected) != len(actual) || len(actual)%4 != 0 {
		return 0, false, directFail("styled frame geometry differs")
	}
	var total, changed, closer, expectedError, sourceError int64
	for i := 0; i < len(actual); i += 4 {
		delta, ee, se := 0, 0, 0
		for j := 0; j < 3; j++ {
			delta += absInt(int(source[i+j]) - int(expected[i+j]))
			ee += absInt(int(expected[i+j]) - int(actual[i+j]))
			se += absInt(int(source[i+j]) - int(actual[i+j]))
		}
		total += int64(ee)
		if delta >= 48 {
			changed++
			expectedError += int64(ee)
			sourceError += int64(se)
			if ee < se {
				closer++
			}
		}
	}
	if total > 14*int64(len(actual)/4)*3 {
		return 0, false, directFail("styled output full-frame fidelity differs")
	}
	if !active && changed != 0 {
		return 0, false, directFail("unexpected inactive caption paint")
	}
	if changed >= 32 && (closer*100 < changed*70 || expectedError*10 > sourceError*7) {
		return 0, false, directFail("visible caption missing or inconsistent")
	}
	return changed, changed >= 32, nil
}
func fidelityStyled(ctx context.Context, t DirectTools, p timeline2.Plan, assets map[string]DirectAsset, path string, ad *styledAdmission, raw bool, progress func(string, int64, int64)) (DirectCaptionEvidence, error) {
	var z DirectCaptionEvidence
	got, e := openRGBAFrames(ctx, t, path, 0, "", raw)
	if e != nil {
		return z, e
	}
	defer got.abort()
	painter := newPainter(ctx, t, p, ad)
	frame, original, out := make([]byte, ad.bytes), make([]byte, ad.bytes), make([]byte, ad.bytes)
	refH, decH := sha256.New(), sha256.New()
	var active, visible, changed, done int64
	for _, s := range p.Visuals {
		e = func() error {
			src, e := openRGBAFrames(ctx, t, assets[s.AssetID].Path, s.VideoStream, fmt.Sprintf("trim=start_frame=%d:end_frame=%d", s.SourceFirstFrame, s.SourceEndFrame), false)
			if e != nil {
				return e
			}
			defer src.abort()
			for n := s.OutputFirstFrame; n < s.OutputEndFrame; n++ {
				if e = ctx.Err(); e != nil {
					return e
				}
				if _, e = io.ReadFull(src.rd, frame); e != nil {
					return e
				}
				copy(original, frame)
				on, e := painter.paint(n, frame)
				if e != nil {
					return e
				}
				if _, e = io.ReadFull(got.rd, out); e != nil {
					return e
				}
				delta, v, e := compareStyledFrame(original, frame, out, on)
				if e != nil {
					return e
				}
				changed += delta
				if on {
					active++
				}
				if v {
					visible++
				}
				refH.Write(frame)
				decH.Write(out)
				done++
				if progress != nil && (done%4096 == 0 || done == p.Frames) {
					progress("verify-styled-frames", done, p.Frames)
				}
			}
			return src.finish()
		}()
		if e != nil {
			return z, e
		}
	}
	if e = got.finish(); e != nil {
		return z, e
	}
	if done != p.Frames {
		return z, errors.New("styled verification frame count differs")
	}
	return DirectCaptionEvidence{TrackSHA256: ad.hash, FontSHA256: ad.face.Receipt.SHA256, Frames: done, ActiveFrames: active, VisibleFrames: visible, StrongChangedPixels: changed, ReferenceRGBA: hex.EncodeToString(refH.Sum(nil)), DecodedRGBA: hex.EncodeToString(decH.Sum(nil))}, nil
}
