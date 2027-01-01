package streammedia

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"io"
	"path/filepath"

	"github.com/geminert6-art/cut/timeline2"
)

// Private short paired A/V positioning candidate, not a registered renderer,
// timeline command or native capability bit. Unlike spatialaudio's explicit
// mono point emitter, this independent horizontal stereo-balance model never
// folds, swaps or crossfeeds the two selected original channels.
const pairedStereoModel = "cut-stereo-position-balance-v1"
const pairedStereoProfile = "cut.internal.paired-stereo-position.1"
const pairedStereoKeys = 8
const pairedStereoQ int64 = 1000000

type pairedStereoKey struct {
	Sample       int64 `json:"sample"`
	PanPermille  int   `json:"panPermille"`
	GainPermille int   `json:"gainPermille"`
}
type pairedStereoPath struct {
	Model string            `json:"model"`
	Keys  []pairedStereoKey `json:"keys"`
}
type pairedStereoPlan struct {
	pair     pairPlan
	path     pairedStereoPath
	pathHash string
}

func planPairedStereo(doc timeline2.Document, path pairedStereoPath) (pairedStereoPlan, error) {
	var z pairedStereoPlan
	// Reuse the proven neutral linked source/edit profile without extending
	// its existing admission or silently replacing authored audio/effects.
	p, e := planNativePair(doc)
	if e != nil {
		return z, e
	}
	if path.Model != pairedStereoModel || len(path.Keys) < 1 || len(path.Keys) > pairedStereoKeys || path.Keys[0].Sample != 0 {
		return z, audioFail("explicit bounded stereo-position path required")
	}
	prev := int64(-1)
	changed := false
	for _, k := range path.Keys {
		// Preserve both channels and headroom. Full mute/hard pan, boosting,
		// physically modeled propagation, or elevation are not this slice.
		if k.Sample <= prev || k.Sample >= p.plan.Samples || k.PanPermille < -750 || k.PanPermille > 750 || k.GainPermille < 250 || k.GainPermille > 1000 {
			return z, audioFail("stereo position outside qualified sample/key/gain range")
		}
		prev = k.Sample
		changed = changed || k.PanPermille != 0 || k.GainPermille != 1000
	}
	if !changed {
		return z, audioFail("neutral stereo already uses the original protected paired profile")
	}
	path.Keys = append([]pairedStereoKey{}, path.Keys...)
	b, e := json.Marshal(path)
	if e != nil {
		return z, e
	}
	return pairedStereoPlan{p, path, pairHash(b)}, nil
}

func stereoPositionCoefficients(k pairedStereoKey) [2]int64 {
	l, r := int64(1000), int64(1000)
	if k.PanPermille > 0 {
		l -= int64(k.PanPermille)
	}
	if k.PanPermille < 0 {
		r += int64(k.PanPermille)
	}
	g := int64(k.GainPermille)
	return [2]int64{l * g, r * g}
}
func stereoPositionAt(keys []pairedStereoKey, seg *int, at int64) [2]int64 {
	for *seg+1 < len(keys) && at >= keys[*seg+1].Sample {
		(*seg)++
	}
	a := keys[*seg]
	coef := stereoPositionCoefficients(a)
	if *seg+1 < len(keys) && at > a.Sample {
		b := keys[*seg+1]
		end := stereoPositionCoefficients(b)
		for c := 0; c < 2; c++ {
			coef[c] += roundRatio((end[c]-coef[c])*(at-a.Sample), b.Sample-a.Sample)
		}
	}
	return coef
}

type pairedStereoPCMEvidence struct {
	Dry, Positioned                PCMEvidence
	DryNonzero, PositionedNonzero  [2]int64
	DryPeak, PositionedPeak        [2]int64
	MinCoefficient, MaxCoefficient [2]int64
}

func stereoAbs(x int64) int64 {
	if x < 0 {
		return -x
	}
	return x
}

// Decode/proof of the original is deliberately separate. This accepts only
// the already selected, exact, verified 44-byte-header PCM16 stereo WAV
// from pairPCM and produces a canonical WAV via a capped forward-only writer.
// A caller must discard any partially written candidate on all failures.
func applyPairedStereo(ctx context.Context, p pairedStereoPlan, dry io.Reader, dryEvidence PCMEvidence, out io.Writer) (pairedStereoPCMEvidence, error) {
	var z pairedStereoPCMEvidence
	if ctx == nil || dry == nil || out == nil || p.path.Model != pairedStereoModel || !validDigest(p.pathHash) || p.pair.plan.Samples < 1 || p.pair.plan.Samples > nativePairMaxFrames*1600 || dryEvidence.Samples != p.pair.plan.Samples || dryEvidence.Bytes != dryEvidence.Samples*4 || !validDigest(dryEvidence.SHA256) {
		return z, audioFail("explicit verified bounded dry PCM required")
	}
	if e := ctx.Err(); e != nil {
		return z, e
	}
	jsonPath, e := json.Marshal(p.path)
	if e != nil || pairHash(jsonPath) != p.pathHash {
		return z, audioFail("stereo positioning path pin differs")
	}
	header, e := wavHeader(dryEvidence.Samples)
	if e != nil {
		return z, e
	}
	got := make([]byte, len(header))
	if _, e = io.ReadFull(dry, got); e != nil || !bytes.Equal(got, header) {
		return z, audioFail("canonical dry WAV header differs")
	}
	sink := &cappedWriter{w: out, left: dryEvidence.Bytes + int64(len(header))}
	if _, e = sink.Write(header); e != nil {
		return z, e
	}
	rawHash, wetHash := sha256.New(), sha256.New()
	z.Dry = dryEvidence
	z.MinCoefficient = [2]int64{pairedStereoQ, pairedStereoQ}
	seg := 0
	var block [16384]byte
	for at := int64(0); at < dryEvidence.Samples; {
		if e = ctx.Err(); e != nil {
			return pairedStereoPCMEvidence{}, e
		}
		n := min(int64(len(block)/4), dryEvidence.Samples-at)
		b := block[:n*4]
		if e = exactPCMRead(ctx, dry, b); e != nil {
			return pairedStereoPCMEvidence{}, e
		}
		rawHash.Write(b)
		for j := int64(0); j < n; j++ {
			coef := stereoPositionAt(p.path.Keys, &seg, at+j)
			for c := 0; c < 2; c++ {
				if coef[c] < 62500 || coef[c] > pairedStereoQ {
					return pairedStereoPCMEvidence{}, audioFail("stereo position coefficient headroom differs")
				}
				i := j*4 + int64(c*2)
				x := int64(int16(binary.LittleEndian.Uint16(b[i:])))
				y := roundRatio(x*coef[c], pairedStereoQ)
				if y < -32768 || y > 32767 {
					return pairedStereoPCMEvidence{}, audioFail("stereo position sample clips")
				}
				z.MinCoefficient[c] = min(z.MinCoefficient[c], coef[c])
				z.MaxCoefficient[c] = max(z.MaxCoefficient[c], coef[c])
				z.DryPeak[c] = max(z.DryPeak[c], stereoAbs(x))
				z.PositionedPeak[c] = max(z.PositionedPeak[c], stereoAbs(y))
				if x != 0 {
					z.DryNonzero[c]++
				}
				if y != 0 {
					z.PositionedNonzero[c]++
				}
				binary.LittleEndian.PutUint16(b[i:], uint16(int16(y)))
			}
		}
		wetHash.Write(b)
		if _, e = sink.Write(b); e != nil {
			return pairedStereoPCMEvidence{}, e
		}
		at += n
	}
	if e = exactEOF(dry); e != nil || sink.left != 0 || hex.EncodeToString(rawHash.Sum(nil)) != dryEvidence.SHA256 {
		return pairedStereoPCMEvidence{}, audioFail("selected dry PCM identity or exact length changed")
	}
	for c := 0; c < 2; c++ {
		// A nonzero channel must not disappear. Intentional original
		// silence remains silence. Even if very quiet material quantizes
		// away entirely, refuse instead of reporting a successful mix.
		if (z.DryNonzero[c] > 0 && z.PositionedNonzero[c] == 0) || z.PositionedPeak[c] > z.DryPeak[c] || (z.DryNonzero[c] == 0 && z.PositionedNonzero[c] != 0) {
			return pairedStereoPCMEvidence{}, audioFail("positioned channel content or headroom differs")
		}
	}
	z.Positioned = PCMEvidence{Samples: dryEvidence.Samples, Bytes: dryEvidence.Bytes, SHA256: hex.EncodeToString(wetHash.Sum(nil))}
	if e = ctx.Err(); e != nil {
		return pairedStereoPCMEvidence{}, e
	}
	return z, nil
}

type pairedStereoFileEvidence struct {
	Bytes  int64
	SHA256 string
}
type pairedStereoDryProof struct {
	Original pairedStereoFileEvidence
	PCM      PCMEvidence
}

// Hash the exact bounded read-only handle, not a name that could be reopened
// later. The eventual native adapter must hold the corresponding path lease
// while external read-only decoders use it. This does not itself acquire one.
func pairedStereoFileHash(ctx context.Context, r io.ReaderAt, size int64) (pairedStereoFileEvidence, error) {
	var z pairedStereoFileEvidence
	if ctx == nil || r == nil || size < 1 || size > nativePairStreamCap {
		return z, audioFail("bounded paired media read handle required")
	}
	h := sha256.New()
	reader := io.NewSectionReader(r, 0, size)
	var block [16384]byte
	for at := int64(0); at < size; {
		if e := ctx.Err(); e != nil {
			return z, e
		}
		n := min(int64(len(block)), size-at)
		if e := exactPCMRead(ctx, reader, block[:n]); e != nil {
			return z, e
		}
		h.Write(block[:n])
		at += n
	}
	var extra [1]byte
	if n, e := r.ReadAt(extra[:], size); n != 0 || e != io.EOF {
		return z, audioFail("paired media handle has extra bytes")
	}
	if e := ctx.Err(); e != nil {
		return z, e
	}
	return pairedStereoFileEvidence{size, hex.EncodeToString(h.Sum(nil))}, nil
}

// Shared preparation for a future protected stage adapter. The caller owns
// the immutable source lease and both read-only handle lifetimes. No output
// pathname is passed to the media tools.
func preparePairedStereoDry(ctx context.Context, t DirectTools, p pairedStereoPlan, originalPath string, original io.ReaderAt, size int64, dryStage io.Writer) (pairedStereoDryProof, error) {
	var z pairedStereoDryProof
	if ctx == nil || !filepath.IsAbs(originalPath) || !filepath.IsAbs(t.FFmpeg) || !filepath.IsAbs(t.FFprobe) || original == nil || dryStage == nil || size < 1 || size > nativePairStreamCap {
		return z, audioFail("pinned bounded paired original required")
	}
	before, e := pairedStereoFileHash(ctx, original, size)
	if e != nil {
		return z, e
	}
	if _, e = VerifyAACEditList(original, size, p.pair.srcFrames*1600); e != nil {
		return z, e
	}
	pcm, e := pairPCM(ctx, t, originalPath, p.pair, dryStage)
	if e != nil {
		return z, e
	}
	after, e := pairedStereoFileHash(ctx, original, size)
	if e != nil || after != before {
		return z, audioFail("paired original changed")
	}
	return pairedStereoDryProof{before, pcm}, nil
}

// Reserve explicit headroom before lossy AAC encoding. This is a conservative
// fixture admission bound, not normalization or a limiter; callers must lower
// selected position gain if an original is too hot. A full-scale integer DSP
// transform can still be safe by itself and intentionally refused for export.
const pairedStereoAACPeakLimit int64 = 30000

func pairedStereoHeadroom(p pairedStereoPlan, pcm pairedStereoPCMEvidence) error {
	if pcm.Positioned.Samples != p.pair.plan.Samples || pcm.Positioned.Bytes != p.pair.plan.Samples*4 || !validDigest(pcm.Positioned.SHA256) {
		return audioFail("positioned stereo receipt differs")
	}
	for _, peak := range pcm.PositionedPeak {
		if peak < 0 || peak > pairedStereoAACPeakLimit {
			return audioFail("positioned PCM lacks AAC headroom; reduce gain")
		}
	}
	return nil
}
func encodePairedStereo(ctx context.Context, t DirectTools, p pairedStereoPlan, sourcePath string, positioned io.Reader, pcm pairedStereoPCMEvidence, out io.Writer) error {
	if ctx == nil || !filepath.IsAbs(sourcePath) || !filepath.IsAbs(t.FFmpeg) || !filepath.IsAbs(t.FFprobe) || positioned == nil || out == nil {
		return audioFail("explicit bounded paired stereo stage required")
	}
	if e := ctx.Err(); e != nil {
		return e
	}
	if e := pairedStereoHeadroom(p, pcm); e != nil {
		return e
	}
	return pairRender(ctx, t, sourcePath, positioned, p.pair, out)
}

type pairedStereoDecodedHeadroom struct {
	Peak, Nonzero [2]int64
}

// Audit the separately read output before qualification. Exact presentation
// excludes encoder padding; still consume the full decoder output to EOF.
// Reject actual presentation PCM endpoints rather than claiming an AAC codec
// cannot overshoot. This is decoded digital headroom, not analog acoustics.
func readPairedStereoHeadroom(ctx context.Context, t DirectTools, p pairedStereoPlan, output string, pcm pairedStereoPCMEvidence) (pairedStereoDecodedHeadroom, error) {
	var z pairedStereoDecodedHeadroom
	if e := pairedStereoHeadroom(p, pcm); e != nil {
		return z, e
	}
	pipe, e := openAACDecode(ctx, t, output, false)
	if e != nil {
		return z, e
	}
	defer pipe.abort()
	total := pcm.Positioned.Samples
	var block [16384]byte
	for at := int64(0); at < total; {
		if e = ctx.Err(); e != nil {
			return pairedStereoDecodedHeadroom{}, e
		}
		n := min(int64(len(block)/4), total-at)
		b := block[:n*4]
		if e = exactPCMRead(ctx, pipe.rd, b); e != nil {
			return pairedStereoDecodedHeadroom{}, e
		}
		for j := int64(0); j < n; j++ {
			for c := 0; c < 2; c++ {
				x := int64(int16(binary.LittleEndian.Uint16(b[j*4+int64(c*2):])))
				if x <= -32768 || x >= 32767 {
					return pairedStereoDecodedHeadroom{}, audioFail("positioned AAC presented PCM reached saturation")
				}
				z.Peak[c] = max(z.Peak[c], stereoAbs(x))
				if x != 0 {
					z.Nonzero[c]++
				}
			}
		}
		at += n
	}
	pad := (1024 - total%1024) % 1024
	if _, e = io.CopyN(io.Discard, pipe.rd, pad*4); e != nil {
		return pairedStereoDecodedHeadroom{}, e
	}
	if e = pipe.finish(); e != nil {
		return pairedStereoDecodedHeadroom{}, e
	}
	for c := 0; c < 2; c++ {
		if pcm.PositionedNonzero[c] > 0 && z.Nonzero[c] == 0 {
			return pairedStereoDecodedHeadroom{}, audioFail("positioned AAC channel disappeared")
		}
	}
	return z, nil
}

type pairedStereoProof struct {
	DecodedHeadroom    pairedStereoDecodedHeadroom
	Profile            string
	PositionPathSHA256 string
	PositionPath       pairedStereoPath
	PCM                pairedStereoPCMEvidence
	Original, Output   pairedStereoFileEvidence
	Media              NativePairedProof // SelectedPCM here is explicitly the positioned, not dry, reference.
}

// Verify all visible/video and AAC edit/sample clocks using the existing
// paired proof. Independently replay the position from the sealed dry
// reference, prove both digests, then compare actual decoded stereo with the
// separately sealed positioned reference. A native adapter would still need
// its own pinned original/receipt/current-scope/non-replace publication gates.
func provePairedStereo(ctx context.Context, t DirectTools, p pairedStereoPlan, sourcePath, outputPath string, original io.ReaderAt, selected pairedStereoDryProof, dry, positioned io.ReadSeeker, pcm pairedStereoPCMEvidence, output io.ReaderAt, size int64) (pairedStereoProof, error) {
	var z pairedStereoProof
	if ctx == nil || original == nil || dry == nil || positioned == nil || output == nil || !filepath.IsAbs(sourcePath) || !filepath.IsAbs(outputPath) || !filepath.IsAbs(t.FFmpeg) || !filepath.IsAbs(t.FFprobe) {
		return z, audioFail("exact sealed stereo proof references required")
	}
	if e := pairedStereoHeadroom(p, pcm); e != nil {
		return z, e
	}
	sourceStamp, e := pairedStereoFileHash(ctx, original, selected.Original.Bytes)
	if e != nil || sourceStamp != selected.Original || selected.PCM != pcm.Dry {
		return z, audioFail("paired original byte/PCM receipt differs")
	}
	outputStamp, e := pairedStereoFileHash(ctx, output, size)
	if e != nil {
		return z, e
	}
	fromOriginal, e := pairPCM(ctx, t, sourcePath, p.pair, io.Discard)
	if e != nil || fromOriginal != pcm.Dry {
		return z, audioFail("selected original dry PCM proof differs")
	}
	if _, e := dry.Seek(0, io.SeekStart); e != nil {
		return z, e
	}
	replayed, e := applyPairedStereo(ctx, p, dry, pcm.Dry, io.Discard)
	if e != nil || replayed != pcm {
		return z, audioFail("independent stereo-position PCM replay differs")
	}
	v, e := pairRenderProof(ctx, t, sourcePath, outputPath, p.pair, positioned, pcm.Positioned, output, size)
	if e != nil {
		return z, e
	}
	if v.AACDecode.SourcePCMSHA256 != pcm.Positioned.SHA256 || v.AACDecode.PresentedSamples != pcm.Positioned.Samples {
		return z, audioFail("positioned AAC proof identity or clock differs")
	}
	decodedHeadroom, e := readPairedStereoHeadroom(ctx, t, p, outputPath, pcm)
	if e != nil {
		return z, e
	}
	again, e := pairedStereoFileHash(ctx, original, selected.Original.Bytes)
	if e != nil || again != sourceStamp {
		return z, audioFail("paired original bytes changed")
	}
	again, e = pairedStereoFileHash(ctx, output, size)
	if e != nil || again != outputStamp {
		return z, audioFail("paired output bytes changed")
	}
	v.SourceSHA256 = sourceStamp.SHA256
	v.OutputBytes = outputStamp.Bytes
	v.OutputSHA256 = outputStamp.SHA256
	v.Profile = pairedStereoProfile
	if e = ctx.Err(); e != nil {
		return z, e
	}
	return pairedStereoProof{Profile: pairedStereoProfile, PositionPathSHA256: p.pathHash, PositionPath: pairedStereoPath{p.path.Model, append([]pairedStereoKey{}, p.path.Keys...)}, PCM: pcm, Original: sourceStamp, Output: outputStamp, DecodedHeadroom: decodedHeadroom, Media: v}, nil
}
