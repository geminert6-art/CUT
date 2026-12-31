package streammedia

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"github.com/geminert6-art/cut/timeline"
	"io"
	"math"
	"math/big"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

const maxFrameRecord = 64 << 10
const maxQualifiedFrames int64 = 4 * 60 * 60 * 240

type Clock struct {
	Rate                     timeline.Time
	TimeBase                 timeline.Time
	FirstPTS, ExpectedFrames int64
}
type ClockEvidence struct{ Frames, FirstPTS, LastPTS, Step, DurationTicks int64 }

func (c Clock) step() (int64, error) {
	if !c.Rate.Valid() || !c.TimeBase.Valid() || c.Rate.Numerator <= 0 || c.TimeBase.Numerator <= 0 || c.Rate.Cmp(timeline.Time{Numerator: 1, Denominator: 1}) < 0 || c.Rate.Cmp(timeline.Time{Numerator: 240, Denominator: 1}) > 0 || c.TimeBase.Cmp(timeline.Time{Numerator: 1, Denominator: 1}) > 0 || c.FirstPTS < 0 || c.ExpectedFrames < 1 || c.ExpectedFrames > maxQualifiedFrames {
		return 0, errors.New("stream media: invalid declared clock")
	}
	r := new(big.Rat).Inv(new(big.Rat).Mul(c.Rate.Rat(), c.TimeBase.Rat()))
	if !r.IsInt() || !r.Num().IsInt64() || r.Num().Sign() <= 0 {
		return 0, errors.New("stream media: nonintegral or overflowing frame grid")
	}
	s := r.Num().Int64()
	if c.ExpectedFrames > math.MaxInt64/s || (c.ExpectedFrames-1)*s > math.MaxInt64-c.FirstPTS {
		return 0, errors.New("stream media: clock overflow")
	}
	return s, nil
}
func VerifyCompactCFR(ctx context.Context, r io.Reader, c Clock) (ClockEvidence, error) {
	return verifyCompact(ctx, r, c, -1, nil)
}
func verifyCompact(ctx context.Context, r io.Reader, c Clock, stream int, v *SelectedVideo) (ClockEvidence, error) {
	step, e := c.step()
	if e != nil {
		return ClockEvidence{}, e
	}
	if ctx == nil || r == nil {
		return ClockEvidence{}, errors.New("stream media: missing context/reader")
	}
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 4096), maxFrameRecord)
	var n int64
	for sc.Scan() {
		if e = ctx.Err(); e != nil {
			return ClockEvidence{}, e
		}
		if n >= c.ExpectedFrames {
			return ClockEvidence{}, errors.New("stream media: extra decoded frame")
		}
		f := strings.Split(sc.Text(), "|")
		if len(f) < 3 || f[0] != "frame" {
			return ClockEvidence{}, errors.New("stream media: invalid frame record")
		}
		m := map[string]string{}
		for _, x := range f[1:] {
			k, z, ok := strings.Cut(x, "=")
			if !ok {
				return ClockEvidence{}, errors.New("invalid evidence field")
			}
			if strings.HasPrefix(k, "side_datum/") {
				continue
			}
			if _, dup := m[k]; dup {
				return ClockEvidence{}, errors.New("duplicate frame evidence")
			}
			m[k] = z
		}
		pts, e := strconv.ParseInt(m["best_effort_timestamp"], 10, 64)
		if e != nil || pts != c.FirstPTS+n*step || m["interlaced_frame"] != "0" {
			return ClockEvidence{}, fmt.Errorf("frame %d clock/interlace differs", n)
		}
		if v == nil {
			if len(m) != 2 {
				return ClockEvidence{}, errors.New("unexpected decoder field")
			}
		} else {
			if len(m) != 12 || m["stream_index"] != strconv.Itoa(stream) || m["duration"] != strconv.FormatInt(step, 10) || m["width"] != strconv.Itoa(v.Width) || m["height"] != strconv.Itoa(v.Height) || m["pix_fmt"] != "yuv420p" || m["sample_aspect_ratio"] != "1:1" || m["color_range"] != "tv" || m["color_space"] != "bt709" || m["color_primaries"] != "bt709" || m["color_transfer"] != "bt709" {
				return ClockEvidence{}, errors.New("selected frame profile differs")
			}
		}
		n++
	}
	if e = sc.Err(); e != nil {
		return ClockEvidence{}, e
	}
	if e = ctx.Err(); e != nil {
		return ClockEvidence{}, e
	}
	if n != c.ExpectedFrames {
		return ClockEvidence{}, errors.New("missing decoded frames")
	}
	return ClockEvidence{n, c.FirstPTS, c.FirstPTS + (n-1)*step, step, n * step}, nil
}

type errorCounter struct{ observed bool }

func (w *errorCounter) Write(p []byte) (int, error) {
	if len(p) > 0 {
		w.observed = true
	}
	return len(p), nil
}
func VerifyFileCFR(ctx context.Context, ffprobe, file string, raw bool, c Clock) (ClockEvidence, error) {
	if ctx == nil || !filepath.IsAbs(ffprobe) || !filepath.IsAbs(file) {
		return ClockEvidence{}, errors.New("invalid trusted source")
	}
	if _, e := c.step(); e != nil {
		return ClockEvidence{}, e
	}
	a := []string{"-v", "error", "-select_streams", "v:0", "-show_frames", "-show_entries", "frame=best_effort_timestamp,interlaced_frame", "-of", "compact=p=1:nk=0"}
	a = append(a, localMOVArgs(file, raw)...)
	cmd := exec.CommandContext(ctx, ffprobe, a...)
	cmd.WaitDelay = 2 * time.Second
	pipe, e := cmd.StdoutPipe()
	if e != nil {
		return ClockEvidence{}, e
	}
	var errs errorCounter
	cmd.Stderr = &errs
	if e = cmd.Start(); e != nil {
		return ClockEvidence{}, e
	}
	p, e := VerifyCompactCFR(ctx, pipe, c)
	if e != nil {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		return ClockEvidence{}, e
	}
	if e = cmd.Wait(); e != nil || errs.observed {
		return ClockEvidence{}, errors.New("actual decoder failed")
	}
	return p, nil
}
