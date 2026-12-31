package streammedia

import (
	"context"
	"encoding/json"
	"github.com/geminert6-art/cut/timeline"
	"github.com/geminert6-art/cut/timeline2"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"time"
)

func DiscoverDirectVideo(ctx context.Context, ffprobe, path string, maxFrames int64) (timeline2.Video, error) {
	var z timeline2.Video
	if ctx == nil || !filepath.IsAbs(ffprobe) || !filepath.IsAbs(path) || filepath.Clean(path) != path || maxFrames < 1 || maxFrames > timeline2.MaxFrames {
		return z, directFail("invalid source discovery bounds")
	}
	if e := ctx.Err(); e != nil {
		return z, e
	}
	i, e := os.Lstat(path)
	if e != nil || !i.Mode().IsRegular() || i.Size() < 1 {
		return z, directFail("ordinary authorized snapshot required")
	}
	if e = VerifySingleVideoStream(ctx, ffprobe, path); e != nil {
		return z, e
	}
	a := []string{"-v", "error", "-select_streams", "0", "-count_packets", "-show_entries", "stream=index,codec_type,codec_name,width,height,pix_fmt,sample_aspect_ratio,color_range,color_space,color_transfer,color_primaries,field_order,avg_frame_rate,time_base,start_pts,duration_ts,nb_read_packets:stream_disposition=attached_pic:stream_side_data=side_data_type,rotation", "-of", "json"}
	a = append(a, localMOVArgs(path, false)...)
	c := exec.CommandContext(ctx, ffprobe, a...)
	c.WaitDelay = 2 * time.Second
	capture := limitedCapture{limit: 64 << 10}
	var errs errorCounter
	c.Stdout = &capture
	c.Stderr = &errs
	if e = c.Run(); e != nil || errs.observed {
		return z, directFail("selected stream discovery failed")
	}
	var m selectedMetadata
	if e = json.Unmarshal(capture.Bytes(), &m); e != nil || len(m.Streams) != 1 {
		return z, directFail("one actual video stream required")
	}
	s := m.Streams[0]
	rate, e := timeline.ParseTime(s.Rate)
	if e != nil || rate.Denominator != 1 || (rate.Numerator != 30 && rate.Numerator != 240) {
		return z, directFail("direct import currently requires qualified integer 30 or 240 fps")
	}
	base, e := timeline.ParseTime(s.Base)
	if e != nil {
		return z, directFail("invalid actual time base")
	}
	n, e := strconv.ParseInt(s.Packets, 10, 64)
	if e != nil || n < 1 || n > maxFrames || s.Start == nil || *s.Start != 0 || s.Duration == nil || *s.Duration < 1 {
		return z, directFail("unsupported actual start, count or duration")
	}
	if s.Width < 2 || s.Height < 2 || s.Width > 3840 || s.Height > 3840 || s.Width%2 != 0 || s.Height%2 != 0 || s.Width*s.Height > 3840*2160 {
		return z, directFail("unsupported actual geometry")
	}
	spec := SelectedVideo{Stream: 0, Width: s.Width, Height: s.Height, Clock: Clock{Rate: rate, TimeBase: base, FirstPTS: 0, ExpectedFrames: n}}
	if e = checkSelectedMetadata(capture.Bytes(), spec); e != nil {
		return z, e
	}
	for _, raw := range []bool{false, true} {
		p, e := VerifySelectedFileCFRMode(ctx, ffprobe, path, spec, raw)
		if e != nil || p.Frames != n || p.DurationTicks != *s.Duration {
			return z, directFail("decoded presentation/storage clock differs")
		}
	}
	after, e := os.Lstat(path)
	if e != nil || !sameFile(i, after) {
		return z, directFail("snapshot identity changed during discovery")
	}
	return timeline2.Video{Stream: 0, Codec: "h264", Width: s.Width, Height: s.Height, Rotation: 0, Color: "bt709", BitDepth: 8, PixelAspect: timeline2.Time{Numerator: 1, Denominator: 1}, TimeBase: base, FirstPTSTicks: 0, DurationTicks: *s.Duration, FrameCount: n, Timing: "cfr", FrameRate: &rate}, nil
}
