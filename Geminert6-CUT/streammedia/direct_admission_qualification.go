package streammedia

import (
	"github.com/geminert6-art/cut/timeline"
	"github.com/geminert6-art/cut/timeline2"
	"math"
)

// DirectVideoAdmission is the pure editorial, clock, decode-work, caption and
// reservation-arithmetic gate shared by editor readiness, request start and
// renderer execution. It grants no filesystem access and does not certify any
// actual source. Snapshot retains exactly selected visual media for this job.
type DirectVideoAdmission struct {
	Snapshot                    timeline2.Document
	Plan                        timeline2.Plan
	SourceIDs                   []string
	DecodeFrames, ReservedBytes int64
	styled                      *styledAdmission
}

// SilentDirectSnapshot first validates the complete saved document. Its copy
// omits unrelated catalog assets and empty tracks, never audio edits or
// disabled/hidden nonempty tracks. It never changes the user's saved project.
func SilentDirectSnapshot(d timeline2.Document) (timeline2.Document, error) {
	p, e := d.DirectVisualCutPlan()
	if e != nil {
		return timeline2.Document{}, e
	}
	var tracks []timeline2.Track
	for _, tr := range d.Tracks {
		if len(tr.Clips) == 0 {
			continue
		}
		if tr.Kind != "video" || !tr.Enabled || len(tracks) > 0 {
			return timeline2.Document{}, directFail("silent direct adapter needs exactly one enabled nonempty recorded video track and no audio clips")
		}
		tracks = append(tracks, tr)
	}
	if len(tracks) != 1 || len(tracks[0].Clips) != len(p.Visuals) || len(p.Audio) != 0 {
		return timeline2.Document{}, directFail("silent direct cannot discard authored clips")
	}
	exact, e := timeline.Frames(p.Frames, p.FrameRate)
	if e != nil || exact != d.Duration {
		return timeline2.Document{}, directFail("direct renderer requires exact editorial frame grid")
	}
	for i, c := range tracks[0].Clips {
		at, e := timeline.Frames(p.Visuals[i].OutputFirstFrame, p.FrameRate)
		if e != nil || at != c.At || !c.Enabled || c.ID != p.Visuals[i].ClipID {
			return timeline2.Document{}, directFail("direct clip placement or enabled scope differs from exact frame grid")
		}
	}
	used := map[string]bool{}
	for _, v := range p.Visuals {
		used[v.AssetID] = true
	}
	sources := make([]timeline2.Source, 0, len(used))
	for _, s := range d.Sources {
		if !used[s.AssetID] {
			continue
		}
		if s.Video == nil || s.Audio != nil || s.Still != nil {
			return timeline2.Document{}, directFail("selected direct source requires one recorded video-only stream")
		}
		sources = append(sources, s)
	}
	if len(sources) != len(used) {
		return timeline2.Document{}, directFail("selected direct source catalog differs")
	}
	snap := d
	snap.Sources = sources
	snap.Tracks = tracks
	// Re-parse the detached canonical subset so neither source metadata nor
	// clip pointers alias the user's document.
	b, e := snap.Bytes()
	if e != nil {
		return timeline2.Document{}, e
	}
	return timeline2.Parse(b)
}

func AdmitDirectVideo(d timeline2.Document, o DirectOptions) (DirectVideoAdmission, error) {
	var z DirectVideoAdmission
	if o.MaxAssetBytes < 1 || o.MaxSpoolBytes < 1 || o.MaxOutputBytes < 1 || o.MaxSpoolBytes > math.MaxInt64-o.MaxOutputBytes || o.MaxFrames < 1 || o.MaxFrames > timeline2.MaxFrames || o.MaxClips < 1 || o.MaxClips > 64 || o.MaxDecodedFrames < 1 || o.MaxDecodedFrames > 12*timeline2.MaxFrames {
		return z, directFail("explicit qualified direct video budgets required")
	}
	snap, e := SilentDirectSnapshot(d)
	if e != nil {
		return z, e
	}
	p, e := snap.DirectCutPlan()
	if e != nil {
		return z, e
	}
	if p.Frames > o.MaxFrames || len(p.Visuals) > o.MaxClips || p.FrameRate.Denominator != 1 || !QualifiedDirectRate(p.FrameRate.Numerator) {
		return z, directFail("selected video exceeds qualified exact integer CFR output profile or frame/clip limit")
	}
	src := map[string]int64{}
	for _, s := range snap.Sources {
		src[s.AssetID] = s.Video.FrameCount
	}
	work := p.Frames * 4
	if work > o.MaxDecodedFrames {
		return z, directFail("source decode work exceeds current job budget")
	}
	seen := map[string]bool{}
	ids := []string{}
	for _, s := range p.Visuals {
		n := src[s.AssetID]
		work += 3 * n
		if !seen[s.AssetID] {
			work += 2 * n
			seen[s.AssetID] = true
			ids = append(ids, s.AssetID)
		}
		if work > o.MaxDecodedFrames {
			return z, directFail("source decode work exceeds current job budget")
		}
	}
	styled, e := admitStyled(snap, p, o.StyledCaptions)
	if e != nil {
		return z, e
	}
	reserve := o.MaxSpoolBytes + o.MaxOutputBytes
	if styled != nil {
		if reserve > math.MaxInt64-StyledCaptionScratch {
			return z, directFail("styled storage reservation overflow")
		}
		reserve += StyledCaptionScratch
	}
	return DirectVideoAdmission{Snapshot: snap, Plan: p, SourceIDs: ids, DecodeFrames: work, ReservedBytes: reserve, styled: styled}, nil
}
