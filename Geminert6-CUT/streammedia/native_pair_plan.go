package streammedia

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"

	"github.com/geminert6-art/cut/timeline"
	"github.com/geminert6-art/cut/timeline2"
)

// Deliberately bounded qualification slice, not a product capability flag.
const nativePairMaxFrames int64 = 120
const nativePairStreamCap int64 = 4 << 20
const nativePairProfile = "cut.windows.protected.paired-av.1"

type pairPlan struct {
	plan                         timeline2.Plan
	documentHash, assetID, group string
	srcFrames, first, end        int64
}

func pairHash(b []byte) string { h := sha256.Sum256(b); return hex.EncodeToString(h[:]) }
func pairClock(f int64) timeline2.Time {
	t, _ := timeline.Frames(f, timeline2.Time{Numerator: 30, Denominator: 1})
	return t
}
func planNativePair(doc timeline2.Document) (pairPlan, error) {
	var z pairPlan
	b, e := doc.Bytes()
	if e != nil {
		return z, e
	}
	d, e := timeline2.Parse(b)
	if e != nil {
		return z, e
	}
	p, e := d.Plan()
	if e != nil {
		return z, e
	}
	refuse := func() (pairPlan, error) {
		return z, directFail("requires one linked neutral H264/AAC 720p30 pair at the same exact frame/sample boundaries")
	}
	rate := timeline2.Time{Numerator: 30, Denominator: 1}
	one := timeline2.Time{Numerator: 1, Denominator: 1}
	zero := pairClock(0)
	if len(d.Sources) != 1 || len(d.Tracks) != 2 || len(p.Placements) != 2 || len(p.Visuals) != 1 || len(p.Audio) != 1 || len(p.Transitions) != 0 || p.Frames < 1 || p.Frames > nativePairMaxFrames || p.Width != 1280 || p.Height != 720 || p.FrameRate != rate || d.Duration != pairClock(p.Frames) {
		return refuse()
	}
	s := d.Sources[0]
	if s.Video == nil || s.Audio == nil || s.Still != nil {
		return refuse()
	}
	v, a := s.Video, s.Audio
	if v.Stream != 0 || v.Width != 1280 || v.Height != 720 || v.Rotation != 0 || v.FirstPTSTicks != 0 || v.FrameRate == nil || *v.FrameRate != rate || v.TimeBase != (timeline2.Time{Numerator: 1, Denominator: 30000}) || v.FrameCount > nativePairMaxFrames || v.DurationTicks != v.FrameCount*1000 || v.PTSIndex != nil || a.Stream != 1 || a.Codec != "aac" || a.Channels != 2 || a.StartOffset != zero || a.DurationSamples != v.FrameCount*1600 {
		return refuse()
	}
	vis, au := p.Visuals[0], p.Audio[0]
	group := ""
	for _, t := range d.Tracks {
		if len(t.Clips) != 1 || !t.Enabled {
			return refuse()
		}
		c := t.Clips[0]
		if !c.Enabled || c.LinkGroup == "" || c.LinkGroup == s.AssetID || c.LinkGroup == c.ID || c.LinkGroup == t.ID || c.AssetID != s.AssetID || c.At != zero || c.Speed != one || c.Ramp != nil || c.Start != pairClock(vis.SourceFirstFrame) || c.End != pairClock(vis.SourceEndFrame) {
			return refuse()
		}
		if group == "" {
			group = c.LinkGroup
		} else if group != c.LinkGroup {
			return refuse()
		}
		if c.Video != nil && *c.Video != timeline2.NeutralVideoEdit() {
			return refuse()
		}
		if c.Audio != nil && *c.Audio != (timeline2.AudioEdit{RateMode: "none", FadeIn: zero, FadeOut: zero}) {
			return refuse()
		}
	}
	if vis.SourceFirstFrame < 0 || vis.SourceEndFrame > v.FrameCount || vis.SourceEndFrame-vis.SourceFirstFrame != p.Frames || vis.OutputFirstFrame != 0 || vis.OutputEndFrame != p.Frames || au.SourceStartSample != vis.SourceFirstFrame*1600 || au.SourceEndSample != vis.SourceEndFrame*1600 || au.OutputStartSample != 0 || au.OutputEndSample != p.Samples || p.Samples != p.Frames*1600 {
		return refuse()
	}
	return pairPlan{p, pairHash(b), s.AssetID, group, v.FrameCount, vis.SourceFirstFrame, vis.SourceEndFrame}, nil
}

// Require exact, independently visible clocks in both MP4 edit-list modes.
func pairInventory(ctx context.Context, t DirectTools, path string, frames int64) error {
	rate := timeline2.Time{Numerator: 30, Denominator: 1}
	p := timeline2.Plan{Frames: frames, Samples: frames * 1600, FrameRate: rate}
	sel := SelectedVideo{Stream: 0, Width: 1280, Height: 720, Clock: Clock{Rate: rate, TimeBase: timeline2.Time{Numerator: 1, Denominator: 30000}, ExpectedFrames: frames}}
	for _, raw := range []bool{false, true} {
		if e := verifyAVInventory(ctx, t, path, p, raw); e != nil {
			return e
		}
		if _, e := VerifySelectedFileCFRMode(ctx, t.FFprobe, path, sel, raw); e != nil {
			return e
		}
		if e := verifyAACPacketsFile(ctx, t, path, p.Samples, raw); e != nil {
			return e
		}
	}
	return ctx.Err()
}

// Decode the original independently with and without MP4 edits. Compare every
// stereo sample pair after discarding *only* the proven 1024 priming samples.
// Retain only the requested interval in canonical WAV. Encoder padding is not
// authored sound and is never admitted as source or appended to the selection.
func pairPCM(ctx context.Context, t DirectTools, path string, p pairPlan, w io.Writer) (PCMEvidence, error) {
	var z PCMEvidence
	if e := pairInventory(ctx, t, path, p.srcFrames); e != nil {
		return z, fmt.Errorf("paired original: %w", e)
	}
	edited, e := openAACDecode(ctx, t, path, false)
	if e != nil {
		return z, e
	}
	defer edited.abort()
	raw, e := openAACDecode(ctx, t, path, true)
	if e != nil {
		return z, e
	}
	defer raw.abort()
	if _, e = io.CopyN(io.Discard, raw.rd, 1024*4); e != nil {
		return z, e
	}
	samples := p.srcFrames * 1600
	bound := (samples + 1023) / 1024 * 1024
	lo, hi := p.first*1600, p.end*1600
	head, e := wavHeader(hi - lo)
	if e != nil {
		return z, e
	}
	if n, e := w.Write(head); e != nil || n != len(head) {
		return z, io.ErrShortWrite
	}
	h := sha256.New()
	out := &cappedWriter{w: io.MultiWriter(w, h), left: (hi - lo) * 4}
	var a, b [16384]byte
	for at := int64(0); at < bound; {
		if e = ctx.Err(); e != nil {
			return z, e
		}
		n := min(int64(len(a)/4), bound-at)
		if _, e = io.ReadFull(raw.rd, b[:n*4]); e != nil {
			return z, e
		}
		if _, e = io.ReadFull(edited.rd, a[:n*4]); e != nil {
			return z, e
		}
		if !bytes.Equal(a[:n*4], b[:n*4]) {
			return z, directFail("original AAC raw/presented samples differ")
		}
		begin, end := max(at, lo), min(at+n, hi)
		if end > begin {
			if _, e = out.Write(a[(begin-at)*4 : (end-at)*4]); e != nil {
				return z, e
			}
		}
		at += n
	}
	if e = raw.finish(); e != nil {
		return z, e
	}
	if e = edited.finish(); e != nil {
		return z, e
	}
	if out.left != 0 {
		return z, directFail("incomplete paired selected PCM")
	}
	return PCMEvidence{Samples: hi - lo, Bytes: out.n, SHA256: hex.EncodeToString(h.Sum(nil))}, nil
}
