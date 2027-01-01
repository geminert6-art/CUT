package streammedia

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"os"

	"github.com/geminert6-art/cut/colorlut"
	"github.com/geminert6-art/cut/timeline"
	"github.com/geminert6-art/cut/timeline2"
)

// No pathname, CSS, FFmpeg filter, or caller-produced proof is accepted for a
// LUT. These options do not enable the feature in any product entry point.
const (
	WindowsEffectsFixtureProfile           = "windows-native-protected-lut-motion-720p30-candidate"
	nativeEffectsProfile                   = WindowsEffectsFixtureProfile
	effectsMaxFrames                 int64 = 120
	effectsStreamCap                 int64 = 4 << 20
	WindowsEffectsFixtureMaxLUTBytes       = 64 << 10
	effectsMaxLUTBytes                     = WindowsEffectsFixtureMaxLUTBytes
	effectsDecodeWork                int64 = 2048
)

type nativeEffectsPlan struct {
	stream       CompositeStreamAdmission
	source       timeline2.Source
	edit         timeline2.LUTEdit
	documentHash string
	hasCrop      bool
	motionKeys   int
}

// ParseWindowsEffectsFixtureLUT is the pure bounded native candidate LUT
// admission. It does not authorize a path, a host, or an installed feature.
func ParseWindowsEffectsFixtureLUT(cube []byte) (*colorlut.LUT, error) {
	if len(cube) == 0 || len(cube) > effectsMaxLUTBytes {
		return nil, directFail("native effects requires bounded original .cube bytes")
	}
	l, e := colorlut.Parse("cube", bytes.Clone(cube))
	if e != nil {
		return nil, e
	}
	info := l.Info()
	if info.Dimensions != 1 || info.Size > 4096 {
		return nil, directFail("native effects requires a 1D .cube of at most 4096 entries")
	}
	return l, nil
}

// AdmitWindowsProtectedEffects checks the exact authored document and LUT;
// actual native source membership, storage and pixel proof remain separate.
func AdmitWindowsProtectedEffects(doc timeline2.Document, cube []byte) error {
	_, e := planNativeEffects(doc, cube)
	return e
}

func planNativeEffects(doc timeline2.Document, cube []byte) (*nativeEffectsPlan, error) {
	if len(cube) == 0 || len(cube) > effectsMaxLUTBytes {
		return nil, directFail("native effects requires bounded original .cube bytes")
	}
	// Preflight structure before canonicalizing. Only one original and clip
	// are admissible, even if a second clip/track is disabled or inaudible.
	if len(doc.Sources) != 1 || len(doc.Tracks) != 1 || len(doc.Tracks[0].Clips) != 1 || len(doc.Transitions) != 0 {
		return nil, directFail("native effects requires exactly one source/track/clip and no transitions")
	}
	b, e := doc.Bytes()
	if e != nil {
		return nil, e
	}
	d, e := timeline2.Parse(b)
	if e != nil {
		return nil, e
	}
	s, tr, c := d.Sources[0], d.Tracks[0], d.Tracks[0].Clips[0]
	rate := timeline2.Time{Numerator: 30, Denominator: 1}
	one := timeline2.Time{Numerator: 1, Denominator: 1}
	v, edit := s.Video, c.Video
	if d.Output.Width != 1280 || d.Output.Height != 720 || d.Output.FrameRate != rate {
		return nil, directFail("native effects output must be 1280x720 at 30 fps")
	}
	if v == nil || s.Audio != nil || s.Still != nil || v.Width != 1280 || v.Height != 720 ||
		v.FrameRate == nil || *v.FrameRate != rate || v.FrameCount < 1 || v.FrameCount > effectsMaxFrames ||
		v.Codec != "h264" || v.Color != "bt709" || v.BitDepth != 8 || v.PTSIndex != nil ||
		v.Stream != 0 || v.PixelAspect != one {
		return nil, directFail("native effects requires one matching 720p30 8-bit SDR H.264 original")
	}
	if !tr.Enabled || tr.Kind != "video" || !c.Enabled || c.AssetID != s.AssetID || c.Speed != one ||
		c.At != (timeline2.Time{Denominator: 1}) || c.Ramp != nil || c.Audio != nil || c.LinkGroup != "" {
		return nil, directFail("native effects requires one enabled, unlinked, 1:1, gapless video clip")
	}
	if edit == nil || edit.LUT == nil || edit.LUT.Format != "cube" || edit.LUT.IntensityPermille < 1 ||
		edit.OpacityPermille != 1000 || edit.Fit != "contain" || edit.Transform != nil || edit.Color != nil {
		return nil, directFail("native effects requires a positive pinned 1D LUT and accepts only crop and position keys")
	}
	keys := 0
	if motion := edit.Motion; motion != nil {
		keys = len(motion.Keys)
		if keys > 8 {
			return nil, directFail("native motion allows at most eight position keys")
		}
		for _, k := range motion.Keys {
			if k.ScalePermille != 1000 || k.BrightnessOffsetPermille != 0 || k.OpacityPermille != 1000 || (k.Curve != "linear" && k.Curve != "hold") {
				return nil, directFail("native effects motion only accepts linear or held x/y translation")
			}
		}
	}
	l, e := ParseWindowsEffectsFixtureLUT(cube)
	if e != nil {
		return nil, e
	}
	info := l.Info()
	if l.Verify(edit.LUT.SourceSHA256, edit.LUT.TransformSHA256) != nil {
		return nil, directFail("native effects requires exact source and transform for a 1D .cube of at most 4096 entries")
	}
	o := DirectOptions{MaxAssetBytes: effectsStreamCap, MaxSpoolBytes: effectsStreamCap, MaxOutputBytes: effectsStreamCap, MaxFrames: effectsMaxFrames, MaxClips: 1, MaxDecodedFrames: effectsDecodeWork, LUTs: map[string]*colorlut.LUT{info.TransformSHA256: l}}
	a, e := AdmitCompositeStreamCandidate(d, o)
	if e != nil {
		return nil, e
	}
	p := a.Composition.Timeline
	if len(p.Visuals) != 1 || p.Visuals[0].OutputFirstFrame != 0 || p.Visuals[0].OutputEndFrame != p.Frames || p.Visuals[0].SourceEndFrame-p.Visuals[0].SourceFirstFrame != p.Frames || a.DecodeFrames > effectsDecodeWork-2*p.Frames || a.ReferencePasses != 3 {
		return nil, directFail("native effects requires contiguous 1:1 frames and bounded full output proof")
	}
	start, e1 := timeline.Frames(p.Visuals[0].SourceFirstFrame, rate)
	end, e2 := timeline.Frames(p.Visuals[0].SourceEndFrame, rate)
	if e1 != nil || e2 != nil || start != c.Start || end != c.End {
		return nil, directFail("native effects trim must use exact source frames")
	}
	h := sha256.Sum256(b)
	return &nativeEffectsPlan{stream: a, source: s, edit: *edit.LUT, documentHash: hex.EncodeToString(h[:]), hasCrop: edit.Crop != nil, motionKeys: keys}, nil
}

type nativeEffectsStream struct {
	ref      streamCompositeReference
	plan     *nativeEffectsPlan
	verified [2]bool
}

func (a *nativeEffectsPlan) reference(ctx context.Context, t DirectTools, asset DirectAsset) (*nativeEffectsStream, error) {
	if ctx == nil || asset.Bytes < 1 || asset.Bytes > effectsStreamCap || !validDigest(asset.SHA256) {
		return nil, directFail("native effects original proof required")
	}
	if e := ctx.Err(); e != nil {
		return nil, e
	}
	for _, raw := range []bool{false, true} {
		if e := t.verify(ctx, asset.Path, *a.source.Video, raw); e != nil {
			return nil, e
		}
	}
	return &nativeEffectsStream{plan: a, ref: streamCompositeReference{ctxSources: map[string]*timeline2.Video{a.source.AssetID: a.source.Video}, records: map[string]DirectAsset{a.source.AssetID: asset}, a: a.stream, tools: t}}, nil
}
func (s *nativeEffectsStream) encode(ctx context.Context, dst io.Writer) error {
	if s.ref.expected != "" {
		return directFail("native effects reference already encoded")
	}
	p := s.plan.stream.Composition.Timeline
	profile := annexProfile{}
	capOut := &cappedWriter{w: dst, left: effectsStreamCap}
	guard := &annexGuard{w: capOut, p: &profile, expected: p.Frames}
	if e := runCompositePipe(ctx, s.ref.produce, func(c context.Context, r *os.File) error { return streamingEncoder(c, s.ref.tools, p, r, guard) }); e != nil {
		return e
	}
	if !validDigest(s.ref.expected) {
		return directFail("native effects missing encoded RGB reference")
	}
	return guard.finish()
}
func (s *nativeEffectsStream) verify(ctx context.Context, readOnlyOutput string, raw bool) error {
	k := 0
	if raw {
		k = 1
	}
	if !validDigest(s.ref.expected) || s.verified[k] {
		return directFail("native effects requires one encoded reference and separate output passes")
	}
	p := s.plan.stream.Composition.Timeline
	v := timeline2.Video{Stream: 0, Codec: "h264", Width: p.Width, Height: p.Height, Color: "bt709", BitDepth: 8, PixelAspect: timeline2.Time{Numerator: 1, Denominator: 1}, TimeBase: timeline2.Time{Numerator: 1, Denominator: 30000}, DurationTicks: p.Frames * 1000, FrameCount: p.Frames, Timing: "cfr", FrameRate: &p.FrameRate}
	if e := s.ref.tools.verify(ctx, readOnlyOutput, v, raw); e != nil {
		return e
	}
	e := runCompositePipe(ctx, s.ref.produce, func(c context.Context, r *os.File) error {
		return verifyStreamingComposite(c, s.ref.tools, p, r, readOnlyOutput, raw, nil)
	})
	if e == nil {
		s.verified[k] = true
	}
	return e
}
