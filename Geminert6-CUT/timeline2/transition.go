package timeline2

import "github.com/geminert6-art/cut/timeline"

const MaxTransitions = 1024

type transitionPair struct{ track, from, to string }

func validateTransition(t Transition) error {
	if !uuid.MatchString(t.ID) || !uuid.MatchString(t.TrackID) || !uuid.MatchString(t.FromClipID) || !uuid.MatchString(t.ToClipID) || t.FromClipID == t.ToClipID || t.Kind != "crossfade" || !bounded(t.Duration) || !pos(t.Duration) {
		return bad("invalid transition identity, duration or unsupported kind")
	}
	return nil
}
func indexTransitions(ts []Transition) (map[transitionPair]Transition, error) {
	if len(ts) > MaxTransitions {
		return nil, bad("crossfade count exceeds budget")
	}
	byPair := make(map[transitionPair]Transition, len(ts))
	ids := make(map[string]bool, len(ts))
	for _, t := range ts {
		if err := validateTransition(t); err != nil {
			return nil, err
		}
		pair := transitionPair{t.TrackID, t.FromClipID, t.ToClipID}
		if _, ok := byPair[pair]; ok || ids[t.ID] {
			return nil, bad("duplicate crossfade identity or adjacent pair")
		}
		byPair[pair] = t
		ids[t.ID] = true
	}
	return byPair, nil
}
func transitionFrames(t Transition, fps Time) (int64, error) {
	if !outputRate(fps) {
		return 0, bad("invalid crossfade output frame rate")
	}
	v := mul(t.Duration, fps)
	if !v.IsInt() || !v.Num().IsInt64() {
		return 0, bad("crossfade duration must be on exact frame grid")
	}
	n := v.Num().Int64()
	if n < 2 || n > MaxFrames {
		return 0, bad("crossfade duration requires at least two displayed frames")
	}
	return n, nil
}
func validateClipCrossfade(t Transition, track Track, from, to Clip, fromEnd, toEnd, fps Time) error {
	if track.Kind != "video" || !track.Enabled || !from.Enabled || !to.Enabled || from.Video == nil || to.Video == nil || from.LinkGroup != "" || to.LinkGroup != "" {
		return bad("crossfade requires two enabled, unlinked video clips on an enabled track")
	}
	if t.TrackID != track.ID || t.FromClipID != from.ID || t.ToClipID != to.ID || from.At.Cmp(to.At) >= 0 || to.At.Cmp(fromEnd) >= 0 || fromEnd.Cmp(toEnd) >= 0 {
		return bad("crossfade must be a partial overlap of adjacent clips")
	}
	if _, err := transitionFrames(t, fps); err != nil {
		return err
	}
	for _, v := range []Time{from.At, to.At, fromEnd, toEnd} {
		if !mul(v, fps).IsInt() {
			return bad("crossfade edges and placements must be on the exact output frame grid")
		}
	}
	if keyDiff(fromEnd, to.At).Cmp(t.Duration.Rat()) != 0 {
		return bad("crossfade duration does not equal the complete adjacent overlap")
	}
	return nil
}

// SetTransition authors an explicit partial overlap without hidden speed,
// trim or ripple. Its only placement change is moving the adjacent To start
// earlier by the requested duration from the From end. A new pair must be
// an existing exact cut; replacing a transition modifies that same pair.
func SetTransition(tr Transition) Edit {
	return func(d *Document) error {
		if err := validateTransition(tr); err != nil {
			return err
		}
		if _, err := transitionFrames(tr, d.Output.FrameRate); err != nil {
			return err
		}
		i, j, k, err := transitionClips(d, tr)
		if err != nil {
			return err
		}
		track := &d.Tracks[i]
		from, to := track.Clips[j], track.Clips[k]
		end, err := from.destEnd()
		if err != nil {
			return err
		}
		found := -1
		for n, old := range d.Transitions {
			samePair := old.TrackID == tr.TrackID && old.FromClipID == tr.FromClipID && old.ToClipID == tr.ToClipID
			if old.ID == tr.ID || samePair {
				if old.ID != tr.ID || !samePair {
					return bad("crossfade replacement must preserve identity and pair")
				}
				found = n
			}
		}
		if found < 0 && to.At != end {
			return bad("first align adjacent clips as an exact cut, then create a crossfade")
		}
		at, err := timeline.Minus(end, tr.Duration)
		if err != nil || !bounded(at) {
			return bad("crossfade overlap exceeds preceding placement")
		}
		to.At = at
		toEnd, err := to.destEnd()
		if err != nil {
			return err
		}
		if err := validateClipCrossfade(tr, *track, from, to, end, toEnd, d.Output.FrameRate); err != nil {
			return err
		}
		track.Clips[k] = to
		if found < 0 {
			d.Transitions = append(d.Transitions, tr)
		} else {
			d.Transitions[found] = tr
		}
		return nil // full document validation must reject collision or unused edge
	}
}

// RemoveTransition restores that pair's exact hard-cut boundary by moving only
// To back to From.end. Document validation refuses any new collision, stale
// downstream transition, or project overflow; no clips are shifted silently.
func RemoveTransition(id string) Edit {
	return func(d *Document) error {
		n := -1
		var tr Transition
		for i, x := range d.Transitions {
			if x.ID == id {
				n, tr = i, x
				break
			}
		}
		if n < 0 {
			return bad("unknown crossfade")
		}
		i, j, k, err := transitionClips(d, tr)
		if err != nil {
			return err
		}
		end, err := d.Tracks[i].Clips[j].destEnd()
		if err != nil {
			return err
		}
		d.Tracks[i].Clips[k].At = end
		d.Transitions = append(d.Transitions[:n], d.Transitions[n+1:]...)
		return nil
	}
}
func transitionClips(d *Document, tr Transition) (int, int, int, error) {
	i, j, e := editableClip(d, tr.FromClipID)
	if e != nil {
		return 0, 0, 0, e
	}
	k, m, e := editableClip(d, tr.ToClipID)
	if e != nil {
		return 0, 0, 0, e
	}
	if i != k || m != j+1 || d.Tracks[i].ID != tr.TrackID || d.Tracks[i].Kind != "video" {
		return 0, 0, 0, bad("crossfade must connect immediately adjacent clips on one video track")
	}
	return i, j, m, nil
}

// CompositionCrossfade addresses both visual decoders, in chronological order,
// at their one contiguous paired stack position for the half-open overlap.
type CompositionCrossfade struct {
	TransitionID string `json:"transitionId"`
	FromVisual   int    `json:"fromVisual"`
	ToVisual     int    `json:"toVisual"`
	FirstFrame   int64  `json:"firstFrame"`
	EndFrame     int64  `json:"endFrame"`
}

func (p Plan) compileCrossfadeGroups() (map[[2]int]CompositionCrossfade, error) {
	groups := make(map[[2]int]CompositionCrossfade)
	if len(p.Transitions) == 0 {
		return groups, nil
	}
	if _, err := indexTransitions(p.Transitions); err != nil {
		return nil, err
	}
	byID := make(map[string]int, len(p.Visuals))
	for i, s := range p.Visuals {
		if _, ok := byID[s.ClipID]; ok {
			return nil, bad("duplicate visual clip")
		}
		byID[s.ClipID] = i
	}
	for _, tr := range p.Transitions {
		i, ok := byID[tr.FromClipID]
		if !ok {
			return nil, bad("missing crossfade from visual")
		}
		j, ok := byID[tr.ToClipID]
		if !ok {
			return nil, bad("missing crossfade to visual")
		}
		from, to := p.Visuals[i], p.Visuals[j]
		if from.TrackID != tr.TrackID || to.TrackID != tr.TrackID || from.TrackOrder != to.TrackOrder || from.OutputFirstFrame >= to.OutputFirstFrame || to.OutputFirstFrame >= from.OutputEndFrame || from.OutputEndFrame >= to.OutputEndFrame {
			return nil, bad("crossfade plan does not describe two partially overlapping same-track clips")
		}
		frames, err := transitionFrames(tr, p.FrameRate)
		if err != nil {
			return nil, err
		}
		if from.OutputEndFrame-to.OutputFirstFrame != frames {
			return nil, bad("crossfade plan duration differs from actual overlap")
		}
		groups[[2]int{i, j}] = CompositionCrossfade{tr.ID, i, j, to.OutputFirstFrame, from.OutputEndFrame}
	}
	return groups, nil
}

// Weights use the first displayed overlap frame as pure From and its last as
// pure To. For N overlap frames the denominator is N-1, so both endpoints are
// exact even with noninteger rational frame rates. Work uses bounded integers.
type CrossfadeWeights struct{ From, To, Denominator int64 }

func (c CompositionCrossfade) WeightsAt(frame int64) (CrossfadeWeights, error) {
	if c.FirstFrame < 0 || c.EndFrame > MaxFrames || c.EndFrame-c.FirstFrame < 2 || frame < c.FirstFrame || frame >= c.EndFrame {
		return CrossfadeWeights{}, bad("frame outside crossfade overlap")
	}
	n := c.EndFrame - c.FirstFrame - 1
	a := frame - c.FirstFrame
	return CrossfadeWeights{From: n - a, To: a, Denominator: n}, nil
}

// CrossfadePixel is independently graded unassociated color and coverage x
// authored opacity, in permille. Outside a clip's sampled geometry use zero
// opacity. No intermediate premultiplied RGB is rounded to 8 bits.
type CrossfadePixel struct {
	RGB           RGB8
	AlphaPermille int
}

func (w CrossfadeWeights) Over(from, to CrossfadePixel, below RGB8) RGB8 {
	if w.Denominator < 1 || w.Denominator >= MaxFrames || w.From < 0 || w.To < 0 || w.From > w.Denominator || w.To != w.Denominator-w.From || !inRange(from.AlphaPermille, 0, 1000) || !inRange(to.AlphaPermille, 0, 1000) {
		return below
	}
	a, b := w.From*int64(from.AlphaPermille), w.To*int64(to.AlphaPermille)
	total := 1000 * w.Denominator
	remaining := total - a - b
	mix := func(x, y, z uint8) uint8 {
		return uint8((a*int64(x) + b*int64(y) + remaining*int64(z) + total/2) / total)
	}
	return RGB8{mix(from.RGB.R, to.RGB.R, below.R), mix(from.RGB.G, to.RGB.G, below.G), mix(from.RGB.B, to.RGB.B, below.B)}
}
