package streammedia

import (
	"context"
	"fmt"
	"github.com/geminert6-art/cut/timeline2"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestActualRecoveredSourceProxy(t *testing.T) {
	if testing.Short() {
		t.Skip("actual renderer")
	}
	ff, fp := os.Getenv("CUT_TEST_FFMPEG"), os.Getenv("CUT_TEST_FFPROBE")
	if ff == "" || fp == "" {
		t.Skip("explicit tools")
	}
	ctx := context.Background()
	tools := DirectTools{ff, fp}
	d := t.TempDir()
	if e := os.Chmod(d, 0700); e != nil {
		t.Fatal(e)
	}
	for i, kind := range []string{"video", "audio"} {
		path := filepath.Join(d, kind+".mov")
		var c *exec.Cmd
		if kind == "video" {
			c = exec.Command(ff, "-v", "error", "-f", "lavfi", "-i", "testsrc2=size=1280x720:rate=240", "-frames:v", "13", "-vf", "setsar=1", "-c:v", "libx264", "-preset", "ultrafast", "-threads", "2", "-bf", "0", "-pix_fmt", "yuv420p", "-x264-params", "colorprim=bt709:transfer=bt709:colormatrix=bt709:range=tv", "-color_range", "tv", "-color_primaries", "bt709", "-color_trc", "bt709", "-colorspace", "bt709", "-video_track_timescale", "240000", path)
		} else {
			c = exec.Command(ff, "-v", "error", "-f", "lavfi", "-i", "sine=frequency=997:sample_rate=48000:duration=0.05", "-ac", "2", "-c:a", "pcm_s16le", "-f", "mov", path)
		}
		if b, e := c.CombinedOutput(); e != nil {
			t.Fatal(e, string(b))
		}
		sha, info, e := digestOrdinary(ctx, path, 64<<20)
		if e != nil {
			t.Fatal(e)
		}
		asset := DirectAsset{Path: path, SHA256: sha, Bytes: info.Size()}
		s := timeline2.Source{AssetID: recID(i + 1)}
		opts := SourceProxyOptions{MaxAssetBytes: 64 << 20, MaxProxyBytes: 64 << 20, MaxDecodedFrames: 1000, MaxPCMDecodeSamples: 100000, TargetLongSide: 960}
		ext := "mp4"
		if kind == "video" {
			v, e := DiscoverDirectVideo(ctx, fp, path, 64)
			if e != nil {
				t.Fatal(e)
			}
			s.Video = &v
		} else {
			a, p, e := DiscoverDirectPCM(ctx, tools, asset, 64<<20, 100000)
			if e != nil {
				t.Fatal(e)
			}
			s.Audio = &a
			opts.ExpectedPCM = &p
			ext = "wav"
		}
		dest := filepath.Join(d, "proxy."+ext)
		p, e := BuildSourceProxy(ctx, tools, asset, s, dest, opts)
		if e != nil {
			t.Fatal(kind, e)
		}
		if !p.ValidFor(s, sha) {
			t.Fatal(p)
		}
		if kind == "video" && (p.Frames != 2 || p.OrdinalStep != 8 || p.Width != 960 || p.Height != 540) {
			t.Fatal(p)
		}
		if kind == "audio" && (p.SourceSamples != 2400 || p.Bytes != 9644) {
			t.Fatal(p)
		}
		t.Logf("verified %s proxy %+v", kind, p)
		if _, e = BuildSourceProxy(ctx, tools, asset, s, dest, opts); e == nil {
			t.Fatal("proxy overwrite accepted")
		}
		sum, _, e := digestOrdinary(ctx, dest, 64<<20)
		if e != nil || sum != p.SHA256 {
			t.Fatal("existing proxy changed")
		}
		opts.MaxProxyBytes = 1
		if _, e = BuildSourceProxy(ctx, tools, asset, s, filepath.Join(d, fmt.Sprintf("tiny%d.%s", i, ext)), opts); e == nil {
			t.Fatal("byte cap not enforced")
		}
	}
}
func TestExpandedSourceProxyClocks(t *testing.T) {
	if testing.Short() {
		t.Skip("actual renderer")
	}
	ff, fp := os.Getenv("CUT_TEST_FFMPEG"), os.Getenv("CUT_TEST_FFPROBE")
	if ff == "" || fp == "" {
		t.Skip("explicit tools")
	}
	for _, fps := range []int64{24, 25, 48, 50, 60, 100, 120, 144} {
		t.Run(fmt.Sprint(fps), func(t *testing.T) {
			ctx := context.Background()
			tools := DirectTools{ff, fp}
			d := t.TempDir()
			if e := os.Chmod(d, 0700); e != nil {
				t.Fatal(e)
			}
			path := filepath.Join(d, "src.mov")
			c := exec.Command(ff, "-v", "error", "-f", "lavfi", "-i", fmt.Sprintf("testsrc2=size=1280x720:rate=%d", fps), "-frames:v", "13", "-vf", "setsar=1", "-c:v", "libx264", "-preset", "ultrafast", "-threads", "2", "-bf", "0", "-pix_fmt", "yuv420p", "-x264-params", "colorprim=bt709:transfer=bt709:colormatrix=bt709:range=tv", "-color_range", "tv", "-color_primaries", "bt709", "-color_trc", "bt709", "-colorspace", "bt709", "-video_track_timescale", fmt.Sprint(fps*1000), path)
			if b, e := c.CombinedOutput(); e != nil {
				t.Fatal(e, string(b))
			}
			sha, info, e := digestOrdinary(ctx, path, 64<<20)
			if e != nil {
				t.Fatal(e)
			}
			v, e := DiscoverDirectVideo(ctx, fp, path, 64)
			if e != nil {
				t.Fatal(e)
			}
			s := timeline2.Source{AssetID: recID(1), Video: &v}
			rate, step := proxyClock(fps)
			a := DirectAsset{Path: path, SHA256: sha, Bytes: info.Size()}
			p, e := BuildSourceProxy(ctx, tools, a, s, filepath.Join(d, "proxy.mp4"), SourceProxyOptions{MaxAssetBytes: 64 << 20, MaxProxyBytes: 64 << 20, MaxDecodedFrames: 1024, TargetLongSide: 960})
			if e != nil {
				t.Fatal(e)
			}
			if p.FrameRate.Numerator != rate || p.OrdinalStep != step || p.Frames != (13+step-1)/step {
				t.Fatal(p)
			}
			t.Logf("%d→%d FPS, %d exact source ordinal stride, %d frames", fps, rate, step, p.Frames)
		})
	}
}
