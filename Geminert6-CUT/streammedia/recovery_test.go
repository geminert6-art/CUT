package streammedia

import (
	"context"
	"fmt"
	"github.com/geminert6-art/cut/timeline"
	"github.com/geminert6-art/cut/timeline2"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func recID(n int) string { return fmt.Sprintf("10000000-0000-4000-8000-%012d", n) }
func TestRecoveredActualDirectVideo(t *testing.T) {
	if testing.Short() {
		t.Skip("actual local renderer")
	}
	ff, fp := os.Getenv("CUT_TEST_FFMPEG"), os.Getenv("CUT_TEST_FFPROBE")
	if ff == "" || fp == "" {
		t.Skip("explicit tools")
	}
	ctx := context.Background()
	tools := DirectTools{ff, fp}
	for _, x := range []struct {
		w, h int
		fps  int64
	}{{1280, 720, 240}, {3840, 2160, 30}, {2160, 3840, 30}, {1280, 720, 24}, {1280, 720, 25}, {1280, 720, 48}, {1280, 720, 50}, {1280, 720, 60}, {1280, 720, 100}, {1280, 720, 120}, {1280, 720, 144}, {3840, 2160, 240}, {2160, 3840, 240}} {
		t.Run(fmt.Sprintf("%dx%d-%d", x.w, x.h, x.fps), func(t *testing.T) {
			d := t.TempDir()
			jobs := filepath.Join(d, "jobs")
			if e := os.Mkdir(jobs, 0700); e != nil {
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
			src := []timeline2.Source{}
			assets := map[string]DirectAsset{}
			for i := 1; i <= 2; i++ {
				path := filepath.Join(d, fmt.Sprintf("source%d.mp4", i))
				vf := "setsar=1"
				if i == 2 {
					vf = "hflip,setsar=1"
				}
				c := exec.Command(ff, "-v", "error", "-nostdin", "-f", "lavfi", "-i", fmt.Sprintf("testsrc2=size=%dx%d:rate=%d", x.w, x.h, x.fps), "-frames:v", "12", "-vf", vf, "-c:v", "libx264", "-preset", "ultrafast", "-threads", "2", "-bf", "0", "-pix_fmt", "yuv420p", "-x264-params", "colorprim=bt709:transfer=bt709:colormatrix=bt709:range=tv", "-color_range", "tv", "-color_primaries", "bt709", "-color_trc", "bt709", "-colorspace", "bt709", "-video_track_timescale", fmt.Sprint(x.fps*1000), path)
				if b, e := c.CombinedOutput(); e != nil {
					t.Fatalf("fixture %v %s", e, b)
				}
				v, e := DiscoverDirectVideo(ctx, fp, path, 100)
				if e != nil {
					t.Fatal("discover", e)
				}
				sha, info, e := digestOrdinary(ctx, path, 128<<20)
				if e != nil {
					t.Fatal(e)
				}
				id := recID(i)
				src = append(src, timeline2.Source{AssetID: id, Video: &v})
				assets[id] = DirectAsset{Path: path, SHA256: sha, Bytes: info.Size()}
			}
			clip := func(n, asset int, at, start, end int64) timeline2.Clip {
				return timeline2.Clip{ID: recID(n), AssetID: recID(asset), At: ft(at), Start: ft(start), End: ft(end), Speed: one, Enabled: true, Video: &timeline2.VideoEdit{Fit: "contain", OpacityPermille: 1000}}
			}
			doc := timeline2.Document{SchemaMajor: 2, Profile: timeline2.Profile, Output: timeline2.Output{Width: x.w, Height: x.h, FrameRate: rate, SampleRate: 48000, Color: "bt709", BitDepth: 8}, Duration: ft(10), Sources: src, Tracks: []timeline2.Track{{ID: recID(10), Kind: "video", Name: "Video", Enabled: true, Clips: []timeline2.Clip{clip(11, 2, 0, 3, 8), clip(12, 1, 5, 1, 6)}}}, Transitions: []timeline2.Transition{}}
			releases := 0
			o := DirectOptions{JobRoot: jobs, MaxAssetBytes: 128 << 20, MaxSpoolBytes: 128 << 20, MaxOutputBytes: 128 << 20, MaxFrames: 32, MaxClips: 4, MaxDecodedFrames: 1000, Reserve: func(context.Context, string, int64) (func(), error) { return func() { releases++ }, nil }}
			r, e := RenderDirectVideo(ctx, tools, doc, assets, o)
			if e != nil {
				t.Fatal("actual direct", e)
			}
			if r.Frames != 10 || r.Width != x.w || r.Height != x.h || r.Rate != rate || r.Bytes < 1 || len(r.SHA256) != 64 {
				t.Fatal(r)
			}
			t.Logf("verified: %d frames %d bytes SHA256 %s", r.Frames, r.Bytes, r.SHA256)
			if e = r.Cleanup(); e != nil || releases != 1 {
				t.Fatal("cleanup", e, releases)
			}
			for _, a := range assets {
				sha, _, e := digestOrdinary(ctx, a.Path, 128<<20)
				if e != nil || sha != a.SHA256 {
					t.Fatal("original changed")
				}
			}
		})
	}
}
