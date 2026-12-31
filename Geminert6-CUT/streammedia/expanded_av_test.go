package streammedia

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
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

func TestExpandedExactAV(t *testing.T) {
	if testing.Short() {
		t.Skip("actual renderer")
	}
	ff, fp := os.Getenv("CUT_TEST_FFMPEG"), os.Getenv("CUT_TEST_FFPROBE")
	if ff == "" || fp == "" {
		t.Skip("explicit tools")
	}
	for _, x := range []struct {
		w, h int
		fps  int64
	}{{1280, 720, 24}, {1280, 720, 25}, {1280, 720, 30}, {1280, 720, 48}, {1280, 720, 50}, {1280, 720, 60}, {1280, 720, 100}, {1280, 720, 120}, {3840, 2160, 240}, {2160, 3840, 240}} {
		t.Run(fmt.Sprintf("%dx%d-%d", x.w, x.h, x.fps), func(t *testing.T) {
			ctx := context.Background()
			tools := DirectTools{ff, fp}
			dir := t.TempDir()
			jobs := filepath.Join(dir, "jobs")
			if e := os.Mkdir(jobs, 0700); e != nil {
				t.Fatal(e)
			}
			rate := timeline2.Time{Numerator: x.fps, Denominator: 1}
			zero := timeline2.Time{Numerator: 0, Denominator: 1}
			one := timeline2.Time{Numerator: 1, Denominator: 1}
			dur, e := timeline.Frames(6, rate)
			if e != nil {
				t.Fatal(e)
			}
			samples := 6 * 48000 / x.fps
			vp := filepath.Join(dir, "source.mp4")
			ap := filepath.Join(dir, "source.mov")
			c := exec.Command(ff, "-v", "error", "-f", "lavfi", "-i", fmt.Sprintf("testsrc2=size=%dx%d:rate=%d", x.w, x.h, x.fps), "-frames:v", "6", "-vf", "setsar=1", "-c:v", "libx264", "-preset", "ultrafast", "-threads", "2", "-bf", "0", "-pix_fmt", "yuv420p", "-x264-params", "colorprim=bt709:transfer=bt709:colormatrix=bt709:range=tv", "-color_range", "tv", "-color_primaries", "bt709", "-color_trc", "bt709", "-colorspace", "bt709", "-video_track_timescale", fmt.Sprint(x.fps*1000), vp)
			if b, e := c.CombinedOutput(); e != nil {
				t.Fatal(e, string(b))
			}
			v, e := DiscoverDirectVideo(ctx, fp, vp, 32)
			if e != nil {
				t.Fatal(e)
			}
			tone := recoveryTone(int(samples), 997, 9000)
			container := "mov"
			if x.fps == 60 {
				container = "wav"
			}
			c = exec.Command(ff, "-v", "error", "-f", "s16le", "-ar", "48000", "-ac", "2", "-channel_layout", "stereo", "-i", "pipe:0", "-c:a", "pcm_s16le", "-f", container, ap)
			c.Stdin = bytes.NewReader(tone)
			if b, e := c.CombinedOutput(); e != nil {
				t.Fatal(e, string(b))
			}
			records := map[string]DirectAsset{}
			for i, p := range []string{vp, ap} {
				h, n, e := digestOrdinary(ctx, p, 128<<20)
				if e != nil {
					t.Fatal(e)
				}
				records[recID(i+1)] = DirectAsset{Path: p, SHA256: h, Bytes: n.Size()}
			}
			a := timeline2.Audio{Stream: 0, Codec: "pcm_s16le", Channels: 2, SampleRate: 48000, StartOffset: zero, DurationSamples: samples}
			doc := timeline2.Document{SchemaMajor: 2, Profile: timeline2.Profile, Output: timeline2.Output{Width: x.w, Height: x.h, FrameRate: rate, SampleRate: 48000, Color: "bt709", BitDepth: 8}, Duration: dur, Sources: []timeline2.Source{{AssetID: recID(1), Video: &v}, {AssetID: recID(2), Audio: &a}}, Tracks: []timeline2.Track{{ID: recID(10), Kind: "video", Name: "Video", Enabled: true, Clips: []timeline2.Clip{{ID: recID(11), AssetID: recID(1), At: zero, Start: zero, End: dur, Speed: one, Enabled: true, Video: &timeline2.VideoEdit{Fit: "contain", OpacityPermille: 1000}}}}, {ID: recID(20), Kind: "audio", Name: "Audio", Enabled: true, Clips: []timeline2.Clip{{ID: recID(21), AssetID: recID(2), At: zero, Start: zero, End: dur, Speed: one, Enabled: true, Audio: &timeline2.AudioEdit{RateMode: "none", FadeIn: zero, FadeOut: zero}}}}}, Transitions: []timeline2.Transition{}}
			o := DirectAVOptions{DirectOptions: DirectOptions{JobRoot: jobs, MaxAssetBytes: 128 << 20, MaxSpoolBytes: 128 << 20, MaxOutputBytes: 128 << 20, MaxFrames: 32, MaxClips: 4, MaxDecodedFrames: 1000, Reserve: func(context.Context, string, int64) (func(), error) { return func() {}, nil }, OnOrphan: func(*DirectResult) { t.Error("orphan") }}, MaxPCMSpoolBytes: 2 << 20, MaxPCMDecodeSamples: 1000000, MuxReserveBytes: MinAVMuxReserve}
			styled := os.Getenv("CUT_TEST_STYLED_AV") == "1" && x.fps == 240
			if styled {
				start, _ := timeline.Frames(1, rate)
				end, _ := timeline.Frames(5, rate)
				style := stylev2.Style{FontID: raster.DejaVuID, FontSizeBps: 300, LineHeightBps: 12000, TextColor: "#ffffffff", Outline: stylev2.Outline{Enabled: true, WidthMilliEm: 40, Color: "#000000ff"}, Shadow: stylev2.Shadow{Enabled: true, OffsetYMilliEm: 70, BlurMilliEm: 80, Color: "#00000099"}, Background: stylev2.Background{Enabled: true, Color: "#101820bb", PaddingXMilliEm: 250, PaddingYMilliEm: 160, RadiusMilliEm: 120}, Position: stylev2.Position{XBps: 5000, YBps: 9000, Anchor: "bottom-center", Align: "center", MaxWidthBps: 9000, Direction: "auto"}, Animation: stylev2.Animation{Keyframes: []stylev2.Keyframe{}}}
				o.StyledCaptions = &DirectCaptionSpec{Track: stylev2.Track{Version: 2, Cues: []stylev2.Cue{{ID: recID(92), Start: start, End: end, Text: "Verified 4K motion", Style: style}}}, Face: raster.BundledFace(), MaxCues: 8, MaxPixelWork: 6_000_000_000}
			}
			r, e := RenderDirectAV(ctx, tools, doc, records, o)
			if e != nil {
				t.Fatal(e)
			}
			defer r.Close()
			hash := sha256.Sum256(tone)
			if r.Frames != 6 || r.Audio.PresentedSamples != samples || r.Audio.SourcePCMSHA256 != hex.EncodeToString(hash[:]) || !validDigest(r.VideoPacketSHA256) {
				t.Fatal(r.DirectAVProof)
			}
			if styled && (r.Styled == nil || r.Styled.ActiveFrames != 4 || r.Styled.VisibleFrames != 4) {
				t.Fatal("styled A/V proof missing", r.Styled)
			}
			t.Logf("actual %dx%d %d FPS with %d exact presented AAC sample pairs; styled=%v", x.w, x.h, x.fps, samples, styled)
		})
	}
}
