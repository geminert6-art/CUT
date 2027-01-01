//go:build windows && (amd64 || arm64) && go1.25

package streammedia

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"path/filepath"
	"regexp"

	"github.com/geminert6-art/cut/timeline2"
)

const (
	WindowsDirectFixtureMaxSourceBytes int64 = 4 << 20
	WindowsDirectFixtureMaxSpoolBytes  int64 = 4 << 20
	WindowsDirectFixtureMaxOutputBytes int64 = 4 << 20
	WindowsDirectFixtureMaxFrames      int64 = 120
	WindowsDirectFixtureMaxDecodeWork  int64 = 4096
	WindowsDirectFixtureProfile              = "windows-native-protected-direct-720p30-candidate"
)

var winDirectUUID = regexp.MustCompile("^[0-9a-f]{8}-[0-9a-f]{4}-[1-8][0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$")

// WindowsDirectScope records the exact host-authorized saved project and
// companion caption revision. The eventual authenticated host must capture
// and recheck it; this storage/render adapter is not an authentication API.
type WindowsDirectScope struct {
	WorkspaceID        string `json:"workspaceId"`
	RevisionID         string `json:"revisionId"`
	CaptionRevisionID  string `json:"captionRevisionId"`
	CaptionTrackSHA256 string `json:"captionTrackSha256"`
	CaptionCues        int    `json:"captionCues"`
}

func (s WindowsDirectScope) valid() bool {
	return winDirectUUID.MatchString(s.WorkspaceID) && winDirectUUID.MatchString(s.RevisionID) && winDirectUUID.MatchString(s.CaptionRevisionID) && validDigest(s.CaptionTrackSHA256) && s.CaptionCues == 0
}

// WindowsDirectProof states the actual independently checked direct-render
// result. Exact raw/presented RGB equality is output-to-output, NOT original
// to lossy encoded pixel identity; source fidelity uses the existing strict
// direct-render per-frame reference comparator.
type WindowsDirectProof struct {
	Profile                  string         `json:"profile"`
	DocumentSHA256           string         `json:"documentSha256"`
	SourceAssetID            string         `json:"sourceAssetId"`
	SourceSHA256             string         `json:"sourceSha256"`
	SourceReceiptSHA256      string         `json:"sourceReceiptSha256"`
	SourceFirstFrame         int64          `json:"sourceFirstFrame"`
	SourceEndFrame           int64          `json:"sourceEndFrame"`
	OutputSHA256             string         `json:"outputSha256"`
	OutputBytes              int64          `json:"outputBytes"`
	Frames                   int64          `json:"frames"`
	Width                    int            `json:"width"`
	Height                   int            `json:"height"`
	FrameRate                timeline2.Time `json:"frameRate"`
	TimeBase                 timeline2.Time `json:"timeBase"`
	OutputRGBSHA256          string         `json:"outputRgbSha256"`
	StoredPresentedRGBFrames int64          `json:"storedPresentedRgbFrames"`
	SourceFidelityPasses     int            `json:"sourceFidelityPasses"`
}
type windowsDirectReceipt struct {
	Format   string             `json:"format"`
	Scope    WindowsDirectScope `json:"scope"`
	OutputID string             `json:"outputId"`
	Proof    WindowsDirectProof `json:"proof"`
}

// WindowsDirectCandidate cannot be constructed outside this verifier with
// verified media fields populated; Commit will not accept a caller-supplied
// checksum as proof. Keep the three project collection handles alive until
// publication or Abort. The launcher and host have no route to this yet.
type WindowsDirectCandidate struct {
	stage                 *timeline2.WindowsMediaStage
	source                *timeline2.WindowsOriginalRenderLease
	assets, jobs, exports *timeline2.WindowsHighStorage
	scope                 WindowsDirectScope
	proof                 WindowsDirectProof
	identity              timeline2.WindowsMediaEvidence
	outputID              string
	reserved              func()
	done                  bool
}

func (r *WindowsDirectCandidate) Proof() WindowsDirectProof {
	if r == nil {
		return WindowsDirectProof{}
	}
	return r.proof
}
func (r *WindowsDirectCandidate) Abort() error {
	if r == nil || r.done {
		return nil
	}
	r.done = true
	var e error
	if r.stage != nil {
		e = r.stage.Abort()
	}
	if r.source != nil {
		e = errors.Join(e, r.source.Close())
	}
	if r.reserved != nil {
		r.reserved()
		r.reserved = nil
	}
	return e
}

// OpenProof is for an authorized read-only independent media check of the
// sealed candidate (e.g. the native qualification test). Close before Commit.
func (r *WindowsDirectCandidate) OpenProof(ctx context.Context) (*timeline2.WindowsMediaProbe, error) {
	if r == nil || r.done || r.stage == nil {
		return nil, directFail("inactive protected Windows candidate")
	}
	return r.stage.OpenProbe(ctx)
}

func nativeDirectDocumentHash(d timeline2.Document) (string, error) {
	b, e := d.Bytes()
	if e != nil {
		return "", e
	}
	hash := sha256.Sum256(b)
	return hex.EncodeToString(hash[:]), nil
}

// Commit revalidates the captured exact scope and document hash and the held
// independently verified original. The caller must hold its authenticated
// job/revision gate while supplying the CURRENT scope/document; no route
// should invoke this with merely cached render request values.
func (r *WindowsDirectCandidate) Commit(ctx context.Context, current WindowsDirectScope, doc timeline2.Document) (*timeline2.WindowsHighStorage, []byte, error) {
	return r.commitVerified(ctx, current, doc, func() ([]byte, error) {
		return json.Marshal(windowsDirectReceipt{Format: "cut.windows.protected.direct.1", Scope: r.scope, OutputID: r.outputID, Proof: r.proof})
	})
}

// Only in-package typed verifiers may supply the receipt builder; all document,
// authority, pinned original, no-replace, and post-publish checks stay common.
func (r *WindowsDirectCandidate) commitVerified(ctx context.Context, current WindowsDirectScope, doc timeline2.Document, receiptForVerifiedOutput func() ([]byte, error)) (*timeline2.WindowsHighStorage, []byte, error) {
	if ctx == nil || r == nil || r.done || r.stage == nil || !current.valid() || current != r.scope {
		return nil, nil, directFail("current authenticated native direct scope differs")
	}
	return r.commitPinnedVerified(ctx, doc, receiptForVerifiedOutput)
}

// The scope must already have been validated by the typed in-package
// verifier. The zero-caption direct gate above remains unchanged; only the
// separate paired-styled verifier admits a nonempty pinned caption scope.
func (r *WindowsDirectCandidate) commitPinnedVerified(ctx context.Context, doc timeline2.Document, receiptForVerifiedOutput func() ([]byte, error)) (*timeline2.WindowsHighStorage, []byte, error) {
	if ctx == nil || r == nil || r.done || r.stage == nil || r.source == nil || receiptForVerifiedOutput == nil {
		return nil, nil, directFail("inactive pinned verified candidate")
	}
	if e := ctx.Err(); e != nil {
		return nil, nil, e
	}
	h, e := nativeDirectDocumentHash(doc)
	if e != nil || h != r.proof.DocumentSHA256 {
		return nil, nil, directFail("current saved native direct document differs")
	}
	if e = timeline2.QualifyWindowsDirectRoots(r.assets, r.jobs, r.exports); e != nil {
		return nil, nil, e
	}
	if e = r.source.Verify(ctx); e != nil {
		return nil, nil, e
	}
	receipt, e := receiptForVerifiedOutput()
	if e != nil {
		return nil, nil, e
	}
	d, e := r.stage.CommitExport(ctx, r.identity, receipt)
	// Abort releases private working state and source leases. Native stage's
	// post-rename uncertain-result guard NEVER deletes committed output.
	if e != nil {
		return nil, receipt, errors.Join(e, r.Abort())
	}
	r.done = true
	closeErr := r.source.Close()
	if r.reserved != nil {
		r.reserved()
		r.reserved = nil
	}
	if closeErr != nil {
		d.Close()
		return nil, receipt, errors.Join(timeline2.ErrReopenJournal, closeErr)
	}
	return d, receipt, nil
}

type WindowsDirectFixtureOptions struct {
	Scope    WindowsDirectScope
	OutputID string
	// Reserve accounts for both protected streams, metadata allowance, and
	// aggregate private job limits. Caller keeps only one job active.
	Reserve  func(context.Context, int64) (func(), error)
	Progress func(string, int64, int64)
}

// AdmitWindowsProtectedDirect is the shared pure clock, geometry and edit
// gate for the internal native host and protected encoder. It neither opens
// files nor asserts available storage or a verified source receipt.
func AdmitWindowsProtectedDirect(d timeline2.Document) (DirectVideoAdmission, error) {
	limits := DirectOptions{MaxAssetBytes: WindowsDirectFixtureMaxSourceBytes, MaxSpoolBytes: WindowsDirectFixtureMaxSpoolBytes, MaxOutputBytes: WindowsDirectFixtureMaxOutputBytes, MaxFrames: WindowsDirectFixtureMaxFrames, MaxClips: 1, MaxDecodedFrames: WindowsDirectFixtureMaxDecodeWork}
	a, e := AdmitDirectVideo(d, limits)
	if e != nil {
		return DirectVideoAdmission{}, e
	}
	p := a.Plan
	rate := timeline2.Time{Numerator: 30, Denominator: 1}
	if p.Width != 1280 || p.Height != 720 || p.FrameRate != rate || len(a.SourceIDs) != 1 || len(a.Snapshot.Sources) != 1 || len(p.Visuals) != 1 || len(p.Audio) != 0 || a.styled != nil || a.Snapshot.Sources[0].Video == nil {
		return DirectVideoAdmission{}, directFail("native fixture admits only one neutral 720p30 silent video clip")
	}
	v := a.Snapshot.Sources[0].Video
	if v.FrameCount > WindowsDirectFixtureMaxFrames || a.DecodeFrames > limits.MaxDecodedFrames-2*p.Frames {
		return DirectVideoAdmission{}, directFail("native direct fixture decode work exceeds bound")
	}
	return a, nil
}

// Qualified Windows 720p30 silent direct render candidate. All external
// writes are through bounded Go writers, with stderr bounded by directRun.
// No writable pathname, generic DirectResult, recursive cleanup, non-neutral
// effect, unsupported audio/caption discard or product route.
func RenderWindowsProtectedDirectVideo(ctx context.Context, t DirectTools, d timeline2.Document, assets, jobs, exports *timeline2.WindowsHighStorage, manifest []timeline2.HighAssetFile, o WindowsDirectFixtureOptions) (*WindowsDirectCandidate, error) {
	if ctx == nil || !filepath.IsAbs(t.FFmpeg) || !filepath.IsAbs(t.FFprobe) || !o.Scope.valid() || !winDirectUUID.MatchString(o.OutputID) || o.Reserve == nil {
		return nil, directFail("explicit native direct fixture scope and tools required")
	}
	if e := ctx.Err(); e != nil {
		return nil, e
	}
	if e := timeline2.QualifyWindowsDirectRoots(assets, jobs, exports); e != nil {
		return nil, e
	}
	hash, e := nativeDirectDocumentHash(d)
	if e != nil {
		return nil, e
	}
	a, e := AdmitWindowsProtectedDirect(d)
	if e != nil {
		return nil, e
	}
	p, s, cut := a.Plan, a.Snapshot.Sources[0], a.Plan.Visuals[0]
	v, rate := *s.Video, p.FrameRate
	var original, receipt timeline2.HighAssetFile
	for _, x := range manifest {
		if x.Name == "original.mp4" {
			original = x
		}
		if x.Name == "receipt.json" {
			receipt = x
		}
	}
	if len(manifest) != 2 || original.Bytes < 1 || original.Bytes > WindowsDirectFixtureMaxSourceBytes || !validDigest(original.SHA256) || !validDigest(receipt.SHA256) {
		return nil, directFail("exact original-only asset evidence required")
	}
	free, e := jobs.AvailableBytes()
	reservation := a.ReservedBytes + timeline2.HighMetadataLimit
	if e != nil || reservation < 1 || reservation > free-(128<<20) {
		return nil, directFail("native direct fixture storage reservation unavailable")
	}
	release, e := o.Reserve(ctx, reservation)
	if e != nil || release == nil {
		return nil, directFail("native direct explicit job reservation failed")
	}
	res := &WindowsDirectCandidate{assets: assets, jobs: jobs, exports: exports, scope: o.Scope, outputID: o.OutputID, reserved: release}
	ok := false
	defer func() {
		if !ok {
			_ = res.Abort()
		}
	}()
	step := func(name string, done, total int64) {
		if o.Progress != nil {
			o.Progress(name, done, total)
		}
	}
	source, e := assets.OpenVerifiedOriginalRenderLease(ctx, s.AssetID, manifest)
	if e != nil {
		return nil, e
	}
	res.source = source
	asset := DirectAsset{Path: source.Path(), SHA256: original.SHA256, Bytes: original.Bytes}
	selected := map[string]DirectAsset{s.AssetID: asset}
	for _, raw := range []bool{false, true} {
		if e = t.verify(ctx, asset.Path, v, raw); e != nil {
			return nil, e
		}
	}
	step("source-verification", 1, 1)
	spool, e := jobs.BeginAnnexSpool(WindowsDirectFixtureMaxSpoolBytes)
	if e != nil {
		return nil, e
	}
	defer spool.Abort()
	var profile annexProfile
	guard := &annexGuard{w: spool, p: &profile, expected: cut.SourceEndFrame - cut.SourceFirstFrame}
	if e = encodeInterval(ctx, t, guard, asset.Path, cut, 30); e != nil {
		return nil, e
	}
	if e = guard.finish(); e != nil {
		return nil, e
	}
	if _, e = spool.Seal(ctx); e != nil {
		return nil, e
	}
	step("encode-clips", 1, 1)
	sp, e := spool.OpenProbe(ctx)
	if e != nil {
		return nil, e
	}
	out, e := exports.BeginExportStage(o.OutputID, WindowsDirectFixtureMaxOutputBytes)
	if e != nil {
		sp.Close()
		return nil, e
	}
	res.stage = out
	e = muxDirect(ctx, t, sp.Path(), out, 30)
	if ce := sp.Close(); e == nil {
		e = ce
	}
	if e != nil {
		return nil, e
	}
	identity, e := out.Seal(ctx)
	if e != nil {
		return nil, e
	}
	if e = spool.Abort(); e != nil {
		return nil, e
	}
	step("mux", 1, 1)
	probe, e := out.OpenProbe(ctx)
	if e != nil {
		return nil, e
	}
	defer probe.Close()
	want := timeline2.Video{Stream: 0, Codec: "h264", Width: 1280, Height: 720, Rotation: 0, Color: "bt709", BitDepth: 8, PixelAspect: timeline2.Time{Numerator: 1, Denominator: 1}, TimeBase: timeline2.Time{Numerator: 1, Denominator: 30000}, FirstPTSTicks: 0, DurationTicks: p.Frames * 1000, FrameCount: p.Frames, Timing: "cfr", FrameRate: &rate}
	for _, raw := range []bool{false, true} {
		if e = t.verify(ctx, probe.Path(), want, raw); e != nil {
			return nil, e
		}
		if e = fidelityDirect(ctx, t, p, selected, probe.Path(), raw, o.Progress); e != nil {
			return nil, e
		}
	}
	rgb, e := windowsDirectCompareStoredPresented(ctx, t, probe.Path(), p.Frames)
	if e != nil {
		return nil, e
	}
	if e = probe.Close(); e != nil {
		return nil, e
	}
	if e = source.Verify(ctx); e != nil {
		return nil, e
	}
	if e = ctx.Err(); e != nil {
		return nil, e
	}
	res.identity = identity
	res.proof = WindowsDirectProof{Profile: WindowsDirectFixtureProfile, DocumentSHA256: hash, SourceAssetID: s.AssetID, SourceSHA256: original.SHA256, SourceReceiptSHA256: receipt.SHA256, SourceFirstFrame: cut.SourceFirstFrame, SourceEndFrame: cut.SourceEndFrame, OutputSHA256: identity.SHA256, OutputBytes: identity.Bytes, Frames: p.Frames, Width: 1280, Height: 720, FrameRate: rate, TimeBase: want.TimeBase, OutputRGBSHA256: rgb, StoredPresentedRGBFrames: p.Frames, SourceFidelityPasses: 2}
	ok = true
	return res, nil
}

// Independently decode every output frame both with and without its edit
// list and compare full-resolution RGB bytes. The lossy source comparator
// remains separate; this does not claim byte-identical source pixels.
func windowsDirectCompareStoredPresented(ctx context.Context, t DirectTools, path string, frames int64) (string, error) {
	if frames < 1 || frames > WindowsDirectFixtureMaxFrames {
		return "", directFail("native direct RGB proof frame bound")
	}
	p, e := openFrames(ctx, t, path, 0, "null", false)
	if e != nil {
		return "", e
	}
	defer p.abort()
	r, e := openFrames(ctx, t, path, 0, "null", true)
	if e != nil {
		return "", e
	}
	defer r.abort()
	const frameBytes = 1280 * 720 * 3
	a, b := make([]byte, frameBytes), make([]byte, frameBytes)
	h := sha256.New()
	for n := int64(0); n < frames; n++ {
		if e = ctx.Err(); e != nil {
			return "", e
		}
		if _, e = io.ReadFull(p.rd, a); e != nil {
			return "", e
		}
		if _, e = io.ReadFull(r.rd, b); e != nil {
			return "", e
		}
		if !bytes.Equal(a, b) {
			return "", directFail("native direct stored/presented full RGB differs")
		}
		h.Write(a)
	}
	if e = p.finish(); e != nil {
		return "", e
	}
	if e = r.finish(); e != nil {
		return "", e
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
