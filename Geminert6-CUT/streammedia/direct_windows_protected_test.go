//go:build windows && (amd64 || arm64) && go1.25

package streammedia

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/geminert6-art/cut/timeline"
	"github.com/geminert6-art/cut/timeline2"
)

func nativeDirectFixtureDigest(b []byte) string {
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

func nativeDirectReadMarkers(t *testing.T, ctx context.Context, tools DirectTools, path string, frames int64, raw bool) [][]byte {
	t.Helper()
	pipe, e := openFrames(ctx, tools, path, 0, "scale=16:9:flags=area", raw)
	if e != nil {
		t.Fatal(e)
	}
	defer pipe.abort()
	out := [][]byte{}
	for n := int64(0); n < frames; n++ {
		b := make([]byte, 16*9*3)
		if _, e = io.ReadFull(pipe.rd, b); e != nil {
			t.Fatal(e)
		}
		out = append(out, b)
	}
	if e = pipe.finish(); e != nil {
		t.Fatal(e)
	}
	return out
}
func nativeMarkerDiff(a, b []byte) int {
	d := 0
	for i, v := range a {
		x := int(v) - int(b[i])
		if x < 0 {
			x = -x
		}
		d += x
	}
	return d
}

func TestWindowsHighNativeProtectedDirect720p30(t *testing.T) {
	if testing.Short() {
		t.Skip("actual local protected Windows software rendering")
	}
	ff, fp := os.Getenv("CUT_TEST_FFMPEG"), os.Getenv("CUT_TEST_FFPROBE")
	if ff == "" || fp == "" {
		t.Skip("explicit pinned local media tool executables required")
	}
	if !filepath.IsAbs(ff) || !filepath.IsAbs(fp) {
		t.Fatal("explicit absolute media tools")
	}
	tools := DirectTools{ff, fp}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	base, e := timeline2.MakeWindowsHighQualificationParent(t.TempDir())
	if e != nil {
		t.Fatal("fixture protected parent", e)
	}
	project, e := timeline2.OpenWindowsHighStorage(base)
	if e != nil {
		t.Fatal(e)
	}
	defer project.Close()
	assets, e := project.CreateChild("assets")
	if e != nil {
		t.Fatal(e)
	}
	defer assets.Close()
	jobs, e := project.CreateChild("jobs")
	if e != nil {
		t.Fatal(e)
	}
	defer jobs.Close()
	exports, e := project.CreateChild("exports")
	if e != nil {
		t.Fatal(e)
	}
	defer exports.Close()

	// Produce a changing-luminance, independently distinguishable synthetic
	// source entirely through a capped stdout buffer. FFmpeg is never given
	// any writable pathname, even for fixture generation.
	const sourceFrames = 12
	const first, end = 3, 9
	var buf bytes.Buffer
	limit := &cappedWriter{w: &buf, left: WindowsDirectFixtureMaxSourceBytes}
	e = directRun(ctx, ff, limit, []string{"-hide_banner", "-loglevel", "error", "-nostdin", "-f", "lavfi", "-i", "nullsrc=s=1280x720:r=30,geq=lum=16+18*N:cb=128:cr=128", "-frames:v", "12", "-vf", "setsar=1,format=yuv420p", "-c:v", "libx264", "-preset", "ultrafast", "-threads", "2", "-bf", "0", "-pix_fmt", "yuv420p", "-x264-params", "colorprim=bt709:transfer=bt709:colormatrix=bt709:range=tv", "-color_range", "tv", "-color_primaries", "bt709", "-color_trc", "bt709", "-colorspace", "bt709", "-video_track_timescale", "30000", "-movflags", "+frag_keyframe+delay_moov+default_base_moof", "-f", "mp4", "pipe:1"})
	if e != nil || buf.Len() < 1 {
		t.Fatal("synthetic fixture generation", e)
	}
	srcBytes := buf.Bytes()
	srcHash := nativeDirectFixtureDigest(srcBytes)
	const receiptJSON = "{\"fixture\":\"synthetic marker source\"}"
	aID := recID(501)
	manifest := []timeline2.HighAssetFile{{Name: "original.mp4", Bytes: int64(len(srcBytes)), SHA256: srcHash}, {Name: "receipt.json", Bytes: int64(len(receiptJSON)), SHA256: nativeDirectFixtureDigest([]byte(receiptJSON))}}
	tx, e := assets.BeginAsset(aID)
	if e != nil {
		t.Fatal(e)
	}
	defer tx.Abort()
	if e = tx.Put(ctx, manifest[0], bytes.NewReader(srcBytes)); e != nil {
		t.Fatal(e)
	}
	if e = tx.Put(ctx, manifest[1], bytes.NewReader([]byte(receiptJSON))); e != nil {
		t.Fatal(e)
	}
	ad, e := tx.Commit(ctx)
	if e != nil {
		t.Fatal("native fixture publish", e)
	}
	ad.Close()
	source, e := assets.OpenVerifiedOriginalRenderLease(ctx, aID, manifest)
	if e != nil {
		t.Fatal("native source proof lock", e)
	}
	video, e := DiscoverDirectVideo(ctx, fp, source.Path(), sourceFrames)
	if e != nil {
		source.Close()
		t.Fatal("exact marker source discovery", e)
	}
	expected := nativeDirectReadMarkers(t, ctx, tools, source.Path(), sourceFrames, false)
	if w, e := os.OpenFile(source.Path(), os.O_WRONLY, 0600); e == nil {
		w.Close()
		source.Close()
		t.Fatal("read-only original path admitted a writer")
	}
	if e = source.Verify(ctx); e != nil {
		source.Close()
		t.Fatal(e)
	}
	source.Close()
	if video.FrameCount != sourceFrames || video.Width != 1280 || video.Height != 720 {
		t.Fatal("unexpected fixture source", video)
	}

	rate := timeline2.Time{Numerator: 30, Denominator: 1}
	ft := func(n int64) timeline2.Time {
		v, e := timeline.Frames(n, rate)
		if e != nil {
			t.Fatal(e)
		}
		return v
	}
	d := timeline2.Document{SchemaMajor: 2, Profile: timeline2.Profile, Output: timeline2.Output{Width: 1280, Height: 720, FrameRate: rate, SampleRate: 48000, Color: "bt709", BitDepth: 8}, Duration: ft(end - first),
		Sources:     []timeline2.Source{{AssetID: aID, Video: &video}},
		Tracks:      []timeline2.Track{{ID: recID(502), Name: "Exact silent cut", Kind: "video", Enabled: true, Clips: []timeline2.Clip{{ID: recID(503), AssetID: aID, At: ft(0), Start: ft(first), End: ft(end), Speed: timeline2.Time{Numerator: 1, Denominator: 1}, Enabled: true, Video: &timeline2.VideoEdit{Fit: "contain", OpacityPermille: 1000}}}}},
		Transitions: []timeline2.Transition{}}
	scope := WindowsDirectScope{WorkspaceID: recID(504), RevisionID: recID(505), CaptionRevisionID: recID(506), CaptionTrackSHA256: nativeDirectFixtureDigest([]byte("empty fixture captions"))}
	id := recID(507)
	reserved, released := 0, 0
	opts := WindowsDirectFixtureOptions{Scope: scope, OutputID: id, Reserve: func(_ context.Context, n int64) (func(), error) {
		if n != WindowsDirectFixtureMaxSpoolBytes+WindowsDirectFixtureMaxOutputBytes+timeline2.HighMetadataLimit {
			t.Fatal("unexpected job reserve", n)
		}
		reserved++
		return func() { released++ }, nil
	}}
	c, e := RenderWindowsProtectedDirectVideo(ctx, tools, d, assets, jobs, exports, manifest, opts)
	if e != nil {
		t.Fatal("native protected software render", e)
	}
	defer c.Abort()
	proof := c.Proof()
	if proof.Frames != end-first || proof.Width != 1280 || proof.Height != 720 || proof.FrameRate != rate || proof.StoredPresentedRGBFrames != end-first || proof.SourceFidelityPasses != 2 || !validDigest(proof.OutputRGBSHA256) || proof.SourceSHA256 != srcHash || proof.SourceFirstFrame != first || proof.SourceEndFrame != end {
		t.Fatal("native proof differs", proof)
	}
	if named, e := exports.OpenChild(id); e == nil {
		named.Close()
		t.Fatal("uncommitted output was visible")
	}
	wrong := scope
	wrong.RevisionID = recID(508)
	if part, _, e := c.Commit(ctx, wrong, d); e == nil {
		part.Close()
		t.Fatal("stale revision escaped commit gate")
	}
	// Snapshot identity includes the independently versioned caption track
	// even when the specifically qualified scene contains no cues.
	for _, field := range []string{"revision", "digest", "cues"} {
		wrongCaption := scope
		switch field {
		case "revision":
			wrongCaption.CaptionRevisionID = recID(510)
		case "digest":
			wrongCaption.CaptionTrackSHA256 = nativeDirectFixtureDigest([]byte("different fixture captions"))
		case "cues":
			wrongCaption.CaptionCues = 1
		}
		if part, _, e := c.Commit(ctx, wrongCaption, d); e == nil {
			part.Close()
			t.Fatal("different caption field escaped commit gate", field)
		}
	}
	// Current document must match even if the revision string is reused.
	// Change only a valid track label (same visual frames).
	currentBytes, e := d.Bytes()
	if e != nil {
		t.Fatal(e)
	}
	wrongDocument, e := timeline2.Parse(currentBytes)
	if e != nil {
		t.Fatal(e)
	}
	wrongDocument.Tracks[0].Name = "Changed fixture document"
	if part, _, e := c.Commit(ctx, scope, wrongDocument); e == nil {
		part.Close()
		t.Fatal("different canonical document escaped commit gate")
	}
	if part, e := exports.OpenChild(id); !errors.Is(e, os.ErrNotExist) {
		if part != nil {
			part.Close()
		}
		t.Fatal("rejected scope published output", e)
	}
	p, e := c.OpenProof(ctx)
	if e != nil {
		t.Fatal(e)
	}
	for _, raw := range []bool{false, true} {
		actual := nativeDirectReadMarkers(t, ctx, tools, p.Path(), end-first, raw)
		for j, b := range actual {
			best, other, bestN := 1<<30, 1<<30, -1
			for n, a := range expected {
				diff := nativeMarkerDiff(a, b)
				if diff < best {
					other = best
					best = diff
					bestN = n
				} else if diff < other {
					other = diff
				}
			}
			if bestN != first+j || other-best < len(b)*8 {
				p.Close()
				t.Fatalf("independent source ordinal proof differs raw=%v at output %d: best source %d, errors %d/%d", raw, j, bestN, best, other)
			}
		}
	}
	if e = p.Close(); e != nil {
		t.Fatal(e)
	}
	out, receipt, e := c.Commit(ctx, scope, d)
	if e != nil {
		t.Fatal("native output publish", e)
	}
	out.Close()
	if reserved != 1 || released != 1 {
		t.Fatal("native working reservation lifecycle", reserved, released)
	}
	exp := timeline2.WindowsMediaEvidence{Name: "output.mp4", Bytes: proof.OutputBytes, SHA256: proof.OutputSHA256}
	reopened, e := exports.OpenVerifiedMediaExport(ctx, id, exp, receipt)
	if e != nil {
		t.Fatal("native output reopen", e)
	}
	defer reopened.Close()
	reader, _, e := reopened.OpenRegular("output.mp4", proof.OutputBytes)
	if e != nil {
		t.Fatal(e)
	}
	h := sha256.New()
	n, e := io.Copy(h, reader)
	reader.Close()
	if e != nil || n != proof.OutputBytes || hex.EncodeToString(h.Sum(nil)) != proof.OutputSHA256 {
		t.Fatal("actual published bytes differ", n, e)
	}
	unchanged, e := assets.OpenVerifiedOriginalRenderLease(ctx, aID, manifest)
	if e != nil {
		t.Fatal("original changed", e)
	}
	unchanged.Close()
	if ids, e := jobs.MediaStages(32); e != nil || len(ids) != 0 {
		t.Fatal("native spool retained", ids, e)
	}
	if ids, e := exports.MediaStages(32); e != nil || len(ids) != 0 {
		t.Fatal("unfinished export retained", ids, e)
	}

	// Admission must reject non-neutral edits before any native job reservation.
	changed := d
	changed.Tracks = append([]timeline2.Track(nil), d.Tracks...)
	changed.Tracks[0].Clips = append([]timeline2.Clip(nil), d.Tracks[0].Clips...)
	edit := *changed.Tracks[0].Clips[0].Video
	edit.OpacityPermille = 900
	changed.Tracks[0].Clips[0].Video = &edit
	opts.OutputID = recID(509)
	if rejected, e := RenderWindowsProtectedDirectVideo(ctx, tools, changed, assets, jobs, exports, manifest, opts); e == nil {
		rejected.Abort()
		t.Fatal("non-neutral native fixture admitted")
	}
	if reserved != 1 || released != 1 {
		t.Fatal("unsupported edit reserved storage")
	}
	// A canceled request before admission must not acquire any working
	// reservation or create any visible/pending output.
	preCanceled, preCancel := context.WithCancel(ctx)
	preCancel()
	opts.OutputID = recID(511)
	if rejected, e := RenderWindowsProtectedDirectVideo(preCanceled, tools, d, assets, jobs, exports, manifest, opts); !errors.Is(e, context.Canceled) {
		if rejected != nil {
			rejected.Abort()
		}
		t.Fatal("pre-canceled native render entered the pipeline", e)
	}
	if reserved != 1 || released != 1 {
		t.Fatal("pre-canceled render acquired a reservation")
	}
	if part, e := exports.OpenChild(opts.OutputID); !errors.Is(e, os.ErrNotExist) {
		if part != nil {
			part.Close()
		}
		t.Fatal("pre-canceled render published output", e)
	}
	// Independently render another valid sealed candidate. A canceled
	// commit cannot publish it, and Abort must release its active read
	// proof lease and private stage without removing the previous export.
	abortedID := recID(512)
	opts.OutputID = abortedID
	aborted, e := RenderWindowsProtectedDirectVideo(ctx, tools, d, assets, jobs, exports, manifest, opts)
	if e != nil {
		t.Fatal("fresh candidate for cancellation fixture", e)
	}
	defer aborted.Abort()
	lateCanceled, lateCancel := context.WithCancel(ctx)
	lateCancel()
	if part, _, e := aborted.Commit(lateCanceled, scope, d); !errors.Is(e, context.Canceled) {
		if part != nil {
			part.Close()
		}
		t.Fatal("canceled native commit did not refuse", e)
	}
	abortProbe, e := aborted.OpenProof(ctx)
	if e != nil {
		t.Fatal("canceled uncommitted candidate cleanup proof", e)
	}
	if e = aborted.Abort(); e != nil {
		t.Fatal("native candidate abort", e)
	}
	if abortProbe.Path() != "" {
		t.Fatal("aborted output still exposes proof path")
	}
	if _, e = abortProbe.Read(make([]byte, 1)); !errors.Is(e, os.ErrClosed) {
		t.Fatal("aborted output read lease still usable", e)
	}
	if part, e := exports.OpenChild(abortedID); !errors.Is(e, os.ErrNotExist) {
		if part != nil {
			part.Close()
		}
		t.Fatal("aborted output was published", e)
	}
	if reserved != 2 || released != 2 {
		t.Fatal("abort did not release working reservation", reserved, released)
	}
	if ids, e := jobs.MediaStages(32); e != nil || len(ids) != 0 {
		t.Fatal("native abort retained spool", ids, e)
	}
	if ids, e := exports.MediaStages(32); e != nil || len(ids) != 0 {
		t.Fatal("native abort retained output stage", ids, e)
	}
	stillOriginal, e := assets.OpenVerifiedOriginalRenderLease(ctx, aID, manifest)
	if e != nil {
		t.Fatal("original changed by cancellation", e)
	}
	stillOriginal.Close()
	previous, e := exports.OpenVerifiedMediaExport(ctx, id, exp, receipt)
	if e != nil {
		t.Fatal("previous committed output lost on abort", e)
	}
	previous.Close()
	t.Logf("actual native protected 720p30: %d frames, %d bytes SHA256 %s, 2 reference passes, identical full RGB stored/presented and independent selected ordinal markers; original unchanged", proof.Frames, proof.OutputBytes, proof.OutputSHA256)
}
