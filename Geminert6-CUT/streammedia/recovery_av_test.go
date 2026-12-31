package streammedia

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"github.com/geminert6-art/cut/timeline"
	"github.com/geminert6-art/cut/timeline2"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func recoveryTone(n int, freq, gain float64) []byte {
	b := make([]byte, n*4)
	for i := 0; i < n; i++ {
		v := int16(gain * math.Sin(2*math.Pi*freq*float64(i)/48000))
		binary.LittleEndian.PutUint16(b[i*4:], uint16(v))
		binary.LittleEndian.PutUint16(b[i*4+2:], uint16(-v))
	}
	return b
}
func TestRecoveredActualAV240(t *testing.T) {
	if testing.Short() {
		t.Skip("actual local renderer")
	}
	ff, fp := os.Getenv("CUT_TEST_FFMPEG"), os.Getenv("CUT_TEST_FFPROBE")
	if ff == "" || fp == "" {
		t.Skip("explicit tools")
	}
	ctx := context.Background()
	tools := DirectTools{ff, fp}
	d := t.TempDir()
	jobs := filepath.Join(d, "jobs")
	if e := os.Mkdir(jobs, 0700); e != nil {
		t.Fatal(e)
	}
	rate := timeline2.Time{Numerator: 240, Denominator: 1}
	one := timeline2.Time{Numerator: 1, Denominator: 1}
	zero := timeline2.Time{Numerator: 0, Denominator: 1}
	ft := func(n int64) timeline2.Time {
		v, e := timeline.Frames(n, rate)
		if e != nil {
			t.Fatal(e)
		}
		return v
	}
	st := func(n int64) timeline2.Time {
		v, e := timeline.NewTime(n, 48000)
		if e != nil {
			t.Fatal(e)
		}
		return v
	}
	src := []timeline2.Source{}
	assets := map[string]DirectAsset{}
	record := func(n int, path string) {
		h, i, e := digestOrdinary(ctx, path, 64<<20)
		if e != nil {
			t.Fatal(e)
		}
		assets[recID(n)] = DirectAsset{Path: path, SHA256: h, Bytes: i.Size()}
	}
	for i := 1; i <= 2; i++ {
		path := filepath.Join(d, fmt.Sprintf("source%d.mp4", i))
		vf := "setsar=1"
		if i == 2 {
			vf = "hflip,setsar=1"
		}
		c := exec.Command(ff, "-v", "error", "-nostdin", "-f", "lavfi", "-i", "testsrc2=size=1280x720:rate=240", "-frames:v", "12", "-vf", vf, "-c:v", "libx264", "-preset", "ultrafast", "-threads", "2", "-bf", "0", "-pix_fmt", "yuv420p", "-x264-params", "colorprim=bt709:transfer=bt709:colormatrix=bt709:range=tv", "-color_range", "tv", "-color_primaries", "bt709", "-color_trc", "bt709", "-colorspace", "bt709", "-video_track_timescale", "240000", path)
		if b, e := c.CombinedOutput(); e != nil {
			t.Fatal(e, string(b))
		}
		v, e := DiscoverDirectVideo(ctx, fp, path, 32)
		if e != nil {
			t.Fatal(e)
		}
		src = append(src, timeline2.Source{AssetID: recID(i), Video: &v})
		record(i, path)
	}
	tones := [][]byte{recoveryTone(1200, 997, 11000), recoveryTone(1200, 1733, 6900)}
	for i, tone := range tones {
		n := i + 3
		path := filepath.Join(d, fmt.Sprintf("source%d.mov", n))
		c := exec.Command(ff, "-v", "error", "-f", "s16le", "-ar", "48000", "-ac", "2", "-channel_layout", "stereo", "-i", "pipe:0", "-c:a", "pcm_s16le", "-f", "mov", path)
		c.Stdin = bytes.NewReader(tone)
		if b, e := c.CombinedOutput(); e != nil {
			t.Fatal(e, string(b))
		}
		src = append(src, timeline2.Source{AssetID: recID(n), Audio: &timeline2.Audio{Stream: 0, Codec: "pcm_s16le", Channels: 2, SampleRate: 48000, StartOffset: zero, DurationSamples: 1200}})
		record(n, path)
	}
	vc := func(n, asset int, at, start, end int64) timeline2.Clip {
		return timeline2.Clip{ID: recID(n), AssetID: recID(asset), At: ft(at), Start: ft(start), End: ft(end), Speed: one, Enabled: true, Video: &timeline2.VideoEdit{Fit: "contain", OpacityPermille: 1000}}
	}
	ac := func(n, asset int, at, start, end int64) timeline2.Clip {
		return timeline2.Clip{ID: recID(n), AssetID: recID(asset), At: st(at), Start: st(start), End: st(end), Speed: one, Enabled: true, Audio: &timeline2.AudioEdit{FadeIn: zero, FadeOut: zero, RateMode: "none"}}
	}
	doc := timeline2.Document{SchemaMajor: 2, Profile: timeline2.Profile, Output: timeline2.Output{Width: 1280, Height: 720, FrameRate: rate, SampleRate: 48000, Color: "bt709", BitDepth: 8}, Duration: ft(17), Sources: src, Tracks: []timeline2.Track{{ID: recID(10), Kind: "video", Name: "Video", Enabled: true, Clips: []timeline2.Clip{vc(20, 2, 0, 1, 9), vc(21, 1, 8, 0, 9)}}, {ID: recID(11), Kind: "audio", Name: "Audio", Enabled: true, Clips: []timeline2.Clip{ac(22, 3, 200, 137, 937), ac(23, 4, 1800, 205, 1005)}}}, Transitions: []timeline2.Transition{}}
	ref := make([]byte, 3400*4)
	copy(ref[200*4:], tones[0][137*4:937*4])
	copy(ref[1800*4:], tones[1][205*4:1005*4])
	hash := sha256.Sum256(ref)
	want := hex.EncodeToString(hash[:])
	releases := 0
	o := DirectAVOptions{DirectOptions: DirectOptions{JobRoot: jobs, MaxAssetBytes: 64 << 20, MaxSpoolBytes: 64 << 20, MaxOutputBytes: 64 << 20, MaxFrames: 32, MaxClips: 8, MaxDecodedFrames: 1024, Reserve: func(context.Context, string, int64) (func(), error) { return func() { releases++ }, nil }, OnOrphan: func(*DirectResult) { t.Error("orphan") }}, MaxPCMSpoolBytes: 2 << 20, MaxPCMDecodeSamples: 100000, MuxReserveBytes: MinAVMuxReserve}
	r, e := RenderDirectAV(ctx, tools, doc, assets, o)
	if e != nil {
		t.Fatal(e)
	}
	if r.Frames != 17 || r.Audio.PresentedSamples != 3400 || r.Audio.RawDecodedSamples != 5120 || r.Audio.PrimingSamples != 1024 || r.Audio.TerminalPaddingSamples != 696 || r.Audio.SourcePCMSHA256 != want || !validDigest(r.VideoPacketSHA256) {
		t.Fatal(r.DirectAVProof)
	}
	t.Logf("verified AV: %d frames, %+v", r.Frames, r.DirectAVProof)
	if e = r.Cleanup(); e != nil || releases != 1 {
		t.Fatal(e, releases)
	}
}
