//go:build windows && (amd64 || arm64) && go1.25

package streammedia

import (
	"bytes"
	"context"
	"io"
	"os"
	"testing"
	"time"

	"github.com/geminert6-art/cut/timeline2"
)

// Mandatory native NTFS proof; cross-compilation and shared Linux tests do not
// replace this test. Uses only a generated marker/two-chirp source, no user files.
func TestWindowsNativeProtectedPaired720p30(t *testing.T) {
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
	doc := pairQualificationDoc(5, 45)
	aid := doc.Sources[0].AssetID
	fixture := pairFixtureOriginal(t, ctx, tools)
	src, e := os.ReadFile(fixture)
	if e != nil {
		t.Fatal(e)
	}
	receipt := []byte("{\"fixture\":\"separate-distinct-video-and-two-audio-markers\"}")
	manifest := []timeline2.HighAssetFile{{Name: "original.mp4", Bytes: int64(len(src)), SHA256: pairHash(src)}, {Name: "receipt.json", Bytes: int64(len(receipt)), SHA256: pairHash(receipt)}}
	tx, e := assets.BeginAsset(aid)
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
	scope := WindowsDirectScope{WorkspaceID: recID(910), RevisionID: recID(911), CaptionRevisionID: recID(912), CaptionTrackSHA256: pairHash([]byte("empty native captions"))}
	op := WindowsDirectFixtureOptions{Scope: scope, OutputID: recID(913)}
	reserved, released := 0, 0
	op.Reserve = func(_ context.Context, n int64) (func(), error) {
		if n != nativePairStreamCap+44+64000*4+timeline2.HighMetadataLimit {
			t.Fatalf("reservation %d", n)
		}
		reserved++
		return func() { released++ }, nil
	}
	cand, e := RenderWindowsProtectedPaired(ctx, tools, doc, assets, jobs, exports, manifest, op)
	if e != nil {
		t.Fatal("native paired render", e)
	}
	defer cand.Abort()
	pr := cand.Proof()
	if pr.SourceSHA256 != manifest[0].SHA256 || pr.SourceReceiptSHA256 != manifest[1].SHA256 || pr.FirstSourceFrame != 5 || pr.EndSourceFrame != 45 || pr.FirstSourceSample != 8000 || pr.EndSourceSample != 72000 || pr.AACDecode.PresentedSamples != 64000 || pr.AACEdit.TerminalPaddingSamples != 512 || pr.PixelComparisons != 221184000 {
		t.Fatal(pr)
	}
	p, e := cand.OpenProof(ctx)
	if e != nil {
		t.Fatal(e)
	}
	if f, e := os.OpenFile(p.Path(), os.O_WRONLY, 0600); e == nil {
		f.Close()
		t.Fatal("sealed staged output admitted writer")
	}
	pairIndependentOracle(t, ctx, tools, fixture, p.Path(), 5, 45)
	if e = p.Close(); e != nil {
		t.Fatal(e)
	}
	stale := scope
	stale.RevisionID = recID(921)
	wrong := append([]timeline2.HighAssetFile{}, manifest...)
	wrong[1].SHA256 = pairHash([]byte("other receipt"))
	wrongSource := append([]timeline2.HighAssetFile{}, manifest...)
	wrongSource[0].SHA256 = pairHash([]byte("other original"))
	type attempt struct {
		label string
		c     context.Context
		s     WindowsDirectScope
		d     timeline2.Document
		m     []timeline2.HighAssetFile
	}
	interrupted, cancel := context.WithCancel(ctx)
	cancel()
	for _, a := range []attempt{{"revision", ctx, stale, doc, manifest}, {"trim", ctx, scope, pairQualificationDoc(4, 44), manifest}, {"receipt", ctx, scope, doc, wrong}, {"original", ctx, scope, doc, wrongSource}, {"cancelled", interrupted, scope, doc, manifest}} {
		if got, _, e := cand.Commit(a.c, a.s, a.d, a.m); e == nil || got != nil {
			t.Fatal("wrong commit accepted", a.label)
		}
		if exists, e := exports.OpenChild(op.OutputID); e == nil {
			exists.Close()
			t.Fatal("refusal published output", a.label)
		}
	}
	committed, report, e := cand.Commit(ctx, scope, doc, manifest)
	if e != nil {
		t.Fatal("verified publish", e)
	}
	defer committed.Close()
	identity := timeline2.WindowsMediaEvidence{Name: "output.mp4", Bytes: pr.OutputBytes, SHA256: pr.OutputSHA256}
	readPrevious := func() {
		down, e := committed.OpenCommittedDirectDownload(ctx, op.OutputID, identity, report)
		if e != nil {
			t.Fatal("retained committed export", e)
		}
		b, e := io.ReadAll(down)
		down.Close()
		if e != nil || int64(len(b)) != pr.OutputBytes || pairHash(b) != pr.OutputSHA256 {
			t.Fatal("committed bytes changed", e)
		}
	}
	readPrevious()
	if got, _, e := cand.Commit(ctx, scope, doc, manifest); e == nil || got != nil {
		t.Fatal("published twice")
	}
	if reserved != 1 || released != 1 {
		t.Fatal("unbalanced success", reserved, released)
	}
	cancelCtx, cancelRender := context.WithCancel(ctx)
	defer cancelRender()
	cancelOpt := op
	cancelOpt.OutputID = recID(914)
	cancelOpt.Progress = func(stage string, _, _ int64) {
		if stage == "paired-sealed-mp4" {
			cancelRender()
		}
	}
	if x, e := RenderWindowsProtectedPaired(cancelCtx, tools, doc, assets, jobs, exports, manifest, cancelOpt); e == nil || x != nil {
		t.Fatal("cancelled job left candidate")
	}
	readPrevious()
	for _, root := range []*timeline2.WindowsHighStorage{jobs, exports} {
		stages, e := root.MediaStages(8)
		if e != nil || len(stages) != 0 {
			t.Fatal("cancelled stage retained", stages, e)
		}
	}
	if reserved != 2 || released != 2 {
		t.Fatal("unbalanced cancel", reserved, released)
	}
	collision, e := RenderWindowsProtectedPaired(ctx, tools, doc, assets, jobs, exports, manifest, op)
	if e == nil {
		defer collision.Abort()
		if got, _, e := collision.Commit(ctx, scope, doc, manifest); e == nil || got != nil {
			t.Fatal("collision replaced prior output")
		}
	}
	readPrevious()
	if reserved != released {
		t.Fatal("unbalanced collision", reserved, released)
	}
	verify, e := assets.OpenVerifiedOriginalRenderLease(ctx, aid, manifest)
	if e != nil {
		t.Fatal("retained original", e)
	}
	defer verify.Close()
	if f, e := os.OpenFile(verify.Path(), os.O_WRONLY, 0600); e == nil {
		f.Close()
		t.Fatal("original admitted writer")
	}
	if e = verify.Verify(ctx); e != nil {
		t.Fatal(e)
	}
	t.Logf("Native NTFS linked trim %d:%d, %d frames / %d stereo pairs; %d padding, %d priming, %d RGB comparisons; stale/changed/cancel/collision refused; previous output and original preserved.", pr.FirstSourceFrame, pr.EndSourceFrame, pr.Frames, pr.SelectedPCM.Samples, pr.AACEdit.TerminalPaddingSamples, pr.AACEdit.PrimingSamples, pr.PixelComparisons)
}
