package streammedia

import (
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/geminert6-art/cut/timeline2"
)

func pairQualificationDoc(first, end int64) timeline2.Document {
	const src = 48
	r := timeline2.Time{Numerator: 30, Denominator: 1}
	one := timeline2.Time{Numerator: 1, Denominator: 1}
	v := effectsTestDesc()
	v.FrameCount = src
	v.DurationTicks = src * 1000
	id := recID(893)
	mk := func(vid bool) timeline2.Clip {
		c := timeline2.Clip{ID: recID(895), AssetID: id, At: pairClock(0), Start: pairClock(first), End: pairClock(end), Speed: one, Enabled: true, LinkGroup: recID(899)}
		if vid {
			c.ID = recID(894)
			x := timeline2.NeutralVideoEdit()
			c.Video = &x
		} else {
			c.Audio = &timeline2.AudioEdit{RateMode: "none", FadeIn: pairClock(0), FadeOut: pairClock(0)}
		}
		return c
	}
	return timeline2.Document{SchemaMajor: 2, Profile: timeline2.Profile, Output: timeline2.Output{Width: 1280, Height: 720, FrameRate: r, SampleRate: 48000, Color: "bt709", BitDepth: 8}, Duration: pairClock(end - first),
		Sources: []timeline2.Source{{AssetID: id, Video: &v, Audio: &timeline2.Audio{Stream: 1, Codec: "aac", Channels: 2, SampleRate: 48000, StartOffset: pairClock(0), DurationSamples: src * 1600}}},
		Tracks:  []timeline2.Track{{ID: recID(891), Name: "Video", Kind: "video", Enabled: true, Clips: []timeline2.Clip{mk(true)}}, {ID: recID(892), Name: "Audio", Kind: "audio", Enabled: true, Clips: []timeline2.Clip{mk(false)}}}, Transitions: []timeline2.Transition{}}
}

func TestNativePairedAdmission(t *testing.T) {
	for k, f := range map[string]func(*timeline2.Document){
		"silent drop":  func(d *timeline2.Document) { d.Tracks = d.Tracks[:1] },
		"hidden audio": func(d *timeline2.Document) { d.Tracks[1].Enabled = false },
		"mute":         func(d *timeline2.Document) { d.Tracks[1].Clips[0].Audio.Muted = true },
		"moved trim": func(d *timeline2.Document) {
			d.Tracks[1].Clips[0].Start = pairClock(6)
			d.Tracks[1].Clips[0].End = pairClock(46)
		},
		"unlinked": func(d *timeline2.Document) { d.Tracks[1].Clips[0].LinkGroup = recID(897) },
		"no group": func(d *timeline2.Document) {
			for i := range d.Tracks {
				d.Tracks[i].Clips[0].LinkGroup = ""
			}
		},
		"opacity":       func(d *timeline2.Document) { d.Tracks[0].Clips[0].Video.OpacityPermille = 750 },
		"unknown grade": func(d *timeline2.Document) { d.Tracks[0].Clips[0].Video.LUT = &timeline2.LUTEdit{} },
		"extra catalog source": func(d *timeline2.Document) {
			s := d.Sources[0]
			s.AssetID = recID(898)
			d.Sources = append(d.Sources, s)
		},
		"source not same length": func(d *timeline2.Document) { d.Sources[0].Audio.DurationSamples-- },
		"multichannel":           func(d *timeline2.Document) { d.Sources[0].Audio.Channels = 6 },
		"rate":                   func(d *timeline2.Document) { d.Output.FrameRate.Numerator = 60 },
		"non-frame trim": func(d *timeline2.Document) {
			for i := range d.Tracks {
				d.Tracks[i].Clips[0].Start = timeline2.Time{Numerator: 8001, Denominator: 48000}
			}
		},
	} {
		t.Run(k, func(t *testing.T) {
			d := pairQualificationDoc(5, 45)
			f(&d)
			if _, e := planNativePair(d); e == nil {
				t.Fatal("unqualified state was accepted")
			}
		})
	}
	d := pairQualificationDoc(5, 45)
	a, e := planNativePair(d)
	if e != nil || a.first != 5 || a.end != 45 || a.plan.Frames != 40 || a.plan.Samples != 64000 || !validDigest(a.documentHash) {
		t.Fatal(a, e)
	}
	d.Tracks[0].Clips[0].Video.OpacityPermille = 71
	if a.plan.Visuals[0].Edit != nil {
		t.Fatal("plan changed after admission")
	}
}
func pairFixtureOriginal(t *testing.T, ctx context.Context, tools DirectTools) string {
	t.Helper()
	// Independent ordinary-file fixture produced by FFmpeg's conventional MOV muxer,
	// not by CUT's sample table writer. Inherit an exclusive pre-opened descriptor.
	name := filepath.Join(t.TempDir(), "reference.mp4")
	f, e := os.OpenFile(name, os.O_RDWR|os.O_CREATE|os.O_EXCL, 0600)
	if e != nil {
		t.Fatal(e)
	}
	args := []string{"-hide_banner", "-v", "error", "-nostdin", "-f", "lavfi", "-i", "nullsrc=s=1280x720:r=30:d=1.6,geq=lum='32+4*mod(13*N,47)+10*gte(X,640)':cb=128:cr=128", "-f", "lavfi", "-i", "aevalsrc=0.30*sin(2*PI*(350*t+34*t*t))|0.20*sin(2*PI*(810*t+90*t*t)):s=48000:d=1.6", "-map", "0:v:0", "-map", "1:a:0", "-vf", "setsar=1,format=yuv420p", "-c:v", "libx264", "-qp", "10", "-threads:v", "2", "-preset", "ultrafast", "-bf", "0", "-g", "48", "-x264-params", "scenecut=0:colorprim=bt709:transfer=bt709:colormatrix=bt709:range=tv", "-pix_fmt", "yuv420p", "-colorspace", "bt709", "-color_range", "tv", "-color_primaries", "bt709", "-color_trc", "bt709", "-c:a", "aac", "-b:a", "192k", "-ar", "48000", "-ac", "2", "-movie_timescale", "240000", "-video_track_timescale", "30000", "-use_editlist", "1", "-f", "mp4", "-fd", "1", "fd:"}
	e = directRun(ctx, tools.FFmpeg, f, args)
	ce := f.Close()
	if e != nil || ce != nil {
		t.Fatal("independent two-stream fixture", e, ce)
	}
	return name
}
func pairIndependentOracle(t *testing.T, ctx context.Context, tools DirectTools, source, output string, first, end int64) {
	t.Helper()
	// Independent test oracle ignores the muxer's WAV, report, plan and raw output
	// proofs. Decode both complete presentations directly and select via Go offsets.
	decode := func(path, kind string) []byte {
		var b bytes.Buffer
		a := append(directBase(), localMOVArgs(path, false)...)
		if kind == "a" {
			a = append(a, "-map", "0:a:0", "-c:a", "pcm_s16le", "-f", "s16le", "pipe:1")
		} else {
			a = append(a, "-map", "0:v:0", "-an", "-vf", "scale=2:2:flags=area", "-pix_fmt", "rgb24", "-fps_mode", "passthrough", "-f", "rawvideo", "pipe:1")
		}
		if e := directRun(ctx, tools.FFmpeg, &cappedWriter{w: &b, left: 1 << 20}, a); e != nil {
			t.Fatal("independent decode", e)
		}
		return b.Bytes()
	}
	a, b := decode(source, "v"), decode(output, "v")
	if len(a) != 48*12 || int64(len(b)) != (end-first)*12 {
		t.Fatal("oracle frame count", len(a), len(b))
	}
	for k, c := range b {
		if math.Abs(float64(c)-float64(a[int(first)*12+k])) > 3 {
			t.Fatalf("wrong visible source marker frame %d", k/12)
		}
	}
	sa, oa := decode(source, "a"), decode(output, "a")
	n := (end - first) * 1600
	if int64(len(oa)) != 4*((n+1023)/1024)*1024 || int64(len(sa)) < end*1600*4 {
		t.Fatal("oracle AAC decoded length", len(sa), len(oa))
	}
	for i := int64(0); i < n; i += 1600 {
		for c := int64(0); c < 2; c++ {
			var xx, xy, yy float64
			for j := int64(0); j < 1600; j++ {
				o := (i+j)*4 + c*2
				s := first*1600*4 + o
				x := float64(int16(binary.LittleEndian.Uint16(sa[s:])))
				y := float64(int16(binary.LittleEndian.Uint16(oa[o:])))
				xx += x * x
				xy += x * y
				yy += y * y
			}
			if xx == 0 || yy == 0 || xy/math.Sqrt(xx*yy) < .96 {
				t.Fatalf("wrong timing or channel in frame %d lane %d", i/1600, c)
			}
		}
	}
}
func TestNativePairedSharedActual(t *testing.T) {
	tools := effectsTestTools(t)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	path := pairFixtureOriginal(t, ctx, tools)
	original, e := os.ReadFile(path)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = VerifyAACEditList(bytes.NewReader(original), int64(len(original)), 48*1600); e != nil {
		t.Fatal("original BMFF", e)
	}
	for _, r := range [][2]int64{{5, 45}, {16, 32}} {
		t.Run(fmt.Sprintf("%d_%d", r[0], r[1]), func(t *testing.T) {
			p, e := planNativePair(pairQualificationDoc(r[0], r[1]))
			if e != nil {
				t.Fatal(e)
			}
			var wav, mp4 bytes.Buffer
			pcm, e := pairPCM(ctx, tools, path, p, &wav)
			if e != nil {
				t.Fatal("source/selected PCM", e)
			}
			if int64(wav.Len()) != 44+p.plan.Samples*4 {
				t.Fatal("WAV length", wav.Len())
			}
			if e = pairRender(ctx, tools, path, bytes.NewReader(wav.Bytes()), p, &mp4); e != nil {
				t.Fatal("bounded mux", e)
			}
			out := filepath.Join(t.TempDir(), "out.mp4")
			if e = os.WriteFile(out, mp4.Bytes(), 0600); e != nil {
				t.Fatal(e)
			}
			proof, e := pairRenderProof(ctx, tools, path, out, p, bytes.NewReader(wav.Bytes()), pcm, bytes.NewReader(mp4.Bytes()), int64(mp4.Len()))
			if e != nil {
				t.Fatal("independent proofs", e)
			}
			if proof.Frames != r[1]-r[0] || proof.AACDecode.PresentedSamples != p.plan.Samples || proof.AACDecode.PrimingSamples != 1024 || proof.AACDecode.TerminalPaddingSamples != (1024-p.plan.Samples%1024)%1024 || !validDigest(proof.StoredPresentedRGBSHA256) {
				t.Fatal(proof)
			}
			if r[0] == 5 {
				shift := p
				shift.first++
				shift.end++
				if _, e = pairRGB(ctx, tools, shift, path, out); e == nil {
					t.Fatal("one-frame-shifted markers passed full RGB verification")
				}
				swapped := bytes.Clone(wav.Bytes())
				for i := 44; i < len(swapped); i += 4 {
					swapped[i], swapped[i+2] = swapped[i+2], swapped[i]
					swapped[i+1], swapped[i+3] = swapped[i+3], swapped[i+1]
				}
				if _, e = pairRenderProof(ctx, tools, path, out, p, bytes.NewReader(swapped), pcm, bytes.NewReader(mp4.Bytes()), int64(mp4.Len())); e == nil {
					t.Fatal("swapped stereo channels passed readback")
				}
				var refused bytes.Buffer
				if e = pairRender(ctx, tools, path, bytes.NewReader(wav.Bytes()), p, &cappedWriter{w: &refused, left: 16}); e == nil || refused.Len() > 16 {
					t.Fatal("writer overflow did not fail closed")
				}
			}
			pairIndependentOracle(t, ctx, tools, path, out, r[0], r[1])
			t.Logf("%d frames / %d selected stereo pairs / %d priming / %d padding / %d compared RGB values. AAC correlations %.6f, %.6f. Output %d bytes.", proof.Frames, proof.AACDecode.PresentedSamples, proof.AACDecode.PrimingSamples, proof.AACDecode.TerminalPaddingSamples, proof.PixelComparisons, proof.AACDecode.Correlation[0], proof.AACDecode.Correlation[1], mp4.Len())
		})
	}
	silent := filepath.Join(t.TempDir(), "video-only.mp4")
	if e = os.WriteFile(silent, effectsTestSource(t, ctx, tools.FFmpeg), 0600); e != nil {
		t.Fatal(e)
	}
	p, e := planNativePair(pairQualificationDoc(5, 45))
	if e != nil {
		t.Fatal(e)
	}
	var refused bytes.Buffer
	if _, e = pairPCM(ctx, tools, silent, p, &refused); e == nil || refused.Len() != 0 {
		t.Fatal("silent source accepted as a linked A/V original")
	}
	curr, e := os.ReadFile(path)
	if e != nil || !bytes.Equal(original, curr) {
		t.Fatal("original changed", e)
	}
}
func TestNativePairedMuxClosed(t *testing.T) {
	var b bytes.Buffer
	ctx, c := context.WithCancel(context.Background())
	c()
	p, e := planNativePair(pairQualificationDoc(5, 45))
	if e != nil {
		t.Fatal(e)
	}
	if e = pairRender(ctx, DirectTools{}, "not-opened", bytes.NewReader(nil), p, &b); e != context.Canceled || b.Len() != 0 {
		t.Fatal("cancelled render wrote data", e)
	}
	for _, s := range [][]byte{nil, []byte("bad file"), pbox("moov", pbox("free")), make([]byte, nativePairStreamCap+1)} {
		if e = pairFlatten(context.Background(), DirectTools{}, s, 40, io.Discard); e == nil {
			t.Fatal("unqualified container accepted")
		}
	}
}
