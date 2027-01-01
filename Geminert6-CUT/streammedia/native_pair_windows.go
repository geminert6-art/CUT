//go:build windows && (amd64 || arm64) && go1.25

package streammedia

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"path/filepath"

	"github.com/geminert6-art/cut/timeline2"
)

type WindowsPairedCandidate struct {
	b                 *WindowsDirectCandidate
	proof             NativePairedProof
	original, receipt timeline2.HighAssetFile
}

func (c *WindowsPairedCandidate) Proof() NativePairedProof {
	if c == nil {
		return NativePairedProof{}
	}
	return c.proof
}
func (c *WindowsPairedCandidate) Abort() error {
	if c == nil {
		return nil
	}
	return c.b.Abort()
}
func (c *WindowsPairedCandidate) OpenProof(ctx context.Context) (*timeline2.WindowsMediaProbe, error) {
	if c == nil {
		return nil, directFail("inactive paired candidate")
	}
	return c.b.OpenProof(ctx)
}
func pairedManifest(m []timeline2.HighAssetFile) (timeline2.HighAssetFile, timeline2.HighAssetFile, error) {
	var a, b timeline2.HighAssetFile
	if len(m) == 2 {
		for _, f := range m {
			switch f.Name {
			case "original.mp4":
				a = f
			case "receipt.json":
				b = f
			}
		}
	}
	if a.Bytes < 1 || a.Bytes > nativePairStreamCap || b.Bytes < 1 || b.Bytes > timeline2.HighMetadataLimit || !validDigest(a.SHA256) || !validDigest(b.SHA256) {
		return a, b, directFail("exact two-member earned original and receipt identity required")
	}
	return a, b, nil
}

// Caller holds the authenticated current-revision gate, rereads both manifests
// and supplies the current saved document. Stale/changed claims cannot publish.
func (c *WindowsPairedCandidate) Commit(ctx context.Context, scope WindowsDirectScope, doc timeline2.Document, current []timeline2.HighAssetFile) (*timeline2.WindowsHighStorage, []byte, error) {
	if c == nil || c.b == nil {
		return nil, nil, directFail("inactive paired candidate")
	}
	o, r, e := pairedManifest(current)
	if e != nil || o != c.original || r != c.receipt {
		return nil, nil, directFail("current paired original or receipt differs")
	}
	return c.b.commitVerified(ctx, scope, doc, func() ([]byte, error) {
		return json.Marshal(struct {
			Format   string             `json:"format"`
			Scope    WindowsDirectScope `json:"scope"`
			OutputID string             `json:"outputId"`
			Proof    NativePairedProof  `json:"proof"`
		}{nativePairProfile, c.b.scope, c.b.outputID, c.proof})
	})
}

// No default launcher or existing renderer uses this gated neutral 720p30 path.
// The single immutable original has both streams. Both linked lanes must name
// that same asset, with the same start/end and group; no silent fallback.
func RenderWindowsProtectedPaired(ctx context.Context, t DirectTools, doc timeline2.Document, assets, jobs, exports *timeline2.WindowsHighStorage, manifest []timeline2.HighAssetFile, o WindowsDirectFixtureOptions) (result *WindowsPairedCandidate, err error) {
	if ctx == nil || !filepath.IsAbs(t.FFmpeg) || !filepath.IsAbs(t.FFprobe) || !o.Scope.valid() || !winDirectUUID.MatchString(o.OutputID) || o.Reserve == nil {
		return nil, directFail("protected paired scope/tools required")
	}
	if err = ctx.Err(); err != nil {
		return nil, err
	}
	if err = timeline2.QualifyWindowsDirectRoots(assets, jobs, exports); err != nil {
		return nil, err
	}
	p, e := planNativePair(doc)
	if e != nil {
		return nil, e
	}
	original, receipt, e := pairedManifest(manifest)
	if e != nil {
		return nil, e
	}
	header, e := wavHeader(p.plan.Samples)
	if e != nil {
		return nil, e
	}
	pcmBytes := int64(len(header)) + p.plan.Samples*4
	wanted := pcmBytes + nativePairStreamCap + timeline2.HighMetadataLimit
	free, e := jobs.AvailableBytes()
	if e != nil || wanted > free-(128<<20) {
		return nil, directFail("protected paired working storage unavailable")
	}
	release, e := o.Reserve(ctx, wanted)
	if e != nil || release == nil {
		return nil, directFail("protected paired reservation unavailable")
	}
	b := &WindowsDirectCandidate{assets: assets, jobs: jobs, exports: exports, scope: o.Scope, outputID: o.OutputID, reserved: release}
	done := false
	defer func() {
		if !done {
			err = errors.Join(err, b.Abort())
			result = nil
		}
	}()
	step := func(name string) {
		if o.Progress != nil {
			o.Progress(name, 1, 1)
		}
	}
	b.source, e = assets.OpenVerifiedOriginalRenderLease(ctx, p.assetID, manifest)
	if e != nil {
		return nil, e
	}
	if _, e = VerifyAACEditList(b.source, original.Bytes, p.srcFrames*1600); e != nil {
		return nil, e
	}
	stage, e := jobs.BeginDerivativeStage("normalized.wav", pcmBytes)
	if e != nil {
		return nil, e
	}
	defer func() {
		if x := stage.Abort(); x != nil {
			done = false
			err = errors.Join(err, x)
			result = nil
		}
	}()
	pcm, e := pairPCM(ctx, t, b.source.Path(), p, stage)
	if e != nil {
		return nil, e
	}
	identity, e := stage.Seal(ctx)
	if e != nil || identity.Bytes != pcmBytes {
		if e != nil {
			return nil, e
		}
		return nil, directFail("protected selected WAV size differs")
	}
	ref, e := stage.OpenProbe(ctx)
	if e != nil {
		return nil, e
	}
	defer ref.Close()
	step("paired-selected-source")
	if e = ctx.Err(); e != nil {
		return nil, e
	}
	b.stage, e = exports.BeginExportStage(o.OutputID, nativePairStreamCap)
	if e != nil {
		return nil, e
	}
	if e = pairRender(ctx, t, b.source.Path(), ref, p, b.stage); e != nil {
		return nil, e
	}
	b.identity, e = b.stage.Seal(ctx)
	if e != nil {
		return nil, e
	}
	step("paired-sealed-mp4")
	if e = ctx.Err(); e != nil {
		return nil, e
	}
	export, e := b.stage.OpenProbe(ctx)
	if e != nil {
		return nil, e
	}
	defer export.Close()
	proof, e := pairRenderProof(ctx, t, b.source.Path(), export.Path(), p, ref, pcm, export, b.identity.Bytes)
	if e != nil {
		return nil, e
	}
	if e = export.Close(); e != nil {
		return nil, e
	}
	if _, e = ref.Seek(0, io.SeekStart); e != nil {
		return nil, e
	}
	if e = ref.Close(); e != nil {
		return nil, e
	}
	if e = stage.Abort(); e != nil {
		return nil, e
	}
	if e = b.source.Verify(ctx); e != nil {
		return nil, e
	}
	step("paired-verified-output")
	if e = ctx.Err(); e != nil {
		return nil, e
	}
	b.proof.DocumentSHA256 = p.documentHash
	proof.SourceSHA256 = original.SHA256
	proof.SourceReceiptSHA256 = receipt.SHA256
	proof.OutputSHA256 = b.identity.SHA256
	proof.OutputBytes = b.identity.Bytes
	done = true
	return &WindowsPairedCandidate{b, proof, original, receipt}, nil
}
