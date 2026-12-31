package streammedia

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/geminert6-art/cut/timeline2"
)

// This deliberately expensive end-to-end test is opt-in. Its synthetic fixture has a
// moving test pattern against a mostly static 720p canvas and two distinct test tones;
// it is not a throughput benchmark of arbitrary footage or a native-device claim.
func TestLongMediaQualification(t *testing.T) {
	if testing.Short() || os.Getenv("CUT_TEST_LONG") != "1" {
		t.Skip("set CUT_TEST_LONG=1 explicitly")
	}
	sec := int64(60)
	switch s := os.Getenv("CUT_TEST_LONG_SECONDS"); s {
	case "", "60":
	case "300":
		sec = 300
	case "600":
		sec = 600
	case "900":
		sec = 900
	default:
		t.Fatal("choose exactly 60, 300, 600 or 900 fixture seconds")
	}
	canonicalOnly := os.Getenv("CUT_TEST_LONG_CANONICAL") == "1"
	if sec == 900 && !canonicalOnly {
		t.Fatal("900s fixture requires explicit CUT_TEST_LONG_CANONICAL=1")
	}
	cancelOnly := os.Getenv("CUT_TEST_LONG_CANCEL_ONLY") == "1"
	if cancelOnly && sec != 60 {
		t.Fatal("in-flight cancellation fixture is 60s")
	}
	ff, fp := os.Getenv("CUT_TEST_FFMPEG"), os.Getenv("CUT_TEST_FFPROBE")
	if !filepath.IsAbs(ff) || !filepath.IsAbs(fp) {
		t.Fatal("explicit absolute FFmpeg and FFprobe required")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Minute)
	defer cancel()
	d := t.TempDir()
	jobs := filepath.Join(d, "jobs")
	if e := os.Mkdir(jobs, 0700); e != nil {
		t.Fatal(e)
	}
	// Poll only our own test directory and our process tree. Values are sampled
	// high-water marks, not guaranteed instantaneous peaks; RSS includes shared pages.
	type peaks struct {
		disk, rss            uint64
		children             int
		duplicateSourceSpool bool
	}
	stop := make(chan struct{})
	summary := make(chan peaks, 1)
	go func() {
		var pk peaks
		tick := time.NewTicker(350 * time.Millisecond)
		defer tick.Stop()
		for {
			var total uint64
			_ = filepath.WalkDir(d, func(p string, x fs.DirEntry, e error) error {
				if e != nil || x.IsDir() || x.Type()&os.ModeSymlink != 0 {
					return nil
				}
				if i, e := x.Info(); e == nil && i.Mode().IsRegular() {
					total += uint64(i.Size())
					if strings.HasPrefix(x.Name(), "pcm-") && strings.HasSuffix(x.Name(), ".raw") {
						pk.duplicateSourceSpool = true
					}
				}
				return nil
			})
			pk.disk = max(pk.disk, total)
			// This opt-in synthetic qualification shares a thin cloud
			// volume with other workers. Cancel before any runaway fixture
			// or private job can consume more than the measured budget.
			if pk.disk > 700<<20 || canonicalOnly && pk.duplicateSourceSpool {
				cancel()
			}
			if runtime.GOOS == "linux" {
				rss, children := longProcessTreeRSS(os.Getpid())
				pk.rss = max(pk.rss, rss)
				pk.children = max(pk.children, children)
			}
			select {
			case <-stop:
				summary <- pk
				return
			case <-tick.C:
			}
		}
	}()
	defer func() {
		close(stop)
		pk := <-summary
		t.Logf("sampled logical fixture+job peak %d bytes; sampled test-tree RSS %d bytes, max %d descendants observed (Linux, includes shared pages); duplicate PCM source spool observed=%v; canonical-only=%v", pk.disk, pk.rss, pk.children, pk.duplicateSourceSpool, canonicalOnly)
		if canonicalOnly && pk.duplicateSourceSpool {
			t.Error("canonical-only qualification observed a duplicate source spool")
		}
		if pk.disk > 700<<20 {
			t.Errorf("sampled logical qualification disk cap exceeded: %d", pk.disk)
		}
	}()
	run := func(exe string, args ...string) []byte {
		t.Helper()
		c := exec.CommandContext(ctx, exe, args...)
		b, e := c.CombinedOutput()
		if e != nil {
			t.Fatalf("%s: %v: %.1000s", filepath.Base(exe), e, b)
		}
		return b
	}
	asset := func(path string) DirectAsset {
		t.Helper()
		f, e := os.Open(path)
		if e != nil {
			t.Fatal(e)
		}
		defer f.Close()
		h := sha256.New()
		n, e := io.Copy(h, f)
		if e != nil {
			t.Fatal(e)
		}
		return DirectAsset{Path: path, Bytes: n, SHA256: hex.EncodeToString(h.Sum(nil))}
	}
	vp, ap := filepath.Join(d, "clock-video.mp4"), filepath.Join(d, "tones.wav")
	started := time.Now()
	nFrames, nSamples := sec*30, sec*48000
	run(ff, "-v", "error", "-nostdin", "-n", "-f", "lavfi", "-i", fmt.Sprintf("testsrc2=size=160x90:rate=30:duration=%d", sec), "-vf", "pad=1280:720:560:314:color=gray,setsar=1,format=yuv420p", "-frames:v", fmt.Sprint(nFrames), "-threads", "2", "-filter_threads", "1", "-c:v", "libx264", "-preset", "ultrafast", "-bf", "0", "-g", "60", "-x264-params", "colorprim=bt709:transfer=bt709:colormatrix=bt709:range=tv", "-color_range", "tv", "-color_primaries", "bt709", "-color_trc", "bt709", "-colorspace", "bt709", "-video_track_timescale", "30000", vp)
	tone := fmt.Sprintf("aevalsrc=0.10*sin(2*PI*353*t)|0.08*sin(2*PI*659*t):s=48000:d=%d", sec)
	if canonicalOnly {
		// Author the fixed-layout header independently from the product
		// writer; stream exactly N stereo sample pairs straight into the
		// synthetic WAV (never create a second temporary PCM file).
		n := nSamples * 4
		header := make([]byte, 44)
		copy(header[0:4], "RIFF")
		binary.LittleEndian.PutUint32(header[4:8], uint32(n+36))
		copy(header[8:12], "WAVE")
		copy(header[12:16], "fmt ")
		binary.LittleEndian.PutUint32(header[16:20], 16)
		binary.LittleEndian.PutUint16(header[20:22], 1)
		binary.LittleEndian.PutUint16(header[22:24], 2)
		binary.LittleEndian.PutUint32(header[24:28], 48000)
		binary.LittleEndian.PutUint32(header[28:32], 192000)
		binary.LittleEndian.PutUint16(header[32:34], 4)
		binary.LittleEndian.PutUint16(header[34:36], 16)
		copy(header[36:40], "data")
		binary.LittleEndian.PutUint32(header[40:44], uint32(n))
		f, e := os.OpenFile(ap, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if e != nil {
			t.Fatal(e)
		}
		defer f.Close()
		if e = writeComplete(f, header); e != nil {
			t.Fatal(e)
		}
		c := exec.CommandContext(ctx, ff, "-v", "error", "-nostdin", "-f", "lavfi", "-i", tone, "-threads", "1", "-ac", "2", "-ar", "48000", "-c:a", "pcm_s16le", "-f", "s16le", "pipe:1")
		w := &cappedWriter{w: f, left: n}
		var diag bytes.Buffer
		c.Stdout, c.Stderr = w, &diag
		if e = c.Run(); e != nil || w.n != n {
			t.Fatalf("canonical synthetic PCM %d/%d: %v %.200s", w.n, n, e, diag.String())
		}
		if e = f.Sync(); e != nil {
			t.Fatal(e)
		}
		if e = f.Close(); e != nil {
			t.Fatal(e)
		}
	} else {
		run(ff, "-v", "error", "-nostdin", "-n", "-f", "lavfi", "-i", tone, "-threads", "1", "-ac", "2", "-ar", "48000", "-c:a", "pcm_s16le", ap)
	}
	assets := map[string]DirectAsset{recID(1): asset(vp), recID(2): asset(ap)}
	v, e := DiscoverDirectVideo(ctx, fp, vp, nFrames)
	if e != nil {
		t.Fatal(e)
	}
	zero, one, duration := timeline2.Time{Numerator: 0, Denominator: 1}, timeline2.Time{Numerator: 1, Denominator: 1}, timeline2.Time{Numerator: sec, Denominator: 1}
	rate := timeline2.Time{Numerator: 30, Denominator: 1}
	a := timeline2.Audio{Stream: 0, Codec: "pcm_s16le", Channels: 2, SampleRate: 48000, StartOffset: zero, DurationSamples: nSamples}
	doc := timeline2.Document{SchemaMajor: 2, Profile: timeline2.Profile, Output: timeline2.Output{Width: 1280, Height: 720, FrameRate: rate, SampleRate: 48000, Color: "bt709", BitDepth: 8}, Duration: duration, Sources: []timeline2.Source{{AssetID: recID(1), Video: &v}, {AssetID: recID(2), Audio: &a}}, Tracks: []timeline2.Track{
		{ID: recID(10), Kind: "video", Name: "Clock", Enabled: true, Clips: []timeline2.Clip{{ID: recID(11), AssetID: recID(1), At: zero, Start: zero, End: duration, Speed: one, Enabled: true, Video: &timeline2.VideoEdit{Fit: "contain", OpacityPermille: 1000}}}},
		{ID: recID(20), Kind: "audio", Name: "Calibration tones", Enabled: true, Clips: []timeline2.Clip{{ID: recID(21), AssetID: recID(2), At: zero, Start: zero, End: duration, Speed: one, Enabled: true, Audio: &timeline2.AudioEdit{RateMode: "none", FadeIn: zero, FadeOut: zero}}}}}, Transitions: []timeline2.Transition{}}
	var reserved int64
	releases := 0
	opts := DirectAVOptions{DirectOptions: DirectOptions{JobRoot: jobs, MaxAssetBytes: max(96<<20, nSamples*4+(1<<20)), MaxSpoolBytes: 64 << 20, MaxOutputBytes: 64 << 20, MaxFrames: nFrames, MaxClips: 2, MaxDecodedFrames: 11 * nFrames,
		Reserve: func(_ context.Context, path string, n int64) (func(), error) {
			if path != jobs || reserved != 0 || n > 700<<20 {
				return nil, fmt.Errorf("reservation outside private test job budget")
			}
			reserved = n
			return func() { reserved = 0; releases++ }, nil
		}, OnOrphan: func(*DirectResult) { t.Error("orphan private job") }},
		MaxPCMSpoolBytes: 2 * nSamples * 4, MaxPCMDecodeSamples: 7 * nSamples, MuxReserveBytes: MinAVMuxReserve}
	if canonicalOnly {
		opts.CanonicalPCMOnly = true
		opts.MaxPCMSpoolBytes = nSamples * 4
		if assets[recID(2)].Bytes != nSamples*4+44 {
			t.Fatal("canonical WAV size differs")
		}
		opts.Progress = func(phase string, _, _ int64) {
			if phase == "verify-selected-audio" || phase == "splice-audio" {
				paths, e := filepath.Glob(filepath.Join(jobs, "direct-av-*", "pcm-*.raw"))
				if e != nil || len(paths) != 0 {
					t.Error("canonical-only phase staged duplicate source", "phase", phase, e, paths)
					cancel()
				}
			}
		}
	}
	if sec > 300 {
		if _, e := AdmitDirectAV(doc, opts); e == nil {
			t.Fatal("legacy zero limit was silently raised")
		}
		opts.MaxPresentationSamples = nSamples
	}
	adm, e := AdmitDirectAV(doc, opts)
	if e != nil {
		t.Fatal(e)
	}
	if canonicalOnly && adm.PCMSpoolBytes != nSamples*4 {
		t.Fatal("canonical admission reserved duplicate source PCM", adm.PCMSpoolBytes)
	}
	tools := DirectTools{FFmpeg: ff, FFprobe: fp}
	reject := func(o DirectAVOptions) {
		t.Helper()
		if _, e := AdmitDirectAV(doc, o); e == nil {
			t.Fatal("insufficient admission erroneously accepted")
		}
	}
	o := opts
	o.MaxPresentationSamples = nSamples - 1
	reject(o)
	o = opts
	o.MaxPresentationSamples = -1
	reject(o)
	o = opts
	o.MaxPresentationSamples = timeline2.MaxSamples + 1
	reject(o)
	o = opts
	o.MaxPCMSpoolBytes = adm.PCMSpoolBytes - 1
	reject(o)
	o = opts
	o.MaxDecodedFrames = adm.VideoDecodeFrames - 1
	reject(o)
	// Cancellation after the exact resource reservation, before media work.
	child, stopChild := context.WithCancel(ctx)
	o = opts
	o.Reserve = func(ctx context.Context, p string, n int64) (func(), error) {
		f, e := opts.Reserve(ctx, p, n)
		stopChild()
		return f, e
	}
	if r, e := RenderDirectAV(child, tools, doc, assets, o); e == nil || r != nil {
		t.Fatal("canceled run returned a result")
	}
	stopChild()
	checkClean := func() {
		t.Helper()
		entries, e := os.ReadDir(jobs)
		if e != nil || len(entries) != 0 || reserved != 0 {
			t.Fatalf("unreleased private job %v %d %v", e, reserved, entries)
		}
	}
	checkClean()
	wantedReleases := 2
	// Exercise a real in-flight encoder write separately from preflight cancel.
	// Track only the private job root; never remove the file ourselves.
	if sec == 60 {
		cctx, kill := context.WithTimeout(ctx, 2*time.Minute)
		wrote := make(chan int64, 1)
		done := make(chan struct{})
		go func() {
			defer close(done)
			tick := time.NewTicker(20 * time.Millisecond)
			defer tick.Stop()
			for {
				select {
				case <-cctx.Done():
					return
				case <-tick.C:
					paths, _ := filepath.Glob(filepath.Join(jobs, "direct-av-*", "direct-video-*", "segments.h264"))
					for _, p := range paths {
						if i, e := os.Lstat(p); e == nil && i.Mode().IsRegular() && i.Size() > 0 {
							wrote <- i.Size()
							kill()
							return
						}
					}
				}
			}
		}()
		candidate, ce := RenderDirectAV(cctx, tools, doc, assets, opts)
		kill()
		<-done
		if ce == nil || candidate != nil {
			if candidate != nil {
				candidate.Close()
			}
			t.Fatal("in-flight cancellation admitted output")
		}
		select {
		case n := <-wrote:
			t.Logf("canceled active encoder after observing %d staged H.264 bytes, no result or residual job", n)
		default:
			t.Fatalf("did not exercise a real staged encoder write: %v", ce)
		}
		checkClean()
		wantedReleases++
		if cancelOnly {
			for _, old := range assets {
				if asset(old.Path) != old {
					t.Fatal("cancel changed original")
				}
			}
			if releases != 2 {
				t.Fatalf("canceled runs released %d reservations, want 2", releases)
			}
			return
		}
	}
	renderStart := time.Now()
	r, e := RenderDirectAV(ctx, tools, doc, assets, opts)
	if e != nil {
		t.Fatal(e)
	}
	defer r.Close()
	renderElapsed := time.Since(renderStart)
	if r.Frames != nFrames || r.Audio.PresentedSamples != nSamples || r.Audio.PrimingSamples != 1024 || r.Edit.TerminalPaddingSamples != (1024-nSamples%1024)%1024 || r.Mix == nil || r.Mix.Contributions != nSamples {
		t.Fatalf("incomplete exported receipts: frames=%d samples=%d", r.Frames, r.Audio.PresentedSamples)
	}
	// These external calls are independent from the renderer receipt: count actual
	// decoded frames, verify the audio stream timeline and decode *all* output PCM.
	frameCount := strings.TrimSpace(string(run(fp, "-v", "error", "-threads", "2", "-select_streams", "v:0", "-count_frames", "-show_entries", "stream=nb_read_frames", "-of", "csv=p=0", r.Path)))
	if frameCount != strconv.FormatInt(nFrames, 10) {
		t.Fatalf("independent decoded frame count=%q want=%d", frameCount, nFrames)
	}
	dur := strings.TrimSpace(string(run(fp, "-v", "error", "-select_streams", "a:0", "-show_entries", "stream=time_base,duration_ts", "-of", "csv=p=0", r.Path)))
	if dur != fmt.Sprintf("1/48000,%d", nSamples) {
		t.Fatalf("independent audio clock=%q", dur)
	}
	decode := func(path string) (string, int64) {
		t.Helper()
		c := exec.CommandContext(ctx, ff, "-v", "error", "-threads", "2", "-i", path, "-map", "0:a:0", "-vn", "-sn", "-dn", "-c:a", "pcm_s16le", "-f", "s16le", "pipe:1")
		var diagnostic bytes.Buffer
		c.Stderr = &diagnostic
		rd, e := c.StdoutPipe()
		if e != nil {
			t.Fatal(e)
		}
		if e = c.Start(); e != nil {
			t.Fatal(e)
		}
		h := sha256.New()
		m, e := io.CopyN(h, rd, nSamples*4)
		if e != nil {
			_ = c.Process.Kill()
			_ = c.Wait()
			t.Fatal(e)
		}
		extra, e := io.Copy(io.Discard, rd)
		if e != nil {
			_ = c.Process.Kill()
			_ = c.Wait()
			t.Fatal(e)
		}
		if e = c.Wait(); e != nil {
			t.Fatal(e, diagnostic.String())
		}
		return hex.EncodeToString(h.Sum(nil)), m + extra
	}
	inHash, inBytes := decode(ap)
	outHash, outBytes := decode(r.Path)
	if inBytes != nSamples*4 || inHash != r.Audio.SourcePCMSHA256 || outHash != r.Audio.PresentedPCMSHA256 || outBytes != (nSamples+r.Edit.TerminalPaddingSamples)*4 {
		t.Fatalf("independent audio mismatch: input/output bytes %d/%d", inBytes, outBytes)
	}
	for _, old := range assets {
		if now := asset(old.Path); now != old {
			t.Fatal("original file changed")
		}
	}
	if now := asset(r.Path); now.SHA256 != r.SHA256 || now.Bytes != r.Bytes {
		t.Fatal("export hash mismatch")
	}
	t.Logf("actual %ds 1280x720/30 CFR: %d decoded video frames, %d presented stereo pairs, %d codec padding pairs, source untouched, export %d bytes SHA256 %s; selected inputs %d bytes, reserved %d bytes, render wall %s, fixture+validation wall %s", sec, nFrames, nSamples, r.Edit.TerminalPaddingSamples, r.Bytes, r.SHA256, assets[recID(1)].Bytes+assets[recID(2)].Bytes, adm.ReserveBytes, renderElapsed.Round(time.Millisecond), time.Since(started).Round(time.Millisecond))
	if e = r.Cleanup(); e != nil {
		t.Fatal(e)
	}
	checkClean()
	if releases != wantedReleases {
		t.Fatalf("released %d reservations want %d", releases, wantedReleases)
	}
}

// Linux reports VmRSS in KiB. Some procfs implementations omit task/*/children;
// use only numeric process parent IDs to identify descendants. Read RSS only
// for the selected test tree, and never read process arguments or environment.
func longProcessTreeRSS(root int) (uint64, int) {
	nodes, _ := os.ReadDir("/proc")
	children := map[int][]int{}
	for _, node := range nodes {
		pid, e := strconv.Atoi(node.Name())
		if e != nil || pid < 1 {
			continue
		}
		b, e := os.ReadFile(filepath.Join("/proc", node.Name(), "stat"))
		if e != nil {
			continue
		}
		// stat begins with PID (comm), followed by state and parent ID.
		end := strings.LastIndexByte(string(b), ')')
		if end < 0 {
			continue
		}
		f := strings.Fields(string(b[end+1:]))
		if len(f) < 2 {
			continue
		}
		parent, e := strconv.Atoi(f[1])
		if e == nil && parent != pid {
			children[parent] = append(children[parent], pid)
		}
	}
	var rss uint64
	queue := []int{root}
	seen := map[int]bool{}
	for len(queue) > 0 && len(seen) < 128 {
		pid := queue[0]
		queue = queue[1:]
		if seen[pid] {
			continue
		}
		seen[pid] = true
		b, e := os.ReadFile(filepath.Join("/proc", strconv.Itoa(pid), "status"))
		if e == nil {
			for _, line := range strings.Split(string(b), "\n") {
				if strings.HasPrefix(line, "VmRSS:") {
					f := strings.Fields(line)
					if len(f) == 3 && f[2] == "kB" {
						n, _ := strconv.ParseUint(f[1], 10, 64)
						rss += n * 1024
					}
					break
				}
			}
		}
		queue = append(queue, children[pid]...)
	}
	return rss, max(0, len(seen)-1)
}

// TestFourHourDirectAVArithmeticAdmission uses metadata only. The caller must
// still supply actual verified originals, adequate private disk and exact
// decoder proofs to render. This intentionally reserves no disk or media.
func TestFourHourDirectAVArithmeticAdmission(t *testing.T) {
	fps := int64(240)
	sec := timeline2.MaxDurationSeconds
	frames := timeline2.MaxFrames
	samples := timeline2.MaxSamples
	zero := timeline2.Time{Numerator: 0, Denominator: 1}
	one := timeline2.Time{Numerator: 1, Denominator: 1}
	duration := timeline2.Time{Numerator: sec, Denominator: 1}
	rate := timeline2.Time{Numerator: fps, Denominator: 1}
	v := timeline2.Video{Stream: 0, Codec: "h264", Width: 3840, Height: 2160, Rotation: 0, Color: "bt709", BitDepth: 8, PixelAspect: one, TimeBase: timeline2.Time{Numerator: 1, Denominator: fps * 1000}, DurationTicks: frames * 1000, FrameCount: frames, Timing: "cfr", FrameRate: &rate}
	audio := timeline2.Audio{Stream: 0, Codec: "pcm_s16le", Channels: 2, SampleRate: 48000, StartOffset: zero, DurationSamples: samples}
	doc := timeline2.Document{SchemaMajor: 2, Profile: timeline2.Profile, Output: timeline2.Output{Width: 3840, Height: 2160, FrameRate: rate, SampleRate: 48000, Color: "bt709", BitDepth: 8}, Duration: duration, Sources: []timeline2.Source{{AssetID: recID(1), Video: &v}, {AssetID: recID(2), Audio: &audio}}, Tracks: []timeline2.Track{
		{ID: recID(10), Kind: "video", Name: "Hypothetical four-hour video", Enabled: true, Clips: []timeline2.Clip{{ID: recID(11), AssetID: recID(1), At: zero, Start: zero, End: duration, Speed: one, Enabled: true, Video: &timeline2.VideoEdit{Fit: "contain", OpacityPermille: 1000}}}},
		{ID: recID(20), Kind: "audio", Name: "Hypothetical four-hour stereo", Enabled: true, Clips: []timeline2.Clip{{ID: recID(21), AssetID: recID(2), At: zero, Start: zero, End: duration, Speed: one, Enabled: true, Audio: &timeline2.AudioEdit{RateMode: "none", FadeIn: zero, FadeOut: zero}}}}}, Transitions: []timeline2.Transition{}}
	o := DirectAVOptions{DirectOptions: DirectOptions{MaxAssetBytes: 64 << 30, MaxSpoolBytes: 64 << 30, MaxOutputBytes: 64 << 30, MaxFrames: frames, MaxClips: 2, MaxDecodedFrames: frames * 11}, MaxPCMSpoolBytes: 2 * samples * 4, MaxPCMDecodeSamples: 7 * samples, MuxReserveBytes: MinAVMuxReserve, MaxPresentationSamples: samples}
	a, e := AdmitDirectAV(doc, o)
	if e != nil {
		t.Fatal(e)
	}
	pad := (1024 - samples%1024) % 1024
	if a.Composite || a.Plan.Frames != 3456000 || a.Plan.Samples != 691200000 || a.PCMSpoolBytes != 5529600000 || a.PCMDecodeSamples != 6*samples+2*pad+1024 || a.VideoDecodeFrames != 38016000 || a.ReserveBytes != (3*int64(64)<<30)+2*samples*4+MinAVMuxReserve {
		t.Fatal("four-hour budget arithmetic differs", a)
	}
	reject := func(x DirectAVOptions) {
		t.Helper()
		if _, e := AdmitDirectAV(doc, x); e == nil {
			t.Fatal("unsafe four-hour admission")
		}
	}
	x := o
	x.MaxPresentationSamples = 0
	reject(x)
	x = o
	x.MaxPresentationSamples = samples - 1
	reject(x)
	x = o
	x.MaxPresentationSamples = samples + 1
	reject(x)
	x = o
	x.MaxPresentationSamples = -1
	reject(x)
	x = o
	x.MaxPCMSpoolBytes = a.PCMSpoolBytes - 1
	reject(x)
	x = o
	x.MaxPCMDecodeSamples = a.PCMDecodeSamples - 1
	reject(x)
	x = o
	x.MaxDecodedFrames = a.VideoDecodeFrames - 1
	reject(x)
	x = o
	x.MaxFrames = frames - 1
	reject(x)
	x = o
	x.MaxPCMSpoolBytes = 512 << 20
	reject(x)
	// Both terms separately fit int64 but their combined reservation
	// must be rejected before any real storage callback.
	x = o
	x.MaxSpoolBytes = 1 << 62
	x.MaxOutputBytes = 1 << 62
	reject(x)
	t.Logf("ARITHMETIC ONLY: 4h 4K240, %d editorial frames, %d audio samples, %d PCM bytes, %d frame-work, %d hypothetical reserved bytes, legacy default rejects", a.Plan.Frames, a.Plan.Samples, a.PCMSpoolBytes, a.VideoDecodeFrames, a.ReserveBytes)
	canonical := o
	canonical.CanonicalPCMOnly = true
	canonical.MaxPCMSpoolBytes = samples * 4
	v2, e := AdmitDirectAV(doc, canonical)
	if e != nil || v2.PCMSpoolBytes != 2764800000 || v2.PCMDecodeSamples != a.PCMDecodeSamples || v2.ReserveBytes != a.ReserveBytes-samples*4 {
		t.Fatal("four-hour canonical budget differs", v2, e)
	}
	x = canonical
	x.MaxPCMSpoolBytes = v2.PCMSpoolBytes - 1
	reject(x)
	x = canonical
	x.MaxPCMSpoolBytes = 512 << 20
	reject(x)
	t.Logf("ARITHMETIC ONLY: same 4h canonical-only admission halves copied/mixed PCM budget to %d bytes; %d hypothetical total reserved bytes, unchanged decode-work", v2.PCMSpoolBytes, v2.ReserveBytes)
	// Exact legacy boundary: trimmed presentation is 300 seconds even if
	// the immutable catalog's originals are four hours long. One more
	// output frame is refused, and only explicit authorization can admit it.
	legacy := o
	legacy.MaxPresentationSamples = 0
	doc.Duration = timeline2.Time{Numerator: 300, Denominator: 1}
	for i := range doc.Tracks {
		doc.Tracks[i].Clips[0].End = doc.Duration
	}
	l, e := AdmitDirectAV(doc, legacy)
	if e != nil || l.Plan.Samples != MaxDirectAVSamples {
		t.Fatal("legacy 300s boundary differs", e)
	}
	doc.Duration = timeline2.Time{Numerator: 300*fps + 1, Denominator: fps}
	for i := range doc.Tracks {
		doc.Tracks[i].Clips[0].End = doc.Duration
	}
	if _, e = AdmitDirectAV(doc, legacy); e == nil {
		t.Fatal("legacy accepted one extra frame")
	}
	legacy.MaxPresentationSamples = MaxDirectAVSamples + 48000/fps
	if l, e = AdmitDirectAV(doc, legacy); e != nil || l.Plan.Samples != MaxDirectAVSamples+48000/fps {
		t.Fatal("exact explicit extension differs", e)
	}
}

// TestOneHourStreamedAVSparseQualification defaults to a real one-hour
// low-complexity 720p30 synthetic timeline; the independent two-hour opt-in
// uses the same proofs and storage guards. Disk admission remains based on
// exact byte ceilings; sparse allocation is only a test-fixture technique,
// never a claim that arbitrary source/output footage needs little storage.
func TestOneHourStreamedAVSparseQualification(t *testing.T) {
	if testing.Short() || os.Getenv("CUT_TEST_HOUR") != "1" {
		t.Skip("set CUT_TEST_HOUR=1 explicitly")
	}
	if runtime.GOOS != "linux" {
		t.Skip("this cloud storage guard uses GNU du/df; no native claim")
	}
	ff, fp := os.Getenv("CUT_TEST_FFMPEG"), os.Getenv("CUT_TEST_FFPROBE")
	root := os.Getenv("CUT_TEST_HOUR_ROOT")
	if !filepath.IsAbs(ff) || !filepath.IsAbs(fp) || !filepath.IsAbs(root) || filepath.Clean(root) != root {
		t.Fatal("explicit media tools and absolute private test storage root required")
	}
	ri, e := os.Lstat(root)
	if e != nil || !ri.IsDir() || ri.Mode()&os.ModeSymlink != 0 {
		t.Fatal("ordinary test root", e)
	}
	sec := int64(3600)
	timeout := 70 * time.Minute
	switch duration := os.Getenv("CUT_TEST_HOUR_SECONDS"); duration {
	case "", "3600":
	case "7200":
		sec = 7200
		timeout = 43 * time.Minute
	default:
		t.Fatal("choose explicit CUT_TEST_HOUR_SECONDS=3600 or 7200")
	}
	if sec < 3600 || sec > timeline2.MaxDurationSeconds {
		t.Fatal("long sparse fixture outside finite four-hour editorial ceiling")
	}
	nFrames, nSamples := sec*30, sec*48000
	saveSource := os.Getenv("CUT_TEST_HOUR_SAVE_SOURCE") == "1"
	resumeDir, resumeSHA := os.Getenv("CUT_TEST_HOUR_RESUME_DIR"), os.Getenv("CUT_TEST_HOUR_RESUME_SHA256")
	if (saveSource || resumeDir != "" || resumeSHA != "") && sec != 7200 {
		t.Fatal("checkpoint only for explicit two-hour synthetic test")
	}
	if (resumeDir == "") != (resumeSHA == "") || saveSource && resumeDir != "" {
		t.Fatal("explicit mutually exclusive source save or trusted resume")
	}

	maxAsset := max(int64(1<<30), nSamples*4+44)
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	d, e := os.MkdirTemp(root, "hour-stream-qualification-")
	if e != nil {
		t.Fatal(e)
	}
	identity, e := os.Lstat(d)
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() {
		i, e := os.Lstat(d)
		if e != nil || !i.IsDir() || i.Mode()&os.ModeSymlink != 0 || !os.SameFile(identity, i) {
			t.Error("fixture cleanup identity unconfirmed", e)
			return
		}
		if e = os.RemoveAll(d); e != nil {
			t.Error("fixture cleanup failed", e)
		}
	})
	jobs := filepath.Join(d, "jobs")
	if e = os.Mkdir(jobs, 0700); e != nil {
		t.Fatal(e)
	}
	const (
		freeFloor       uint64 = 500 << 20
		physicalCeiling uint64 = 650 << 20
	)
	// GNU du counts allocated blocks rather than apparent sparse file size.
	// df is queried on the SAME volume as all fixtures and render output.
	free := func() (uint64, error) {
		c, stop := context.WithTimeout(context.Background(), 3*time.Second)
		defer stop()
		b, e := exec.CommandContext(c, "/usr/bin/df", "-PB1", "--", d).Output()
		if e != nil {
			return 0, e
		}
		lines := strings.Split(strings.TrimSpace(string(b)), "\n")
		if len(lines) < 2 {
			return 0, fmt.Errorf("df response missing")
		}
		f := strings.Fields(lines[len(lines)-1])
		if len(f) < 5 {
			return 0, fmt.Errorf("df allocation fields missing")
		}
		return strconv.ParseUint(f[3], 10, 64)
	}
	physical := func() (uint64, error) {
		c, stop := context.WithTimeout(context.Background(), 3*time.Second)
		defer stop()
		b, e := exec.CommandContext(c, "/usr/bin/du", "-s", "-B1", "--", d).Output()
		if e != nil {
			return 0, e
		}
		f := strings.Fields(string(b))
		if len(f) < 1 {
			return 0, fmt.Errorf("du allocation fields missing")
		}
		return strconv.ParseUint(f[0], 10, 64)
	}
	before, e := free()
	if e != nil || before < freeFloor+(600<<20) {
		t.Fatalf("insufficient free space for guarded hour job: %d %v", before, e)
	}
	type hourPeaks struct {
		phys, logical, rss, minFree uint64
		children                    int
		sourceSpool, mixSpool       bool
		guard                       string
	}
	stop := make(chan struct{})
	endMonitor := make(chan hourPeaks, 1)
	go func() {
		peak := hourPeaks{minFree: before}
		tick := time.NewTicker(500 * time.Millisecond)
		defer tick.Stop()
		for {
			var logical uint64
			_ = filepath.WalkDir(d, func(p string, x fs.DirEntry, e error) error {
				if e != nil || x.IsDir() || x.Type()&os.ModeSymlink != 0 {
					return nil
				}
				if i, e := x.Info(); e == nil && i.Mode().IsRegular() {
					logical += uint64(i.Size())
					name := x.Name()
					if strings.HasPrefix(name, "pcm-") && strings.HasSuffix(name, ".raw") {
						peak.sourceSpool = true
					}
					if name == "mixed.pcm" {
						peak.mixSpool = true
					}
				}
				return nil
			})
			peak.logical = max(peak.logical, logical)
			allocated, e := physical()
			// A completed job stage may remove a file between du's directory
			// walk and stat. Retry once, then fail closed on unavailable
			// allocation evidence instead of silently skipping a sample.
			if e != nil {
				time.Sleep(50 * time.Millisecond)
				allocated, e = physical()
			}
			available, f := free()
			if e != nil || f != nil {
				peak.guard = "physical/free monitoring unavailable"
			} else {
				peak.phys = max(peak.phys, allocated)
				peak.minFree = min(peak.minFree, available)
				if peak.phys > physicalCeiling {
					peak.guard = fmt.Sprintf("physical cap reached: %d", peak.phys)
				}
				if peak.minFree < freeFloor {
					peak.guard = fmt.Sprintf("free-space floor reached: %d", peak.minFree)
				}
			}
			if peak.sourceSpool || peak.mixSpool {
				peak.guard = "forbidden source/mixed PCM spool observed"
			}
			if peak.guard != "" {
				cancel()
			}
			rss, children := longProcessTreeRSS(os.Getpid())
			peak.rss = max(peak.rss, rss)
			peak.children = max(peak.children, children)
			select {
			case <-stop:
				endMonitor <- peak
				return
			case <-tick.C:
			}
		}
	}()
	defer func() {
		close(stop)
		p := <-endMonitor
		t.Logf("hour guard: sampled physical peak %d bytes, logical peak %d bytes, minimum same-volume free %d bytes, process tree RSS %d bytes (max %d descendant processes), duplicate source PCM=%v mixed PCM=%v, guard=%q", p.phys, p.logical, p.minFree, p.rss, p.children, p.sourceSpool, p.mixSpool, p.guard)
		if p.guard != "" {
			t.Errorf("hour storage/proof guard: %s", p.guard)
		}
	}()
	run := func(exe string, args ...string) []byte {
		t.Helper()
		c := exec.CommandContext(ctx, exe, args...)
		b, e := c.CombinedOutput()
		if e != nil {
			t.Fatalf("%s: %v: %.500s", filepath.Base(exe), e, b)
		}
		return b
	}
	asset := func(path string, maxBytes int64) DirectAsset {
		t.Helper()
		f, e := os.Open(path)
		if e != nil {
			t.Fatal(e)
		}
		defer f.Close()
		st, e := f.Stat()
		if e != nil || !st.Mode().IsRegular() || st.Size() < 1 || st.Size() > maxBytes {
			t.Fatal("invalid fixture size", e)
		}
		h := sha256.New()
		n, e := io.Copy(h, f)
		if e != nil || n != st.Size() {
			t.Fatal("fixture digest", e, n)
		}
		return DirectAsset{Path: path, Bytes: n, SHA256: hex.EncodeToString(h.Sum(nil))}
	}
	vp, ap := filepath.Join(d, "hour-video.mp4"), filepath.Join(d, "hour-sparse.wav")
	start := time.Now()
	// Independent fixed 44-byte PCM header and exact sparse logical file.
	// No product WAV construction helper and no unbounded PCM byte slice.
	n := nSamples * 4
	header := make([]byte, 44)
	copy(header[:4], "RIFF")
	binary.LittleEndian.PutUint32(header[4:8], uint32(n+36))
	copy(header[8:12], "WAVE")
	copy(header[12:16], "fmt ")
	binary.LittleEndian.PutUint32(header[16:20], 16)
	binary.LittleEndian.PutUint16(header[20:22], 1)
	binary.LittleEndian.PutUint16(header[22:24], 2)
	binary.LittleEndian.PutUint32(header[24:28], 48000)
	binary.LittleEndian.PutUint32(header[28:32], 192000)
	binary.LittleEndian.PutUint16(header[32:34], 4)
	binary.LittleEndian.PutUint16(header[34:36], 16)
	copy(header[36:40], "data")
	binary.LittleEndian.PutUint32(header[40:44], uint32(n))
	f, e := os.OpenFile(ap, os.O_RDWR|os.O_CREATE|os.O_EXCL, 0600)
	if e != nil {
		t.Fatal(e)
	}
	defer f.Close()
	if e = writeComplete(f, header); e != nil {
		t.Fatal(e)
	}
	if e = f.Truncate(n + 44); e != nil {
		t.Fatal(e)
	}
	nBlocks, e := physical()
	if e != nil || nBlocks > 8<<20 {
		t.Fatalf("fixture filesystem did not allocate sparse holes: physical=%d err=%v", nBlocks, e)
	}
	const burstPairs = 2 * 48000
	burst := make([]byte, burstPairs*4)
	nonzero := int64(0)
	bursts := int(sec / 60)
	for k := 0; k <= bursts; k++ {
		if e = ctx.Err(); e != nil {
			t.Fatal(e)
		}
		at := int64(k*60+30) * 48000
		if k == bursts {
			at = nSamples - burstPairs
		}
		f1, f2 := 353+float64(k%5)*37, 659+float64(k%7)*19
		for j := 0; j < burstPairs; j++ {
			// Raised cosine attack/release avoids a discontinuity into the
			// exact silent hole and supports independent AAC silence gates.
			env := 1.0
			const fade = 4000
			if j < fade {
				env = 0.5 - 0.5*math.Cos(math.Pi*float64(j)/fade)
			}
			if j >= burstPairs-fade {
				env = 0.5 - 0.5*math.Cos(math.Pi*float64(burstPairs-1-j)/fade)
			}
			a := int16(math.Round(7000 * env * math.Sin(2*math.Pi*f1*float64(j)/48000)))
			b := int16(math.Round(5500 * env * math.Sin(2*math.Pi*f2*float64(j)/48000)))
			binary.LittleEndian.PutUint16(burst[j*4:j*4+2], uint16(a))
			binary.LittleEndian.PutUint16(burst[j*4+2:j*4+4], uint16(b))
			if a != 0 || b != 0 {
				nonzero++
			}
		}
		x, e := f.WriteAt(burst, 44+at*4)
		if e != nil || x != len(burst) {
			t.Fatal("sparse tone burst write", k, x, e)
		}
	}
	if e = f.Sync(); e != nil {
		t.Fatal(e)
	}
	if e = f.Close(); e != nil {
		t.Fatal(e)
	}
	allocated, e := physical()
	if e != nil || allocated > uint64(40<<20)*uint64(sec/3600) || nonzero < 5_000_000*sec/3600 {
		t.Fatal("nontrivial sparse WAV allocation/energy differs", allocated, nonzero, e)
	}
	t.Logf("hour fixture: exact %d-byte sparse canonical WAV, %d nonzero synthetic stereo pairs, allocated directory bytes %d; starting source setup", 44+n, nonzero, allocated)
	// Actual full-duration coded source frames; static background plus two
	// deterministic independently authored sparse changes, not a duration
	// metadata patch or looped final file. GOP/direct decode proof retained.
	recipeArgs := []string{"-v", "error", "-nostdin", "-n", "-f", "lavfi", "-i", fmt.Sprintf("color=c=gray:s=1280x720:r=30:d=%d", sec), "-vf", "drawbox=x=100:y=100:w=160:h=90:color=white:t=fill:enable='lt(mod(t,60),2)',drawbox=x=900:y=530:w=90:h=90:color=blue:t=fill:enable='lt(mod(t,97),3)',setsar=1,format=yuv420p", "-frames:v", fmt.Sprint(nFrames), "-threads", "2", "-filter_threads", "1", "-c:v", "libx264", "-preset", "ultrafast", "-bf", "0", "-g", "300", "-x264-params", "colorprim=bt709:transfer=bt709:colormatrix=bt709:range=tv", "-color_range", "tv", "-color_primaries", "bt709", "-color_trc", "bt709", "-colorspace", "bt709", "-video_track_timescale", "30000"}
	recipeSHA := longSyntheticRecipeDigest(recipeArgs)
	var checkpointDir string
	var sourceReceipt longSyntheticSourceReceipt
	if resumeDir != "" {
		sourceReceipt, e = longSyntheticReadReceipt(root, resumeDir, resumeSHA, recipeSHA)
		if e != nil {
			t.Fatal(e)
		}
		if e = longSyntheticCopy(ctx, filepath.Join(resumeDir, "hour-video.mp4"), vp, sourceReceipt.Bytes, sourceReceipt.SHA256); e != nil {
			t.Fatal(e)
		}
		t.Logf("restored exact synthetic 2h source SHA %s: full independent CFR discovery still required", sourceReceipt.SHA256)
	} else {
		run(ff, append(append([]string{}, recipeArgs...), vp)...)
	}
	videoAsset := asset(vp, maxAsset)
	if resumeDir != "" && (videoAsset.SHA256 != sourceReceipt.SHA256 || videoAsset.Bytes != sourceReceipt.Bytes) {
		t.Fatal("resumed synthetic source changed")
	}
	if saveSource {
		avail, err := free()
		if err != nil || avail < freeFloor+uint64(longSyntheticMaxVideo) {
			t.Fatal("insufficient checkpoint storage", avail, err)
		}
		checkpointDir, e = os.MkdirTemp(root, "hour-source-checkpoint-")
		if e != nil {
			t.Fatal(e)
		}
		sourceReceipt = longSyntheticSourceReceipt{RecipeID: longSyntheticRecipeID, RecipeSHA256: recipeSHA, Seconds: sec, Frames: nFrames, Width: 1280, Height: 720, FPS: 30, Bytes: videoAsset.Bytes, SHA256: videoAsset.SHA256}
		if e = longSyntheticCopy(ctx, vp, filepath.Join(checkpointDir, "hour-video.mp4"), sourceReceipt.Bytes, sourceReceipt.SHA256); e != nil {
			t.Fatal(e)
		}
		if e = longWriteReceipt(filepath.Join(checkpointDir, "source-receipt.json"), sourceReceipt); e != nil {
			t.Fatal(e)
		}
		t.Logf("PRIVATE SYNTHETIC SOURCE CHECKPOINT READY: %s; SHA256 %s; bytes %d; source decode/admission still pending", checkpointDir, sourceReceipt.SHA256, sourceReceipt.Bytes)
	}
	id1, id2 := recID(1), recID(2)
	assets := map[string]DirectAsset{id1: videoAsset, id2: asset(ap, maxAsset)}

	if assets[id2].Bytes != n+44 {
		t.Fatal("source WAV count differs")
	}
	t.Logf("hour fixture encoded: actual source bytes video=%d audio logical=%d; discovering %d exact CFR frames", assets[id1].Bytes, assets[id2].Bytes, nFrames)
	v, e := DiscoverDirectVideo(ctx, fp, vp, nFrames)
	if e != nil {
		t.Fatal(e)
	}
	if v.FrameCount != nFrames || v.Width != 1280 || v.Height != 720 || v.FrameRate == nil || v.FrameRate.Numerator != 30 || v.FrameRate.Denominator != 1 || v.TimeBase.Numerator != 1 || v.TimeBase.Denominator != 30000 || v.DurationTicks != nFrames*1000 || v.FirstPTSTicks != 0 {
		t.Fatal("synthetic source exact decoded CFR geometry/clock differs")
	}
	if checkpointDir != "" {
		proof := map[string]any{"status": "PARTIAL_SOURCE_DECODE_ONLY_NOT_EXPORT", "sourceSha256": sourceReceipt.SHA256, "actualFrames": v.FrameCount, "width": v.Width, "height": v.Height, "timeBase": v.TimeBase, "durationTicks": v.DurationTicks}
		if e = longWriteReceipt(filepath.Join(checkpointDir, "source-decode.json"), proof); e != nil {
			t.Fatal(e)
		}
		t.Logf("PARTIAL SYNTHETIC SOURCE DECODE VERIFIED: %s", checkpointDir)
	}

	zero := timeline2.Time{Denominator: 1}
	one := timeline2.Time{Numerator: 1, Denominator: 1}
	duration := timeline2.Time{Numerator: sec, Denominator: 1}
	rate := timeline2.Time{Numerator: 30, Denominator: 1}
	a := timeline2.Audio{Stream: 0, Codec: "pcm_s16le", Channels: 2, SampleRate: 48000, StartOffset: zero, DurationSamples: nSamples}
	doc := timeline2.Document{SchemaMajor: 2, Profile: timeline2.Profile, Output: timeline2.Output{Width: 1280, Height: 720, FrameRate: rate, SampleRate: 48000, Color: "bt709", BitDepth: 8}, Duration: duration, Sources: []timeline2.Source{{AssetID: id1, Video: &v}, {AssetID: id2, Audio: &a}}, Tracks: []timeline2.Track{{ID: recID(10), Kind: "video", Name: "Actual hour video", Enabled: true, Clips: []timeline2.Clip{{ID: recID(11), AssetID: id1, At: zero, Start: zero, End: duration, Speed: one, Enabled: true, Video: &timeline2.VideoEdit{Fit: "contain", OpacityPermille: 1000}}}}, {ID: recID(20), Kind: "audio", Name: "Actual hour sparse tones", Enabled: true, Clips: []timeline2.Clip{{ID: recID(21), AssetID: id2, At: zero, Start: zero, End: duration, Speed: one, Enabled: true, Audio: &timeline2.AudioEdit{RateMode: "none", FadeIn: zero, FadeOut: zero}}}}}, Transitions: []timeline2.Transition{}}
	var reservation int64
	reserves, releases := 0, 0
	lastPhase := ""
	opts := DirectAVOptions{DirectOptions: DirectOptions{JobRoot: jobs, MaxAssetBytes: maxAsset, MaxSpoolBytes: 96 << 20, MaxOutputBytes: 128 << 20, MaxFrames: nFrames, MaxClips: 2, MaxDecodedFrames: 11 * nFrames,
		Reserve: func(c context.Context, path string, k int64) (func(), error) {
			if c.Err() != nil {
				return nil, c.Err()
			}
			avail, e := free()
			if path != jobs || reservation != 0 || k < 1 || k > 512<<20 || e != nil || avail < freeFloor+uint64(k) {
				return nil, fmt.Errorf("hour reservation unavailable k=%d available=%d err=%v", k, avail, e)
			}
			reservation = k
			reserves++
			return func() { reservation = 0; releases++ }, nil
		},
		OnOrphan: func(*DirectResult) { t.Error("hour private job orphan") },
		Progress: func(phase string, n, total int64) {
			// In addition to the continuous monitor, ensure each actual
			// stage and proof boundary is free of either PCM staging file.
			_ = filepath.WalkDir(jobs, func(p string, d fs.DirEntry, e error) error {
				if e != nil {
					return nil
				}
				if !d.IsDir() {
					name := d.Name()
					if name == "mixed.pcm" || strings.HasPrefix(name, "pcm-") && strings.HasSuffix(name, ".raw") {
						t.Errorf("forbidden PCM stage %q at phase %q", name, phase)
						cancel()
					}
				}
				return nil
			})
			if phase != lastPhase || n == total {
				t.Logf("hour phase %s %d/%d elapsed=%v", phase, n, total, time.Since(start).Round(time.Second))
				lastPhase = phase
			}
		}}, MaxPCMSpoolBytes: 1, MaxPCMDecodeSamples: 7 * nSamples, MuxReserveBytes: MinAVMuxReserve, MaxPresentationSamples: nSamples, CanonicalPCMOnly: true, StreamMixedPCM: true, MaxMixWorkPairs: 4 * nSamples}
	adm, e := AdmitDirectAV(doc, opts)
	if e != nil {
		t.Fatal(e)
	}
	if adm.PCMSpoolBytes != 0 || adm.MixWorkPairs != 4*nSamples || adm.VideoDecodeFrames != 11*nFrames || adm.Plan.Samples != nSamples {
		t.Fatal("hour streaming admission differs", adm)
	}
	reject := func(o DirectAVOptions) {
		t.Helper()
		if _, e := AdmitDirectAV(doc, o); e == nil {
			t.Fatal("unsafe hour admission accepted")
		}
	}
	x := opts
	x.MaxPresentationSamples = 0
	reject(x)
	x = opts
	x.MaxPresentationSamples = nSamples - 1
	reject(x)
	x = opts
	x.CanonicalPCMOnly = false
	reject(x)
	x = opts
	x.StreamMixedPCM = false
	reject(x)
	x = opts
	x.MaxMixWorkPairs = adm.MixWorkPairs - 1
	reject(x)
	x = opts
	x.MaxDecodedFrames = adm.VideoDecodeFrames - 1
	reject(x)
	x = opts
	x.MaxPCMDecodeSamples = adm.PCMDecodeSamples - 1
	reject(x)
	tools := DirectTools{ff, fp}
	// Canceled reservation must be released without media work or leftovers.
	c, stopCanceled := context.WithCancel(ctx)
	x = opts
	x.Reserve = func(c context.Context, p string, k int64) (func(), error) {
		r, e := opts.Reserve(c, p, k)
		stopCanceled()
		return r, e
	}
	if r, e := RenderDirectAV(c, tools, doc, assets, x); e == nil || r != nil {
		t.Fatal("canceled hour render returned result")
	}
	stopCanceled()
	clean := func() {
		t.Helper()
		entries, e := os.ReadDir(jobs)
		if e != nil || len(entries) != 0 || reservation != 0 || reserves != releases {
			t.Fatal("residual hour job", e, entries, reservation, reserves, releases)
		}
	}
	clean()

	if checkpointDir != "" {
		proof := map[string]any{"status": "PARTIAL_SOURCE_DECODE_AND_ARITHMETIC_ADMISSION_ONLY_NOT_EXPORT", "sourceSha256": sourceReceipt.SHA256, "actualFrames": v.FrameCount, "plannedPresentationPairs": adm.Plan.Samples, "pcmSpoolBytes": adm.PCMSpoolBytes, "repeatMixWorkPairs": adm.MixWorkPairs, "reservedBytes": adm.ReserveBytes, "canceledReservationReleased": true}
		if e = longWriteReceipt(filepath.Join(checkpointDir, "source-admission.json"), proof); e != nil {
			t.Fatal(e)
		}
		t.Logf("PARTIAL SYNTHETIC SOURCE ADMISSION VERIFIED: %s", checkpointDir)
	}
	t.Logf("hour admitted exact %d frames / %d stereo sample pairs, zero PCM staging bytes, %d repeat mix work pairs, %d reserved bytes; starting real export", nFrames, nSamples, adm.MixWorkPairs, adm.ReserveBytes)
	renderStart := time.Now()
	r, e := RenderDirectAV(ctx, tools, doc, assets, opts)
	if e != nil {
		t.Fatal(e)
	}
	defer r.Close()
	renderElapsed := time.Since(renderStart)
	pad := (1024 - nSamples%1024) % 1024
	if !r.StreamedPCM || r.Frames != nFrames || r.Width != 1280 || r.Height != 720 || r.Rate != rate || r.Audio.PresentedSamples != nSamples || r.Audio.PrimingSamples != 1024 || r.Edit.TerminalPaddingSamples != pad || r.Mix == nil || r.Mix.Contributions != nSamples || !validDigest(r.VideoPacketSHA256) {
		t.Fatal("hour proof incomplete", r)
	}
	// Independent ffprobe decoded video and packet counts, exact duration
	// ticks and time base, in addition to the production per-frame/packet
	// payload hashes and source/output fidelity proofs.
	b := run(fp, "-v", "error", "-threads", "2", "-select_streams", "v:0", "-count_frames", "-count_packets", "-show_entries", "stream=width,height,avg_frame_rate,time_base,duration_ts,nb_read_frames,nb_read_packets", "-of", "json", r.Path)
	var video struct {
		Streams []struct {
			Width, Height int
			Rate          string `json:"avg_frame_rate"`
			Clock         string `json:"time_base"`
			Ticks         int64  `json:"duration_ts"`
			Frames        string `json:"nb_read_frames"`
			Packets       string `json:"nb_read_packets"`
		} `json:"streams"`
	}
	if e = json.Unmarshal(b, &video); e != nil || len(video.Streams) != 1 {
		t.Fatal("independent hour video inventory", e, string(b))
	}
	s := video.Streams[0]
	if s.Width != 1280 || s.Height != 720 || s.Rate != "30/1" || s.Clock != "1/30000" || s.Ticks != nFrames*1000 || s.Frames != fmt.Sprint(nFrames) || s.Packets != fmt.Sprint(nFrames) {
		t.Fatal("independent hour video count/clock", s)
	}
	ad := strings.TrimSpace(string(run(fp, "-v", "error", "-select_streams", "a:0", "-show_entries", "stream=time_base,duration_ts", "-of", "csv=p=0", r.Path)))
	if ad != fmt.Sprintf("1/48000,%d", nSamples) {
		t.Fatal("independent hour audio clock", ad)
	}
	decode := func(path string) (string, int64) {
		t.Helper()
		c := exec.CommandContext(ctx, ff, "-v", "error", "-threads", "2", "-i", path, "-map", "0:a:0", "-vn", "-sn", "-dn", "-c:a", "pcm_s16le", "-f", "s16le", "pipe:1")
		var diag bytes.Buffer
		c.Stderr = &diag
		rd, e := c.StdoutPipe()
		if e != nil {
			t.Fatal(e)
		}
		if e = c.Start(); e != nil {
			t.Fatal(e)
		}
		h := sha256.New()
		m, e := io.CopyN(h, rd, nSamples*4)
		if e != nil {
			_ = c.Process.Kill()
			_ = c.Wait()
			t.Fatal(e)
		}
		extra, e := io.Copy(io.Discard, rd)
		if e != nil {
			_ = c.Process.Kill()
			_ = c.Wait()
			t.Fatal(e)
		}
		if e = c.Wait(); e != nil {
			t.Fatal(e, diag.String())
		}
		return hex.EncodeToString(h.Sum(nil)), m + extra
	}
	origHash, origBytes := decode(ap)
	outHash, outBytes := decode(r.Path)
	if origBytes != nSamples*4 || origHash != r.Audio.SourcePCMSHA256 || outHash != r.Audio.PresentedPCMSHA256 || outBytes != (nSamples+pad)*4 {
		t.Fatal("independent hour complete audio hash/count mismatch", origBytes, outBytes)
	}
	for _, a := range assets {
		if now := asset(a.Path, maxAsset); now != a {
			t.Fatal("hour original changed", a.Path)
		}
	}
	if now := asset(r.Path, opts.MaxOutputBytes); now.SHA256 != r.SHA256 || now.Bytes != r.Bytes {
		t.Fatal("hour final candidate changed")
	}
	t.Logf("ACTUAL %d SECONDS 720p30: %d independently decoded frames and packets; %d exact stereo presentation pairs, %d terminal codec pad, independently decoded source and presented PCM match their respective SHA receipts; source files untouched; streamed mix, zero PCM staging; final %d bytes SHA %s, video packet SHA %s, correlation %v RMS ratio %v, render wall %v, complete fixture+proof wall %v", sec, nFrames, nSamples, pad, r.Bytes, r.SHA256, r.VideoPacketSHA256, r.Audio.Correlation, r.Audio.RMSRatio, renderElapsed, time.Since(start))
	if e = r.Cleanup(); e != nil {
		t.Fatal(e)
	}
	clean()
	if reserves != 2 || releases != 2 {
		t.Fatal("hour reservation lifecycle differs", reserves, releases)
	}
}

const longSyntheticRecipeID = "cut.synthetic.sparse-boxes.720p30.v1"
const longSyntheticMaxVideo = int64(16 << 20)

type longSyntheticSourceReceipt struct {
	RecipeID     string `json:"recipeId"`
	RecipeSHA256 string `json:"recipeSha256"`
	Seconds      int64  `json:"seconds"`
	Frames       int64  `json:"frames"`
	Width        int    `json:"width"`
	Height       int    `json:"height"`
	FPS          int    `json:"fps"`
	Bytes        int64  `json:"bytes"`
	SHA256       string `json:"sha256"`
}

func longSyntheticRecipeDigest(args []string) string {
	b, _ := json.Marshal(args)
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}
func longWriteReceipt(path string, value any) error {
	b, e := json.Marshal(value)
	if e != nil {
		return e
	}
	if len(b) > 4096 {
		return fmt.Errorf("long synthetic receipt exceeds cap")
	}
	f, e := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if e != nil {
		return e
	}
	defer f.Close()
	if e = writeComplete(f, append(b, '\n')); e != nil {
		return e
	}
	if e = f.Sync(); e != nil {
		return e
	}
	if e = f.Close(); e != nil {
		return e
	}
	return os.Chmod(path, 0400)
}
func longSyntheticCopy(ctx context.Context, src, dst string, n int64, expected string) error {
	if n < 1 || n > longSyntheticMaxVideo || !validDigest(expected) {
		return fmt.Errorf("invalid long synthetic source receipt")
	}
	h, st, e := digestOrdinary(ctx, src, longSyntheticMaxVideo)
	if e != nil || h != expected || st.Size() != n {
		return fmt.Errorf("long synthetic original receipt differs")
	}
	in, e := os.Open(src)
	if e != nil {
		return e
	}
	defer in.Close()
	i, e := in.Stat()
	if e != nil || !sameFile(st, i) {
		return fmt.Errorf("long synthetic original identity differs")
	}
	out, e := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if e != nil {
		return e
	}
	defer out.Close()
	k, e := io.Copy(out, io.LimitReader(in, n+1))
	if e != nil || k != n {
		return fmt.Errorf("long synthetic copy length differs")
	}
	if e = out.Sync(); e != nil {
		return e
	}
	if e = out.Close(); e != nil {
		return e
	}
	h, i, e = digestOrdinary(ctx, src, longSyntheticMaxVideo)
	if e != nil || h != expected || !sameFile(st, i) {
		return fmt.Errorf("long synthetic original changed")
	}
	h, i, e = digestOrdinary(ctx, dst, longSyntheticMaxVideo)
	if e != nil || h != expected || i.Size() != n {
		return fmt.Errorf("long synthetic copy receipt differs")
	}
	return os.Chmod(dst, 0400)
}
func longSyntheticReadReceipt(root, dir, expected, recipeHash string) (longSyntheticSourceReceipt, error) {
	var z longSyntheticSourceReceipt
	if !filepath.IsAbs(dir) || filepath.Clean(dir) != dir || !validDigest(expected) || !validDigest(recipeHash) {
		return z, fmt.Errorf("explicit trusted synthetic directory and SHA required")
	}
	rel, e := filepath.Rel(root, dir)
	if e != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) {
		return z, fmt.Errorf("synthetic checkpoint must be a child of guarded root")
	}
	clean, e := filepath.EvalSymlinks(dir)
	if e != nil || clean != dir {
		return z, fmt.Errorf("synthetic checkpoint path differs")
	}
	d, e := os.Lstat(dir)
	if e != nil || !d.IsDir() || d.Mode()&os.ModeSymlink != 0 {
		return z, fmt.Errorf("ordinary synthetic checkpoint required")
	}
	path := filepath.Join(dir, "source-receipt.json")
	st, e := os.Lstat(path)
	if e != nil || !st.Mode().IsRegular() || st.Size() < 1 || st.Size() > 4097 {
		return z, fmt.Errorf("bounded ordinary synthetic receipt required")
	}
	f, e := os.Open(path)
	if e != nil {
		return z, e
	}
	defer f.Close()
	i, e := f.Stat()
	if e != nil || !sameFile(st, i) {
		return z, fmt.Errorf("synthetic receipt identity differs")
	}
	b, e := io.ReadAll(io.LimitReader(f, 4098))
	if e != nil || int64(len(b)) != st.Size() {
		return z, fmt.Errorf("synthetic receipt length differs")
	}
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	if e = dec.Decode(&z); e != nil {
		return longSyntheticSourceReceipt{}, e
	}
	var extra any
	if dec.Decode(&extra) != io.EOF {
		return longSyntheticSourceReceipt{}, fmt.Errorf("extra synthetic receipt data")
	}
	want := longSyntheticSourceReceipt{RecipeID: longSyntheticRecipeID, RecipeSHA256: recipeHash, Seconds: 7200, Frames: 216000, Width: 1280, Height: 720, FPS: 30, Bytes: z.Bytes, SHA256: expected}
	if z != want || z.Bytes < 1 || z.Bytes > longSyntheticMaxVideo {
		return longSyntheticSourceReceipt{}, fmt.Errorf("synthetic receipt provenance differs")
	}
	return z, nil
}

// Small synthetic byte test only: source checkpoint receipt and copy guards.
// It never claims this byte fixture is a video; actual resume must still
// independently decode the full video clock and pass final output proofs.
func TestLongSyntheticCheckpointGuards(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "private")
	if e := os.Mkdir(dir, 0700); e != nil {
		t.Fatal(e)
	}
	b := []byte("qualification source checkpoint byte fixture")
	h := sha256.Sum256(b)
	hash := hex.EncodeToString(h[:])
	recipe := longSyntheticRecipeDigest([]string{"fixed", "recipe"})
	src := filepath.Join(dir, "hour-video.mp4")
	if e := os.WriteFile(src, b, 0600); e != nil {
		t.Fatal(e)
	}
	r := longSyntheticSourceReceipt{RecipeID: longSyntheticRecipeID, RecipeSHA256: recipe, Seconds: 7200, Frames: 216000, Width: 1280, Height: 720, FPS: 30, Bytes: int64(len(b)), SHA256: hash}
	if e := longWriteReceipt(filepath.Join(dir, "source-receipt.json"), r); e != nil {
		t.Fatal(e)
	}
	got, e := longSyntheticReadReceipt(root, dir, hash, recipe)
	if e != nil || got != r {
		t.Fatal("receipt differs", e)
	}
	if _, e = longSyntheticReadReceipt(root, dir, strings.Repeat("0", 64), recipe); e == nil {
		t.Fatal("untrusted expected digest accepted")
	}
	if _, e = longSyntheticReadReceipt(root, dir, hash, strings.Repeat("0", 64)); e == nil {
		t.Fatal("wrong recipe accepted")
	}
	if _, e = longSyntheticReadReceipt(dir, dir, hash, recipe); e == nil {
		t.Fatal("checkpoint outside strict child scope accepted")
	}
	dst := filepath.Join(root, "copy.mp4")
	if e = longSyntheticCopy(context.Background(), src, dst, r.Bytes, hash); e != nil {
		t.Fatal(e)
	}
	if got, e := os.ReadFile(dst); e != nil || !bytes.Equal(got, b) {
		t.Fatal("copy differs", e)
	}
	if e = longSyntheticCopy(context.Background(), src, dst, r.Bytes, hash); e == nil {
		t.Fatal("existing destination overwritten")
	}
	if e = longSyntheticCopy(context.Background(), src, filepath.Join(root, "wrong.mp4"), r.Bytes, strings.Repeat("f", 64)); e == nil {
		t.Fatal("wrong digest copied")
	}
}
