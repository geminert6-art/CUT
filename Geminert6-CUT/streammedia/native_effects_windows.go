//go:build windows && (amd64 || arm64) && go1.25

package streammedia

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"

	"github.com/geminert6-art/cut/timeline2"
)

// Explicit isolated profile. No public launcher, default, Android or native
// media capability calls this entry point. The source and destination are
// protected collection handles; the LUT is already user-authorized bytes.
type WindowsEffectsProof struct {
	Profile                  string            `json:"profile"`
	DocumentSHA256           string            `json:"documentSha256"`
	SourceAssetID            string            `json:"sourceAssetId"`
	SourceSHA256             string            `json:"sourceSha256"`
	SourceReceiptSHA256      string            `json:"sourceReceiptSha256"`
	FirstSourceFrame         int64             `json:"firstSourceFrame"`
	EndSourceFrameExclusive  int64             `json:"endSourceFrameExclusive"`
	LUT                      timeline2.LUTEdit `json:"lut"`
	Crop                     bool              `json:"crop"`
	PositionKeys             int               `json:"positionKeys"`
	Width                    int               `json:"width"`
	Height                   int               `json:"height"`
	FrameRate                timeline2.Time    `json:"frameRate"`
	TimeBase                 timeline2.Time    `json:"timeBase"`
	Frames                   int64             `json:"frames"`
	ReferenceSHA256          string            `json:"referenceRgbSha256"`
	ReferenceBytesPerPass    int64             `json:"referenceRgbBytesPerPass"`
	ReferencePasses          int64             `json:"referencePasses"`
	ComparedFrames           int64             `json:"comparedFrames"`
	StoredPresentedRGBSHA256 string            `json:"storedPresentedRgbSha256"`
	OutputSHA256             string            `json:"outputSha256"`
	OutputBytes              int64             `json:"outputBytes"`
}

type WindowsEffectsCandidate struct {
	base  *WindowsDirectCandidate
	proof WindowsEffectsProof
}

func (r *WindowsEffectsCandidate) Proof() WindowsEffectsProof {
	if r == nil {
		return WindowsEffectsProof{}
	}
	return r.proof
}
func (r *WindowsEffectsCandidate) Abort() error {
	if r == nil {
		return nil
	}
	return r.base.Abort()
}
func (r *WindowsEffectsCandidate) OpenProof(ctx context.Context) (*timeline2.WindowsMediaProbe, error) {
	if r == nil {
		return nil, directFail("inactive effects candidate")
	}
	return r.base.OpenProof(ctx)
}
func (r *WindowsEffectsCandidate) Commit(ctx context.Context, current WindowsDirectScope, doc timeline2.Document) (*timeline2.WindowsHighStorage, []byte, error) {
	if r == nil || r.base == nil {
		return nil, nil, directFail("inactive effects candidate")
	}
	return r.base.commitVerified(ctx, current, doc, func() ([]byte, error) {
		return json.Marshal(struct {
			Format   string              `json:"format"`
			Scope    WindowsDirectScope  `json:"scope"`
			OutputID string              `json:"outputId"`
			Proof    WindowsEffectsProof `json:"proof"`
		}{"cut.windows.protected.effects.1", r.base.scope, r.base.outputID, r.proof})
	})
}

func RenderWindowsProtectedEffects(ctx context.Context, t DirectTools, doc timeline2.Document, cube []byte, assets, jobs, exports *timeline2.WindowsHighStorage, manifest []timeline2.HighAssetFile, o WindowsDirectFixtureOptions) (result *WindowsEffectsCandidate, err error) {
	if ctx == nil || !filepath.IsAbs(t.FFmpeg) || !filepath.IsAbs(t.FFprobe) || !o.Scope.valid() || !winDirectUUID.MatchString(o.OutputID) || o.Reserve == nil {
		return nil, directFail("explicit protected effects scope and tools required")
	}
	if e := ctx.Err(); e != nil {
		return nil, e
	}
	if e := timeline2.QualifyWindowsDirectRoots(assets, jobs, exports); e != nil {
		return nil, e
	}
	a, e := planNativeEffects(doc, cube)
	if e != nil {
		return nil, e
	}
	if len(manifest) != 2 {
		return nil, directFail("native effects original and receipt manifest required")
	}
	manifest = append([]timeline2.HighAssetFile(nil), manifest...)
	var original, receipt timeline2.HighAssetFile
	for _, f := range manifest {
		switch f.Name {
		case "original.mp4":
			original = f
		case "receipt.json":
			receipt = f
		}
	}
	if original.Bytes < 1 || original.Bytes > effectsStreamCap || receipt.Bytes < 1 || receipt.Bytes > timeline2.HighMetadataLimit || !validDigest(original.SHA256) || !validDigest(receipt.SHA256) {
		return nil, directFail("native effects original and receipt manifest invalid")
	}
	reservation := a.stream.ReservedBytes + timeline2.HighMetadataLimit
	free, e := jobs.AvailableBytes()
	if e != nil || reservation > free-(128<<20) {
		return nil, directFail("native effects storage reservation unavailable")
	}
	release, e := o.Reserve(ctx, reservation)
	if e != nil || release == nil {
		return nil, directFail("native effects explicit reservation failed")
	}
	b := &WindowsDirectCandidate{assets: assets, jobs: jobs, exports: exports, scope: o.Scope, outputID: o.OutputID, reserved: release}
	// The private base's only semantic dependency for Commit is the exact
	// current document hash. Never return a direct-source-fidelity receipt
	// for intentionally transformed pixels.
	b.proof.DocumentSHA256 = a.documentHash
	defer func() {
		if result == nil {
			err = errors.Join(err, b.Abort())
		}
	}()
	s, e := assets.OpenVerifiedOriginalRenderLease(ctx, a.source.AssetID, manifest)
	if e != nil {
		return nil, e
	}
	b.source = s
	x, e := a.reference(ctx, t, DirectAsset{Path: s.Path(), SHA256: original.SHA256, Bytes: original.Bytes})
	if e != nil {
		return nil, e
	}
	p := a.stream.Composition.Timeline
	step := func(label string, n, total int64) {
		if o.Progress != nil {
			o.Progress(label, n, total)
		}
	}
	step("verify-effects-source", 1, 1)
	if e = ctx.Err(); e != nil {
		return nil, e
	}
	spool, e := jobs.BeginAnnexSpool(effectsStreamCap)
	if e != nil {
		return nil, e
	}
	defer func() { err = errors.Join(err, spool.Abort()) }()
	if e = x.encode(ctx, spool); e != nil {
		return nil, e
	}
	if _, e = spool.Seal(ctx); e != nil {
		return nil, e
	}
	step("encode-effects", p.Frames, p.Frames)
	if e = ctx.Err(); e != nil {
		return nil, e
	}
	sp, e := spool.OpenProbe(ctx)
	if e != nil {
		return nil, e
	}
	stage, e := exports.BeginExportStage(o.OutputID, effectsStreamCap)
	if e != nil {
		return nil, errors.Join(e, sp.Close())
	}
	b.stage = stage
	e = muxDirect(ctx, t, sp.Path(), stage, 30)
	e = errors.Join(e, sp.Close())
	if e != nil {
		return nil, e
	}
	id, e := stage.Seal(ctx)
	if e != nil {
		return nil, e
	}
	b.identity = id
	if e = spool.Abort(); e != nil {
		return nil, e
	}
	probe, e := stage.OpenProbe(ctx)
	if e != nil {
		return nil, e
	}
	rgb, e := func() (string, error) {
		for _, raw := range []bool{false, true} {
			if e := x.verify(ctx, probe.Path(), raw); e != nil {
				return "", e
			}
		}
		return windowsDirectCompareStoredPresented(ctx, t, probe.Path(), p.Frames)
	}()
	e = errors.Join(e, probe.Close())
	if e != nil {
		return nil, e
	}
	if !x.verified[0] || !x.verified[1] || !validDigest(rgb) {
		return nil, directFail("native effects full output proof incomplete")
	}
	if e = s.Verify(ctx); e != nil {
		return nil, e
	}
	if e = ctx.Err(); e != nil {
		return nil, e
	}
	step("verify-effects-output", 2*p.Frames, 2*p.Frames)
	if e = ctx.Err(); e != nil {
		return nil, e
	}
	cut := p.Visuals[0]
	r := &WindowsEffectsCandidate{base: b, proof: WindowsEffectsProof{
		Profile: nativeEffectsProfile, DocumentSHA256: a.documentHash,
		SourceAssetID: a.source.AssetID, SourceSHA256: original.SHA256, SourceReceiptSHA256: receipt.SHA256,
		FirstSourceFrame: cut.SourceFirstFrame, EndSourceFrameExclusive: cut.SourceEndFrame,
		LUT: a.edit, Crop: a.hasCrop, PositionKeys: a.motionKeys,
		Width: p.Width, Height: p.Height, FrameRate: p.FrameRate, TimeBase: timeline2.Time{Numerator: 1, Denominator: 30000}, Frames: p.Frames,
		ReferenceSHA256: x.ref.expected, ReferenceBytesPerPass: a.stream.ReferenceRGBBytes,
		ReferencePasses: 3, ComparedFrames: 2 * p.Frames,
		StoredPresentedRGBSHA256: rgb, OutputSHA256: id.SHA256, OutputBytes: id.Bytes,
	}}
	return r, nil
}
