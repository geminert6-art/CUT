package streammedia

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"sync/atomic"
	"testing"
	"time"

	"github.com/geminert6-art/cut/spatialaudio"
	"github.com/geminert6-art/cut/timeline"
	"github.com/geminert6-art/cut/timeline2"
)

func savTools(t *testing.T) DirectTools { return cwTools(t) }
func savPlan(t *testing.T, frames, fps int64, w, h int) timeline2.Plan {
	t.Helper()
	rate := timeline2.Time{Numerator: fps, Denominator: 1}
	dur, e := timeline.Frames(frames, rate)
	if e != nil {
		t.Fatal(e)
	}
	return timeline2.Plan{FrameRate: rate, Frames: frames, Samples: frames * 48000 / fps, SampleRate: 48000, Width: w, Height: h, Duration: dur}
}
func savDir(t *testing.T, parent, name string) string {
	t.Helper()
	path := filepath.Join(parent, name)
	if e := os.Mkdir(path, 0700); e != nil {
		t.Fatal(e)
	}
	return path
}
func savVideo(t *testing.T, tools DirectTools, dir string, p timeline2.Plan, solid bool) *DirectResult {
	t.Helper()
	path := filepath.Join(dir, "video.mp4")
	src := fmt.Sprintf("testsrc2=size=%dx%d:rate=%d", p.Width, p.Height, p.FrameRate.Numerator)
	if solid {
		src = fmt.Sprintf("color=c=black:s=%dx%d:r=%d", p.Width, p.Height, p.FrameRate.Numerator)
	}
	c := exec.Command(tools.FFmpeg, "-v", "error", "-f", "lavfi", "-i", src, "-frames:v", fmt.Sprint(p.Frames), "-vf", "setsar=1",
		"-c:v", "libx264", "-preset", "ultrafast", "-threads", "2", "-bf", "0", "-pix_fmt", "yuv420p", "-color_range", "tv",
		"-color_primaries", "bt709", "-color_trc", "bt709", "-colorspace", "bt709", "-x264-params", "colorprim=bt709:transfer=bt709:colormatrix=bt709:range=tv",
		"-video_track_timescale", fmt.Sprint(p.FrameRate.Numerator*1000), path)
	if b, e := c.CombinedOutput(); e != nil {
		t.Fatal(e, string(b))
	}
	sha, i, e := digestOrdinary(context.Background(), path, 64<<20)
	if e != nil {
		t.Fatal(e)
	}
	sel := SelectedVideo{Stream: 0, Width: p.Width, Height: p.Height, Clock: Clock{Rate: p.FrameRate, TimeBase: timeline2.Time{Numerator: 1, Denominator: p.FrameRate.Numerator * 1000}, ExpectedFrames: p.Frames}}
	if _, e = VerifySelectedFileCFRMode(context.Background(), tools.FFprobe, path, sel, false); e != nil {
		t.Fatal("real video fixture proof", e)
	}
	return &DirectResult{Path: path, SHA256: sha, Bytes: i.Size(), Frames: p.Frames, Width: p.Width, Height: p.Height, Rate: p.FrameRate}
}
func savCanonical(t *testing.T, tools DirectTools, path string, src []byte) CanonicalPCM {
	t.Helper()
	asset := cwWrite(t, path, src)
	n := int64(len(src) / 4)
	want := PCMEvidence{Samples: n, Bytes: int64(len(src)), SHA256: cwHash(src)}
	q, e := VerifyCanonicalPCM(context.Background(), tools, asset, cwAudio(n), asset.Bytes, &want)
	if e != nil {
		t.Fatal(e)
	}
	return q
}
func savOptions(p timeline2.Plan) StreamedAVPCMOptions {
	a, e := AdmitMixPCM(p)
	if e != nil {
		panic(e)
	}
	return StreamedAVPCMOptions{MaxOutputBytes: 64 << 20, MaxMixWorkPairs: 2 * (p.Samples + a.Contributions)}
}
func savOnlyCandidate(t *testing.T, dir string) {
	t.Helper()
	entries, e := os.ReadDir(dir)
	if e != nil || len(entries) != 1 || entries[0].Name() != "verified.mp4" {
		t.Fatalf("unapproved mixed spool or staging: %v %v", entries, e)
	}
}
func savMono(src []byte) {
	for i := 0; i < len(src); i += 4 {
		copy(src[i+2:i+4], src[i:i+2])
	}
}

func TestStreamedAVPCMAdmission(t *testing.T) {
	p := savPlan(t, 15, 30, 1280, 720)
	p.Audio = []timeline2.AudioInterval{{AssetID: "a", SourceStartSample: 10, SourceEndSample: 1010, OutputEndSample: 1000}}
	o := savOptions(p)
	a, e := AdmitStreamedAVPCM(p, o)
	if e != nil || a.MixPasses != 2 || a.MixWorkPairs != 2*(p.Samples+1000) {
		t.Fatalf("admission %v %v", a, e)
	}
	o.MaxMixWorkPairs--
	if _, e = AdmitStreamedAVPCM(p, o); e == nil {
		t.Fatal("replay work not charged")
	}
	o = savOptions(p)
	p.Samples--
	if _, e = AdmitStreamedAVPCM(p, o); e == nil {
		t.Fatal("non-frame-exact plan admitted")
	}
	p = savPlan(t, 4*60*60*240, 240, 3840, 2160)
	o = savOptions(p)
	a, e = AdmitStreamedAVPCM(p, o)
	if e != nil || a.MixWorkPairs != 2*timeline2.MaxSamples {
		t.Fatalf("four-hour admission arithmetic %v %v", a, e)
	}
	p.Duration = timeline2.Time{Numerator: 1, Denominator: 1}
	if _, e = AdmitStreamedAVPCM(p, o); e == nil {
		t.Fatal("inconsistent duration admitted")
	}
}

func TestStreamedAVPCMActualSpatialLegacyEquivalence(t *testing.T) {
	tools := savTools(t)
	ctx := context.Background()
	root := t.TempDir()
	srcDir := savDir(t, root, "sources")
	legacyDir := savDir(t, root, "legacy-baseline")
	candidateDir := savDir(t, root, "streamed")
	p := savPlan(t, 15, 30, 1280, 720)
	video := savVideo(t, tools, srcDir, p, false)
	x := recoveryTone(24400, 997, 12000)
	savMono(x)
	y := recoveryTone(23000, 1733, 9000)
	a := savCanonical(t, tools, filepath.Join(srcDir, "a.wav"), x)
	b := savCanonical(t, tools, filepath.Join(srcDir, "b.wav"), y)
	p.Audio = []timeline2.AudioInterval{
		{AssetID: "a", SourceStartSample: 100, SourceEndSample: 24100, OutputStartSample: 0, OutputEndSample: 24000, GainMilliDB: -5000, FadeInSamples: 900, FadeOutSamples: 1200, Spatial: &timeline2.SpatialEdit{Keys: []spatialaudio.Keyframe{
			{Sample: 0, Position: spatialaudio.Position{AzimuthMilliDeg: -75000, DistanceMM: 1000}},
			{Sample: 12000, Position: spatialaudio.Position{ElevationMilliDeg: 23000, DistanceMM: 1100}},
			{Sample: 23999, Position: spatialaudio.Position{AzimuthMilliDeg: 75000, DistanceMM: 1250}},
		}}},
		{AssetID: "b", SourceStartSample: 200, SourceEndSample: 19400, OutputStartSample: 3200, OutputEndSample: 22400, GainMilliDB: -7000, PanPermille: 150, FadeInSamples: 640, FadeOutSamples: 850},
	}
	var calls atomic.Int32
	open := func(c context.Context, i timeline2.AudioInterval) (io.ReadCloser, error) {
		calls.Add(1)
		switch i.AssetID {
		case "a":
			return a.Slice(c, i)
		case "b":
			return b.Slice(c, i)
		default:
			return nil, errors.New("unknown test source")
		}
	}
	rawPath := filepath.Join(legacyDir, "mixed.pcm")
	f, e := os.OpenFile(rawPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if e != nil {
		t.Fatal(e)
	}
	legacyMix, e := MixPCM(ctx, p, open, f)
	ce := f.Close()
	if e != nil || ce != nil {
		t.Fatal(e, ce)
	}
	legacyPath := filepath.Join(legacyDir, "verified.mp4")
	o := savOptions(p)
	if e = muxDirectPCM(ctx, tools, video.Path, rawPath, legacyPath, p.FrameRate.Numerator, o.MaxOutputBytes); e != nil {
		t.Fatal("legacy mux", e)
	}
	legacyProof, legacySHA, _, e := verifyFinalDirectAV(ctx, tools, p, video, rawPath, legacyMix.PCMEvidence, legacyPath, o.MaxOutputBytes, legacyMix.Bytes)
	if e != nil {
		t.Fatal("legacy proof", e)
	}
	calls.Store(0)
	outPath := filepath.Join(candidateDir, "verified.mp4")
	got, e := RenderStreamedAVPCM(ctx, tools, p, video, open, outPath, o)
	if e != nil {
		t.Fatal("streamed proof", e)
	}
	if got.Mix != legacyMix || !reflect.DeepEqual(got.Proof, legacyProof) || got.Mix.SpatialContributions != 24000 || got.Mix.Contributions != 43200 || got.Mix.PeakActive != 2 || calls.Load() != 4 {
		t.Fatalf("streamed vs legacy: mix=%+v / %+v; proof=%+v / %+v; opens=%d", got.Mix, legacyMix, got.Proof, legacyProof, calls.Load())
	}
	if got.Proof.Audio.SourcePCMSHA256 != got.Mix.SHA256 || got.Proof.Audio.PresentedSamples != 24000 || got.Proof.Audio.TerminalPaddingSamples != 576 {
		t.Fatal("AAC exact sample accounting", got.Proof.Audio)
	}
	if got.SHA256 != legacySHA {
		t.Logf("container bytes differ, verified media payload and full proof equal: %s %s", got.SHA256, legacySHA)
	} else {
		t.Logf("streamed and spooled MP4 byte-identical SHA %s", got.SHA256)
	}
	savOnlyCandidate(t, candidateDir)
	srcBefore := []struct {
		path  string
		proof CanonicalPCM
	}{{filepath.Join(srcDir, "a.wav"), a}, {filepath.Join(srcDir, "b.wav"), b}}
	for _, s := range srcBefore {
		pth, e := os.Stat(s.path)
		if e != nil || !sameFile(pth, s.proof.identity) {
			t.Fatal("source changed by render")
		}
	}
	t.Logf("actual %d 720p frames, %d stereo pairs, mix %+v; unchanged video packet SHA %s; no private mixed PCM spool", p.Frames, p.Samples, got.Mix, got.Proof.VideoPacketSHA256)
}

type savCancelReader struct {
	io.ReadCloser
	cancel context.CancelFunc
}

func (s savCancelReader) Read(b []byte) (int, error) {
	n, e := s.ReadCloser.Read(b)
	s.cancel()
	return n, e
}

func TestStreamedAVPCMRefusesFailedReplayCanceledAndCapped(t *testing.T) {
	tools := savTools(t)
	ctx, deadline := context.WithTimeout(context.Background(), 45*time.Second)
	defer deadline()
	root := t.TempDir()
	srcDir := savDir(t, root, "sources")
	p := savPlan(t, 12, 30, 1280, 720)
	video := savVideo(t, tools, srcDir, p, false)
	src := recoveryTone(int(p.Samples), 997, 10000)
	savMono(src)
	a := savCanonical(t, tools, filepath.Join(srcDir, "a.wav"), src)
	alt := append([]byte{}, src...)
	idx := 100 * 4
	binary.LittleEndian.PutUint16(alt[idx:], uint16(int16(binary.LittleEndian.Uint16(alt[idx:]))+29))
	b := savCanonical(t, tools, filepath.Join(srcDir, "b.wav"), alt)
	p.Audio = []timeline2.AudioInterval{{AssetID: "a", SourceStartSample: 0, SourceEndSample: p.Samples, OutputStartSample: 0, OutputEndSample: p.Samples, GainMilliDB: 0}}
	o := savOptions(p)
	open := func(c context.Context, i timeline2.AudioInterval) (io.ReadCloser, error) { return a.Slice(c, i) }
	fail := func(name string, c context.Context, provider PCMSlice, opts StreamedAVPCMOptions) error {
		t.Helper()
		d := savDir(t, root, name)
		path := filepath.Join(d, "verified.mp4")
		r, e := RenderStreamedAVPCM(c, tools, p, video, provider, path, opts)
		if r != nil || e == nil {
			t.Fatalf("unexpected successful candidate %s", name)
		}
		entries, x := os.ReadDir(d)
		if x != nil {
			t.Fatal(x)
		}
		for _, entry := range entries {
			if entry.Name() != "verified.mp4" {
				t.Fatalf("failed candidate leaked a raw spool: %s", entry.Name())
			}
		}
		return e
	}
	// Changed reference is deliberately small enough to preserve the lossy
	// AAC correlation gate; complete second-pass MixEvidence must refuse it.
	var calls atomic.Int32
	e := fail("different-replay", ctx, func(c context.Context, i timeline2.AudioInterval) (io.ReadCloser, error) {
		if calls.Add(1) == 1 {
			return a.Slice(c, i)
		}
		return b.Slice(c, i)
	}, o)
	if calls.Load() != 2 || e.Error() != "stream audio: streamed A/V replay, decode and edit proofs disagree" {
		t.Fatalf("expected exact replay-refusal evidence: %d %v", calls.Load(), e)
	}
	calls.Store(0)
	short := func(context.Context, timeline2.AudioInterval) (io.ReadCloser, error) {
		return io.NopCloser(bytes.NewReader(make([]byte, 12))), nil
	}
	_ = fail("short-input", ctx, short, o)
	var replayErr = errors.New("test second pass failed")
	e = fail("failed-replay", ctx, func(c context.Context, i timeline2.AudioInterval) (io.ReadCloser, error) {
		if calls.Add(1) == 1 {
			return a.Slice(c, i)
		}
		return nil, replayErr
	}, o)
	if !errors.Is(e, replayErr) {
		t.Logf("second pass failure correctly refused via decoder or producer error: %v", e)
	}
	cancelCtx, cancel := context.WithCancel(ctx)
	e = fail("cancel-mid-read", cancelCtx, func(c context.Context, i timeline2.AudioInterval) (io.ReadCloser, error) {
		r, e := a.Slice(c, i)
		if e != nil {
			return nil, e
		}
		return savCancelReader{r, cancel}, nil
	}, o)
	if !errors.Is(e, context.Canceled) {
		t.Fatal("cancellation cause lost", e)
	}
	capOpt := o
	capOpt.MaxOutputBytes = video.Bytes + 100
	_ = fail("small-cap", ctx, open, capOpt)
	noWork := o
	noWork.MaxMixWorkPairs--
	_ = fail("too-small-work", ctx, open, noWork)
	_ = fail("missing-provider", ctx, nil, o)
	// Exclude unsafe overwrite even with a valid provider and media.
	d := savDir(t, root, "existing")
	path := filepath.Join(d, "verified.mp4")
	sentinel := []byte("do not overwrite")
	if e = os.WriteFile(path, sentinel, 0600); e != nil {
		t.Fatal(e)
	}
	if r, e := RenderStreamedAVPCM(ctx, tools, p, video, open, path, o); r != nil || e == nil {
		t.Fatal("existing destination accepted")
	}
	body, e := os.ReadFile(path)
	if e != nil || !bytes.Equal(body, sentinel) {
		t.Fatal("pre-existing candidate damaged")
	}
}

// Six minutes is deliberately outside the previous 300-second presentation
// cap. The real source has sparse long silence and nontrivial first/last tones,
// so a shortened/shifted encode cannot claim success by only rendering silence.
func TestStreamedAVPCMSixMinuteStreaming(t *testing.T) {
	if os.Getenv("CUT_TEST_LONG_STREAM_AV") != "1" {
		t.Skip("set CUT_TEST_LONG_STREAM_AV=1 for real six-minute 720p audio/video proof")
	}
	if runtime.GOOS != "linux" {
		t.Skip("known sparse source semantics required")
	}
	tools := savTools(t)
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()
	root := t.TempDir()
	srcDir := savDir(t, root, "sources")
	d := savDir(t, root, "streamed")
	p := savPlan(t, 6*60*30, 30, 1280, 720)
	video := savVideo(t, tools, srcDir, p, true)
	path := filepath.Join(srcDir, "long.wav")
	h, e := wavHeader(p.Samples)
	if e != nil {
		t.Fatal(e)
	}
	f, e := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_RDWR, 0600)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = f.Write(h); e != nil {
		f.Close()
		t.Fatal(e)
	}
	if e = f.Truncate(p.Samples*4 + 44); e != nil {
		f.Close()
		t.Fatal(e)
	}
	startEnd := recoveryTone(48000, 997, 6000)
	terminal := recoveryTone(48000, 1511, 9000)
	// Sample-wise soft entrance and exit around the intentional silence.
	for _, tone := range [][]byte{startEnd, terminal} {
		for i := 0; i < len(tone)/4; i++ {
			g := min(i, len(tone)/4-1-i, 960)
			for ch := 0; ch < 2; ch++ {
				off := 4*i + 2*ch
				v := int32(int16(binary.LittleEndian.Uint16(tone[off:])))
				binary.LittleEndian.PutUint16(tone[off:], uint16(int16(v*int32(g)/960)))
			}
		}
	}
	if _, e = f.WriteAt(startEnd, 44); e != nil {
		f.Close()
		t.Fatal(e)
	}
	if _, e = f.WriteAt(terminal, 44+p.Samples*4-int64(len(terminal))); e != nil {
		f.Close()
		t.Fatal(e)
	}
	if e = f.Close(); e != nil {
		t.Fatal(e)
	}
	hash := sha256.New()
	hash.Write(startEnd)
	zeros := make([]byte, 64<<10)
	for left := p.Samples*4 - int64(len(startEnd)+len(terminal)); left > 0; {
		n := min(left, int64(len(zeros)))
		hash.Write(zeros[:n])
		left -= n
	}
	hash.Write(terminal)
	want := PCMEvidence{Samples: p.Samples, Bytes: p.Samples * 4, SHA256: hex.EncodeToString(hash.Sum(nil))}
	record := cwAsset(t, path)
	a, e := VerifyCanonicalPCM(ctx, tools, record, cwAudio(p.Samples), record.Bytes, &want)
	if e != nil {
		t.Fatal("six-minute original receipt", e)
	}
	p.Audio = []timeline2.AudioInterval{{AssetID: "a", SourceStartSample: 0, SourceEndSample: p.Samples, OutputStartSample: 0, OutputEndSample: p.Samples, FadeInSamples: 480, FadeOutSamples: 480}}
	o := savOptions(p)
	got, e := RenderStreamedAVPCM(ctx, tools, p, video, func(c context.Context, i timeline2.AudioInterval) (io.ReadCloser, error) { return a.Slice(c, i) }, filepath.Join(d, "verified.mp4"), o)
	if e != nil {
		t.Fatal("six-minute streamed A/V", e)
	}
	if got.Mix.Samples != p.Samples || got.Mix.Bytes != p.Samples*4 || got.Mix.Contributions != p.Samples || got.Proof.Audio.SourcePCMSHA256 != got.Mix.SHA256 || got.Proof.Audio.PresentedSamples != p.Samples {
		t.Fatalf("six-minute proof %+v", got)
	}
	savOnlyCandidate(t, d)
	t.Logf("real six-minute 720p30: %d exact video frames, %d PCM pairs, output %d bytes SHA %s, source mix hash %s, AAC correlation %v, no duplicate raw mix %d bytes; both independent AAC decodes and unchanged H264 packet proof", p.Frames, p.Samples, got.Bytes, got.SHA256, got.Mix.SHA256, got.Proof.Audio.Correlation, p.Samples*4)
}
