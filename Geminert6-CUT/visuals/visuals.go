// Package visuals generates bounded, truthful editor timeline contact sheets and
// waveform envelopes from a private, receipt-verified local media selection.
// FFmpeg/ffprobe are separately installed development tools, never bundled.
package visuals

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"io"
	"math/big"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

const (
	MaxStagedBytes      int64 = 256 << 20
	MaxFrames                 = 18000 // ten minutes; same as direct-import host
	MaxAudioSamples           = MaxFrames*1600 + 48000
	DefaultThumbnails         = 24
	MaxThumbnails             = 48
	DefaultWaveformBins       = 512
	MaxWaveformBins           = 2048
	CellWidth                 = 120
	CellHeight                = 68
	MaxSpriteBytes            = 1 << 20
	MaxGenerationTime         = 45 * time.Second
	VideoFPS                  = 30
	AudioRate                 = 48000
)

type Tools struct{ FFmpeg, FFprobe string }

// Path is a caller-owned immutable staged local file, not a browser-supplied
// path. SHA256 is its already-verified private receipt fingerprint. Callers must
// restrict Path resolution to a selected source in a private workspace.
type Request struct {
	Path, SHA256             string
	Thumbnails, WaveformBins int // zero selects bounded defaults
}

type Cell struct {
	Frame  int `json:"frame"` // source time is exactly Frame/FPS seconds
	X      int `json:"x"`
	Y      int `json:"y"`
	Width  int `json:"width"`
	Height int `json:"height"`
}

type Sprite struct {
	Width  int    `json:"width"`
	Height int    `json:"height"`
	Cells  []Cell `json:"cells"`
}

type Waveform struct {
	SampleRate     int       `json:"sampleRate"`
	Samples        int       `json:"samples"`        // declared presentation samples per channel
	DecodedSamples int       `json:"decodedSamples"` // actual decoded samples, before AAC terminal alignment
	Channels       int       `json:"channels"`
	Bins           int       `json:"bins"`
	Min            [][]int16 `json:"min"`
	Max            [][]int16 `json:"max"`
	// Min[channel][bin] and Max[channel][bin] derived from signed 16-bit PCM;
	// bin j contains [floor(j*Samples/Bins),floor((j+1)*Samples/Bins)).
	// AAC admitted trailing decoded padding is trimmed; a short admitted tail
	// is zero padded, with actual DecodedSamples explicitly reported.
}

type Result struct {
	SHA256   string    `json:"sha256"`
	Frames   int       `json:"frames"`
	FPS      int       `json:"fps"`
	Sprite   Sprite    `json:"sprite"`
	Waveform *Waveform `json:"waveform,omitempty"`
	JPEG     []byte    `json:"-"` // serve separately as authenticated image/jpeg
}

func mediaError(why string) error { return fmt.Errorf("timeline visuals: %s", why) }

func clampCount(value, def, maximum int) (int, error) {
	if value == 0 {
		return def, nil
	}
	if value < 1 || value > maximum {
		return 0, mediaError("request exceeds visual detail limits")
	}
	return value, nil
}
func validSHA(s string) bool {
	if len(s) != 64 || strings.ToLower(s) != s {
		return false
	}
	_, e := hex.DecodeString(s)
	return e == nil
}
func hashStaged(ctx context.Context, path, want string) (os.FileInfo, error) {
	if !filepath.IsAbs(path) || filepath.Clean(path) != path || strings.ContainsRune(path, 0) || !validSHA(want) {
		return nil, mediaError("an absolute staged path and receipt digest are required")
	}
	i, e := os.Lstat(path)
	if e != nil || !i.Mode().IsRegular() || i.Size() < 1 || i.Size() > MaxStagedBytes {
		return nil, mediaError("staged media must be a bounded non-symlink regular file")
	}
	f, e := os.Open(path)
	if e != nil {
		return nil, mediaError("staged media is unavailable")
	}
	defer f.Close()
	opened, e := f.Stat()
	if e != nil || !os.SameFile(i, opened) || opened.Size() != i.Size() {
		return nil, mediaError("staged media identity changed")
	}
	h := sha256.New()
	b := make([]byte, 64*1024)
	var total int64
	for {
		if e := ctx.Err(); e != nil {
			return nil, e
		}
		n, x := f.Read(b)
		total += int64(n)
		if total > i.Size() || total > MaxStagedBytes {
			return nil, mediaError("staged media size changed")
		}
		_, _ = h.Write(b[:n])
		if x == io.EOF {
			break
		}
		if x != nil {
			return nil, mediaError("cannot read staged media")
		}
	}
	after, e := f.Stat()
	if e != nil || !os.SameFile(i, after) || !i.ModTime().Equal(after.ModTime()) || total != i.Size() || after.Size() != i.Size() || hex.EncodeToString(h.Sum(nil)) != want {
		return nil, mediaError("staged media does not match its receipt")
	}
	return i, nil
}

func toolOutput(ctx context.Context, executable string, consume func(io.Reader) error, args ...string) error {
	if !filepath.IsAbs(executable) {
		return mediaError("configure absolute installed media tools")
	}
	if e := ctx.Err(); e != nil {
		return e
	}
	cmd := exec.CommandContext(ctx, executable, args...)
	cmd.Stderr = io.Discard // avoid untrusted decoder text or paths escaping
	cmd.WaitDelay = 2 * time.Second
	pipe, e := cmd.StdoutPipe()
	if e != nil {
		return mediaError("cannot open local decoder pipe")
	}
	if e = cmd.Start(); e != nil {
		return mediaError("cannot start installed media tool")
	}
	readErr := consume(pipe)
	if readErr != nil {
		_ = cmd.Process.Kill()
	} // only our exact subprocess
	waitErr := cmd.Wait()
	if e := ctx.Err(); e != nil {
		return e
	}
	if readErr != nil {
		return readErr
	}
	if waitErr != nil {
		return mediaError("local media decoder failed")
	}
	return nil
}

func capture(ctx context.Context, executable string, maximum int, args ...string) ([]byte, error) {
	var b []byte
	e := toolOutput(ctx, executable, func(r io.Reader) error {
		var e error
		b, e = io.ReadAll(io.LimitReader(r, int64(maximum)+1))
		if e != nil || len(b) > maximum {
			return mediaError("decoder output exceeded its bound")
		}
		return nil
	}, args...)
	if e != nil {
		return nil, e
	}
	return b, nil
}

// The receipt only admits the direct-import MOV/MP4 profile. Force the MOV
// demuxer, explicitly disable external QuickTime references and use local
// file/pipe protocols only; neither arbitrary formats nor network inputs.
func movInput(path string) []string {
	return []string{"-protocol_whitelist", "file,pipe", "-format_whitelist", "mov", "-f", "mov", "-enable_drefs", "0", "-use_absolute_path", "0", "-i", path}
}
func ffbase() []string {
	return []string{"-hide_banner", "-loglevel", "error", "-nostdin", "-max_alloc", "134217728", "-threads", "2", "-filter_threads", "1"}
}

type stream struct {
	Index       int               `json:"index"`
	Type        string            `json:"codec_type"`
	Codec       string            `json:"codec_name"`
	Width       int               `json:"width"`
	Height      int               `json:"height"`
	Channels    int               `json:"channels"`
	Rate        string            `json:"avg_frame_rate"`
	NominalRate string            `json:"r_frame_rate"`
	SampleRate  string            `json:"sample_rate"`
	TimeBase    string            `json:"time_base"`
	StartPTS    *int64            `json:"start_pts"`
	DurationTS  *int64            `json:"duration_ts"`
	Frames      string            `json:"nb_frames"`
	Color       string            `json:"color_space"`
	Primaries   string            `json:"color_primaries"`
	Transfer    string            `json:"color_transfer"`
	Aspect      string            `json:"sample_aspect_ratio"`
	Pixel       string            `json:"pix_fmt"`
	FieldOrder  string            `json:"field_order"`
	SideData    []json.RawMessage `json:"side_data_list"`
	Disposition struct {
		AttachedPic int `json:"attached_pic"`
	} `json:"disposition"`
}

func timeBase(s string) (int64, int64, bool) {
	a, b, ok := strings.Cut(s, "/")
	if !ok {
		return 0, 0, false
	}
	n, e := strconv.ParseInt(a, 10, 64)
	d, f := strconv.ParseInt(b, 10, 64)
	return n, d, e == nil && f == nil && n > 0 && n <= 1_000_000 && d > 0 && d <= 1_000_000_000
}
func validVideo(v stream) (int, error) {
	if v.Index != 0 || v.Type != "video" || v.Codec != "h264" || v.Width < 2 || v.Height < 2 ||
		v.Width > 1920 || v.Height > 1920 || v.Width%2 != 0 || v.Height%2 != 0 || v.Width*v.Height > 1920*1080 ||
		v.Rate != "30/1" || v.NominalRate != "30/1" || v.Aspect != "1:1" || v.Pixel != "yuv420p" ||
		v.Color != "bt709" || v.Primaries != "bt709" || v.Transfer != "bt709" ||
		(v.FieldOrder != "progressive" && v.FieldOrder != "unknown") || len(v.SideData) != 0 || v.Disposition.AttachedPic != 0 ||
		v.StartPTS == nil || *v.StartPTS != 0 || v.DurationTS == nil || *v.DurationTS < 1 {
		return 0, mediaError("selected video is outside the verified 30 fps SDR direct profile")
	}
	n, d, ok := timeBase(v.TimeBase)
	if !ok || d%(n*VideoFPS) != 0 {
		return 0, mediaError("video presentation clock is unsupported")
	}
	step := d / (n * VideoFPS)
	if step < 1 || *v.DurationTS%step != 0 {
		return 0, mediaError("video presentation duration is invalid")
	}
	frames := *v.DurationTS / step
	if frames < 1 || frames > MaxFrames {
		return 0, mediaError("video exceeds the direct-profile frame budget")
	}
	if v.Frames != "" && v.Frames != "N/A" && v.Frames != strconv.FormatInt(frames, 10) {
		return 0, mediaError("video metadata frame count does not match duration")
	}
	return int(frames), nil
}
func validAudio(a stream) (samples, channels, tolerance int, err error) {
	if a.Index != 1 || a.Type != "audio" || (a.Codec != "aac" && a.Codec != "pcm_s16le") || a.SampleRate != "48000" ||
		(a.Channels != 1 && a.Channels != 2) || a.StartPTS == nil || *a.StartPTS != 0 || a.DurationTS == nil || *a.DurationTS < 1 {
		return 0, 0, 0, mediaError("selected audio is outside the verified 48 kHz direct profile")
	}
	n, d, ok := timeBase(a.TimeBase)
	if !ok {
		return 0, 0, 0, mediaError("audio presentation clock is unsupported")
	}
	q := new(big.Int).Mul(big.NewInt(*a.DurationTS), big.NewInt(n*AudioRate))
	rem := new(big.Int)
	q.QuoRem(q, big.NewInt(d), rem)
	if !q.IsInt64() || rem.Sign() != 0 || q.Sign() < 1 || q.Int64() > MaxAudioSamples {
		return 0, 0, 0, mediaError("audio duration exceeds the sample budget or grid")
	}
	if a.Codec == "aac" {
		tolerance = 1024
	}
	return int(q.Int64()), a.Channels, tolerance, nil
}
func inspect(ctx context.Context, t Tools, path string) (frames, samples, channels, tolerance int, e error) {
	args := []string{"-v", "error", "-max_alloc", "134217728", "-show_streams", "-of", "json"}
	args = append(args, movInput(path)...)
	b, err := capture(ctx, t.FFprobe, 128<<10, args...)
	if err != nil {
		return 0, 0, 0, 0, err
	}
	var metadata struct {
		Streams []stream `json:"streams"`
	}
	if json.Unmarshal(b, &metadata) != nil || len(metadata.Streams) < 1 || len(metadata.Streams) > 2 {
		return 0, 0, 0, 0, mediaError("one selected video and optional selected audio are required")
	}
	frames, e = validVideo(metadata.Streams[0])
	if e != nil {
		return
	}
	if len(metadata.Streams) == 2 {
		samples, channels, tolerance, e = validAudio(metadata.Streams[1])
	}
	return
}

func sampleFrames(frames, count int) []int {
	count = min(frames, count)
	a := make([]int, count)
	if count == 1 {
		a[0] = (frames - 1) / 2
		return a
	}
	for i := range a {
		a[i] = i * (frames - 1) / (count - 1)
	}
	return a
}
func secondsMicros(us int64) string { return fmt.Sprintf("%d.%06d", us/1_000_000, us%1_000_000) }

func decodeCells(ctx context.Context, t Tools, path string, targets []int) ([]byte, error) {
	// A seek just before the first requested grid point, not a rounded seek
	// at it. The exact presentation PTS filter then refuses the wrong frame.
	startUS := max(int64(0), int64(targets[0])*1_000_000/VideoFPS-1)
	spanUS := int64(targets[len(targets)-1]-targets[0])*1_000_000/VideoFPS + 2_000_000
	args := ffbase()
	args = append(args, "-copyts", "-ss", secondsMicros(startUS), "-t", secondsMicros(spanUS), "-noautorotate")
	args = append(args, movInput(path)...)
	var selection []string
	for _, f := range targets {
		selection = append(selection, fmt.Sprintf("eq(pts\\,%d)", f*1000))
	}
	filter := fmt.Sprintf("settb=1/30000,select=%s,scale=%d:%d:force_original_aspect_ratio=decrease:force_divisible_by=2:in_color_matrix=bt709:flags=bilinear,pad=%d:%d:(ow-iw)/2:(oh-ih)/2:color=0x101419,setsar=1,format=rgb24", strings.Join(selection, "+"), CellWidth, CellHeight, CellWidth, CellHeight)
	args = append(args, "-map", "0:v:0", "-vf", filter, "-frames:v", strconv.Itoa(len(targets)), "-fps_mode", "passthrough", "-an", "-sn", "-dn", "-c:v", "rawvideo", "-threads", "1", "-pix_fmt", "rgb24", "-f", "rawvideo", "pipe:1")
	expected := len(targets) * CellWidth * CellHeight * 3
	b, e := capture(ctx, t.FFmpeg, expected, args...)
	if e != nil {
		return nil, e
	}
	if len(b) != expected {
		return nil, mediaError("could not decode every requested exact presentation frame")
	}
	return b, nil
}
func makeSprite(ctx context.Context, t Tools, path string, targets []int) (Sprite, []byte, error) {
	var s Sprite
	if len(targets) < 1 || len(targets) > MaxThumbnails {
		return s, nil, mediaError("thumbnail count is invalid")
	}
	columns := min(len(targets), 8)
	rows := (len(targets) + columns - 1) / columns
	s = Sprite{Width: columns * CellWidth, Height: rows * CellHeight, Cells: make([]Cell, len(targets))}
	im := image.NewRGBA(image.Rect(0, 0, s.Width, s.Height))
	draw.Draw(im, im.Bounds(), &image.Uniform{C: color.RGBA{R: 16, G: 20, B: 25, A: 255}}, image.Point{}, draw.Src)
	const rawCell = CellWidth * CellHeight * 3
	for first := 0; first < len(targets); {
		// Decode nearby frames in a single bounded group. For wide gaps use
		// separate keyframe seeks rather than decoding many unused minutes.
		end := first + 1
		for end < len(targets) && targets[end]-targets[end-1] <= 90 && targets[end]-targets[first] <= 900 {
			end++
		}
		raw, e := decodeCells(ctx, t, path, targets[first:end])
		if e != nil {
			return Sprite{}, nil, e
		}
		for i := first; i < end; i++ {
			cell := Cell{Frame: targets[i], X: (i % columns) * CellWidth, Y: (i / columns) * CellHeight, Width: CellWidth, Height: CellHeight}
			s.Cells[i] = cell
			rgb := raw[(i-first)*rawCell : (i-first+1)*rawCell]
			for y := 0; y < CellHeight; y++ {
				dst := im.Pix[(cell.Y+y)*im.Stride+cell.X*4:]
				src := rgb[y*CellWidth*3:]
				for x := 0; x < CellWidth; x++ {
					copy(dst[x*4:x*4+3], src[x*3:x*3+3])
					dst[x*4+3] = 255
				}
			}
		}
		first = end
	}
	var jpegBytes bytes.Buffer
	if e := jpeg.Encode(&jpegBytes, im, &jpeg.Options{Quality: 82}); e != nil || jpegBytes.Len() < 1 || jpegBytes.Len() > MaxSpriteBytes {
		return Sprite{}, nil, mediaError("contact sheet exceeds JPEG budget or encoding failed")
	}
	return s, jpegBytes.Bytes(), nil
}

// Generate does no writes and returns no partial visual result on failure.
// The caller controls caching and aggregate concurrency. Every invocation has
// a context deadline, independently verifies the staged digest before/after
// tool work, and uses bounded image memory and streaming audio accumulation.
func Generate(ctx context.Context, t Tools, q Request) (Result, error) {
	if ctx == nil {
		return Result{}, mediaError("a cancellation context is required")
	}
	thumbs, e := clampCount(q.Thumbnails, DefaultThumbnails, MaxThumbnails)
	if e != nil {
		return Result{}, e
	}
	bins, e := clampCount(q.WaveformBins, DefaultWaveformBins, MaxWaveformBins)
	if e != nil {
		return Result{}, e
	}
	if !filepath.IsAbs(t.FFmpeg) || !filepath.IsAbs(t.FFprobe) {
		return Result{}, mediaError("configure absolute installed FFmpeg and ffprobe paths")
	}
	ctx, cancel := context.WithTimeout(ctx, MaxGenerationTime)
	defer cancel()
	initial, e := hashStaged(ctx, q.Path, q.SHA256)
	if e != nil {
		return Result{}, e
	}
	frames, samples, channels, tolerance, e := inspect(ctx, t, q.Path)
	if e != nil {
		return Result{}, e
	}
	sprite, jpegBytes, e := makeSprite(ctx, t, q.Path, sampleFrames(frames, thumbs))
	if e != nil {
		return Result{}, e
	}
	var wave *Waveform
	if channels > 0 {
		wave, e = decodeWaveform(ctx, t, q.Path, samples, channels, bins, tolerance)
		if e != nil {
			return Result{}, e
		}
	}
	after, e := hashStaged(ctx, q.Path, q.SHA256)
	if e != nil {
		return Result{}, e
	}
	if !os.SameFile(initial, after) || initial.Size() != after.Size() || !initial.ModTime().Equal(after.ModTime()) {
		return Result{}, mediaError("staged media changed during visualization")
	}
	if e := ctx.Err(); e != nil {
		return Result{}, e
	}
	return Result{SHA256: q.SHA256, Frames: frames, FPS: VideoFPS, Sprite: sprite, Waveform: wave, JPEG: jpegBytes}, nil
}
