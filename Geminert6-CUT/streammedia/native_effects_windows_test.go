//go:build windows && (amd64 || arm64) && go1.25

package streammedia

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"testing"
	"time"

	"github.com/geminert6-art/cut/timeline2"
)

// A Linux pass of TestNativeEffectsCoreActualPipeline or a PE crossbuild
// is not a substitute for this named, non-skipped, actual Windows gate.
func TestWindowsProtectedEffects720p30Actual(t *testing.T) {
	tools := effectsTestTools(t)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	parent, e := timeline2.MakeWindowsHighQualificationParent(t.TempDir())
	if e != nil {
		t.Fatal(e)
	}
	project, e := timeline2.OpenWindowsHighStorage(parent)
	if e != nil {
		t.Fatal(e)
	}
	defer project.Close()
	child := func(name string) *timeline2.WindowsHighStorage {
		t.Helper()
		d, e := project.CreateChild(name)
		if e != nil {
			t.Fatal(e)
		}
		return d
	}
	assets, jobs, exports := child("assets"), child("jobs"), child("exports")
	defer assets.Close()
	defer jobs.Close()
	defer exports.Close()
	payload := effectsTestSource(t, ctx, tools.FFmpeg)
	receiptBytes := []byte("{\"fixture\":\"original ordinal bars\"}")
	original := timeline2.HighAssetFile{Name: "original.mp4", Bytes: int64(len(payload)), SHA256: effectsTestDigest(payload)}
	receipt := timeline2.HighAssetFile{Name: "receipt.json", Bytes: int64(len(receiptBytes)), SHA256: effectsTestDigest(receiptBytes)}
	manifest := []timeline2.HighAssetFile{original, receipt}
	sid := recID(501)
	tx, e := assets.BeginAsset(sid)
	if e != nil {
		t.Fatal(e)
	}
	defer tx.Abort()
	if e = tx.Put(ctx, original, bytes.NewReader(payload)); e != nil {
		t.Fatal(e)
	}
	if e = tx.Put(ctx, receipt, bytes.NewReader(receiptBytes)); e != nil {
		t.Fatal(e)
	}
	a, e := tx.Commit(ctx)
	if e != nil {
		t.Fatal(e)
	}
	a.Close()
	source, e := assets.OpenVerifiedOriginalRenderLease(ctx, sid, manifest)
	if e != nil {
		t.Fatal(e)
	}
	v, e := DiscoverDirectVideo(ctx, tools.FFprobe, source.Path(), effectsTestSourceFrames)
	if e != nil {
		source.Close()
		t.Fatal(e)
	}
	if e = source.Close(); e != nil {
		t.Fatal(e)
	}
	doc := effectsTestDoc(t, v)
	scope := WindowsDirectScope{WorkspaceID: recID(591), RevisionID: recID(592), CaptionRevisionID: recID(593), CaptionTrackSHA256: effectsTestDigest([]byte("empty authorized captions"))}
	n, r := 0, 0
	opts := WindowsDirectFixtureOptions{Scope: scope, OutputID: recID(594), Reserve: func(_ context.Context, size int64) (func(), error) {
		if size != 2*effectsStreamCap+timeline2.HighMetadataLimit {
			t.Fatal("scratch admission", size)
		}
		n++
		return func() { r++ }, nil
	}}
	if x, e := RenderWindowsProtectedEffects(ctx, tools, doc, []byte(effectsTestCube+"# stale"), assets, jobs, exports, manifest, opts); e == nil || x != nil {
		t.Fatal("changed LUT admitted")
	}
	bad := opts
	bad.Scope.CaptionCues = 1
	if x, e := RenderWindowsProtectedEffects(ctx, tools, doc, []byte(effectsTestCube), assets, jobs, exports, manifest, bad); e == nil || x != nil {
		t.Fatal("captions discarded")
	}
	if n != 0 || r != 0 {
		t.Fatal("rejected edit reserved storage")
	}
	x, e := RenderWindowsProtectedEffects(ctx, tools, doc, []byte(effectsTestCube), assets, jobs, exports, manifest, opts)
	if e != nil {
		t.Fatal("protected Windows effects", e)
	}
	defer x.Abort()
	p := x.Proof()
	if p.Profile != nativeEffectsProfile || p.Frames != 5 || p.ComparedFrames != 10 || p.FirstSourceFrame != 2 || p.EndSourceFrameExclusive != 7 || p.ReferencePasses != 3 || p.ReferenceBytesPerPass != 1280*720*3*5 || !p.Crop || p.PositionKeys != 2 || p.LUT.IntensityPermille != 750 || p.SourceSHA256 != original.SHA256 || p.SourceReceiptSHA256 != receipt.SHA256 || !validDigest(p.StoredPresentedRGBSHA256) || !validDigest(p.ReferenceSHA256) {
		t.Fatal("semantic evidence", p)
	}
	change := effectsTestDoc(t, v)
	change.Tracks[0].Clips[0].Video.LUT.IntensityPermille = 500
	if opened, _, e := x.Commit(ctx, scope, change); e == nil {
		opened.Close()
		t.Fatal("changed grade allowed at publish")
	}
	rev := scope
	rev.RevisionID = recID(595)
	if opened, _, e := x.Commit(ctx, rev, doc); e == nil {
		opened.Close()
		t.Fatal("stale revision allowed at publish")
	}
	if opened, e := exports.OpenChild(opts.OutputID); !errors.Is(e, os.ErrNotExist) {
		if opened != nil {
			opened.Close()
		}
		t.Fatal("premature visible result", e)
	}
	held, e := assets.OpenVerifiedOriginalRenderLease(ctx, sid, manifest)
	if e != nil {
		t.Fatal(e)
	}
	defer held.Close()
	check, e := x.OpenProof(ctx)
	if e != nil {
		t.Fatal(e)
	}
	effectsIndependentOracle(t, ctx, tools, held.Path(), check.Path(), true, 750)
	if e = check.Close(); e != nil {
		t.Fatal(e)
	}
	published, proofReceipt, e := x.Commit(ctx, scope, doc)
	if e != nil {
		t.Fatal(e)
	}
	published.Close()
	var got struct {
		Format   string
		Scope    WindowsDirectScope
		OutputID string
		Proof    WindowsEffectsProof
	}
	if e = json.Unmarshal(proofReceipt, &got); e != nil || got.Format != "cut.windows.protected.effects.1" || got.Proof != p || got.Scope != scope || got.OutputID != opts.OutputID {
		t.Fatalf("wrong typed receipt: %v %#v", e, got)
	}
	if n != 1 || r != 1 {
		t.Fatal("success reservation", n, r)
	}
	// A new private stage can be opened even with this target UUID, but
	// the no-replace publish must specifically report the name collision.
	// Make the proposed contents different so reopening the original after
	// failure tests actual byte preservation, not just deterministic encoding.
	dupe, e := RenderWindowsProtectedEffects(ctx, tools, change, []byte(effectsTestCube), assets, jobs, exports, manifest, opts)
	if e != nil {
		t.Fatal("valid second sealed candidate required for no-replace proof", e)
	}
	if dupe.Proof().OutputSHA256 == p.OutputSHA256 {
		t.Fatal("collision probe did not differ")
	}
	if d, _, er := dupe.Commit(ctx, scope, change); !errors.Is(er, os.ErrExist) {
		if d != nil {
			d.Close()
		}
		t.Fatal("expected existing-target refusal", er)
	}
	if er := dupe.Abort(); er != nil {
		t.Fatal(er)
	}
	abort, cancel2 := context.WithCancel(ctx)
	defer cancel2()
	ao := opts
	ao.OutputID = recID(596)
	sawEncoded := false
	ao.Progress = func(label string, _, _ int64) {
		if label == "encode-effects" {
			sawEncoded = true
			cancel2()
		}
	}
	if candidate, e := RenderWindowsProtectedEffects(abort, tools, doc, []byte(effectsTestCube), assets, jobs, exports, manifest, ao); !errors.Is(e, context.Canceled) || candidate != nil || !sawEncoded {
		t.Fatal("canceled encoded candidate admitted", e)
	}
	if d, e := exports.OpenChild(ao.OutputID); !errors.Is(e, os.ErrNotExist) {
		if d != nil {
			d.Close()
		}
		t.Fatal("canceled output published", e)
	}
	if n != r {
		t.Fatal("reservation leak", n, r)
	}
	for _, c := range []*timeline2.WindowsHighStorage{jobs, exports} {
		if s, e := c.MediaStages(32); e != nil || len(s) != 0 {
			t.Fatal("private stage leak", s, e)
		}
	}
	if e = held.Verify(ctx); e != nil {
		t.Fatal("immutable source changed", e)
	}
	media := timeline2.WindowsMediaEvidence{Name: "output.mp4", SHA256: p.OutputSHA256, Bytes: p.OutputBytes}
	readback, e := exports.OpenVerifiedMediaExport(ctx, opts.OutputID, media, proofReceipt)
	if e != nil {
		t.Fatal(e)
	}
	dl, e := readback.OpenCommittedDirectDownload(ctx, opts.OutputID, media, proofReceipt)
	if e != nil {
		readback.Close()
		t.Fatal(e)
	}
	b, e := io.ReadAll(io.LimitReader(dl, effectsStreamCap+1))
	if closeErr := dl.Close(); e == nil {
		e = closeErr
	}
	readback.Close()
	if e != nil {
		t.Fatal(e)
	}
	if int64(len(b)) != p.OutputBytes || effectsTestDigest(b) != p.OutputSHA256 {
		t.Fatal("fresh committed readback differs")
	}
	t.Logf("actual Windows protected LUT+crop+linear motion: 5 frames/30fps, all 180 independent marker values and 10 full YUV frames passed, output %d bytes; original, old output, cancellation, work budget, scope and stale LUT checks passed", p.OutputBytes)
}
