package streammedia

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/geminert6-art/cut/colorlut"
	"github.com/geminert6-art/cut/timeline"
	"github.com/geminert6-art/cut/timeline2"
)

const effectsTestCube = "TITLE \"Red Inverse\"\nLUT_1D_SIZE 2\n1 0 0\n0 1 1\n"
const effectsTestSourceFrames = 9
const effectsTestFirst = 2
const effectsTestEnd = 7

func effectsTestDigest(b []byte) string { h := sha256.Sum256(b); return hex.EncodeToString(h[:]) }

func effectsTestTools(t *testing.T) DirectTools {
	t.Helper()
	if testing.Short() {
		t.Skip("explicit actual-media gate")
	}
	ff, fp := os.Getenv("CUT_TEST_FFMPEG"), os.Getenv("CUT_TEST_FFPROBE")
	if ff == "" || fp == "" {
		t.Skip("explicit media tool paths required")
	}
	if !filepath.IsAbs(ff) || !filepath.IsAbs(fp) {
		t.Fatal("absolute fixture tools required")
	}
	return DirectTools{ff, fp}
}
func effectsTestSource(t *testing.T, ctx context.Context, ff string) []byte {
	t.Helper()
	var b bytes.Buffer
	e := directRun(ctx, ff, &cappedWriter{w: &b, left: effectsStreamCap}, []string{"-hide_banner", "-loglevel", "error", "-nostdin", "-f", "lavfi", "-i", "nullsrc=s=1280x720:r=30,geq=lum='32+14*N+12*gte(X,640)':cb=128:cr=128", "-frames:v", "9", "-vf", "setsar=1,format=yuv420p", "-c:v", "libx264", "-qp", "0", "-preset", "ultrafast", "-threads", "2", "-bf", "0", "-pix_fmt", "yuv420p", "-x264-params", "colorprim=bt709:transfer=bt709:colormatrix=bt709:range=tv", "-color_range", "tv", "-color_primaries", "bt709", "-color_trc", "bt709", "-colorspace", "bt709", "-video_track_timescale", "30000", "-movflags", "+frag_keyframe+delay_moov+default_base_moof", "-f", "mp4", "pipe:1"})
	if e != nil || b.Len() == 0 {
		t.Fatal("synthetic media fixture", e)
	}
	return b.Bytes()
}
func effectsTestDoc(t *testing.T, v timeline2.Video) timeline2.Document {
	t.Helper()
	rate := timeline2.Time{Numerator: 30, Denominator: 1}
	ft := func(n int64) timeline2.Time {
		x, e := timeline.Frames(n, rate)
		if e != nil {
			t.Fatal(e)
		}
		return x
	}
	l, e := colorlut.Parse("cube", []byte(effectsTestCube))
	if e != nil {
		t.Fatal(e)
	}
	left, right := timeline2.NeutralMotionPose(), timeline2.NeutralMotionPose()
	left.OffsetXPPM = -125000
	right.OffsetXPPM = 125000
	sid := recID(501)
	return timeline2.Document{SchemaMajor: 2, Profile: timeline2.Profile, Output: timeline2.Output{Width: 1280, Height: 720, FrameRate: rate, SampleRate: 48000, Color: "bt709", BitDepth: 8}, Duration: ft(5), Sources: []timeline2.Source{{AssetID: sid, Video: &v}}, Tracks: []timeline2.Track{{ID: recID(502), Kind: "video", Name: "Motion grade", Enabled: true, Clips: []timeline2.Clip{{ID: recID(503), AssetID: sid, At: ft(0), Start: ft(effectsTestFirst), End: ft(effectsTestEnd), Speed: timeline2.Time{Numerator: 1, Denominator: 1}, Enabled: true, Video: &timeline2.VideoEdit{Fit: "contain", OpacityPermille: 1000, LUT: &timeline2.LUTEdit{SourceSHA256: l.Info().SHA256, TransformSHA256: l.Info().TransformSHA256, Format: "cube", IntensityPermille: 750}, Crop: &timeline2.CropEdit{LeftPPM: 250000, RightPPM: 250000}, Motion: &timeline2.MotionTrack{Keys: []timeline2.MotionKey{{At: ft(0), Curve: "linear", MotionPose: left}, {At: ft(4), Curve: "hold", MotionPose: right}}}}}}}}, Transitions: []timeline2.Transition{}}
}
func effectsTestDesc() timeline2.Video {
	r := timeline2.Time{Numerator: 30, Denominator: 1}
	return timeline2.Video{Stream: 0, Codec: "h264", Width: 1280, Height: 720, Color: "bt709", BitDepth: 8, PixelAspect: timeline2.Time{Numerator: 1, Denominator: 1}, TimeBase: timeline2.Time{Numerator: 1, Denominator: 30000}, DurationTicks: 9000, FrameCount: 9, Timing: "cfr", FrameRate: &r}
}
func TestNativeEffectsContract(t *testing.T) {
	type mut func(*timeline2.Document)
	cases := map[string]mut{
		"unapproved LUT bytes":     func(d *timeline2.Document) { d.Tracks[0].Clips[0].Video.LUT.SourceSHA256 = strings.Repeat("f", 64) },
		"shifted transform digest": func(d *timeline2.Document) { d.Tracks[0].Clips[0].Video.LUT.TransformSHA256 = strings.Repeat("a", 64) },
		"no LUT":                   func(d *timeline2.Document) { d.Tracks[0].Clips[0].Video.LUT = nil },
		"no neutral masquerading":  func(d *timeline2.Document) { d.Tracks[0].Clips[0].Video.LUT.IntensityPermille = 0 },
		"extra track including disabled": func(d *timeline2.Document) {
			d.Tracks = append(d.Tracks, timeline2.Track{Kind: "audio", Enabled: false})
		},
		"hidden clip": func(d *timeline2.Document) { d.Tracks[0].Clips[0].Enabled = false },
		"authored manual color": func(d *timeline2.Document) {
			d.Tracks[0].Clips[0].Video.Color = &timeline2.ColorEdit{ContrastPermille: 1000, SaturationPermille: 1000, BrightnessPermille: 75}
		},
		"opacity":         func(d *timeline2.Document) { d.Tracks[0].Clips[0].Video.OpacityPermille = 500 },
		"motion scale":    func(d *timeline2.Document) { d.Tracks[0].Clips[0].Video.Motion.Keys[0].ScalePermille = 1200 },
		"smooth":          func(d *timeline2.Document) { d.Tracks[0].Clips[0].Video.Motion.Keys[0].Curve = "smooth" },
		"output geometry": func(d *timeline2.Document) { d.Output.Width = 1920; d.Output.Height = 1080 },
		"source duration": func(d *timeline2.Document) {
			d.Sources[0].Video.FrameCount = 121
			d.Sources[0].Video.DurationTicks = 121000
		},
		"non-frame trim": func(d *timeline2.Document) {
			c := &d.Tracks[0].Clips[0]
			c.Start = compositeTime(2001, 30000)
			c.End = compositeTime(7001, 30000)
		},
		"nonzero gap": func(d *timeline2.Document) {
			d.Duration = compositeTime(6, 30)
			d.Tracks[0].Clips[0].At = compositeTime(1, 30)
		},
	}
	d := effectsTestDoc(t, effectsTestDesc())
	a, e := planNativeEffects(d, []byte(effectsTestCube))
	if e != nil {
		t.Fatal(e)
	}
	// The plan and transform table are detached before any process is started.
	d.Tracks[0].Clips[0].Video.LUT.IntensityPermille = 100
	d.Sources[0].Video.Width = 100
	if !validDigest(a.documentHash) || a.edit.IntensityPermille != 750 || a.source.Video.Width != 1280 || a.motionKeys != 2 || !a.hasCrop || a.stream.ReservedBytes != 2*effectsStreamCap {
		t.Fatal("mutable or inaccurate effects plan")
	}
	for name, f := range cases {
		t.Run(name, func(t *testing.T) {
			d := effectsTestDoc(t, effectsTestDesc())
			f(&d)
			if _, e := planNativeEffects(d, []byte(effectsTestCube)); e == nil {
				t.Fatal("unqualified effect accepted")
			}
		})
	}
	for _, data := range [][]byte{nil, []byte(effectsTestCube + "# reauthored\n"), make([]byte, effectsMaxLUTBytes+1)} {
		if _, e := planNativeEffects(effectsTestDoc(t, effectsTestDesc()), data); e == nil {
			t.Fatal("unqualified/incorrect raw table accepted")
		}
	}
	// This is a syntactically valid 3D .cube with correct source and
	// transform pins. The native slice still must reject unsupported tables.
	three := []byte("LUT_3D_SIZE 2\n0 0 0\n1 0 0\n0 1 0\n1 1 0\n0 0 1\n1 0 1\n0 1 1\n1 1 1\n")
	l, e := colorlut.Parse("cube", three)
	if e != nil {
		t.Fatal(e)
	}
	extra := effectsTestDoc(t, effectsTestDesc())
	pin := extra.Tracks[0].Clips[0].Video.LUT
	pin.SourceSHA256 = l.Info().SHA256
	pin.TransformSHA256 = l.Info().TransformSHA256
	if _, e = planNativeEffects(extra, three); e == nil {
		t.Fatal("recognized but unqualified 3D .cube accepted")
	}
	only := effectsTestDoc(t, effectsTestDesc())
	only.Tracks[0].Clips[0].Video.Motion = nil
	only.Tracks[0].Clips[0].Video.Crop = nil
	if a, e = planNativeEffects(only, []byte(effectsTestCube)); e != nil || a.motionKeys != 0 || a.hasCrop {
		t.Fatal("standalone LUT not accepted", e)
	}
}
func effectsIndependentOracle(t *testing.T, ctx context.Context, tools DirectTools, source, out string, animatedCrop bool, intensity int) {
	t.Helper()
	const sz = 1280 * 720 * 3
	frame := make([]byte, sz)
	colors := [effectsTestSourceFrames][2][3]int{}
	get := func(x, k int) int { return int(frame[(360*1280+x)*3+k]) }
	diff := func(a, b int) int {
		if a > b {
			return a - b
		}
		return b - a
	}
	for _, raw := range []bool{false, true} {
		src, e := openFrames(ctx, tools, source, 0, "scale=in_color_matrix=bt709:in_range=tv:out_range=pc,format=rgb24", raw)
		if e != nil {
			t.Fatal(e)
		}
		defer src.abort()
		for n := 0; n < effectsTestSourceFrames; n++ {
			if _, e = io.ReadFull(src.rd, frame); e != nil {
				t.Fatal(e)
			}
			for region, x := range []int{400, 880} {
				// Synthetic luma is legal range; expected per-frame identity is
				// analytic, independent of CUT's compositor and LUT evaluator.
				nominal := ((32+14*n+12*region-16)*255 + 109) / 219
				// swscale may round each RGB channel differently; retain the independently decoded channels.
				for k := 0; k < 3; k++ {
					colors[n][region][k] = get(x, k)
					if diff(get(x, k), nominal) > 5 {
						t.Fatalf("fixture marker raw=%v frame=%d region=%d ch=%d got=%d expected=%d", raw, n, region, k, get(x, k), nominal)
					}
				}
			}
		}
		if e = src.finish(); e != nil {
			t.Fatal(e)
		}
		got, e := openFrames(ctx, tools, out, 0, "scale=in_color_matrix=bt709:in_range=tv:out_range=pc,format=rgb24", raw)
		if e != nil {
			t.Fatal(e)
		}
		defer got.abort()
		for n := 0; n < effectsTestEnd-effectsTestFirst; n++ {
			if _, e = io.ReadFull(got.rd, frame); e != nil {
				t.Fatal(e)
			}
			// Crop 25% from each side at native height, center 640px-wide
			// image. First x=-160, then +80px per displayed frame to +160.
			left, right := 0, 1280
			samples := []int{24, 160, 400, 800, 1000, 1256}
			if animatedCrop {
				left = 160 + 80*n
				right = left + 640
				samples = []int{left - 24, left + 24, left + 280, left + 360, right - 24, right + 24}
			}
			for _, x := range samples {
				wanted := [3]int{}
				if x >= left && x < right {
					region := 0
					if x >= (left+right)/2 {
						region = 1
					}
					g := colors[effectsTestFirst+n][region]
					wanted = [3]int{((1000-intensity)*g[0] + intensity*(255-g[0]) + 500) / 1000, g[1], g[2]}
				}
				for ch, expected := range wanted {
					if diff(get(x, ch), expected) > 5 {
						t.Fatalf("wrong trim/LUT/crop/motion raw=%v frame=%d x=%d ch=%d actual=%d want=%d", raw, n, x, ch, get(x, ch), expected)
					}
				}
			}
		}
		if e = got.finish(); e != nil {
			t.Fatal(e)
		}
	}
}
func TestNativeEffectsCoreActualPipeline(t *testing.T) {
	tools := effectsTestTools(t)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	root := t.TempDir()
	src := filepath.Join(root, "source.mp4")
	srcBytes := effectsTestSource(t, ctx, tools.FFmpeg)
	if e := os.WriteFile(src, srcBytes, 0600); e != nil {
		t.Fatal(e)
	}
	v, e := DiscoverDirectVideo(ctx, tools.FFprobe, src, 9)
	if e != nil {
		t.Fatal(e)
	}
	record := DirectAsset{Path: src, SHA256: effectsTestDigest(srcBytes), Bytes: int64(len(srcBytes))}
	build := func(label string, doc timeline2.Document) (*nativeEffectsStream, string, int) {
		t.Helper()
		plan, e := planNativeEffects(doc, []byte(effectsTestCube))
		if e != nil {
			t.Fatal(e)
		}
		s, e := plan.reference(ctx, tools, record)
		if e != nil {
			t.Fatal(e)
		}
		// Test-only Go files simulate native stage writers. No native
		// Windows filesystem or installation result is implied here.
		var annex, encoded bytes.Buffer
		if e = s.encode(ctx, &annex); e != nil {
			t.Fatal(e)
		}
		spool := filepath.Join(root, label+".h264")
		if e = os.WriteFile(spool, annex.Bytes(), 0600); e != nil {
			t.Fatal(e)
		}
		if e = muxDirect(ctx, tools, spool, &cappedWriter{w: &encoded, left: effectsStreamCap}, 30); e != nil {
			t.Fatal(e)
		}
		out := filepath.Join(root, label+".mp4")
		if e = os.WriteFile(out, encoded.Bytes(), 0600); e != nil {
			t.Fatal(e)
		}
		for _, raw := range []bool{false, true} {
			if e = s.verify(ctx, out, raw); e != nil {
				t.Fatal(e)
			}
		}
		effectsIndependentOracle(t, ctx, tools, src, out, s.plan.hasCrop, s.plan.edit.IntensityPermille)
		return s, out, encoded.Len()
	}
	doc := effectsTestDoc(t, v)
	animated, animPath, animBytes := build("cropped-moving", doc)
	doc.Tracks[0].Clips[0].Video.Motion = nil
	doc.Tracks[0].Clips[0].Video.Crop = nil
	doc.Tracks[0].Clips[0].Video.LUT.IntensityPermille = 1000
	full, wholePath, wholeBytes := build("full-frame", doc)
	if animated.ref.expected == full.ref.expected || animated.plan.documentHash == full.plan.documentHash {
		t.Fatal("different edits did not get different proof")
	}
	if e = animated.verify(ctx, animPath, false); e == nil {
		t.Fatal("duplicate comparison claimed")
	}
	// The alternate output is another verified clip with exactly the same
	// codec, rate, duration and timestamps. A timestamp-only (or SHA-only)
	// verifier cannot distinguish these; require specific pixel rejection.
	for _, tc := range []struct {
		stream *nativeEffectsStream
		other  string
	}{{animated, wholePath}, {full, animPath}} {
		for _, raw := range []bool{false, true} {
			bad := *tc.stream
			bad.verified = [2]bool{}
			if e = bad.verify(ctx, tc.other, raw); e == nil || !strings.Contains(e.Error(), "composite readback") {
				t.Fatalf("did not reject wrong grade/geometry at pixel comparison: %v", e)
			}
		}
	}
	halt, stop := context.WithCancel(ctx)
	stop()
	if _, e = animated.plan.reference(halt, tools, record); !errors.Is(e, context.Canceled) {
		t.Fatal("canceled reference", e)
	}
	t.Logf("Actual portable effects compute only: 2 clips x 5 frames; each has 3 reference passes, 10 full-frame YUV comparisons; 360 independent RGB channel samples and 4 wrong-output pixel rejections. Animated/cropped at 75%%=%d bytes, whole frame at 100%%=%d bytes.", animBytes, wholeBytes)
}
