package streammedia

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/geminert6-art/cut/captions/raster"
	"github.com/geminert6-art/cut/captions/stylev2"
	"github.com/geminert6-art/cut/colorlut"
	"github.com/geminert6-art/cut/timeline2"
)

// Explicit private, narrow combined candidate. No host, capability, or
// default renderer is activated here. The actual original is still paired.
const WindowsPairedStyledFixtureProfile = "cut.windows.protected.paired-styled-lut.1"

const (
	nativePairedStyledProfile         = WindowsPairedStyledFixtureProfile
	nativePairedStyledMaxCaptionBytes = 16 << 10
	nativePairedStyledMaxCues         = 4
	nativePairedStyledPixels          = nativePairMaxFrames * 1280 * 720 * 5
)

type nativePairedStyledPlan struct {
	pair                 pairPlan
	visual               *nativeEffectsPlan
	compose              CompositeStreamAdmission
	docHash, captionHash string
	cues                 int
}

// Admission binds the FULL saved linked document before making two strictly
// internal planner views. Neutralization is ONLY for the unchanged paired
// frame/sample admission; the actual render uses the graded visual view and
// the exact selected PCM from the held single A/V original.
func planNativePairedStyled(doc timeline2.Document, cube, captionBytes []byte) (*nativePairedStyledPlan, error) {
	if len(doc.Sources) != 1 || len(doc.Tracks) != 2 || len(doc.Tracks[0].Clips) != 1 || len(doc.Tracks[1].Clips) != 1 || len(doc.Transitions) != 0 ||
		len(captionBytes) < 1 || len(captionBytes) > nativePairedStyledMaxCaptionBytes {
		return nil, directFail("combined candidate requires exactly one linked pair, bounded captions, no transitions")
	}
	b, e := doc.Bytes()
	if e != nil {
		return nil, e
	}
	d, e := timeline2.Parse(b)
	if e != nil {
		return nil, e
	}
	neutral, e := timeline2.Parse(b)
	if e != nil {
		return nil, e
	}
	vi := -1
	for i, tr := range d.Tracks {
		if tr.Kind == "video" {
			if vi >= 0 {
				return nil, directFail("combined candidate requires one video track")
			}
			vi = i
		}
	}
	if vi < 0 || d.Tracks[vi].Clips[0].Video == nil {
		return nil, directFail("combined candidate requires a graded linked clip")
	}
	// Do not grandfather crop/motion/opacity changes into this first slice:
	// exactly the neutral video edit plus one positive verified 1D LUT.
	ve := *d.Tracks[vi].Clips[0].Video
	lut := ve.LUT
	ve.LUT = nil
	if ve != timeline2.NeutralVideoEdit() || lut == nil || lut.IntensityPermille < 1 {
		return nil, directFail("combined video permits only neutral geometry plus one pinned positive LUT")
	}
	vn := timeline2.NeutralVideoEdit()
	neutral.Tracks[vi].Clips[0].Video = &vn
	pair, e := planNativePair(neutral)
	if e != nil {
		return nil, e
	}
	// This view still references the same source ID, exact source frame
	// boundaries and original held file. Its descriptor deliberately
	// advertises only selected stream 0 for the visual compositor, not
	// a new or silently stripped original.
	d.Sources[0].Audio = nil
	d.Tracks[vi].Clips[0].LinkGroup = ""
	d.Tracks = []timeline2.Track{d.Tracks[vi]}
	vis, e := planNativeEffects(d, cube)
	if e != nil {
		return nil, e
	}
	track, e := stylev2.Decode(captionBytes, d.Duration)
	if e != nil {
		return nil, e
	}
	canonical, e := track.CanonicalBytes(d.Duration)
	if e != nil || !bytes.Equal(canonical, captionBytes) || len(track.Cues) < 1 || len(track.Cues) > nativePairedStyledMaxCues {
		return nil, directFail("exact bounded canonical nonempty caption bytes required")
	}
	l, e := ParseWindowsEffectsFixtureLUT(cube)
	if e != nil {
		return nil, e
	}
	info := l.Info()
	spec := &DirectCaptionSpec{Track: track, Face: raster.BundledFace(), MaxCues: nativePairedStyledMaxCues, MaxPixelWork: nativePairedStyledPixels}
	opt := DirectOptions{MaxAssetBytes: nativePairStreamCap, MaxSpoolBytes: nativePairStreamCap, MaxOutputBytes: nativePairStreamCap, MaxFrames: nativePairMaxFrames, MaxClips: 1, MaxDecodedFrames: effectsDecodeWork, LUTs: map[string]*colorlut.LUT{info.TransformSHA256: l}, StyledCaptions: spec}
	compose, e := AdmitCompositeStreamStyledCandidate(d, opt)
	if e != nil {
		return nil, e
	}
	p := compose.Composition.Timeline
	if compose.ReferencePasses != 3 || len(p.Visuals) != 1 || p.Frames != pair.plan.Frames || p.Samples != pair.plan.Samples || p.FrameRate != pair.plan.FrameRate || p.Width != pair.plan.Width || p.Height != pair.plan.Height || p.Visuals[0].AssetID != pair.assetID || p.Visuals[0].SourceFirstFrame != pair.first || p.Visuals[0].SourceEndFrame != pair.end || p.Visuals[0].OutputFirstFrame != 0 || p.Visuals[0].OutputEndFrame != p.Frames || compose.captions == nil || compose.captions.style.hash != pairHash(captionBytes) {
		return nil, directFail("paired and styled visual plans differ")
	}
	return &nativePairedStyledPlan{pair: pair, visual: vis, compose: compose, docHash: pairHash(b), captionHash: pairHash(captionBytes), cues: len(track.Cues)}, nil
}

// Pure preflight, NOT qualification, user authentication or current revision
// verification. Protected Windows code separately binds the held manifest.
func AdmitWindowsProtectedPairedStyled(doc timeline2.Document, cube, captionBytes []byte) error {
	_, e := planNativePairedStyled(doc, cube, captionBytes)
	return e
}

// ProtectedPairedStyledReservation exposes the exact bounded protected job
// reservation to the separate host without granting any render authority.
func ProtectedPairedStyledReservation(doc timeline2.Document, cube, captionBytes []byte) (int64, error) {
	p, e := planNativePairedStyled(doc, cube, captionBytes)
	if e != nil {
		return 0, e
	}
	h, e := wavHeader(p.pair.plan.Samples)
	if e != nil {
		return 0, e
	}
	return p.compose.ReservedBytes + int64(len(h)) + p.pair.plan.Samples*4 + timeline2.HighMetadataLimit, nil
}

type NativePairedStyledProof struct {
	Profile                   string                `json:"profile"`
	DocumentSHA256            string                `json:"documentSha256"`
	AssetID                   string                `json:"assetId"`
	LinkedGroup               string                `json:"linkGroup"`
	SourceSHA256              string                `json:"sourceSha256"`
	SourceReceiptSHA256       string                `json:"sourceReceiptSha256"`
	FirstSourceFrame          int64                 `json:"firstSourceFrame"`
	EndSourceFrame            int64                 `json:"endSourceFrameExclusive"`
	FirstSourceSample         int64                 `json:"firstSourceSample"`
	EndSourceSample           int64                 `json:"endSourceSampleExclusive"`
	Frames                    int64                 `json:"frames"`
	Width                     int                   `json:"width"`
	Height                    int                   `json:"height"`
	FrameRate                 timeline2.Time        `json:"frameRate"`
	TimeBase                  timeline2.Time        `json:"timeBase"`
	LUT                       timeline2.LUTEdit     `json:"lut"`
	CaptionTrackSHA256        string                `json:"captionTrackSha256"`
	CaptionCues               int                   `json:"captionCues"`
	PresentedCaptions         DirectCaptionEvidence `json:"presentedCaptions"`
	StoredCaptions            DirectCaptionEvidence `json:"storedCaptions"`
	ReferenceRGBSHA256        string                `json:"referenceRgbSha256"`
	PreCaptionRGBSHA256       string                `json:"preCaptionRgbSha256"`
	ReferenceRGBBytesPerPass  int64                 `json:"referenceRgbBytesPerPass"`
	ReferencePasses           int64                 `json:"referencePasses"`
	ComparedYUVFrames         int64                 `json:"comparedYuvFrames"`
	ComparedRGBAFrames        int64                 `json:"comparedRgbaFrames"`
	StoredPresentedRGBASHA256 string                `json:"storedPresentedRgbaSha256"`
	SelectedPCM               PCMEvidence           `json:"selectedPcm"`
	AACEdit                   AACEditEvidence       `json:"aacEdit"`
	AACDecode                 AACDecodedEvidence    `json:"aacDecode"`
	OutputBytes               int64                 `json:"outputBytes"`
	OutputSHA256              string                `json:"outputSha256"`
}

type nativePairedStyledReference struct {
	p        *nativePairedStyledPlan
	ref      streamCompositeReference
	pcm      PCMEvidence
	asset    DirectAsset
	encoded  bool
	verified bool
}

// Check actual A/V source inventory/edit-list and both AAC decoding modes
// before any visual encode. Caller must hold an independently verified
// source file lease over the supplied reader AND pathname (or synthetic
// ordinary local test file; no released file or user path authority here).
func (p *nativePairedStyledPlan) prepare(ctx context.Context, t DirectTools, asset DirectAsset, original io.ReaderAt, wav io.Writer) (*nativePairedStyledReference, error) {
	if ctx == nil || ctx.Err() != nil || !filepath.IsAbs(t.FFmpeg) || !filepath.IsAbs(t.FFprobe) || !filepath.IsAbs(asset.Path) || filepath.Clean(asset.Path) != asset.Path || asset.Bytes < 1 || asset.Bytes > nativePairStreamCap || !validDigest(asset.SHA256) || original == nil || wav == nil {
		return nil, directFail("actual held bounded paired original required")
	}
	if _, e := VerifyAACEditList(original, asset.Bytes, p.pair.srcFrames*1600); e != nil {
		return nil, e
	}
	pcm, e := pairPCM(ctx, t, asset.Path, p.pair, wav)
	if e != nil {
		return nil, e
	}
	if pcm.Samples != p.pair.plan.Samples || pcm.Bytes != pcm.Samples*4 || !validDigest(pcm.SHA256) {
		return nil, directFail("selected paired PCM differs")
	}
	ref := streamCompositeReference{ctxSources: map[string]*timeline2.Video{p.pair.assetID: p.visual.source.Video}, records: map[string]DirectAsset{p.pair.assetID: asset}, a: p.compose, tools: t}
	return &nativePairedStyledReference{p: p, ref: ref, pcm: pcm, asset: asset}, nil
}

// Freshly composed RGB flows through a bounded OS pipe. The second input
// is the exact sealed selected WAV; the only fragment retained in memory
// is bounded at the unchanged paired stream cap. Existing classic MP4
// packet/timestamp flattening refuses missing audio or excess media.
func (s *nativePairedStyledReference) encode(ctx context.Context, wavPath string, dst io.Writer) error {
	if s.encoded || s.verified || s.ref.expected != "" || !filepath.IsAbs(wavPath) || filepath.Clean(wavPath) != wavPath || dst == nil {
		return directFail("invalid paired styled encoder scope")
	}
	p := s.p.compose.Composition.Timeline
	if e := encodePairedRGB(ctx, s.ref.tools, p, wavPath, s.ref.produce, dst); e != nil {
		return e
	}
	if !validDigest(s.ref.expected) || !validDigest(s.ref.expectedBase) {
		return directFail("combined RGB/caption reference missing")
	}
	s.encoded = true
	return nil
}

func encodePairedRGB(ctx context.Context, t DirectTools, p timeline2.Plan, wavPath string, produce func(context.Context, io.Writer) error, dst io.Writer) error {
	if ctx == nil || ctx.Err() != nil || !filepath.IsAbs(wavPath) || filepath.Clean(wavPath) != wavPath || produce == nil || dst == nil || p.Width != 1280 || p.Height != 720 || p.FrameRate != (timeline2.Time{Numerator: 30, Denominator: 1}) || p.Frames < 1 || p.Frames > nativePairMaxFrames || p.Samples != p.Frames*1600 {
		return directFail("bounded paired RGB/PCM encoder scope required")
	}
	var fragment bytes.Buffer
	e := runCompositePipe(ctx, produce, func(c context.Context, in *os.File) error {
		args := append(directBase(), streamingRawInput(p)...)
		args = append(args, "-protocol_whitelist", "file", "-format_whitelist", "wav", "-f", "wav", "-i", wavPath, "-map", "0:v:0", "-map", "1:a:0", "-sn", "-dn",
			"-vf", compositeYUVFilter, "-fps_mode", "passthrough", "-enc_time_base:v", "1/30", "-c:v", "libx264", "-profile:v", "high", "-preset", "veryfast", "-threads:v", "2", "-crf", "14", "-bf", "0", "-g", "60", "-x264-params", "open-gop=0:scenecut=0:colorprim=bt709:transfer=bt709:colormatrix=bt709:range=tv",
			"-color_range", "tv", "-color_primaries", "bt709", "-color_trc", "bt709", "-colorspace", "bt709", "-c:a", "aac", "-profile:a", "aac_low", "-b:a", "192k", "-ar", "48000", "-ac", "2",
			"-map_metadata", "-1", "-map_chapters", "-1", "-movie_timescale", "240000", "-video_track_timescale", "30000", "-movflags", "+frag_keyframe+delay_moov+default_base_moof", "-f", "mp4", "pipe:1")
		return pairProcess(c, t.FFmpeg, in, &cappedWriter{w: &fragment, left: nativePairStreamCap}, args)
	})
	if e != nil {
		return e
	}
	return pairFlatten(ctx, t, fragment.Bytes(), p.Frames, dst)
}

func (s *nativePairedStyledReference) verify(ctx context.Context, outputPath string, wav io.ReadSeeker, out io.ReaderAt, size int64) (NativePairedStyledProof, error) {
	var z NativePairedStyledProof
	if ctx == nil || ctx.Err() != nil || !filepath.IsAbs(outputPath) || filepath.Clean(outputPath) != outputPath || wav == nil || out == nil || size < 1 || size > nativePairStreamCap || !s.encoded || s.verified || !validDigest(s.ref.expected) || !validDigest(s.ref.expectedBase) {
		return z, directFail("combined output has no unique encoded reference")
	}
	p := s.p.compose.Composition.Timeline
	audio, e := verifyPairedAudio(ctx, s.ref.tools, outputPath, s.p.pair, wav, s.pcm, out, size)
	if e != nil {
		return z, e
	}
	ref, base := s.ref.expected, s.ref.expectedBase
	var captions [2]DirectCaptionEvidence
	for i, raw := range []bool{false, true} {
		// Independently regenerate every graded + painted frame, compare
		// all YUV samples and visible RGBA pixels (relative to graded,
		// unpainted originals). Compare both actual decoded presentations.
		e = runCompositePipe(ctx, func(c context.Context, w io.Writer) error {
			return s.ref.produceStyledProof(c, w, outputPath, raw, &captions[i])
		},
			func(c context.Context, r *os.File) error {
				return verifyStreamingComposite(c, s.ref.tools, p, r, outputPath, raw, nil)
			})
		if e != nil {
			return z, fmt.Errorf("paired styled output pass: %w", e)
		}
		q := captions[i]
		if q.Frames != p.Frames || q.ActiveFrames != s.p.compose.CaptionActiveFrames || q.VisibleFrames != q.ActiveFrames || q.StrongChangedPixels < 32 || q.TrackSHA256 != s.p.captionHash || q.FontSHA256 != raster.DejaVuSHA || !validDigest(q.ReferenceRGBA) || !validDigest(q.DecodedRGBA) || ref != s.ref.expected || base != s.ref.expectedBase {
			return z, directFail("combined output caption visibility or reference proof incomplete")
		}
	}
	if captions[0] != captions[1] {
		return z, directFail("combined output stored/presented captioned RGBA differs")
	}
	if e = ctx.Err(); e != nil {
		return z, e
	}
	s.verified = true
	pa := s.p.pair
	return NativePairedStyledProof{Profile: nativePairedStyledProfile, DocumentSHA256: s.p.docHash, AssetID: pa.assetID, LinkedGroup: pa.group, SourceSHA256: s.asset.SHA256, FirstSourceFrame: pa.first, EndSourceFrame: pa.end,
		FirstSourceSample: pa.first * 1600, EndSourceSample: pa.end * 1600, Frames: p.Frames, Width: p.Width, Height: p.Height, FrameRate: p.FrameRate, TimeBase: timeline2.Time{Numerator: 1, Denominator: 30000}, LUT: s.p.visual.edit, CaptionTrackSHA256: s.p.captionHash, CaptionCues: s.p.cues,
		PresentedCaptions: captions[0], StoredCaptions: captions[1], ReferenceRGBSHA256: ref, PreCaptionRGBSHA256: base, ReferenceRGBBytesPerPass: s.p.compose.ReferenceRGBBytes, ReferencePasses: 3, ComparedYUVFrames: 2 * p.Frames, ComparedRGBAFrames: 2 * p.Frames, StoredPresentedRGBASHA256: captions[0].DecodedRGBA,
		SelectedPCM: s.pcm, AACEdit: audio.edit, AACDecode: audio.decoded, OutputBytes: size}, nil
}
