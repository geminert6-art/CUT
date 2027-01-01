//go:build windows && (amd64 || arm64) && go1.25

package streammedia

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"time"

	"github.com/geminert6-art/cut/timeline2"
)

const (
	windowsPairedStereoFormat      = "cut.windows.protected.paired.stereo-position.1"
	windowsPairedStereoRenderLimit = 3 * time.Minute
)

// Explicit sidecar snapshot, in addition to the current protected media and
// empty caption revision. The future authenticated host must persist/resolve
// the position revision and its canonical path from its own saved records
// under its job gate; none of these request values are a grant of authority.
// The current fixture has no public writer, current-revision or HTTP route.
type windowsPairedStereoScope struct {
	Media              WindowsDirectScope `json:"media"`
	PositionRevisionID string             `json:"positionRevisionId"`
	PositionPathSHA256 string             `json:"positionPathSha256"`
}

func (s windowsPairedStereoScope) valid(pathHash string) bool {
	return s.Media.valid() && winDirectUUID.MatchString(s.PositionRevisionID) &&
		s.PositionRevisionID != s.Media.WorkspaceID && s.PositionRevisionID != s.Media.RevisionID && s.PositionRevisionID != s.Media.CaptionRevisionID &&
		validDigest(s.PositionPathSHA256) && s.PositionPathSHA256 == pathHash
}

type windowsPairedStereoOptions struct {
	Scope    windowsPairedStereoScope
	OutputID string
	Reserve  func(context.Context, int64) (func(), error)
	Progress func(string, int64, int64)
}
type windowsPairedStereoEvidence struct {
	Proof         pairedStereoProof              `json:"proof"`
	DryWAV        timeline2.WindowsMediaEvidence `json:"dryWav"`
	PositionedWAV timeline2.WindowsMediaEvidence `json:"positionedWav"`
}
type windowsPairedStereoReceipt struct {
	Format   string                      `json:"format"`
	Scope    windowsPairedStereoScope    `json:"scope"`
	OutputID string                      `json:"outputId"`
	Evidence windowsPairedStereoEvidence `json:"evidence"`
}
type windowsPairedStereoCandidate struct {
	base              *WindowsDirectCandidate
	scope             windowsPairedStereoScope
	evidence          windowsPairedStereoEvidence
	original, receipt timeline2.HighAssetFile
}

func (c *windowsPairedStereoCandidate) Proof() windowsPairedStereoEvidence {
	if c == nil || c.base == nil {
		return windowsPairedStereoEvidence{}
	}
	p := c.evidence
	p.Proof.PositionPath.Keys = append([]pairedStereoKey{}, p.Proof.PositionPath.Keys...)
	return p
}
func (c *windowsPairedStereoCandidate) Abort() error {
	if c == nil {
		return nil
	}
	return c.base.Abort()
}
func (c *windowsPairedStereoCandidate) OpenProof(ctx context.Context) (*timeline2.WindowsMediaProbe, error) {
	if c == nil || c.base == nil {
		return nil, directFail("inactive paired-position candidate")
	}
	return c.base.OpenProof(ctx)
}

// The caller holds its authenticated current revision gate while providing
// the freshly captured media/caption/position scope, document, position
// selection and immutable original manifest. This separate candidate has no
// implicit editing or publication interface outside this internal verifier.
func (c *windowsPairedStereoCandidate) Commit(ctx context.Context, current windowsPairedStereoScope, doc timeline2.Document, path pairedStereoPath, manifest []timeline2.HighAssetFile) (*timeline2.WindowsHighStorage, []byte, error) {
	if ctx == nil || c == nil || c.base == nil || c.base.done || current != c.scope {
		return nil, nil, directFail("current protected position scope differs")
	}
	if e := ctx.Err(); e != nil {
		return nil, nil, e
	}
	p, e := planPairedStereo(doc, path)
	if e != nil || !current.valid(p.pathHash) || p.pathHash != c.evidence.Proof.PositionPathSHA256 || p.pair.documentHash != c.evidence.Proof.Media.DocumentSHA256 {
		return nil, nil, directFail("current linked document or position path differs")
	}
	original, receipt, e := pairedManifest(manifest)
	if e != nil || original != c.original || receipt != c.receipt {
		return nil, nil, directFail("current positioned original or receipt differs")
	}
	return c.base.commitVerified(ctx, current.Media, doc, func() ([]byte, error) {
		return json.Marshal(windowsPairedStereoReceipt{windowsPairedStereoFormat, c.scope, c.base.outputID, c.evidence})
	})
}

// Read back a complete bounded WAV from its protected sealed read handle.
// The full WAV identity (including canonical header) is distinct from its
// PCM-only evidence, which the shared verifier independently checks.
func samePositionedWAVHandle(ctx context.Context, p *timeline2.WindowsMediaProbe, want timeline2.WindowsMediaEvidence) error {
	got, e := pairedStereoFileHash(ctx, p, want.Bytes)
	if e != nil {
		return e
	}
	if want.Name != "normalized.wav" || got.Bytes != want.Bytes || got.SHA256 != want.SHA256 {
		return directFail("protected position WAV handle differs")
	}
	return nil
}

// Standalone private native fixture adapter. Never registered as a native
// host capability. Every external decoder/encoder gets immutable read-only
// source/probe paths or bounded Go writer/stdin pipes, never a writable
// encoder path. Two private canonically sealed WAVs use different stage IDs.
func renderWindowsProtectedPairedStereo(ctx context.Context, t DirectTools, doc timeline2.Document, path pairedStereoPath, assets, jobs, exports *timeline2.WindowsHighStorage, manifest []timeline2.HighAssetFile, o windowsPairedStereoOptions) (result *windowsPairedStereoCandidate, err error) {
	if ctx == nil || !filepath.IsAbs(t.FFmpeg) || !filepath.IsAbs(t.FFprobe) || !winDirectUUID.MatchString(o.OutputID) || o.Reserve == nil {
		return nil, directFail("explicit protected paired-position options required")
	}
	if err = ctx.Err(); err != nil {
		return nil, err
	}
	// All actual reads, decoders, verification and cooperative callbacks use
	// the earlier of the caller deadline and this private elapsed cap.
	ctx, cancel := context.WithTimeout(ctx, windowsPairedStereoRenderLimit)
	defer cancel()
	// Freeze the one manifest before admitting it and before any callback.
	// The exact same original and receipt evidence opens the held lease.
	if len(manifest) != 2 {
		return nil, directFail("exact two-member positioned manifest required")
	}
	captured := append([]timeline2.HighAssetFile(nil), manifest...)
	if err = timeline2.QualifyWindowsDirectRoots(assets, jobs, exports); err != nil {
		return nil, err
	}
	p, e := planPairedStereo(doc, path)
	if e != nil || !o.Scope.valid(p.pathHash) {
		return nil, directFail("protected linked position profile or captured scope differs")
	}
	original, receipt, e := pairedManifest(captured)
	if e != nil {
		return nil, e
	}
	header, e := wavHeader(p.pair.plan.Samples)
	if e != nil {
		return nil, e
	}
	wavBytes := int64(len(header)) + p.pair.plan.Samples*4
	reservation := 2*wavBytes + nativePairStreamCap + timeline2.HighMetadataLimit
	free, e := jobs.AvailableBytes()
	if e != nil || reservation < 1 || reservation > free-(128<<20) {
		return nil, directFail("protected positioned working reserve unavailable")
	}
	release, e := o.Reserve(ctx, reservation)
	if e != nil || release == nil {
		if release != nil {
			release()
		}
		return nil, directFail("protected positioned exclusive reservation refused")
	}
	b := &WindowsDirectCandidate{assets: assets, jobs: jobs, exports: exports, scope: o.Scope.Media, outputID: o.OutputID, reserved: release}
	success := false
	defer func() {
		if !success {
			err = errors.Join(err, b.Abort())
			result = nil
		}
	}()
	// Stage/probe errors must prevent successful handoff, not disappear.
	cleanup := func(e error) {
		if e != nil {
			success = false
			err = errors.Join(err, e)
			result = nil
		}
	}
	step := func(name string) error {
		if o.Progress != nil {
			o.Progress(name, 1, 1)
		}
		return ctx.Err()
	}
	if e = ctx.Err(); e != nil {
		return nil, e
	}
	b.source, e = assets.OpenVerifiedOriginalRenderLease(ctx, p.pair.assetID, captured)
	if e != nil {
		return nil, e
	}
	dry, e := jobs.BeginDerivativeStage("normalized.wav", wavBytes)
	if e != nil {
		return nil, e
	}
	defer func() { cleanup(dry.Abort()) }()
	selected, e := preparePairedStereoDry(ctx, t, p, b.source.Path(), b.source, original.Bytes, dry)
	if e != nil {
		return nil, e
	}
	if selected.Original != (pairedStereoFileEvidence{original.Bytes, original.SHA256}) {
		return nil, directFail("positioned original byte proof differs")
	}
	dryIdentity, e := dry.Seal(ctx)
	if e != nil {
		return nil, e
	}
	if dryIdentity.Bytes != wavBytes {
		return nil, directFail("protected dry WAV size differs")
	}
	dryProbe, e := dry.OpenProbe(ctx)
	if e != nil {
		return nil, e
	}
	defer func() { cleanup(dryProbe.Close()) }()
	if e = samePositionedWAVHandle(ctx, dryProbe, dryIdentity); e != nil {
		return nil, e
	}
	if e = step("positioned-dry-sealed"); e != nil {
		return nil, e
	}
	wet, e := jobs.BeginDerivativeStage("normalized.wav", wavBytes)
	if e != nil {
		return nil, e
	}
	defer func() { cleanup(wet.Abort()) }()
	if dry.StageID() == wet.StageID() {
		return nil, directFail("dry and positioned tracks share a stage")
	}
	pcm, e := applyPairedStereo(ctx, p, dryProbe, selected.PCM, wet)
	if e != nil {
		return nil, e
	}
	if e = pairedStereoHeadroom(p, pcm); e != nil {
		return nil, e
	}
	wetIdentity, e := wet.Seal(ctx)
	if e != nil {
		return nil, e
	}
	if wetIdentity.Bytes != wavBytes {
		return nil, directFail("protected positioned WAV size differs")
	}
	wetProbe, e := wet.OpenProbe(ctx)
	if e != nil {
		return nil, e
	}
	defer func() { cleanup(wetProbe.Close()) }()
	if e = samePositionedWAVHandle(ctx, wetProbe, wetIdentity); e != nil {
		return nil, e
	}
	if e = step("positioned-wet-sealed"); e != nil {
		return nil, e
	}
	b.stage, e = exports.BeginExportStage(o.OutputID, nativePairStreamCap)
	if e != nil {
		return nil, e
	}
	if e = encodePairedStereo(ctx, t, p, b.source.Path(), wetProbe, pcm, b.stage); e != nil {
		return nil, e
	}
	b.identity, e = b.stage.Seal(ctx)
	if e != nil {
		return nil, e
	}
	if e = step("positioned-output-sealed"); e != nil {
		return nil, e
	}
	output, e := b.stage.OpenProbe(ctx)
	if e != nil {
		return nil, e
	}
	defer func() { cleanup(output.Close()) }()
	proof, e := provePairedStereo(ctx, t, p, b.source.Path(), output.Path(), b.source, selected, dryProbe, wetProbe, pcm, output, b.identity.Bytes)
	if e != nil {
		return nil, e
	}
	if proof.Original != (pairedStereoFileEvidence{original.Bytes, original.SHA256}) ||
		proof.Output != (pairedStereoFileEvidence{b.identity.Bytes, b.identity.SHA256}) ||
		proof.PositionPathSHA256 != o.Scope.PositionPathSHA256 || proof.Media.DocumentSHA256 != p.pair.documentHash {
		return nil, directFail("protected positioned exact media proof differs")
	}
	if e = samePositionedWAVHandle(ctx, dryProbe, dryIdentity); e != nil {
		return nil, e
	}
	if e = samePositionedWAVHandle(ctx, wetProbe, wetIdentity); e != nil {
		return nil, e
	}
	if e = output.Close(); e != nil {
		return nil, e
	}
	if e = wetProbe.Close(); e != nil {
		return nil, e
	}
	if e = dryProbe.Close(); e != nil {
		return nil, e
	}
	if e = wet.Abort(); e != nil {
		return nil, e
	}
	if e = dry.Abort(); e != nil {
		return nil, e
	}
	if e = b.source.Verify(ctx); e != nil {
		return nil, e
	}
	if e = step("positioned-output-verified"); e != nil {
		return nil, e
	}
	b.proof.DocumentSHA256 = p.pair.documentHash
	proof.Media.SourceReceiptSHA256 = receipt.SHA256
	proof.Media.OutputSHA256 = b.identity.SHA256
	proof.Media.OutputBytes = b.identity.Bytes
	success = true
	return &windowsPairedStereoCandidate{base: b, scope: o.Scope, evidence: windowsPairedStereoEvidence{proof, dryIdentity, wetIdentity}, original: original, receipt: receipt}, nil
}
