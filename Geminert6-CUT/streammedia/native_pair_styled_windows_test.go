//go:build windows && (amd64 || arm64) && go1.25

package streammedia

import (
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/geminert6-art/cut/captions/raster"
	"github.com/geminert6-art/cut/captions/stylev2"
	"github.com/geminert6-art/cut/timeline2"
)

// Actual NTFS + local protected FFmpeg gate. Compilation and the shared
// Linux combined proof cannot replace this test on a real Windows host.
func TestWindowsNativeProtectedPairedStyled720p30(t *testing.T) {
	tools := effectsTestTools(t)
	ctx, stop := context.WithTimeout(context.Background(), 4*time.Minute)
	defer stop()
	base, e := timeline2.MakeWindowsHighQualificationParent(t.TempDir())
	if e != nil {
		t.Fatal(e)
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
	doc, cube, cap := pairedStyledFixture(t)
	originalPath := pairFixtureOriginal(t, ctx, tools)
	src, e := os.ReadFile(originalPath)
	if e != nil {
		t.Fatal(e)
	}
	receipt := []byte(`{"fixture":"paired-styled-synthetic-only"}`)
	manifest := []timeline2.HighAssetFile{{Name: "original.mp4", Bytes: int64(len(src)), SHA256: pairHash(src)}, {Name: "receipt.json", Bytes: int64(len(receipt)), SHA256: pairHash(receipt)}}
	tx, e := assets.BeginAsset(doc.Sources[0].AssetID)
	if e != nil {
		t.Fatal(e)
	}
	defer tx.Abort()
	if e = tx.Put(ctx, manifest[0], bytes.NewReader(src)); e != nil {
		t.Fatal(e)
	}
	if e = tx.Put(ctx, manifest[1], bytes.NewReader(receipt)); e != nil {
		t.Fatal(e)
	}
	ad, e := tx.Commit(ctx)
	if e != nil {
		t.Fatal(e)
	}
	ad.Close()
	// Deliberately make ordinary caption TEMP unusable. An accidental
	// fallback to raster.Prepare must refuse rather than write plaintext.
	blocked := filepath.Join(t.TempDir(), "ordinary-temp-is-a-file")
	if e = os.WriteFile(blocked, []byte("not a directory"), 0600); e != nil {
		t.Fatal(e)
	}
	t.Setenv("TMP", blocked)
	t.Setenv("TEMP", blocked)
	t.Setenv("TMPDIR", blocked)
	track, e := stylev2.Decode(cap, doc.Duration)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = raster.Prepare(ctx, tools.FFmpeg, raster.BundledFace(), track.Cues[0], 1280, 720); e == nil {
		t.Fatal("ordinary TEMP is not actually blocked")
	}
	scope := WindowsDirectScope{WorkspaceID: recID(940), RevisionID: recID(941), CaptionRevisionID: recID(942), CaptionTrackSHA256: pairHash(cap), CaptionCues: len(track.Cues)}
	op := WindowsDirectFixtureOptions{Scope: scope, OutputID: recID(943)}
	reserved, released := 0, 0
	op.Reserve = func(_ context.Context, n int64) (func(), error) {
		if n != 2*nativePairStreamCap+StyledCaptionScratch+44+19200*4+timeline2.HighMetadataLimit {
			t.Fatalf("combined reservation differs %d", n)
		}
		reserved++
		return func() { released++ }, nil
	}
	if x, e := RenderWindowsProtectedPaired(ctx, tools, doc, assets, jobs, exports, manifest, op); e == nil || x != nil {
		if x != nil {
			x.Abort()
		}
		t.Fatal("neutral scoped render accepted nonzero caption scope")
	}
	cand, e := RenderWindowsProtectedPairedStyled(ctx, tools, doc, cube, cap, assets, jobs, exports, manifest, op)
	if e != nil {
		t.Fatal("protected combined native render", e)
	}
	defer cand.Abort()
	pr := cand.Proof()
	if pr.DocumentSHA256 == "" || pr.SourceSHA256 != manifest[0].SHA256 || pr.SourceReceiptSHA256 != manifest[1].SHA256 || pr.CaptionTrackSHA256 != scope.CaptionTrackSHA256 || pr.Frames != 12 || pr.Width != 1280 || pr.Height != 720 || pr.FrameRate != (timeline2.Time{Numerator: 30, Denominator: 1}) || pr.TimeBase != (timeline2.Time{Numerator: 1, Denominator: 30000}) || pr.AACDecode.PresentedSamples != 19200 || pr.PresentedCaptions.VisibleFrames != 8 || pr.StoredCaptions != pr.PresentedCaptions || pr.ComparedYUVFrames != 24 || pr.ComparedRGBAFrames != 24 || !validDigest(pr.OutputSHA256) {
		t.Fatal("protected combined proof", pr)
	}
	probe, e := cand.OpenProof(ctx)
	if e != nil {
		t.Fatal(e)
	}
	if f, e := os.OpenFile(probe.Path(), os.O_WRONLY, 0600); e == nil {
		f.Close()
		t.Fatal("sealed combined output admitted writer")
	}
	pairedStyledIndependentVisual(t, ctx, tools, originalPath, probe.Path())
	pairedStyledIndependentAudio(t, ctx, tools, originalPath, probe.Path())
	if e = probe.Close(); e != nil {
		t.Fatal(e)
	}
	checkAbsent := func() {
		t.Helper()
		if ex, e := exports.OpenChild(op.OutputID); e == nil {
			ex.Close()
			t.Fatal("refused stale state published output")
		}
	}
	stale := scope
	stale.RevisionID = recID(950)
	staleCaption := scope
	staleCaption.CaptionRevisionID = recID(951)
	wrongCaptionHash := scope
	wrongCaptionHash.CaptionTrackSHA256 = pairHash([]byte("stale"))
	wrongCueCount := scope
	wrongCueCount.CaptionCues++
	wrongReceipt := append([]timeline2.HighAssetFile(nil), manifest...)
	wrongReceipt[1].SHA256 = pairHash([]byte("changed receipt"))
	wrongOriginal := append([]timeline2.HighAssetFile(nil), manifest...)
	wrongOriginal[0].SHA256 = pairHash([]byte("changed original"))
	newDoc, _, _ := pairedStyledFixture(t)
	newDoc.Tracks[0].Clips[0].Video.LUT.IntensityPermille = 750
	c, cancel := context.WithCancel(ctx)
	cancel()
	type attempt struct {
		ctx       context.Context
		scope     WindowsDirectScope
		doc       timeline2.Document
		cube, cap []byte
		m         []timeline2.HighAssetFile
	}
	for _, a := range []attempt{{ctx, stale, doc, cube, cap, manifest}, {ctx, staleCaption, doc, cube, cap, manifest}, {ctx, wrongCaptionHash, doc, cube, cap, manifest}, {ctx, wrongCueCount, doc, cube, cap, manifest}, {ctx, scope, newDoc, cube, cap, manifest}, {ctx, scope, doc, append(bytes.Clone(cube), []byte("# new\n")...), cap, manifest}, {ctx, scope, doc, cube, append([]byte(" "), cap...), manifest}, {ctx, scope, doc, cube, cap, wrongReceipt}, {ctx, scope, doc, cube, cap, wrongOriginal}, {c, scope, doc, cube, cap, manifest}} {
		if x, _, e := cand.Commit(a.ctx, a.scope, a.doc, a.cube, a.cap, a.m); e == nil || x != nil {
			t.Fatal("stale changed combined state accepted")
		}
		checkAbsent()
	}
	committed, report, e := cand.Commit(ctx, scope, doc, cube, cap, manifest)
	if e != nil {
		t.Fatal("combined protected publish", e)
	}
	defer committed.Close()
	ident := timeline2.WindowsMediaEvidence{Name: "output.mp4", Bytes: pr.OutputBytes, SHA256: pr.OutputSHA256}
	checkPublished := func() {
		t.Helper()
		out, e := committed.OpenCommittedDirectDownload(ctx, op.OutputID, ident, report)
		if e != nil {
			t.Fatal(e)
		}
		b, e := io.ReadAll(io.LimitReader(out, nativePairStreamCap+1))
		out.Close()
		if e != nil || int64(len(b)) != pr.OutputBytes || pairHash(b) != pr.OutputSHA256 {
			t.Fatal("committed output differs", e)
		}
	}
	checkPublished()
	if x, _, e := cand.Commit(ctx, scope, doc, cube, cap, manifest); e == nil || x != nil {
		t.Fatal("committed candidate reused")
	}
	if reserved != 1 || released != 1 {
		t.Fatal("unbalanced reservation", reserved, released)
	}
	interrupted, abort := context.WithCancel(ctx)
	defer abort()
	cancelOpt := op
	cancelOpt.OutputID = recID(952)
	cancelOpt.Progress = func(stage string, _, _ int64) {
		if stage == "paired-styled-sealed-mp4" {
			abort()
		}
	}
	if x, e := RenderWindowsProtectedPairedStyled(interrupted, tools, doc, cube, cap, assets, jobs, exports, manifest, cancelOpt); e == nil || x != nil {
		if x != nil {
			x.Abort()
		}
		t.Fatal("cancelled combined render retained candidate")
	}
	checkPublished()
	for _, r := range []*timeline2.WindowsHighStorage{jobs, exports} {
		stages, e := r.MediaStages(8)
		if e != nil || len(stages) != 0 {
			t.Fatal("combined cancel or caption scratch leaked", stages, e)
		}
	}
	if reserved != 2 || released != 2 {
		t.Fatal("unbalanced cancel reservation", reserved, released)
	}
	if b, e := os.ReadFile(blocked); e != nil || string(b) != "not a directory" {
		t.Fatal("ordinary scratch sentinel changed", e)
	}
	t.Logf("protected native paired subtitle/LUT 12 frames, exact 19200 stereo pairs, 8 visible caption frames each proof; ordinary TEMP blocked, all caption/job stages removed, current receipt committed and cancellation preserved previous MP4 SHA=%s", pr.OutputSHA256)
}
