package streammedia

import (
	"context"
	"fmt"
	"github.com/geminert6-art/cut/captions/raster"
	"github.com/geminert6-art/cut/captions/stylev2"
	"github.com/geminert6-art/cut/timeline"
	"github.com/geminert6-art/cut/timeline2"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestActualStyledRecovery(t *testing.T) {
	if testing.Short() {
		t.Skip("actual styled codec")
	}
	ff, fp, font := os.Getenv("CUT_TEST_FFMPEG"), os.Getenv("CUT_TEST_FFPROBE"), os.Getenv("CUT_TEST_FONT")
	if ff == "" || fp == "" || font == "" {
		t.Skip("explicit tools and qualified font")
	}
	face, e := os.ReadFile(font)
	if e != nil {
		t.Fatal(e)
	}
	for _, x := range []struct {
		w, h int
		fps  int64
	}{{1280, 720, 240}, {3840, 2160, 30}, {2160, 3840, 30}} {
		t.Run(fmt.Sprintf("%dx%d-%d", x.w, x.h, x.fps), func(t *testing.T) {
			ctx := context.Background()
			tools := DirectTools{ff, fp}
			dir := t.TempDir()
			jobs := filepath.Join(dir, "jobs")
			if e = os.Mkdir(jobs, 0700); e != nil {
				t.Fatal(e)
			}
			rate := timeline2.Time{Numerator: x.fps, Denominator: 1}
			one := timeline2.Time{Numerator: 1, Denominator: 1}
			ft := func(n int64) timeline2.Time {
				v, e := timeline.Frames(n, rate)
				if e != nil {
					t.Fatal(e)
				}
				return v
			}
			assetPath := filepath.Join(dir, "src.mp4")
			c := exec.Command(ff, "-v", "error", "-f", "lavfi", "-i", fmt.Sprintf("testsrc2=size=%dx%d:rate=%d", x.w, x.h, x.fps), "-frames:v", "12", "-vf", "setsar=1", "-c:v", "libx264", "-preset", "ultrafast", "-threads", "2", "-bf", "0", "-pix_fmt", "yuv420p", "-x264-params", "colorprim=bt709:transfer=bt709:colormatrix=bt709:range=tv", "-color_range", "tv", "-color_primaries", "bt709", "-color_trc", "bt709", "-colorspace", "bt709", "-video_track_timescale", fmt.Sprint(x.fps*1000), assetPath)
			if b, e := c.CombinedOutput(); e != nil {
				t.Fatal(e, string(b))
			}
			v, e := DiscoverDirectVideo(ctx, fp, assetPath, 32)
			if e != nil {
				t.Fatal(e)
			}
			sha, i, e := digestOrdinary(ctx, assetPath, 64<<20)
			if e != nil {
				t.Fatal(e)
			}
			clip := func(id int, at, start, end int64) timeline2.Clip {
				return timeline2.Clip{ID: recID(id), AssetID: recID(1), At: ft(at), Start: ft(start), End: ft(end), Speed: one, Enabled: true, Video: &timeline2.VideoEdit{Fit: "contain", OpacityPermille: 1000}}
			}
			doc := timeline2.Document{SchemaMajor: 2, Profile: timeline2.Profile, Output: timeline2.Output{Width: x.w, Height: x.h, FrameRate: rate, SampleRate: 48000, Color: "bt709", BitDepth: 8}, Duration: ft(8), Sources: []timeline2.Source{{AssetID: recID(1), Video: &v}}, Tracks: []timeline2.Track{{ID: recID(10), Kind: "video", Name: "Video", Enabled: true, Clips: []timeline2.Clip{clip(11, 0, 2, 6), clip(12, 4, 3, 7)}}}, Transitions: []timeline2.Transition{}}
			style := stylev2.Style{FontID: "dejavu-sans", FontSizeBps: 300, LineHeightBps: 14000, TextColor: "#ffffffff", Outline: stylev2.Outline{Enabled: true, WidthMilliEm: 60, Color: "#ffaa30ff"}, Shadow: stylev2.Shadow{Enabled: true, OffsetXMilliEm: 40, OffsetYMilliEm: 70, BlurMilliEm: 80, Color: "#000000cc"}, Background: stylev2.Background{Enabled: x.fps != 240, Color: "#081020bb", PaddingXMilliEm: 260, PaddingYMilliEm: 160, RadiusMilliEm: 120}, Position: stylev2.Position{XBps: 5000, YBps: 9000, Anchor: "bottom-center", Align: "center", MaxWidthBps: 9000, Direction: "auto"}, Animation: stylev2.Animation{Keyframes: []stylev2.Keyframe{{Offset: ft(0), OpacityBps: 6000, ScaleBps: 10000, Easing: "linear"}, {Offset: ft(4), OpacityBps: 10000, OffsetXBps: 500, ScaleBps: 10000, Easing: "linear"}}}}
			cue := stylev2.Cue{ID: recID(99), Start: ft(2), End: ft(6), Text: "Café quiet", Style: style}
			spec := &DirectCaptionSpec{Track: stylev2.Track{Version: 2, Cues: []stylev2.Cue{cue}}, Face: raster.Face{ID: "dejavu-sans", Bytes: face, Receipt: stylev2.FontReceipt{SHA256: raster.DejaVuSHA, License: raster.DejaVuLicense, Qualified: true}}, MaxCues: 8, MaxPixelWork: 6_000_000_000}
			o := DirectOptions{JobRoot: jobs, MaxAssetBytes: 64 << 20, MaxSpoolBytes: 64 << 20, MaxOutputBytes: 64 << 20, MaxFrames: 32, MaxClips: 4, MaxDecodedFrames: 1024, Reserve: func(_ context.Context, _ string, n int64) (func(), error) {
				if n != (128<<20)+StyledCaptionScratch {
					t.Fatal("missing styled reservation", n)
				}
				return func() {}, nil
			}, StyledCaptions: spec}
			r, e := RenderDirectVideo(ctx, tools, doc, map[string]DirectAsset{recID(1): {Path: assetPath, SHA256: sha, Bytes: i.Size()}}, o)
			if e != nil {
				t.Fatal(e)
			}
			defer r.Close()
			proof := r.Styled
			if proof == nil || proof.Frames != 8 || proof.ActiveFrames != 4 || proof.VisibleFrames != 4 || proof.StrongChangedPixels < 32 || !validDigest(proof.DecodedRGBA) || !validDigest(proof.ReferenceRGBA) {
				t.Fatal(proof)
			}
			t.Logf("actual styled output: %+v", proof)
		})
	}
}
