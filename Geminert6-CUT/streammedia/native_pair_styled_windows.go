//go:build windows && (amd64 || arm64) && go1.25

package streammedia

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"time"

	"github.com/geminert6-art/cut/captions/raster"
	"github.com/geminert6-art/cut/captions/stylev2"
	"github.com/geminert6-art/cut/timeline2"
)

// Explicit protected candidate. No installed editor, HTTP route, installer
// or default/native capability invokes this path. Scope comes from a caller
// with an authenticated saved document, original, LUT and caption receipt.
type WindowsPairedStyledCandidate struct {
	b                 *WindowsDirectCandidate
	proof             NativePairedStyledProof
	original, receipt timeline2.HighAssetFile
}

func (c *WindowsPairedStyledCandidate) Proof() NativePairedStyledProof {
	if c == nil {
		return NativePairedStyledProof{}
	}
	return c.proof
}
func (c *WindowsPairedStyledCandidate) Abort() error {
	if c == nil {
		return nil
	}
	return c.b.Abort()
}
func (c *WindowsPairedStyledCandidate) OpenProof(ctx context.Context) (*timeline2.WindowsMediaProbe, error) {
	if c == nil || c.b == nil {
		return nil, directFail("inactive combined protected candidate")
	}
	return c.b.OpenProof(ctx)
}

func validPairedStyledScope(s WindowsDirectScope, p *nativePairedStyledPlan) bool {
	return p != nil && winDirectUUID.MatchString(s.WorkspaceID) && winDirectUUID.MatchString(s.RevisionID) && winDirectUUID.MatchString(s.CaptionRevisionID) && validDigest(s.CaptionTrackSHA256) && s.CaptionTrackSHA256 == p.captionHash && s.CaptionCues == p.cues && s.CaptionCues > 0 && s.CaptionCues <= nativePairedStyledMaxCues
}

// Commit requires current, not cached, authorized authored document, actual
// canonical caption bytes, actual original LUT bytes, and both manifest
// receipts. Caller holds the current revision/caption authority gate for
// the entire call. Neutral scope rules and direct publication are unchanged.
func (c *WindowsPairedStyledCandidate) Commit(ctx context.Context, scope WindowsDirectScope, doc timeline2.Document, cube, captionBytes []byte, current []timeline2.HighAssetFile) (*timeline2.WindowsHighStorage, []byte, error) {
	if c == nil || c.b == nil || ctx == nil || ctx.Err() != nil || c.b.done || scope != c.b.scope {
		return nil, nil, directFail("inactive or stale combined protected scope")
	}
	p, e := planNativePairedStyled(doc, cube, captionBytes)
	if e != nil || !validPairedStyledScope(scope, p) || p.docHash != c.proof.DocumentSHA256 || p.visual.edit != c.proof.LUT || p.captionHash != c.proof.CaptionTrackSHA256 || p.cues != c.proof.CaptionCues {
		return nil, nil, directFail("current saved combined document, grade or caption receipt differs")
	}
	original, receipt, e := pairedManifest(current)
	if e != nil || original != c.original || receipt != c.receipt {
		return nil, nil, directFail("current combined original or receipt differs")
	}
	return c.b.commitPinnedVerified(ctx, doc, func() ([]byte, error) {
		return json.Marshal(struct {
			Format   string                  `json:"format"`
			Scope    WindowsDirectScope      `json:"scope"`
			OutputID string                  `json:"outputId"`
			Proof    NativePairedStyledProof `json:"proof"`
		}{nativePairedStyledProfile, scope, c.b.outputID, c.proof})
	})
}

// RenderWindowsProtectedPairedStyled uses the existing one-pair limits
// (120 source frames, 4MiB source/final/fragment) plus the exact compositor
// styled scratch allowance and selected WAV reservation. No path supplied
// by a caption or user LUT is passed to FFmpeg; both caption files are held
// by typed bounded NTFS read-only stages throughout drawtext.
func RenderWindowsProtectedPairedStyled(ctx context.Context, t DirectTools, doc timeline2.Document, cube, captionBytes []byte, assets, jobs, exports *timeline2.WindowsHighStorage, manifest []timeline2.HighAssetFile, o WindowsDirectFixtureOptions) (result *WindowsPairedStyledCandidate, err error) {
	if ctx == nil || ctx.Err() != nil || !filepath.IsAbs(t.FFmpeg) || !filepath.IsAbs(t.FFprobe) || !winDirectUUID.MatchString(o.OutputID) || o.Reserve == nil {
		return nil, directFail("explicit combined protected tools/scope required")
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Minute)
	defer cancel()
	if e := timeline2.QualifyWindowsDirectRoots(assets, jobs, exports); e != nil {
		return nil, e
	}
	p, e := planNativePairedStyled(doc, cube, captionBytes)
	if e != nil {
		return nil, e
	}
	if !validPairedStyledScope(o.Scope, p) {
		return nil, directFail("exact nonempty caption revision/bytes required")
	}
	// This pin cannot silently fall back to raster.Prepare's ordinary TEMP
	// files. A protected storage/raster failure refuses the whole candidate.
	p.compose.captions.style.prepare = func(c context.Context, ff string, f raster.Face, cue stylev2.Cue, w, h int) (*raster.Layer, error) {
		return raster.PrepareWindowsProtected(c, ff, f, cue, w, h, jobs)
	}
	captured := append([]timeline2.HighAssetFile(nil), manifest...)
	original, receipt, e := pairedManifest(captured)
	if e != nil {
		return nil, e
	}
	header, e := wavHeader(p.pair.plan.Samples)
	if e != nil {
		return nil, e
	}
	pcmBytes := int64(len(header)) + p.pair.plan.Samples*4
	wanted := p.compose.ReservedBytes + pcmBytes + timeline2.HighMetadataLimit
	free, e := jobs.AvailableBytes()
	if e != nil || wanted > free-(128<<20) {
		return nil, directFail("combined protected working storage unavailable")
	}
	release, e := o.Reserve(ctx, wanted)
	if e != nil || release == nil {
		return nil, directFail("combined protected reservation unavailable")
	}
	b := &WindowsDirectCandidate{assets: assets, jobs: jobs, exports: exports, scope: o.Scope, outputID: o.OutputID, reserved: release}
	defer func() {
		if result == nil || err != nil {
			result = nil
			err = errors.Join(err, b.Abort())
		}
	}()
	step := func(name string) {
		if o.Progress != nil {
			o.Progress(name, 1, 1)
		}
	}
	b.source, e = assets.OpenVerifiedOriginalRenderLease(ctx, p.pair.assetID, captured)
	if e != nil {
		return nil, e
	}
	wav, e := jobs.BeginDerivativeStage("normalized.wav", pcmBytes)
	if e != nil {
		return nil, e
	}
	defer func() {
		if x := wav.Abort(); x != nil {
			result = nil
			err = errors.Join(err, x)
		}
	}()
	ref, e := p.prepare(ctx, t, DirectAsset{Path: b.source.Path(), SHA256: original.SHA256, Bytes: original.Bytes}, b.source, wav)
	if e != nil {
		return nil, e
	}
	id, e := wav.Seal(ctx)
	if e != nil {
		return nil, e
	}
	if id.Bytes != pcmBytes {
		return nil, directFail("combined protected selected WAV length differs")
	}
	wavProbe, e := wav.OpenProbe(ctx)
	if e != nil {
		return nil, e
	}
	defer func() {
		if x := wavProbe.Close(); x != nil {
			result = nil
			err = errors.Join(err, x)
		}
	}()
	step("paired-styled-selected-source")
	if e = ctx.Err(); e != nil {
		return nil, e
	}
	b.stage, e = exports.BeginExportStage(o.OutputID, nativePairStreamCap)
	if e != nil {
		return nil, e
	}
	if e = ref.encode(ctx, wavProbe.Path(), b.stage); e != nil {
		return nil, e
	}
	b.identity, e = b.stage.Seal(ctx)
	if e != nil {
		return nil, e
	}
	step("paired-styled-sealed-mp4")
	if e = ctx.Err(); e != nil {
		return nil, e
	}
	out, e := b.stage.OpenProbe(ctx)
	if e != nil {
		return nil, e
	}
	defer func() {
		if x := out.Close(); x != nil {
			result = nil
			err = errors.Join(err, x)
		}
	}()
	proof, e := ref.verify(ctx, out.Path(), wavProbe, out, b.identity.Bytes)
	if e != nil {
		return nil, e
	}
	if e = out.Close(); e != nil {
		return nil, e
	}
	if e = wavProbe.Close(); e != nil {
		return nil, e
	}
	if e = wav.Abort(); e != nil {
		return nil, e
	}
	if e = b.source.Verify(ctx); e != nil {
		return nil, e
	}
	step("paired-styled-verified-output")
	if e = ctx.Err(); e != nil {
		return nil, e
	}
	if !ref.verified || proof.DocumentSHA256 != p.docHash || proof.CaptionTrackSHA256 != o.Scope.CaptionTrackSHA256 || proof.SourceSHA256 != original.SHA256 || proof.OutputBytes != b.identity.Bytes {
		return nil, directFail("combined protected proof scope incomplete")
	}
	proof.SourceReceiptSHA256 = receipt.SHA256
	proof.OutputSHA256 = b.identity.SHA256
	b.proof.DocumentSHA256 = p.docHash
	return &WindowsPairedStyledCandidate{b: b, proof: proof, original: original, receipt: receipt}, nil
}
