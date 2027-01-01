package streammedia

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
)

type NativePairedProof struct {
	Profile                  string             `json:"profile"`
	DocumentSHA256           string             `json:"documentSha256"`
	AssetID                  string             `json:"assetId"`
	LinkedGroup              string             `json:"linkGroup"`
	SourceSHA256             string             `json:"sourceSha256"`
	SourceReceiptSHA256      string             `json:"sourceReceiptSha256"`
	FirstSourceFrame         int64              `json:"firstSourceFrame"`
	EndSourceFrame           int64              `json:"endSourceFrameExclusive"`
	FirstSourceSample        int64              `json:"firstSourceSample"`
	EndSourceSample          int64              `json:"endSourceSampleExclusive"`
	Frames                   int64              `json:"frames"`
	SelectedPCM              PCMEvidence        `json:"selectedPcm"`
	AACEdit                  AACEditEvidence    `json:"aacEdit"`
	AACDecode                AACDecodedEvidence `json:"aacDecode"`
	StoredPresentedRGBSHA256 string             `json:"storedPresentedRgbSha256"`
	PixelComparisons         int64              `json:"comparedRgbValues"`
	OutputBytes              int64              `json:"outputBytes"`
	OutputSHA256             string             `json:"outputSha256"`
}

type pairedAudioProof struct {
	edit    AACEditEvidence
	decoded AACDecodedEvidence
}

// The exact packet/edit-list/stereo proof is the same for neutral and
// intentionally transformed video. Full visual proof is always separate.
func verifyPairedAudio(ctx context.Context, t DirectTools, outputPath string, p pairPlan, pcm io.ReadSeeker, expected PCMEvidence, out io.ReaderAt, size int64) (pairedAudioProof, error) {
	var z pairedAudioProof
	if size < 1 || size > nativePairStreamCap {
		return z, directFail("paired output size outside cap")
	}
	if e := pairInventory(ctx, t, outputPath, p.plan.Frames); e != nil {
		return z, fmt.Errorf("paired export: %w", e)
	}
	edit, e := VerifyAACEditList(out, size, p.plan.Samples)
	if e != nil {
		return z, e
	}
	if expected.Bytes != p.plan.Samples*4 || expected.Samples != p.plan.Samples {
		return z, directFail("paired reference PCM count differs")
	}
	// The selected stage is a canonical WAV with a fixed, checked header.
	if _, e = pcm.Seek(0, io.SeekStart); e != nil {
		return z, e
	}
	header, e := wavHeader(expected.Samples)
	if e != nil {
		return z, e
	}
	got := make([]byte, len(header))
	if _, e = io.ReadFull(pcm, got); e != nil || !bytes.Equal(got, header) {
		return z, directFail("selected PCM header differs")
	}
	normal, e := openAACDecode(ctx, t, outputPath, false)
	if e != nil {
		return z, e
	}
	defer normal.abort()
	raw, e := openAACDecode(ctx, t, outputPath, true)
	if e != nil {
		return z, e
	}
	defer raw.abort()
	audio, e := VerifyAACDecoded(ctx, pcm, normal.rd, raw.rd, p.plan.Samples)
	if e != nil {
		return z, e
	}
	if e = normal.finish(); e != nil {
		return z, e
	}
	if e = raw.finish(); e != nil {
		return z, e
	}
	if audio.SourcePCMSHA256 != expected.SHA256 || audio.PrimingSamples != edit.PrimingSamples || audio.PresentedSamples != edit.PresentedSamples || audio.TerminalPaddingSamples != edit.TerminalPaddingSamples {
		return z, directFail("paired AAC clock/reference proofs disagree")
	}
	return pairedAudioProof{edit, audio}, ctx.Err()
}

func pairRenderProof(ctx context.Context, t DirectTools, sourcePath, outputPath string, p pairPlan, pcm io.ReadSeeker, expected PCMEvidence, out io.ReaderAt, size int64) (NativePairedProof, error) {
	var z NativePairedProof
	a, e := verifyPairedAudio(ctx, t, outputPath, p, pcm, expected, out, size)
	if e != nil {
		return z, e
	}
	digest, e := pairRGB(ctx, t, p, sourcePath, outputPath)
	if e != nil {
		return z, e
	}
	return NativePairedProof{Profile: nativePairProfile, DocumentSHA256: p.documentHash, AssetID: p.assetID, LinkedGroup: p.group,
		FirstSourceFrame: p.first, EndSourceFrame: p.end, FirstSourceSample: p.first * 1600, EndSourceSample: p.end * 1600,
		Frames: p.plan.Frames, SelectedPCM: expected, AACEdit: a.edit, AACDecode: a.decoded, StoredPresentedRGBSHA256: digest,
		PixelComparisons: p.plan.Frames * 1280 * 720 * 3 * 2}, ctx.Err()
}

// Compare all full-resolution RGB values of each final frame to exactly the
// corresponding original frame. Presented/raw output pixels must be identical;
// lossy source fidelity is independently bounded per frame and 80x80 tile.
func pairRGB(ctx context.Context, t DirectTools, p pairPlan, sourcePath, outputPath string) (string, error) {
	src, e := openFrames(ctx, t, sourcePath, 0, fmt.Sprintf("trim=start_frame=%d:end_frame=%d", p.first, p.end), false)
	if e != nil {
		return "", e
	}
	defer src.abort()
	presented, e := openFrames(ctx, t, outputPath, 0, "null", false)
	if e != nil {
		return "", e
	}
	defer presented.abort()
	raw, e := openFrames(ctx, t, outputPath, 0, "null", true)
	if e != nil {
		return "", e
	}
	defer raw.abort()
	const width = 1280
	const height = 720
	const fb = width * height * 3
	a, b, c := make([]byte, fb), make([]byte, fb), make([]byte, fb)
	h := sha256.New()
	for n := int64(0); n < p.plan.Frames; n++ {
		if e = ctx.Err(); e != nil {
			return "", e
		}
		if _, e = io.ReadFull(src.rd, a); e != nil {
			return "", e
		}
		if _, e = io.ReadFull(presented.rd, b); e != nil {
			return "", e
		}
		if _, e = io.ReadFull(raw.rd, c); e != nil {
			return "", e
		}
		if !bytes.Equal(b, c) {
			return "", directFail("stored/presented paired video pixels differ")
		}
		var total int64
		for y0 := 0; y0 < height; y0 += 80 {
			for x0 := 0; x0 < width; x0 += 80 {
				var tile int
				for y := y0; y < y0+80; y++ {
					start := (y*width + x0) * 3
					for j := start; j < start+80*3; j++ {
						v := int(a[j]) - int(b[j])
						if v < 0 {
							v = -v
						}
						tile += v
					}
				}
				if tile > 24*80*80*3 {
					return "", directFail("paired video tile fidelity differs")
				}
				total += int64(tile)
			}
		}
		if total > 7*fb {
			return "", directFail("paired video frame fidelity differs")
		}
		h.Write(b)
	}
	if e = src.finish(); e != nil {
		return "", e
	}
	if e = presented.finish(); e != nil {
		return "", e
	}
	if e = raw.finish(); e != nil {
		return "", e
	}
	return hex.EncodeToString(h.Sum(nil)), ctx.Err()
}
