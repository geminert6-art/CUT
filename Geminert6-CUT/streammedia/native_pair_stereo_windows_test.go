//go:build windows && (amd64 || arm64) && go1.25

package streammedia

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"math"
	"os"
	"testing"
	"time"

	"github.com/geminert6-art/cut/timeline2"
)

// Independent PCM reference for actual native output: use a separately
// decoded full original and continuous sample-position interpolation, not
// either of the private native PCM staging files or their reported digests.
func independentPositionedWAV(t *testing.T, ctx context.Context, tools DirectTools, original string, p pairedStereoPlan) []byte {
	t.Helper()
	a := stereoOracleDecode(t, ctx, tools, original)
	n := p.pair.plan.Samples
	lo := p.pair.first * 1600
	if int64(len(a)) != p.pair.srcFrames*1600*4 {
		t.Fatal("original PCM presentation count")
	}
	h, e := wavHeader(n)
	if e != nil {
		t.Fatal(e)
	}
	samples := make([]byte, n*4)
	for j := int64(0); j < n; j++ {
		for c := 0; c < 2; c++ {
			x := int16(binary.LittleEndian.Uint16(a[(lo+j)*4+int64(c*2):]))
			y := int16(math.Round(float64(x) * stereoReference(p.path.Keys, j, c)))
			binary.LittleEndian.PutUint16(samples[j*4+int64(c*2):], uint16(y))
		}
	}
	return append(h, samples...)
}

// Mandatory native NTFS acceptance. Cross-compile or portable actual RGB/PCM
// proof does not qualify this Windows wrapper. Only generated fixture bytes,
// not user assets. No HTTP, launcher, installer or hardware capability.
func TestWindowsNativeProtectedPairedStereoPosition720p30(t *testing.T) {
	tools := effectsTestTools(t)
	ctx, stop := context.WithTimeout(context.Background(), 5*time.Minute)
	defer stop()
	protected, e := timeline2.MakeWindowsHighQualificationParent(t.TempDir())
	if e != nil {
		t.Fatal(e)
	}
	project, e := timeline2.OpenWindowsHighStorage(protected)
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
	path := stereoFixturePath(64000)
	p, e := planPairedStereo(doc, path)
	if e != nil {
		t.Fatal(e)
	}
	fixture := pairFixtureOriginal(t, ctx, tools)
	src, e := os.ReadFile(fixture)
	if e != nil {
		t.Fatal(e)
	}
	note := []byte("{\"fixture\":\"two distinct channels, marker video, explicit positioning\"}")
	manifest := []timeline2.HighAssetFile{{Name: "original.mp4", Bytes: int64(len(src)), SHA256: pairHash(src)}, {Name: "receipt.json", Bytes: int64(len(note)), SHA256: pairHash(note)}}
	assetID := doc.Sources[0].AssetID
	tx, e := assets.BeginAsset(assetID)
	if e != nil {
		t.Fatal(e)
	}
	defer tx.Abort()
	if e = tx.Put(ctx, manifest[0], bytes.NewReader(src)); e != nil {
		t.Fatal(e)
	}
	if e = tx.Put(ctx, manifest[1], bytes.NewReader(note)); e != nil {
		t.Fatal(e)
	}
	acquired, e := tx.Commit(ctx)
	if e != nil {
		t.Fatal(e)
	}
	if e = acquired.Close(); e != nil {
		t.Fatal(e)
	}
	scope := windowsPairedStereoScope{Media: WindowsDirectScope{WorkspaceID: recID(950), RevisionID: recID(951), CaptionRevisionID: recID(952), CaptionTrackSHA256: pairHash([]byte("empty positioned captions"))}, PositionRevisionID: recID(953), PositionPathSHA256: p.pathHash}
	op := windowsPairedStereoOptions{Scope: scope, OutputID: recID(954)}
	reserved, released := 0, 0
	op.Reserve = func(_ context.Context, n int64) (func(), error) {
		if n != 2*(44+64000*4)+nativePairStreamCap+timeline2.HighMetadataLimit {
			t.Fatalf("working reservation omitted a positioned or dry WAV: %d", n)
		}
		reserved++
		return func() { released++ }, nil
	}
	badOpt := op
	badOpt.Scope.PositionRevisionID = scope.Media.RevisionID
	if c, e := renderWindowsProtectedPairedStereo(ctx, tools, doc, path, assets, jobs, exports, manifest, badOpt); e == nil || c != nil || reserved != 0 {
		t.Fatal("unqualified position revision entered allocation")
	}
	badOpt = op
	badOpt.Scope.PositionPathSHA256 = pairHash([]byte("another position"))
	if c, e := renderWindowsProtectedPairedStereo(ctx, tools, doc, path, assets, jobs, exports, manifest, badOpt); e == nil || c != nil || reserved != 0 {
		t.Fatal("changed position digest entered allocation")
	}
	// Inspect the actual context received by a reservation callback. A
	// no-deadline caller must be capped, and a tighter caller deadline must
	// remain exact. These probes refuse allocation, without waiting minutes.
	budgetProbe := op
	budgetCalls := 0
	checkBudget := func(parent context.Context, want time.Time) {
		before := time.Now()
		budgetProbe.Reserve = func(actual context.Context, _ int64) (func(), error) {
			budgetCalls++
			deadline, ok := actual.Deadline()
			if !ok || deadline.After(time.Now().Add(windowsPairedStereoRenderLimit)) || deadline.Before(before) {
				t.Fatal("protected positioning deadline absent or invalid", deadline, ok)
			}
			if !want.IsZero() && !deadline.Equal(want) {
				t.Fatal("tighter caller deadline changed", deadline, want)
			}
			if want.IsZero() && deadline.Before(before.Add(windowsPairedStereoRenderLimit)) {
				t.Fatal("private cap not exact", deadline)
			}
			return nil, errors.New("qualification reservation refused")
		}
		if x, e := renderWindowsProtectedPairedStereo(parent, tools, doc, path, assets, jobs, exports, manifest, budgetProbe); e == nil || x != nil {
			t.Fatal("budget probe unexpectedly allocated")
		}
	}
	checkBudget(context.Background(), time.Time{})
	shortDeadline := time.Now().Add(20 * time.Second)
	shorter, shortCancel := context.WithDeadline(context.Background(), shortDeadline)
	checkBudget(shorter, shortDeadline)
	shortCancel()
	expired, expiredCancel := context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
	defer expiredCancel()
	if x, e := renderWindowsProtectedPairedStereo(expired, tools, doc, path, assets, jobs, exports, manifest, budgetProbe); !errors.Is(e, context.DeadlineExceeded) || x != nil || budgetCalls != 2 {
		t.Fatal("expired caller entered reservation or was not refused", e, budgetCalls)
	}
	phases := map[string]bool{}
	op.Progress = func(phase string, _, _ int64) { phases[phase] = true }
	// Mutate the caller's same slice during Reserve, after admission but
	// before the lease. This must neither alter the lease nor its receipt.
	// The correct on-disk original and receipt are unchanged.
	mutableManifest := append([]timeline2.HighAssetFile(nil), manifest...)
	mutate := op
	mutate.Reserve = func(c context.Context, n int64) (func(), error) {
		mutableManifest[1].SHA256 = pairHash([]byte("untrusted changed receipt after admission"))
		return op.Reserve(c, n)
	}
	cand, e := renderWindowsProtectedPairedStereo(ctx, tools, doc, path, assets, jobs, exports, mutableManifest, mutate)
	if e != nil {
		t.Fatal("native protected positioned render", e)
	}
	defer cand.Abort()
	for _, phase := range []string{"positioned-dry-sealed", "positioned-wet-sealed", "positioned-output-sealed", "positioned-output-verified"} {
		if !phases[phase] {
			t.Fatal("missing actual protected phase", phase)
		}
	}
	pr := cand.Proof()
	if pr.Proof.Profile != pairedStereoProfile || pr.Proof.PositionPathSHA256 != scope.PositionPathSHA256 || pr.Proof.Original.SHA256 != manifest[0].SHA256 || pr.Proof.Media.SourceReceiptSHA256 != manifest[1].SHA256 || pr.Proof.Media.Frames != 40 ||
		pr.Proof.PCM.Dry.Samples != 64000 || pr.Proof.PCM.Positioned.Samples != 64000 || pr.Proof.PCM.Dry.SHA256 == pr.Proof.PCM.Positioned.SHA256 ||
		pr.Proof.Media.AACEdit.PrimingSamples != 1024 || pr.Proof.Media.AACEdit.TerminalPaddingSamples != 512 || pr.Proof.Media.PixelComparisons != 221184000 || pr.Proof.DecodedHeadroom.Peak[0] >= 32767 || pr.Proof.DecodedHeadroom.Peak[1] >= 32767 || pr.Proof.DecodedHeadroom.Nonzero[0] == 0 || pr.Proof.DecodedHeadroom.Nonzero[1] == 0 ||
		pr.DryWAV.Bytes != 44+64000*4 || pr.PositionedWAV.Bytes != pr.DryWAV.Bytes || pr.DryWAV.SHA256 == pr.PositionedWAV.SHA256 {
		t.Fatal("native positioned proof fields differ", pr)
	}
	// The receipt path is cloned. A consumer cannot mutate candidate authority.
	changedProof := cand.Proof()
	changedProof.Proof.PositionPath.Keys[0].PanPermille = 1
	if cand.Proof().Proof.PositionPath.Keys[0].PanPermille != path.Keys[0].PanPermille {
		t.Fatal("proof path not detached")
	}
	probe, e := cand.OpenProof(ctx)
	if e != nil {
		t.Fatal(e)
	}
	if w, e := os.OpenFile(probe.Path(), os.O_WRONLY, 0600); e == nil {
		w.Close()
		t.Fatal("sealed output allowed writable reopen")
	}
	if w, e := os.OpenFile(cand.base.source.Path(), os.O_WRONLY, 0600); e == nil {
		w.Close()
		t.Fatal("leased original allowed writable reopen")
	}
	expected := independentPositionedWAV(t, ctx, tools, fixture, p)
	stereoOracleActual(t, ctx, tools, fixture, probe.Path(), p, expected)
	if e = probe.Close(); e != nil {
		t.Fatal(e)
	}
	// Private dry/wet stages are gone before handoff. Exactly one sealed
	// export stage is retained until publish or Abort.
	if ids, e := jobs.MediaStages(8); e != nil || len(ids) != 0 {
		t.Fatal("private positioning stages retained", ids, e)
	}
	if ids, e := exports.MediaStages(8); e != nil || len(ids) != 1 {
		t.Fatal("candidate export stage not exact", ids, e)
	}
	wrongRev := scope
	wrongRev.PositionRevisionID = recID(960)
	wrongMedia := scope
	wrongMedia.Media.RevisionID = recID(961)
	wrongCaption := scope
	wrongCaption.Media.CaptionRevisionID = recID(962)
	wrongDigest := scope
	wrongDigest.PositionPathSHA256 = pairHash([]byte("altered path"))
	wrongPath := stereoFixturePath(64000)
	wrongPath.Keys[0].PanPermille = -500
	wrongManifest := append([]timeline2.HighAssetFile{}, manifest...)
	wrongManifest[1].SHA256 = pairHash([]byte("different receipt"))
	wrongSource := append([]timeline2.HighAssetFile{}, manifest...)
	wrongSource[0].SHA256 = pairHash([]byte("different original"))
	wrongDoc := pairQualificationDoc(4, 44)
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	for _, a := range []struct {
		ctx      context.Context
		scope    windowsPairedStereoScope
		doc      timeline2.Document
		path     pairedStereoPath
		manifest []timeline2.HighAssetFile
	}{
		{ctx, wrongRev, doc, path, manifest}, {ctx, wrongMedia, doc, path, manifest}, {ctx, wrongCaption, doc, path, manifest}, {ctx, wrongDigest, doc, path, manifest}, {ctx, scope, doc, wrongPath, manifest}, {ctx, scope, wrongDoc, path, manifest}, {ctx, scope, doc, path, wrongManifest}, {ctx, scope, doc, path, mutableManifest}, {ctx, scope, doc, path, wrongSource}, {cancelled, scope, doc, path, manifest},
	} {
		if got, _, e := cand.Commit(a.ctx, a.scope, a.doc, a.path, a.manifest); e == nil || got != nil {
			t.Fatal("stale position/media/source/caption published")
		}
		if d, e := exports.OpenChild(op.OutputID); e == nil {
			d.Close()
			t.Fatal("refusal left published output")
		}
	}
	committed, receipt, e := cand.Commit(ctx, scope, doc, path, manifest)
	if e != nil {
		t.Fatal("verified position publish", e)
	}
	defer committed.Close()
	var decoded windowsPairedStereoReceipt
	if e = json.Unmarshal(receipt, &decoded); e != nil {
		t.Fatal(e)
	}
	canonical, e := json.Marshal(decoded.Evidence.Proof.PositionPath)
	if e != nil || decoded.Format != windowsPairedStereoFormat || decoded.Scope != scope || decoded.OutputID != op.OutputID || pairHash(canonical) != scope.PositionPathSHA256 || decoded.Evidence.Proof.PCM.Positioned.SHA256 != pr.Proof.PCM.Positioned.SHA256 {
		t.Fatal("typed canonical position receipt differs")
	}
	ident := timeline2.WindowsMediaEvidence{Name: "output.mp4", Bytes: pr.Proof.Output.Bytes, SHA256: pr.Proof.Output.SHA256}
	previous := func() {
		f, e := committed.OpenCommittedDirectDownload(ctx, op.OutputID, ident, receipt)
		if e != nil {
			t.Fatal(e)
		}
		b, e := io.ReadAll(f)
		ce := f.Close()
		if e != nil || ce != nil || int64(len(b)) != ident.Bytes || pairHash(b) != ident.SHA256 {
			t.Fatal("previous positioned output changed", e, ce)
		}
	}
	previous()
	if got, _, e := cand.Commit(ctx, scope, doc, path, manifest); e == nil || got != nil {
		t.Fatal("duplicate position publish")
	}
	if reserved != 1 || released != 1 {
		t.Fatal("initial reservation imbalance", reserved, released)
	}
	cancelCtx, cancelRender := context.WithCancel(ctx)
	defer cancelRender()
	opt := op
	opt.OutputID = recID(955)
	opt.Progress = func(phase string, _, _ int64) {
		if phase == "positioned-wet-sealed" {
			cancelRender()
		}
	}
	if c, e := renderWindowsProtectedPairedStereo(cancelCtx, tools, doc, path, assets, jobs, exports, manifest, opt); !errors.Is(e, context.Canceled) || c != nil {
		t.Fatal("cancelled positioned work left candidate")
	}
	previous()
	for _, root := range []*timeline2.WindowsHighStorage{jobs, exports} {
		ids, e := root.MediaStages(8)
		if e != nil || len(ids) != 0 {
			t.Fatal("cancelled position stages retained", ids, e)
		}
	}
	if reserved != 2 || released != 2 {
		t.Fatal("cancel reservation imbalance", reserved, released)
	}
	// Existing no-replacement commit must refuse a colliding output identifier
	// even when a different explicitly authorized path completes qualification.
	conflictPath := stereoFixturePath(64000)
	conflictPath.Keys[0].PanPermille = -450
	cp, e := planPairedStereo(doc, conflictPath)
	if e != nil {
		t.Fatal(e)
	}
	conflict := op
	conflict.Scope.PositionRevisionID = recID(963)
	conflict.Scope.PositionPathSHA256 = cp.pathHash
	c, e := renderWindowsProtectedPairedStereo(ctx, tools, doc, conflictPath, assets, jobs, exports, manifest, conflict)
	if e != nil || c == nil {
		t.Fatal("collision control did not reach second qualified render", e)
	}
	defer c.Abort()
	conflictProof := c.Proof()
	if conflictProof.Proof.PositionPathSHA256 != cp.pathHash || conflictProof.Proof.Media.Frames != 40 ||
		conflictProof.Proof.PCM.Positioned.Samples != 64000 ||
		conflictProof.Proof.PCM.Positioned.SHA256 == pr.Proof.PCM.Positioned.SHA256 {
		t.Fatal("collision control did not qualify distinct position", conflictProof)
	}
	if got, _, e := c.Commit(ctx, conflict.Scope, doc, conflictPath, manifest); !errors.Is(e, os.ErrExist) || got != nil {
		t.Fatal("positioned collision did not return exact no-replace refusal", e)
	}
	previous()
	if reserved != 3 || released != 3 {
		t.Fatal("collision reservation imbalance", reserved, released)
	}
	originalLease, e := assets.OpenVerifiedOriginalRenderLease(ctx, assetID, manifest)
	if e != nil {
		t.Fatal(e)
	}
	defer originalLease.Close()
	if e = originalLease.Verify(ctx); e != nil {
		t.Fatal("original or receipt changed", e)
	}
	for _, root := range []*timeline2.WindowsHighStorage{jobs, exports} {
		ids, e := root.MediaStages(8)
		if e != nil || len(ids) != 0 {
			t.Fatal("unexpected stages retained", ids, e)
		}
	}
	t.Logf("Windows NTFS protected positioned 40f / 64000 pairs, 1024 priming/512 padding, 221184000 actual RGB comparisons, decoded peaks %v. Separate sealed dry/wet WAVs, canonical position receipt, manifest capture under callback mutation, private/caller deadlines, stale/cancel/exact no-replace and previous original/output preserved.", pr.Proof.DecodedHeadroom.Peak)
}
