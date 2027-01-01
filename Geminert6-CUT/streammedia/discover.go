package streammedia

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"github.com/geminert6-art/cut/timeline"
	"github.com/geminert6-art/cut/timeline2"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"time"
)

func DiscoverDirectVideo(ctx context.Context, ffprobe, path string, maxFrames int64) (timeline2.Video, error) {
	return discoverDirectVideo(ctx, ffprobe, path, maxFrames, false)
}

// First ordinary MP4 file-type atom; content and decoded clocks are verified separately.
func trimMP4Header(r io.ReaderAt, size int64) bool {
	var b [16]byte
	if r == nil || size < 16 || size > 4<<20 {
		return false
	}
	if n, e := r.ReadAt(b[:], 0); e != nil || n != len(b) {
		return false
	}
	n := int64(binary.BigEndian.Uint32(b[:4]))
	if string(b[4:8]) != "ftyp" || n < 16 || n > 4096 || n > size || n%4 != 0 {
		return false
	}
	switch string(b[8:12]) {
	case "isom", "iso2", "iso3", "iso4", "iso5", "iso6", "mp41", "mp42", "avc1", "dash", "M4V ":
		return true
	}
	return false
}

// DiscoverWindowsTrimVideo refuses outside container, geometry and rate before
// expensive decoded-clock checks. Generic direct import keeps its existing rules.
func DiscoverWindowsTrimVideo(ctx context.Context, ffprobe, path string) (timeline2.Video, error) {
	// The Windows importer holds the staged private original against writes
	// and deletion for this call. Reject QuickTime and unrelated MOV-family
	// containers; an extension/MIME declaration is not proof of MP4.
	var z timeline2.Video
	if ctx == nil || ctx.Err() != nil || !filepath.IsAbs(path) || filepath.Clean(path) != path {
		return z, directFail("ordinary selected MP4 required")
	}
	f, e := os.Open(path)
	if e != nil {
		return z, e
	}
	i, e := f.Stat()
	ok := e == nil && i.Mode().IsRegular() && trimMP4Header(f, i.Size())
	f.Close()
	if !ok {
		return z, directFail("recognized MP4 file-type box and size required")
	}
	return discoverDirectVideo(ctx, ffprobe, path, timeline2.PilotSourceFrames, true)
}
func discoverDirectVideo(ctx context.Context, ffprobe, path string, maxFrames int64, trimOnly bool) (timeline2.Video, error) {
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
	if e != nil || rate.Denominator != 1 || !QualifiedDirectRate(rate.Numerator) {
		return z, directFail("direct import requires qualified integer CFR rate")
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
	if trimOnly && (s.Width != 1280 || s.Height != 720 || rate.Numerator != 30 || rate.Denominator != 1) {
		return z, directFail("trim pilot requires 1280x720 at 30 fps")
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
