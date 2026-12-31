package streammedia

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"github.com/geminert6-art/cut/timeline"
	"github.com/geminert6-art/cut/timeline2"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"
)

type VideoNormalizeOptions struct {
	MaxOriginalBytes, MaxNormalizedBytes, MaxFrames, MaxDecodedPixels int64
	// Only set after the user explicitly confirms their untagged material
	// is SDR BT.709, limited-range where the range is untagged. Known
	// incompatible values are rejected regardless of confirmation.
	ConfirmUntaggedSDR709 bool
}

// NormalizedVideo records a canonical, independently requalified derivative.
// Source and derivative hashes identify their exact bytes. YUV hashes bind
// the independent reference and decoded pixels (lossy H264 may differ).
// MaxAbsSampleError is evidence, not the admission gate: each plane and
// each 16x16 tile must also pass the bounded mean absolute error criterion.
type NormalizedVideo struct {
	OriginalSHA256, NormalizedSHA256  string
	Bytes                             int64
	Video                             timeline2.Video
	OriginalCodec, OriginalContainer  string
	SourceFrames                      int64
	OriginalTimeBase                  timeline2.Time
	OriginalStoredStartPTS            int64
	QuantizedContainerClock           bool
	UntaggedSDR709Confirmed           bool
	OriginalRange                     string
	SourceYUVSHA256, DecodedYUVSHA256 string
	ComparedSamples                   int64
	MaxAbsSampleError                 int
}

type normalizeVideoMeta struct {
	Streams []struct {
		Index      *int   `json:"index"`
		Type       string `json:"codec_type"`
		Codec      string `json:"codec_name"`
		Width      int    `json:"width"`
		Height     int    `json:"height"`
		Pixel      string `json:"pix_fmt"`
		SAR        string `json:"sample_aspect_ratio"`
		Range      string `json:"color_range"`
		Space      string `json:"color_space"`
		Transfer   string `json:"color_transfer"`
		Primaries  string `json:"color_primaries"`
		FieldOrder string `json:"field_order"`
		Rate       string `json:"avg_frame_rate"`
		RRate      string `json:"r_frame_rate"`
		TimeBase   string `json:"time_base"`
		Start      *int64 `json:"start_pts"`
		Duration   *int64 `json:"duration_ts"`
		Frames     string `json:"nb_frames"`
		HasBFrames *int   `json:"has_b_frames"`
		Disp       struct {
			Attached *int `json:"attached_pic"`
		} `json:"disposition"`
		Side []json.RawMessage `json:"side_data_list"`
	} `json:"streams"`
	Format struct {
		Name string `json:"format_name"`
	} `json:"format"`
}
type normalizedVideoSource struct {
	Kind, Container, Codec, Range string
	Width, Height                 int
	Rate, Base                    timeline2.Time
	FirstPTS, Frames              int64
	Quantized, Confirmed          bool
}

const normalizedVideoMetaEntries = "stream=index,codec_type,codec_name,width,height,pix_fmt,sample_aspect_ratio,color_range,color_space,color_transfer,color_primaries,field_order,avg_frame_rate,r_frame_rate,time_base,start_pts,duration_ts,nb_frames,has_b_frames:stream_disposition=attached_pic:stream_side_data=side_data_type,rotation:format=format_name"
const normalizedVideoFrameEntries = "frame=stream_index,pts,pkt_dts,best_effort_timestamp,duration,interlaced_frame,width,height,pix_fmt,sample_aspect_ratio,color_range,color_space,color_primaries,color_transfer:frame_side_data=side_data_type"

func normalizationVideoInput(path string, raw bool) ([]string, string, error) {
	f, e := os.Open(path)
	if e != nil {
		return nil, "", e
	}
	defer f.Close()
	var h [16]byte
	if _, e = io.ReadFull(f, h[:]); e != nil {
		return nil, "", directFail("selected video header missing")
	}
	switch {
	case bytes.Equal(h[4:8], []byte("ftyp")):
		return localMOVArgs(path, raw), "mov", nil
	case bytes.Equal(h[:4], []byte{0x1a, 0x45, 0xdf, 0xa3}):
		if raw {
			return nil, "", directFail("raw edit-list mode is MOV only")
		}
		return []string{"-protocol_whitelist", "file,pipe", "-format_whitelist", "matroska,webm", "-f", "matroska", "-i", path}, "matroska", nil
	case bytes.Equal(h[:4], []byte("RIFF")) && bytes.Equal(h[8:12], []byte("AVI ")):
		if raw {
			return nil, "", directFail("raw edit-list mode is MOV only")
		}
		return []string{"-protocol_whitelist", "file,pipe", "-format_whitelist", "avi", "-f", "avi", "-i", path}, "avi", nil
	default:
		return nil, "", directFail("unsupported selected video container")
	}
}
func normalizedCodec(kind, codec string) bool {
	switch kind {
	case "mov":
		return codec == "h264" || codec == "hevc" || codec == "mpeg4"
	case "matroska":
		return codec == "vp9" || codec == "h264" || codec == "hevc" || codec == "av1"
	case "avi":
		return codec == "mpeg4" || codec == "h264"
	}
	return false
}
func normalizedContainer(kind, actual string) bool {
	switch kind {
	case "mov":
		return actual == "mov,mp4,m4a,3gp,3g2,mj2"
	case "matroska":
		return actual == "matroska,webm"
	case "avi":
		return actual == "avi"
	}
	return false
}
func qualifiedVideoPixel(pixel, rangeName string) bool {
	// FFmpeg's legacy full-range 420 alias is only unambiguous when the
	// source explicitly signals full range. Canonical output is limited 420.
	return pixel == "yuv420p" || pixel == "yuvj420p" && rangeName == "pc"
}
func unknownVideoTag(s string) bool { return s == "" || s == "unknown" || s == "unspecified" }
func matchSDRTag(got, want string, allow bool, used *bool) bool {
	if got == want {
		return true
	}
	if allow && unknownVideoTag(got) {
		*used = true
		return true
	}
	return false
}
func (s normalizedVideoSource) tick(index int64) int64 {
	// Every represented tick is exactly nearest on the rational CFR grid.
	// Bounded 4h/240 and denominator <= 1e9 avoid int64 multiplication
	// overflow. The only nonintegral supported container clock is EBML.
	return s.FirstPTS + (index*s.Base.Denominator+s.Rate.Numerator/2)/s.Rate.Numerator
}
func (s normalizedVideoSource) matches(other normalizedVideoSource) bool {
	return s.Kind == other.Kind && s.Container == other.Container && s.Codec == other.Codec && s.Range == other.Range && s.Width == other.Width && s.Height == other.Height && s.Rate == other.Rate && s.Base == other.Base && s.Frames == other.Frames && s.Quantized == other.Quantized
}
func probeNormalizedVideoSource(ctx context.Context, t DirectTools, path string, raw bool, o VideoNormalizeOptions) (normalizedVideoSource, error) {
	var z normalizedVideoSource
	in, kind, e := normalizationVideoInput(path, raw)
	if e != nil {
		return z, e
	}
	p := append([]string{"-v", "error", "-max_alloc", "134217728", "-threads", "2", "-show_entries", normalizedVideoMetaEntries, "-of", "json"}, in...)
	out := limitedCapture{limit: 64 << 10}
	if e = directRun(ctx, t.FFprobe, &out, p); e != nil {
		return z, e
	}
	var inv normalizeVideoMeta
	if e = json.Unmarshal(out.Bytes(), &inv); e != nil || len(inv.Streams) != 1 {
		return z, directFail("normalizer requires one video-only stream; audio, attachments and other streams refused")
	}
	m := inv.Streams[0]
	if m.Index == nil || *m.Index != 0 || m.Type != "video" || m.Disp.Attached == nil || *m.Disp.Attached != 0 || len(m.Side) != 0 || !normalizedCodec(kind, m.Codec) || !normalizedContainer(kind, inv.Format.Name) {
		return z, directFail("selected video stream/codec/container/side metadata unsupported")
	}
	if m.Width < 2 || m.Height < 2 || m.Width > 3840 || m.Height > 3840 || m.Width%2 != 0 || m.Height%2 != 0 || m.Width*m.Height > 3840*2160 || !qualifiedVideoPixel(m.Pixel, m.Range) || m.SAR != "1:1" || (m.FieldOrder != "progressive" && !unknownVideoTag(m.FieldOrder)) {
		return z, directFail("only progressive square-pixel 8-bit 4:2:0 video up to UHD is qualified")
	}
	var confirmed bool
	rangeWant := "tv"
	if m.Range == "pc" {
		rangeWant = "pc"
	}
	if !matchSDRTag(m.Range, rangeWant, o.ConfirmUntaggedSDR709, &confirmed) || !matchSDRTag(m.Space, "bt709", o.ConfirmUntaggedSDR709, &confirmed) || !matchSDRTag(m.Primaries, "bt709", o.ConfirmUntaggedSDR709, &confirmed) || !matchSDRTag(m.Transfer, "bt709", o.ConfirmUntaggedSDR709, &confirmed) {
		return z, directFail("explicit SDR BT.709 metadata required; untagged SDR confirmation never overrides contradictory metadata")
	}
	rate, e := timeline.ParseTime(m.Rate)
	if e != nil || rate.Denominator != 1 || !QualifiedDirectRate(rate.Numerator) {
		return z, directFail("qualified integer nominal source frame rate required")
	}
	report, e := timeline.ParseTime(m.RRate)
	if e != nil || report != rate {
		return z, directFail("ambiguous nominal CFR rate")
	}
	base, e := timeline.ParseTime(m.TimeBase)
	if e != nil || base.Numerator != 1 || base.Denominator < rate.Numerator || base.Denominator > 1_000_000_000 || m.Start == nil || *m.Start < 0 || *m.Start > 1_000_000_000_000_000 || (!raw && *m.Start != 0) {
		return z, directFail("unsupported source origin or media time base")
	}
	quantized := base.Denominator%rate.Numerator != 0
	if quantized && kind != "matroska" {
		return z, directFail("nonintegral non-EBML source clock")
	}
	s := normalizedVideoSource{Kind: kind, Container: inv.Format.Name, Codec: m.Codec, Range: rangeWant, Width: m.Width, Height: m.Height, Rate: rate, Base: base, FirstPTS: *m.Start, Quantized: quantized, Confirmed: confirmed}
	// Reserve conservative total full-raster passes before touching any
	// unbounded output: source metadata/raw+present, encode, independent
	// original reference/raw and two derivative metadata/readback decodes.
	passes := int64(8)
	if kind == "mov" {
		passes = 10
	}
	limit := min(o.MaxFrames, timeline2.MaxDurationSeconds*rate.Numerator, o.MaxDecodedPixels/(int64(m.Width)*int64(m.Height)*passes))
	if limit < 1 {
		return z, directFail("normalization decode-work limit cannot fit a frame")
	}
	var declared int64
	if m.Frames != "" && m.Frames != "N/A" {
		declared, e = strconv.ParseInt(m.Frames, 10, 64)
		if e != nil || declared < 1 || declared > limit {
			return z, directFail("declared video count exceeds normalization bounds")
		}
	}
	if m.Duration != nil && (*m.Duration < 1 || *m.Duration > s.tick(limit)-s.FirstPTS) {
		return z, directFail("declared video duration exceeds normalization bounds")
	}
	args := append([]string{"-v", "error", "-max_alloc", "134217728", "-threads", "2", "-select_streams", "0", "-show_frames", "-show_entries", normalizedVideoFrameEntries, "-of", "compact=p=1:nk=0"}, in...)
	cmd := exec.CommandContext(ctx, t.FFprobe, args...)
	cmd.WaitDelay = 2 * time.Second
	rd, e := cmd.StdoutPipe()
	if e != nil {
		return z, e
	}
	var errOut errorCounter
	cmd.Stderr = &errOut
	if e = cmd.Start(); e != nil {
		return z, directFail("source frame evidence decoder unavailable")
	}
	defer func() {
		if cmd.ProcessState == nil {
			_ = rd.Close()
			_ = cmd.Process.Kill()
			_ = cmd.Wait()
		}
	}()
	if e = readNormalizedFrameEvidence(ctx, rd, &s, limit, o.ConfirmUntaggedSDR709, m.HasBFrames != nil && *m.HasBFrames == 0 && kind == "avi"); e != nil {
		return z, e
	}
	if e = cmd.Wait(); e != nil || errOut.observed {
		return z, directFail("actual source frame evidence failed")
	}
	if declared > 0 && declared != s.Frames {
		return z, directFail("declared and decoded frame counts differ")
	}
	if m.Duration != nil && *m.Duration != s.tick(s.Frames)-s.FirstPTS {
		return z, directFail("declared source duration differs from all-frame grid")
	}
	return s, ctx.Err()
}
func readNormalizedFrameEvidence(ctx context.Context, r io.Reader, s *normalizedVideoSource, limit int64, allow, aviDTS bool) error {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 4096), maxFrameRecord)
	stepLow := s.Base.Denominator / s.Rate.Numerator
	stepHigh := (s.Base.Denominator + s.Rate.Numerator - 1) / s.Rate.Numerator
	for sc.Scan() {
		if e := ctx.Err(); e != nil {
			return e
		}
		if s.Frames >= limit {
			return directFail("decoded video exceeds normalization frame/work limit")
		}
		f := strings.Split(sc.Text(), "|")
		if len(f) < 2 || f[0] != "frame" {
			return directFail("unexpected video frame evidence")
		}
		m := make(map[string]string, 16)
		for _, part := range f[1:] {
			k, v, ok := strings.Cut(part, "=")
			if !ok {
				return directFail("malformed video frame evidence")
			}
			if strings.HasPrefix(k, "side_datum/") {
				// Encoder identification SEI is common. Never ignore
				// display transforms, HDR metadata, Dolby Vision, etc.
				if v != "H.26[45] User Data Unregistered SEI message" {
					return directFail("unsupported decoded frame side metadata")
				}
				continue
			}
			switch k {
			case "stream_index", "pts", "pkt_dts", "best_effort_timestamp", "duration", "width", "height", "pix_fmt", "sample_aspect_ratio", "interlaced_frame", "color_range", "color_space", "color_primaries", "color_transfer":
			default:
				return directFail("unexpected frame evidence field")
			}
			if _, has := m[k]; has {
				return directFail("duplicate frame evidence")
			}
			m[k] = v
		}
		if m["stream_index"] != "0" || m["width"] != strconv.Itoa(s.Width) || m["height"] != strconv.Itoa(s.Height) || !qualifiedVideoPixel(m["pix_fmt"], m["color_range"]) || m["sample_aspect_ratio"] != "1:1" || m["interlaced_frame"] != "0" {
			return directFail("decoded frame geometry/interlace profile differs")
		}
		if !matchSDRTag(m["color_range"], s.Range, allow, &s.Confirmed) || !matchSDRTag(m["color_space"], "bt709", allow, &s.Confirmed) || !matchSDRTag(m["color_primaries"], "bt709", allow, &s.Confirmed) || !matchSDRTag(m["color_transfer"], "bt709", allow, &s.Confirmed) {
			return directFail("decoded frame color contradicts SDR709 selection")
		}
		want := s.tick(s.Frames)
		pts, e := strconv.ParseInt(m["pts"], 10, 64)
		if e != nil && aviDTS && (m["pts"] == "" || m["pts"] == "N/A") {
			pts, e = strconv.ParseInt(m["pkt_dts"], 10, 64)
		}
		best, x := strconv.ParseInt(m["best_effort_timestamp"], 10, 64)
		dur, y := strconv.ParseInt(m["duration"], 10, 64)
		if e != nil || x != nil || y != nil || pts != want || best != want || dur < stepLow || dur > stepHigh {
			return fmt.Errorf("video source frame %d is not exact represented CFR; VFR or timestamp ambiguity", s.Frames)
		}
		s.Frames++
	}
	if e := sc.Err(); e != nil {
		return e
	}
	if s.Frames < 1 {
		return directFail("no actual video frames")
	}
	return ctx.Err()
}

func normalizedVideoFilter(s normalizedVideoSource) string {
	return "scale=in_color_matrix=bt709:out_color_matrix=bt709:in_range=" + s.Range + ":out_range=tv:flags=accurate_rnd,format=yuv420p,setsar=1"
}
func openNormalizationYUV(ctx context.Context, t DirectTools, path string, s normalizedVideoSource, raw bool) (*framePipe, error) {
	in, kind, e := normalizationVideoInput(path, raw)
	if e != nil || kind != s.Kind {
		return nil, directFail("normalization source container changed")
	}
	a := append(directBase(), in...)
	a = append(a, "-map", "0:v:0", "-an", "-sn", "-dn", "-vf", normalizedVideoFilter(s), "-pix_fmt", "yuv420p", "-fps_mode", "passthrough", "-threads", "1", "-f", "rawvideo", "pipe:1")
	return openAVProof(ctx, t.FFmpeg, a)
}
func normalizationYUVHash(ctx context.Context, pipe *framePipe, w, h int, n int64) (string, error) {
	defer pipe.abort()
	hash := sha256.New()
	pix := make([]byte, w*h*3/2)
	for i := int64(0); i < n; i++ {
		if e := ctx.Err(); e != nil {
			return "", e
		}
		if _, e := io.ReadFull(pipe.rd, pix); e != nil {
			return "", directFail("normalization readback frame missing")
		}
		hash.Write(pix)
	}
	if e := pipe.finish(); e != nil {
		return "", e
	}
	return hex.EncodeToString(hash.Sum(nil)), ctx.Err()
}

// NormalizeSelectedVideo owns no existing source or destination. The caller
// supplies an authorized immutable source receipt, trusted absolute tools and
// a fresh private staging path. We publish no-clobber canonical video only if
// both timestamp representations and every independently decoded frame pass.
func NormalizeSelectedVideo(ctx context.Context, t DirectTools, asset DirectAsset, dest string, o VideoNormalizeOptions) (NormalizedVideo, error) {
	var z NormalizedVideo
	if ctx == nil || !filepath.IsAbs(t.FFmpeg) || !filepath.IsAbs(t.FFprobe) || !filepath.IsAbs(dest) || filepath.Clean(dest) != dest || o.MaxOriginalBytes < 1 || o.MaxNormalizedBytes < 1 || o.MaxFrames < 1 || o.MaxFrames > timeline2.MaxFrames || o.MaxDecodedPixels < 1 || o.MaxDecodedPixels > 12*timeline2.MaxFrames*3840*2160 || asset.Bytes < 1 || asset.Bytes > o.MaxOriginalBytes || !validDigest(asset.SHA256) {
		return z, directFail("explicit private video normalization bounds and receipt required")
	}
	if e := ctx.Err(); e != nil {
		return z, e
	}
	if _, e := os.Lstat(dest); !os.IsNotExist(e) {
		return z, directFail("normalized video destination exists")
	}
	parent, e := os.Lstat(filepath.Dir(dest))
	if e != nil || !parent.IsDir() || parent.Mode()&os.ModeSymlink != 0 || (runtime.GOOS != "windows" && parent.Mode().Perm()&0077 != 0) {
		return z, directFail("fresh private normalizer directory required")
	}
	orig, prior, e := digestOrdinary(ctx, asset.Path, o.MaxOriginalBytes)
	if e != nil || orig != asset.SHA256 || prior.Size() != asset.Bytes {
		return z, directFail("selected video original receipt differs")
	}
	src, e := probeNormalizedVideoSource(ctx, t, asset.Path, false, o)
	if e != nil {
		return z, e
	}
	stored := src
	if src.Kind == "mov" {
		stored, e = probeNormalizedVideoSource(ctx, t, asset.Path, true, o)
		if e != nil {
			return z, e
		}
		if !src.matches(stored) {
			return z, directFail("MOV raw and presentation frame inventory differ")
		}
		src.Confirmed = src.Confirmed || stored.Confirmed
	}
	now, e := os.Lstat(filepath.Dir(dest))
	if e != nil || !os.SameFile(parent, now) || !now.IsDir() || now.Mode()&os.ModeSymlink != 0 {
		return z, directFail("video normalization staging identity changed")
	}
	f, e := os.OpenFile(dest, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if e != nil {
		return z, e
	}
	identity, e := f.Stat()
	if e != nil {
		f.Close()
		return z, e
	}
	ok := false
	defer func() {
		_ = f.Close()
		if !ok {
			if at, x := os.Lstat(dest); x == nil && at.Mode().IsRegular() && os.SameFile(at, identity) {
				_ = os.Remove(dest)
			}
		}
	}()
	input, kind, e := normalizationVideoInput(asset.Path, false)
	if e != nil || kind != src.Kind {
		return z, directFail("source video container changed")
	}
	fps := src.Rate.Numerator
	a := append(directBase(), input...)
	// Original PTS and every decoded ordinal were established above.
	// Rewrite only their exact rational grid representation; no fps
	// filter, interpolation, -frames cap, or hidden frame dropping.
	filter := fmt.Sprintf("%s,settb=1/%d,setpts=N*1000", normalizedVideoFilter(src), fps*1000)
	a = append(a, "-map", "0:v:0", "-an", "-sn", "-dn", "-vf", filter, "-fps_mode", "passthrough", "-enc_time_base:v", fmt.Sprintf("1/%d", fps), "-c:v", "libx264", "-preset", "veryfast", "-threads", "2", "-crf", "12", "-bf", "0", "-g", fmt.Sprint(fps*2), "-pix_fmt", "yuv420p", "-color_range", "tv", "-colorspace", "bt709", "-color_primaries", "bt709", "-color_trc", "bt709", "-x264-params", "repeat-headers=1:aud=1:open-gop=0:scenecut=0:colorprim=bt709:transfer=bt709:colormatrix=bt709:range=tv", "-video_track_timescale", fmt.Sprint(fps*1000), "-map_metadata", "-1", "-map_chapters", "-1", "-movflags", "+frag_keyframe+delay_moov+default_base_moof", "-f", "mp4", "pipe:1")
	capOut := &cappedWriter{w: f, left: o.MaxNormalizedBytes}
	if e = directRun(ctx, t.FFmpeg, capOut, a); e != nil {
		return z, e
	}
	if capOut.n < 1 {
		return z, directFail("empty normalized video")
	}
	if e = f.Sync(); e != nil {
		return z, e
	}
	if e = f.Close(); e != nil {
		return z, e
	}
	sum, info, e := digestOrdinary(ctx, dest, o.MaxNormalizedBytes)
	if e != nil || !os.SameFile(identity, info) || info.Size() != capOut.n {
		return z, directFail("normalized video identity differs")
	}
	v, e := DiscoverDirectVideo(ctx, t.FFprobe, dest, src.Frames)
	if e != nil {
		return z, fmt.Errorf("normalized video actual output profile: %w", e)
	}
	if v.FrameCount != src.Frames || v.Width != src.Width || v.Height != src.Height || v.FrameRate == nil || *v.FrameRate != src.Rate || v.FirstPTSTicks != 0 {
		return z, directFail("normalized video ordinal/profile differs")
	}
	// Decode both paths independently from the encode process. Verify all
	// samples of every stored frame via the existing conservative per-plane
	// and per-16x16-tile error gate; no frame hashes of the encoder's own
	// input/output spool are substituted for this fidelity proof.
	sourcePipe, e := openNormalizationYUV(ctx, t, asset.Path, src, false)
	if e != nil {
		return z, e
	}
	defer sourcePipe.abort()
	got, e := decodedYUV(ctx, t, dest, false)
	if e != nil {
		return z, e
	}
	defer got.abort()
	n := src.Width * src.Height * 3 / 2
	x, y := make([]byte, n), make([]byte, n)
	hx, hy := sha256.New(), sha256.New()
	maxErr := 0
	for i := int64(0); i < src.Frames; i++ {
		if e = ctx.Err(); e != nil {
			return z, e
		}
		if _, e = io.ReadFull(sourcePipe.rd, x); e != nil {
			return z, directFail("reference source normalization frame missing")
		}
		if _, e = io.ReadFull(got.rd, y); e != nil {
			return z, directFail("decoded normalized frame missing")
		}
		if e = compareCompositeYUV(x, y, src.Width, src.Height); e != nil {
			return z, fmt.Errorf("normalized frame %d fidelity: %w", i, e)
		}
		for j, b := range x {
			maxErr = max(maxErr, absInt(int(b)-int(y[j])))
		}
		hx.Write(x)
		hy.Write(y)
	}
	if e = sourcePipe.finish(); e != nil {
		return z, e
	}
	if e = got.finish(); e != nil {
		return z, e
	}
	sourceHash, decodedHash := hex.EncodeToString(hx.Sum(nil)), hex.EncodeToString(hy.Sum(nil))
	if src.Kind == "mov" {
		raw, e := openNormalizationYUV(ctx, t, asset.Path, stored, true)
		if e != nil {
			return z, e
		}
		rh, e := normalizationYUVHash(ctx, raw, src.Width, src.Height, src.Frames)
		if e != nil {
			return z, e
		}
		if rh != sourceHash {
			return z, directFail("MOV edit changes original decoded frame pixels or ordinals")
		}
	}
	rawOut, e := decodedYUV(ctx, t, dest, true)
	if e != nil {
		return z, e
	}
	rawHash, e := normalizationYUVHash(ctx, rawOut, src.Width, src.Height, src.Frames)
	if e != nil || rawHash != decodedHash {
		return z, directFail("normalized video raw and presentation pixels differ")
	}
	again, final, e := digestOrdinary(ctx, asset.Path, o.MaxOriginalBytes)
	if e != nil || again != orig || !sameFile(prior, final) {
		return z, directFail("selected video original changed")
	}
	again, final, e = digestOrdinary(ctx, dest, o.MaxNormalizedBytes)
	if e != nil || again != sum || !sameFile(info, final) {
		return z, directFail("normalized video changed during proof")
	}
	now, e = os.Lstat(filepath.Dir(dest))
	if e != nil || !os.SameFile(parent, now) || !now.IsDir() || now.Mode()&os.ModeSymlink != 0 {
		return z, directFail("video normalizer staging changed")
	}
	if e = ctx.Err(); e != nil {
		return z, e
	}
	ok = true
	return NormalizedVideo{OriginalSHA256: orig, NormalizedSHA256: sum, Bytes: info.Size(), Video: v, OriginalCodec: src.Codec, OriginalContainer: src.Container, SourceFrames: src.Frames, OriginalTimeBase: src.Base, OriginalStoredStartPTS: stored.FirstPTS, QuantizedContainerClock: src.Quantized, UntaggedSDR709Confirmed: src.Confirmed, OriginalRange: src.Range, SourceYUVSHA256: sourceHash, DecodedYUVSHA256: decodedHash, ComparedSamples: src.Frames * int64(n), MaxAbsSampleError: maxErr}, nil
}
