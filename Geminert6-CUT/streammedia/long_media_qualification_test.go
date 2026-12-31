package streammedia

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"io"
	"io/fs"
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
