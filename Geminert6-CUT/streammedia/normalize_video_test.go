package streammedia

import (
	"bytes"
	"context"
	"fmt"
	"github.com/geminert6-art/cut/timeline2"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func normVideoOptions() VideoNormalizeOptions {
	return VideoNormalizeOptions{MaxOriginalBytes: 32 << 20, MaxNormalizedBytes: 32 << 20, MaxFrames: 120, MaxDecodedPixels: 1_000_000_000}
}

func normVideoTools(t *testing.T) DirectTools {
	t.Helper()
	if testing.Short() {
		t.Skip("actual local media normalization tools")
	}
	ff, fp := os.Getenv("CUT_TEST_FFMPEG"), os.Getenv("CUT_TEST_FFPROBE")
	if ff == "" || fp == "" {
		t.Skip("explicit local ffmpeg/ffprobe")
	}
	return DirectTools{ff, fp}
}
func normVideoFixture(t *testing.T, tools DirectTools, extension string, w, h int, rate, frames int, codecArgs ...string) (DirectAsset, string) {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "selected."+extension)
	args := []string{"-v", "error", "-nostdin", "-n", "-f", "lavfi", "-i", fmt.Sprintf("testsrc2=size=%dx%d:rate=%d", w, h, rate), "-frames:v", fmt.Sprint(frames), "-vf", "setsar=1", "-pix_fmt", "yuv420p", "-color_range", "tv", "-colorspace", "bt709", "-color_primaries", "bt709", "-color_trc", "bt709"}
	args = append(args, codecArgs...)
	args = append(args, path)
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, tools.FFmpeg, args...)
	if b, e := cmd.CombinedOutput(); e != nil {
		t.Fatal("fixture encode", e, string(b))
	}
	hash, i, e := digestOrdinary(ctx, path, 32<<20)
	if e != nil {
		t.Fatal(e)
	}
	stage := filepath.Join(dir, "stage")
	if e = os.Mkdir(stage, 0700); e != nil {
		t.Fatal(e)
	}
	return DirectAsset{Path: path, SHA256: hash, Bytes: i.Size()}, filepath.Join(stage, "normalized.mp4")
}
func checkNormalizedVideo(t *testing.T, tools DirectTools, asset DirectAsset, dest string, r NormalizedVideo, w, h int, frames int64, rate int, codec string) {
	t.Helper()
	if r.OriginalSHA256 != asset.SHA256 || r.OriginalCodec != codec || r.SourceFrames != frames || r.Video.FrameCount != frames || r.Video.Width != w || r.Video.Height != h || r.Video.FrameRate == nil || *r.Video.FrameRate != (timeline2.Time{Numerator: int64(rate), Denominator: 1}) || r.ComparedSamples != frames*int64(w*h*3/2) || !validDigest(r.SourceYUVSHA256) || !validDigest(r.DecodedYUVSHA256) {
		t.Fatal("normalized video receipt differs", r)
	}
	hash, i, e := digestOrdinary(context.Background(), dest, 32<<20)
	if e != nil || hash != r.NormalizedSHA256 || i.Size() != r.Bytes {
		t.Fatal("normalized persisted digest differs", e)
	}
	hash, i, e = digestOrdinary(context.Background(), asset.Path, 32<<20)
	if e != nil || hash != asset.SHA256 || i.Size() != asset.Bytes {
		t.Fatal("original mutated")
	}
	// Independent second public qualification of the persisted derivative.
	known, e := DiscoverDirectVideo(context.Background(), tools.FFprobe, dest, frames)
	if e != nil || known.FrameCount != r.Video.FrameCount || known.FrameRate == nil || *known.FrameRate != *r.Video.FrameRate {
		t.Fatal("persisted derivative re-discovery differs", e)
	}
	t.Logf("actual %s/%s %dx%d %dfps, %d frames, %d decoded sample checks, max code delta %d, bytes %d; quantized clock=%v user-confirmed untagged SDR=%v original/derived SHA %s/%s", r.OriginalContainer, codec, w, h, rate, frames, r.ComparedSamples, r.MaxAbsSampleError, r.Bytes, r.QuantizedContainerClock, r.UntaggedSDR709Confirmed, r.OriginalSHA256, r.NormalizedSHA256)
}
func TestActualVideoNormalizeQualifiedFormats(t *testing.T) {
	tools := normVideoTools(t)
	ctx := context.Background()
	cases := []struct {
		name, extension, codec string
		w, h, rate             int
		args                   []string
		confirm                bool
		quant                  bool
	}{
		{"vp9-webm", "webm", "vp9", 320, 180, 30, []string{"-c:v", "libvpx-vp9", "-deadline", "realtime", "-cpu-used", "6", "-threads", "2", "-b:v", "0", "-crf", "20"}, true, true},
		{"vp9-webm-240-portrait", "webm", "vp9", 180, 320, 240, []string{"-c:v", "libvpx-vp9", "-deadline", "realtime", "-cpu-used", "6", "-threads", "2", "-b:v", "0", "-crf", "20"}, true, true},
		{"mpeg4-avi", "avi", "mpeg4", 320, 180, 25, []string{"-c:v", "mpeg4", "-q:v", "2", "-bf", "0", "-threads", "2"}, true, false},
		{"av1-mkv", "mkv", "av1", 320, 180, 30, []string{"-c:v", "libaom-av1", "-cpu-used", "8", "-threads", "2", "-b:v", "0", "-crf", "30"}, true, true},
		{"h264-mkv", "mkv", "h264", 320, 180, 50, []string{"-c:v", "libx264", "-preset", "ultrafast", "-threads", "2", "-bf", "0", "-x264-params", "colorprim=bt709:transfer=bt709:colormatrix=bt709:range=tv"}, false, false},
		{"hevc-mov", "mov", "hevc", 320, 180, 60, []string{"-c:v", "libx265", "-preset", "ultrafast", "-threads", "2", "-x265-params", "pools=none:frame-threads=1:log-level=error:colorprim=bt709:transfer=bt709:colormatrix=bt709:range=limited", "-tag:v", "hvc1", "-video_track_timescale", "60000"}, false, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			args := append([]string(nil), c.args...)
			if c.confirm {
				args = append(args, "-color_primaries", "unknown", "-color_trc", "unknown")
			}
			asset, dest := normVideoFixture(t, tools, c.extension, c.w, c.h, c.rate, 8, args...)
			o := normVideoOptions()
			if c.confirm {
				if r, e := NormalizeSelectedVideo(ctx, tools, asset, dest, o); e == nil || r.Bytes != 0 {
					t.Fatal("untagged source accepted without explicit confirmation")
				}
				if _, e := os.Lstat(dest); !os.IsNotExist(e) {
					t.Fatal("default refusal wrote derivative")
				}
				o.ConfirmUntaggedSDR709 = true
			}
			r, e := NormalizeSelectedVideo(ctx, tools, asset, dest, o)
			if e != nil {
				t.Fatal(e)
			}
			checkNormalizedVideo(t, tools, asset, dest, r, c.w, c.h, 8, c.rate, c.codec)
			if c.name == "hevc-mov" && r.OriginalStoredStartPTS <= 0 {
				t.Fatal("fixture missing raw B-frame presentation offset", r.OriginalStoredStartPTS)
			}
			if c.quant != r.QuantizedContainerClock || c.confirm != r.UntaggedSDR709Confirmed {
				t.Fatal("receipt clock or SDR confirmation differs", r.QuantizedContainerClock, r.UntaggedSDR709Confirmed)
			}
			// No-clobber even on repeated import.
			if _, e = NormalizeSelectedVideo(ctx, tools, asset, dest, o); e == nil {
				t.Fatal("existing derivative replaced")
			}
			hash, _, e := digestOrdinary(ctx, dest, o.MaxNormalizedBytes)
			if e != nil || hash != r.NormalizedSHA256 {
				t.Fatal("second import changed existing derivative", e)
			}
		})
	}
}
func TestNormalizationVideoFrameEvidenceStrictQuantization(t *testing.T) {
	makeFrame := func(pts, dur int64, space string) string {
		return fmt.Sprintf("frame|stream_index=0|pts=%d|pkt_dts=%d|best_effort_timestamp=%d|duration=%d|width=320|height=180|pix_fmt=yuv420p|sample_aspect_ratio=1:1|interlaced_frame=0|color_range=tv|color_space=%s|color_primaries=bt709|color_transfer=bt709\n", pts, pts, pts, dur, space)
	}
	base := normalizedVideoSource{Kind: "matroska", Width: 320, Height: 180, Range: "tv", Rate: timeline2.Time{Numerator: 240, Denominator: 1}, Base: timeline2.Time{Numerator: 1, Denominator: 1000}, Quantized: true}
	var b strings.Builder
	for i := int64(0); i < 240; i++ {
		b.WriteString(makeFrame((i*1000+120)/240, 4, "bt709"))
	}
	s := base
	if e := readNormalizedFrameEvidence(context.Background(), strings.NewReader(b.String()), &s, 240, false, false); e != nil || s.Frames != 240 {
		t.Fatal("exact represented CFR rejected", s.Frames, e)
	}
	for _, data := range []string{
		strings.Replace(b.String(), makeFrame(13, 4, "bt709"), makeFrame(12, 4, "bt709"), 1),
		strings.Replace(b.String(), makeFrame(13, 4, "bt709"), makeFrame(13, 3, "bt709"), 1),
		strings.Replace(b.String(), "color_space=bt709", "color_space=bt2020nc", 1),
		strings.Replace(b.String(), "color_transfer=bt709", "color_transfer=smpte2084", 1),
		strings.Replace(b.String(), "color_transfer=bt709", "color_transfer=bt709|side_datum/custom:side_data_type=Mastering display metadata", 1),
		strings.Replace(b.String(), "interlaced_frame=0", "interlaced_frame=1", 1),
		strings.Replace(b.String(), "pts=0|", "pts=N/A|", 1),
	} {
		s := base
		if e := readNormalizedFrameEvidence(context.Background(), strings.NewReader(data), &s, 240, true, false); e == nil {
			t.Fatal("accepted invalid frame/clock under confirmation")
		}
	}
	// An actually absent metadata field and FFprobe's "unknown" sentinel
	// both require explicit confirmation; arbitrary substitute fields fail.
	missing := strings.ReplaceAll(b.String(), "|color_primaries=bt709", "")
	s = base
	if e := readNormalizedFrameEvidence(context.Background(), strings.NewReader(missing), &s, 240, false, false); e == nil {
		t.Fatal("missing unconfirmed tag accepted")
	}
	s = base
	if e := readNormalizedFrameEvidence(context.Background(), strings.NewReader(missing), &s, 240, true, false); e != nil || !s.Confirmed || s.Frames != 240 {
		t.Fatal("explicit untagged confirmation rejected", e, s.Frames)
	}
	s = base
	if e := readNormalizedFrameEvidence(context.Background(), strings.NewReader(strings.Replace(missing, "|color_transfer=bt709", "|forged_field=bt709", 1)), &s, 240, true, false); e == nil {
		t.Fatal("unknown field accepted")
	}
	s = base
	if e := readNormalizedFrameEvidence(context.Background(), strings.NewReader(b.String()), &s, 239, true, false); e == nil {
		t.Fatal("frame admission bypass")
	}
}

func TestActualVideoNormalizeRefusalCleanupAndCancellation(t *testing.T) {
	tools := normVideoTools(t)
	ctx := context.Background()
	asset, dest := normVideoFixture(t, tools, "mp4", 320, 180, 30, 6, "-c:v", "libx264", "-threads", "2", "-bf", "0", "-x264-params", "colorprim=bt709:transfer=bt709:colormatrix=bt709:range=tv")
	o := normVideoOptions()
	reject := func(a DirectAsset, options VideoNormalizeOptions) {
		t.Helper()
		if r, e := NormalizeSelectedVideo(ctx, tools, a, dest, options); e == nil || r.Bytes != 0 {
			t.Fatal("invalid input accepted")
		}
		if _, e := os.Lstat(dest); !os.IsNotExist(e) {
			t.Fatal("failure left a candidate", e)
		}
	}
	bad := asset
	bad.SHA256 = strings.Repeat("f", 64)
	reject(bad, o)
	bad = asset
	bad.Bytes--
	reject(bad, o)
	short := o
	short.MaxFrames = 5
	reject(asset, short)
	short = o
	short.MaxDecodedPixels = 320 * 180 * 10 * 5
	reject(asset, short)
	short = o
	short.MaxNormalizedBytes = 80
	reject(asset, short)
	cancel, c := context.WithCancel(ctx)
	c()
	if r, e := NormalizeSelectedVideo(cancel, tools, asset, dest, o); e == nil || r.Bytes != 0 {
		t.Fatal("pre-cancel ignored")
	}
	if _, e := os.Lstat(dest); !os.IsNotExist(e) {
		t.Fatal("cancellation left output")
	}
	sentinel := []byte("existing destination")
	if e := os.WriteFile(dest, sentinel, 0600); e != nil {
		t.Fatal(e)
	}
	if _, e := NormalizeSelectedVideo(ctx, tools, asset, dest, o); e == nil {
		t.Fatal("existing output accepted")
	}
	if got, e := os.ReadFile(dest); e != nil || !bytes.Equal(got, sentinel) {
		t.Fatal("existing file overwritten")
	}
	if e := os.Remove(dest); e != nil {
		t.Fatal(e)
	}
	hdr, _ := normVideoFixture(t, tools, "mp4", 320, 180, 30, 6, "-c:v", "libx264", "-threads", "2", "-bf", "0", "-x264-params", "colorprim=bt2020:transfer=smpte2084:colormatrix=bt2020nc:range=tv")
	o.ConfirmUntaggedSDR709 = true
	reject(hdr, o)
	// VP8 is an explicit unsupported profile; the local decoder exposes
	// a contradictory legacy color matrix even with nominal container tags.
	vp8, _ := normVideoFixture(t, tools, "webm", 320, 180, 25, 6, "-c:v", "libvpx", "-deadline", "realtime", "-cpu-used", "6", "-threads", "2", "-b:v", "450k")
	reject(vp8, o)
	// Actual video with another stream, even if user confirms untagged SDR.
	dir := t.TempDir()
	av := filepath.Join(dir, "av.mp4")
	cmd := exec.Command(tools.FFmpeg, "-v", "error", "-n", "-f", "lavfi", "-i", "testsrc2=size=320x180:rate=30", "-f", "lavfi", "-i", "anullsrc=r=48000:cl=stereo", "-t", "0.2", "-vf", "setsar=1", "-c:v", "libx264", "-threads", "2", "-bf", "0", "-x264-params", "colorprim=bt709:transfer=bt709:colormatrix=bt709:range=tv", "-c:a", "aac", av)
	if b, e := cmd.CombinedOutput(); e != nil {
		t.Fatal(e, string(b))
	}
	hash, info, e := digestOrdinary(ctx, av, o.MaxOriginalBytes)
	if e != nil {
		t.Fatal(e)
	}
	reject(DirectAsset{Path: av, SHA256: hash, Bytes: info.Size()}, o)
	hash, _, e = digestOrdinary(ctx, asset.Path, o.MaxOriginalBytes)
	if e != nil || hash != asset.SHA256 {
		t.Fatal("original changed on refusal")
	}
}

// Real irregular timestamped local MP4 with no audio. The exact input
// source proof must fail, rather than normalizing its count onto a fake CFR
// clock even when presentation count and total duration look ordinary.
func TestActualVideoNormalizeVFRAndRotationRefusal(t *testing.T) {
	tools := normVideoTools(t)
	ctx := context.Background()
	asset, dest := normVideoFixture(t, tools, "mp4", 320, 180, 30, 8, "-vf", `setsar=1,settb=1/30000,setpts=N*1000+if(eq(N\,2)\,400\,0)`, "-fps_mode", "passthrough", "-enc_time_base:v", "1/30000", "-c:v", "libx264", "-threads", "2", "-bf", "0", "-x264-params", "colorprim=bt709:transfer=bt709:colormatrix=bt709:range=tv", "-video_track_timescale", "30000")
	cmd := exec.Command(tools.FFprobe, "-v", "error", "-show_entries", "frame=best_effort_timestamp", "-of", "csv=p=0", asset.Path)
	b, e := cmd.Output()
	if e != nil {
		t.Fatal(e)
	}
	if !strings.Contains(string(b), "2400") {
		t.Fatal("actual VFR fixture did not retain irregular PTS", string(b))
	}
	o := normVideoOptions()
	o.ConfirmUntaggedSDR709 = true
	if r, e := NormalizeSelectedVideo(ctx, tools, asset, dest, o); e == nil || r.Bytes != 0 {
		t.Fatal("actual VFR accepted")
	}
	if _, e := os.Lstat(dest); !os.IsNotExist(e) {
		t.Fatal("VFR refusal wrote output")
	}
	good, _ := normVideoFixture(t, tools, "mp4", 320, 180, 30, 8, "-c:v", "libx264", "-threads", "2", "-bf", "0", "-x264-params", "colorprim=bt709:transfer=bt709:colormatrix=bt709:range=tv")
	rot := filepath.Join(t.TempDir(), "rotated.mp4")
	cmd = exec.Command(tools.FFmpeg, "-v", "error", "-n", "-display_rotation:v:0", "90", "-i", good.Path, "-map", "0:v:0", "-c", "copy", rot)
	if out, e := cmd.CombinedOutput(); e != nil {
		t.Fatal("rotate fixture", e, string(out))
	}
	sha, i, e := digestOrdinary(ctx, rot, o.MaxOriginalBytes)
	if e != nil {
		t.Fatal(e)
	}
	if r, e := NormalizeSelectedVideo(ctx, tools, DirectAsset{Path: rot, SHA256: sha, Bytes: i.Size()}, dest, o); e == nil || r.Bytes != 0 {
		t.Fatal("actual rotation matrix accepted")
	}
	if _, e := os.Lstat(dest); !os.IsNotExist(e) {
		t.Fatal("rotation refusal wrote output")
	}
}
func TestActualVideoNormalizeUHD240(t *testing.T) {
	tools := normVideoTools(t)
	for _, wh := range [][2]int{{3840, 2160}, {2160, 3840}} {
		t.Run(fmt.Sprintf("%dx%d", wh[0], wh[1]), func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
			defer cancel()
			asset, dest := normVideoFixture(t, tools, "webm", wh[0], wh[1], 240, 3, "-c:v", "libvpx-vp9", "-deadline", "realtime", "-cpu-used", "8", "-threads", "2", "-tile-columns", "2", "-row-mt", "1", "-b:v", "0", "-crf", "25")
			o := normVideoOptions()
			o.ConfirmUntaggedSDR709 = true
			r, e := NormalizeSelectedVideo(ctx, tools, asset, dest, o)
			if e != nil {
				t.Fatal(e)
			}
			checkNormalizedVideo(t, tools, asset, dest, r, wh[0], wh[1], 3, 240, "vp9")
			if !r.QuantizedContainerClock {
				t.Fatal("expected EBML millisecond quantization")
			}
		})
	}
}

func TestActualVideoNormalizeExplicitFullRange(t *testing.T) {
	tools := normVideoTools(t)
	asset, dest := normVideoFixture(t, tools, "mp4", 320, 180, 30, 8, "-vf", "setsar=1,scale=in_range=tv:out_range=pc", "-c:v", "libx264", "-threads", "2", "-bf", "0", "-color_range", "pc", "-x264-params", "colorprim=bt709:transfer=bt709:colormatrix=bt709:range=pc")
	r, e := NormalizeSelectedVideo(context.Background(), tools, asset, dest, normVideoOptions())
	if e != nil {
		t.Fatal(e)
	}
	checkNormalizedVideo(t, tools, asset, dest, r, 320, 180, 8, 30, "h264")
	if r.OriginalRange != "pc" || r.UntaggedSDR709Confirmed {
		t.Fatal("explicit source range receipt differs", r.OriginalRange, r.UntaggedSDR709Confirmed)
	}
}

// Observe the exclusive candidate's actual creation, then cancel the ongoing
// media work. This exercises cleanup of an owned candidate, not just a
// pre-cancelled function call or a mocked process.
func TestActualVideoNormalizeCancelOwnedCandidate(t *testing.T) {
	tools := normVideoTools(t)
	asset, dest := normVideoFixture(t, tools, "mp4", 320, 180, 30, 24, "-c:v", "libx264", "-threads", "2", "-bf", "0", "-x264-params", "colorprim=bt709:transfer=bt709:colormatrix=bt709:range=tv")
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	observed := make(chan bool, 1)
	go func() {
		tick := time.NewTicker(time.Millisecond)
		defer tick.Stop()
		for {
			select {
			case <-ctx.Done():
				observed <- false
				return
			case <-tick.C:
				if info, e := os.Lstat(dest); e == nil && info.Mode().IsRegular() {
					observed <- true
					cancel()
					return
				}
			}
		}
	}()
	r, e := NormalizeSelectedVideo(ctx, tools, asset, dest, normVideoOptions())
	cancel()
	if !<-observed || e == nil || r.Bytes != 0 {
		t.Fatal("in-flight cancellation after owned candidate creation not established", e, r.Bytes)
	}
	if _, e = os.Lstat(dest); !os.IsNotExist(e) {
		t.Fatal("cancelled candidate not cleaned", e)
	}
	h, info, e := digestOrdinary(context.Background(), asset.Path, normVideoOptions().MaxOriginalBytes)
	if e != nil || h != asset.SHA256 || info.Size() != asset.Bytes {
		t.Fatal("cancelled normalization changed original", e)
	}
}
