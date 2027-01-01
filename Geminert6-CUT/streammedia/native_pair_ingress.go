package streammedia

import (
	"context"
	"encoding/json"
	"io"
	"path/filepath"
	"strconv"

	"github.com/geminert6-art/cut/timeline2"
)

const WindowsPairedFixtureProfile = nativePairProfile
const NativePairedSourceBytes = nativePairStreamCap

// Bounded, portable discovery over an already-authorized pinned original.
// The caller retains read-only identity, hash and ancestor authority until
// sealing the asset. This function never publishes or modifies media.
func DiscoverProtectedPairedOriginal(ctx context.Context, t DirectTools, path, assetID string, pinned io.ReaderAt, bytes int64) (timeline2.Source, PCMEvidence, error) {
	var s timeline2.Source
	var z PCMEvidence
	if ctx == nil || !filepath.IsAbs(path) || !filepath.IsAbs(t.FFmpeg) || !filepath.IsAbs(t.FFprobe) || pinned == nil || bytes < 1 || bytes > nativePairStreamCap {
		return s, z, directFail("explicit pinned paired selection required")
	}
	if e := ctx.Err(); e != nil {
		return s, z, e
	}
	args := append([]string{"-v", "error", "-select_streams", "0", "-count_packets", "-show_entries", "stream=nb_read_packets", "-of", "json"}, localMOVArgs(path, false)...)
	b := limitedCapture{limit: 8 << 10}
	if e := directRun(ctx, t.FFprobe, &b, args); e != nil {
		return s, z, e
	}
	var m struct {
		Streams []struct {
			Count string `json:"nb_read_packets"`
		} `json:"streams"`
	}
	if e := json.Unmarshal(b.Bytes(), &m); e != nil || len(m.Streams) != 1 {
		return s, z, directFail("unknown paired video clock")
	}
	n, e := strconv.ParseInt(m.Streams[0].Count, 10, 64)
	if e != nil || n < 1 || n > nativePairMaxFrames {
		return s, z, directFail("paired source frame bound")
	}
	rate := timeline2.Time{Numerator: 30, Denominator: 1}
	s = timeline2.Source{AssetID: assetID, Video: &timeline2.Video{Stream: 0, Codec: "h264", Width: 1280, Height: 720, Color: "bt709", BitDepth: 8, PixelAspect: timeline2.Time{Numerator: 1, Denominator: 1}, TimeBase: timeline2.Time{Numerator: 1, Denominator: 30000}, DurationTicks: n * 1000, FrameCount: n, Timing: "cfr", FrameRate: &rate}, Audio: &timeline2.Audio{Stream: 1, Codec: "aac", Channels: 2, SampleRate: 48000, StartOffset: pairClock(0), DurationSamples: n * 1600}}
	if !timeline2.PairedPilotSource(s) {
		return timeline2.Source{}, z, directFail("unqualified paired original descriptor")
	}
	if _, e = VerifyAACEditList(pinned, bytes, n*1600); e != nil {
		return timeline2.Source{}, z, e
	}
	pcm, e := pairPCM(ctx, t, path, pairPlan{srcFrames: n, first: 0, end: n}, io.Discard)
	if e != nil {
		return timeline2.Source{}, z, e
	}
	return s, pcm, nil
}

// A separately invoked editorial gate; not a platform capability assertion.
func AdmitProtectedPairedDocument(d timeline2.Document) (int64, error) {
	p, e := planNativePair(d)
	if e != nil {
		return 0, e
	}
	return 44 + p.plan.Samples*4 + nativePairStreamCap + timeline2.HighMetadataLimit, nil
}
