package streammedia

import (
	"bytes"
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

func TestActualCompositeMixedStyledAV(t *testing.T) {
	if testing.Short() {
		t.Skip("actual local codec")
	}
	ff, fp := os.Getenv("CUT_TEST_FFMPEG"), os.Getenv("CUT_TEST_FFPROBE")
	if ff == "" || fp == "" {
		t.Skip("explicit media tools")
	}
	ctx := context.Background()
	tools := DirectTools{ff, fp}
	d := t.TempDir()
	jobs := filepath.Join(d, "jobs")
	if e := os.Mkdir(jobs, 0700); e != nil {
		t.Fatal(e)
	}
	rate := timeline2.Time{Numerator: 30, Denominator: 1}
	one := timeline2.Time{Numerator: 1, Denominator: 1}
	zero := timeline2.Time{Numerator: 0, Denominator: 1}
	ft := func(n int64) timeline2.Time {
		x, e := timeline.Frames(n, rate)
		if e != nil {
			t.Fatal(e)
		}
		return x
	}
	st := func(n int64) timeline2.Time {
		x, e := timeline.NewTime(n, 48000)
		if e != nil {
			t.Fatal(e)
		}
		return x
	}
	sources := []timeline2.Source{}
	assets := map[string]DirectAsset{}
	rec := func(id int, path string) {
		h, i, e := digestOrdinary(ctx, path, 64<<20)
		if e != nil {
			t.Fatal(e)
		}
		assets[recID(id)] = DirectAsset{Path: path, SHA256: h, Bytes: i.Size()}
	}
	path := filepath.Join(d, "video.mp4")
	c := exec.Command(ff, "-v", "error", "-f", "lavfi", "-i", "testsrc2=size=1280x720:rate=240", "-frames:v", "12", "-vf", "setsar=1", "-c:v", "libx264", "-preset", "ultrafast", "-threads", "2", "-bf", "0", "-pix_fmt", "yuv420p", "-x264-params", "colorprim=bt709:transfer=bt709:colormatrix=bt709:range=tv", "-color_range", "tv", "-color_primaries", "bt709", "-color_trc", "bt709", "-colorspace", "bt709", "-video_track_timescale", "240000", path)
	if b, e := c.CombinedOutput(); e != nil {
		t.Fatal(e, string(b))
	}
	v, e := DiscoverDirectVideo(ctx, fp, path, 64)
	if e != nil {
		t.Fatal(e)
	}
	sources = append(sources, timeline2.Source{AssetID: recID(1), Video: &v})
	rec(1, path)
	for n := 2; n <= 3; n++ {
		path := filepath.Join(d, fmt.Sprintf("audio%d.wav", n))
		tone := recoveryTone(19200, 997*float64(n), 9000)
		c := exec.Command(ff, "-v", "error", "-f", "s16le", "-ar", "48000", "-ac", "2", "-i", "pipe:0", "-c:a", "pcm_s16le", "-f", "wav", path)
		c.Stdin = bytes.NewReader(tone)
		if b, e := c.CombinedOutput(); e != nil {
			t.Fatal(e, string(b))
		}
		a := timeline2.Audio{Stream: 0, Codec: "pcm_s16le", Channels: 2, SampleRate: 48000, StartOffset: zero, DurationSamples: 19200}
		sources = append(sources, timeline2.Source{AssetID: recID(n), Audio: &a})
		rec(n, path)
	}
	vc := timeline2.Clip{ID: recID(21), AssetID: recID(1), At: zero, Start: zero, End: timeline2.Time{Numerator: 1, Denominator: 20}, Speed: timeline2.Time{Numerator: 1, Denominator: 8}, Enabled: true, Video: &timeline2.VideoEdit{Fit: "contain", OpacityPermille: 1000}}
	overlay := vc
	overlay.ID = recID(22)
	overlay.At = ft(3)
	overlay.End = timeline2.Time{Numerator: 1, Denominator: 40}
	overlay.Video = &timeline2.VideoEdit{Fit: "contain", OpacityPermille: 500, Transform: &timeline2.TransformEdit{ScalePermille: 600, TranslateXPPM: 200000, QuarterTurns: 1}, Color: &timeline2.ColorEdit{BrightnessPermille: 100, ContrastPermille: 1100, SaturationPermille: 800}}
	ac := func(n, id int, at, end, pan int64) timeline2.Clip {
		return timeline2.Clip{ID: recID(n), AssetID: recID(id), At: st(at), Start: zero, End: st(end), Speed: one, Enabled: true, Audio: &timeline2.AudioEdit{GainMilliDB: -9000, PanPermille: int(pan), FadeIn: st(300), FadeOut: st(400), RateMode: "none"}}
	}
	doc := timeline2.Document{SchemaMajor: 2, Profile: timeline2.Profile, Output: timeline2.Output{Width: 1280, Height: 720, FrameRate: rate, SampleRate: 48000, Color: "bt709", BitDepth: 8}, Duration: ft(12), Sources: sources, Tracks: []timeline2.Track{{ID: recID(10), Kind: "video", Name: "Base", Enabled: true, Clips: []timeline2.Clip{vc}}, {ID: recID(11), Kind: "video", Name: "Overlay", Enabled: true, Clips: []timeline2.Clip{overlay}}, {ID: recID(12), Kind: "audio", Name: "A", Enabled: true, Clips: []timeline2.Clip{ac(23, 2, 0, 19200, -300)}}, {ID: recID(13), Kind: "audio", Name: "B", Enabled: true, Clips: []timeline2.Clip{ac(24, 3, 3200, 16000, 300)}}}, Transitions: []timeline2.Transition{}}
	style := stylev2.Style{FontID: raster.DejaVuID, FontSizeBps: 420, LineHeightBps: 12000, TextColor: "#ffffffff", Outline: stylev2.Outline{Enabled: true, WidthMilliEm: 40, Color: "#000000ff"}, Shadow: stylev2.Shadow{Color: "#00000099"}, Background: stylev2.Background{Color: "#00000099"}, Position: stylev2.Position{XBps: 5000, YBps: 9000, Anchor: "bottom-center", Align: "center", MaxWidthBps: 9000, Direction: "auto"}, Animation: stylev2.Animation{Keyframes: []stylev2.Keyframe{}}}
	spec := &DirectCaptionSpec{Track: stylev2.Track{Version: 2, Cues: []stylev2.Cue{{ID: recID(99), Start: ft(2), End: ft(10), Text: "Combined edit", Style: style}}}, Face: raster.BundledFace(), MaxCues: 8, MaxPixelWork: 6_000_000_000}
	o := DirectAVOptions{DirectOptions: DirectOptions{JobRoot: jobs, MaxAssetBytes: 64 << 20, MaxSpoolBytes: 128 << 20, MaxOutputBytes: 64 << 20, MaxFrames: 32, MaxClips: 8, MaxDecodedFrames: 4096, Reserve: func(context.Context, string, int64) (func(), error) { return func() {}, nil }, OnOrphan: func(*DirectResult) { t.Error("unexpected orphan") }, StyledCaptions: spec}, MaxPCMSpoolBytes: 8 << 20, MaxPCMDecodeSamples: 1000000, MuxReserveBytes: MinAVMuxReserve}
	admission, e := AdmitDirectAV(doc, o)
	if e != nil || !admission.Composite {
		t.Fatal(admission, e)
	}
	r, e := RenderDirectAV(ctx, tools, doc, assets, o)
	if e != nil {
		t.Fatal(e)
	}
	defer r.Close()
	if r.Frames != 12 || r.Audio.PresentedSamples != 19200 || r.Mix == nil || r.Mix.PeakActive != 2 || r.Styled == nil || r.Styled.ActiveFrames != 8 || r.Styled.VisibleFrames != 8 || r.Audio.SourcePCMSHA256 != r.Mix.PCMEvidence.SHA256 {
		t.Fatal(r.DirectAVProof, r.Styled, r.Mix)
	}
	t.Logf("actual composite + two-layer effected audio + styled captions: %d frames, %+v, %+v", r.Frames, r.Mix, r.Styled)
}
