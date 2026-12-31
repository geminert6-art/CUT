package streammedia

import (
	"context"
	"fmt"
	"github.com/geminert6-art/cut/timeline2"
	"io"
)

func rawCompositeInput(path string, p timeline2.Plan) []string {
	return []string{"-protocol_whitelist", "file,pipe", "-format_whitelist", "rawvideo", "-f", "rawvideo", "-pix_fmt", "rgb24", "-video_size", fmt.Sprintf("%dx%d", p.Width, p.Height), "-framerate", "30", "-i", path}
}

const compositeYUVFilter = "scale=in_range=pc:out_color_matrix=bt709:out_range=tv:flags=accurate_rnd,format=yuv420p,setsar=1"

func encodeCompositeReference(ctx context.Context, t DirectTools, path string, p timeline2.Plan, w io.Writer) error {
	a := append(directBase(), rawCompositeInput(path, p)...)
	a = append(a, "-map", "0:v:0", "-an", "-sn", "-dn", "-vf", compositeYUVFilter, "-fps_mode", "passthrough", "-enc_time_base:v", "1/30", "-c:v", "libx264", "-preset", "veryfast", "-threads", "2", "-crf", "14", "-bf", "0", "-g", "60", "-pix_fmt", "yuv420p", "-color_range", "tv", "-colorspace", "bt709", "-color_primaries", "bt709", "-color_trc", "bt709", "-x264-params", "repeat-headers=1:aud=1:open-gop=0:scenecut=0:rc-lookahead=10:ref=2:colorprim=bt709:transfer=bt709:colormatrix=bt709:range=tv", "-f", "h264", "pipe:1")
	return directRun(ctx, t.FFmpeg, w, a)
}

func referenceYUV(ctx context.Context, t DirectTools, ref string, p timeline2.Plan) (*framePipe, error) {
	a := append(directBase(), rawCompositeInput(ref, p)...)
	a = append(a, "-map", "0:v:0", "-an", "-sn", "-dn", "-vf", compositeYUVFilter, "-pix_fmt", "yuv420p", "-fps_mode", "passthrough", "-threads", "1", "-f", "rawvideo", "pipe:1")
	return openAVProof(ctx, t.FFmpeg, a)
}
func decodedYUV(ctx context.Context, t DirectTools, out string, raw bool) (*framePipe, error) {
	a := append(directBase(), localMOVArgs(out, raw)...)
	a = append(a, "-map", "0:v:0", "-an", "-sn", "-dn", "-pix_fmt", "yuv420p", "-fps_mode", "passthrough", "-threads", "1", "-f", "rawvideo", "pipe:1")
	return openAVProof(ctx, t.FFmpeg, a)
}

// This readback compares every sample of every decoded frame against a separate
// lossless conversion of the actual intended RGB spool. It tolerates only
// bounded H.264 compression error, not frame mismatch, gross color loss, or a
// distant missing layer averaged into a large frame. Each 16x16 tile on each
// Y, U, V plane has its own bound as well as the entire plane.
func compareCompositeYUV(expected, actual []byte, w, h int) error {
	if w < 1 || h < 1 || w%2 != 0 || h%2 != 0 || len(expected) != w*h*3/2 || len(actual) != len(expected) {
		return directFail("composite readback raster differs")
	}
	offset := 0
	for plane := 0; plane < 3; plane++ {
		pw, ph := w, h
		if plane != 0 {
			pw, ph = w/2, h/2
		}
		total := int64(0)
		for top := 0; top < ph; top += 16 {
			for left := 0; left < pw; left += 16 {
				right, bottom := min(pw, left+16), min(ph, top+16)
				n := int64((right - left) * (bottom - top))
				var errSum int64
				for y := top; y < bottom; y++ {
					row := offset + y*pw
					for x := left; x < right; x++ {
						delta := int(expected[row+x]) - int(actual[row+x])
						if delta < 0 {
							delta = -delta
						}
						errSum += int64(delta)
					}
				}
				if errSum > 12*n {
					return directFail("composite readback differs in a local image tile")
				}
				total += errSum
			}
		}
		if total > 4*int64(pw*ph) {
			return directFail("composite readback mean-plane error exceeds bound")
		}
		offset += pw * ph
	}
	return nil
}
func verifyCompositePixels(ctx context.Context, t DirectTools, ref, out string, p timeline2.Plan, raw bool, progress func(string, int64, int64)) error {
	expect, err := referenceYUV(ctx, t, ref, p)
	if err != nil {
		return err
	}
	defer expect.abort()
	got, err := decodedYUV(ctx, t, out, raw)
	if err != nil {
		return err
	}
	defer got.abort()
	a, b := make([]byte, p.Width*p.Height*3/2), make([]byte, p.Width*p.Height*3/2)
	for f := int64(0); f < p.Frames; f++ {
		if err := ctx.Err(); err != nil {
			return err
		}
		if _, err := io.ReadFull(expect.rd, a); err != nil {
			return directFail("composition reference frame missing")
		}
		if _, err := io.ReadFull(got.rd, b); err != nil {
			return directFail("composite output decoded frame missing")
		}
		if err = compareCompositeYUV(a, b, p.Width, p.Height); err != nil {
			return fmt.Errorf("composition frame %d: %w", f, err)
		}
		if progress != nil && ((f+1)%30 == 0 || f+1 == p.Frames) {
			phase := "verify-composite-presented"
			if raw {
				phase = "verify-composite-stored"
			}
			progress(phase, f+1, p.Frames)
		}
	}
	if err = expect.finish(); err != nil {
		return err
	}
	return got.finish()
}
