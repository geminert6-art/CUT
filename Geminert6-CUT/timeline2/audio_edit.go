package timeline2

import "github.com/geminert6-art/cut/spatialaudio"

// SpatialEdit is optional explicit mono-emitter headphone positioning. It never
// alters the stored original and its keyframe times use clip-relative samples.
type SpatialEdit struct {
	Keys []spatialaudio.Keyframe `json:"keys"`
}

func cloneSpatial(s *SpatialEdit) *SpatialEdit {
	if s == nil {
		return nil
	}
	return &SpatialEdit{Keys: append([]spatialaudio.Keyframe(nil), s.Keys...)}
}

// Audio fades are clip-relative linear envelopes on the exact 48kHz sample
// grid. Fades cannot overlap each other within a clip. Different tracks can
// overlap in the dedicated PCM mix; the source itself is never modified.
func (a AudioEdit) validateEffects() error {
	if !gain(a.GainMilliDB) || a.PanPermille < -1000 || a.PanPermille > 1000 ||
		a.RateMode != "none" || !bounded(a.FadeIn) || !bounded(a.FadeOut) ||
		!sampleGrid(a.FadeIn) || !sampleGrid(a.FadeOut) {
		return bad("gain, pan, sample-exact fades or playback mode outside qualified audio range")
	}
	if a.Spatial != nil {
		if e := spatialaudio.Validate(MaxSamples, a.Spatial.Keys); e != nil {
			return bad("invalid spatial audio path")
		}
	}
	return nil
}
func (a AudioEdit) sampleFades(length int64) (int64, int64, error) {
	if e := a.validateEffects(); e != nil {
		return 0, 0, e
	}
	in, e := sample(a.FadeIn)
	if e != nil {
		return 0, 0, e
	}
	out, e := sample(a.FadeOut)
	if e != nil {
		return 0, 0, e
	}
	if in+out > length {
		return 0, 0, bad("fade durations exceed audio clip length; adjust fades before trimming")
	}
	if a.Spatial != nil {
		if e := spatialaudio.Validate(length, a.Spatial.Keys); e != nil {
			return 0, 0, bad("spatial audio path exceeds selected clip length")
		}
	}
	return in, out, nil
}
func SetAudio(id string, a AudioEdit) Edit {
	return func(d *Document) error {
		i, j, e := editableClip(d, id)
		if e != nil {
			return e
		}
		if d.Tracks[i].Kind != "audio" || d.Tracks[i].Clips[j].Audio == nil {
			return bad("selected clip is not audio")
		}
		if e = a.validateEffects(); e != nil {
			return e
		}
		a.Spatial = cloneSpatial(a.Spatial)
		d.Tracks[i].Clips[j].Audio = &a
		return nil
	}
}

// AudioMixPlan qualifies the exact local source subset of the ordinary plan.
// Visual geometry/speed/compositing support is checked independently by the
// chosen renderer. Muted clips contribute no samples or decoder work.
func (d Document) AudioMixPlan() (Plan, error) {
	p, e := d.Plan()
	if e != nil {
		return p, e
	}
	byID := make(map[string]Source, len(d.Sources))
	for _, s := range d.Sources {
		byID[s.AssetID] = s
	}
	for _, a := range p.Audio {
		if a.Muted {
			continue
		}
		s := byID[a.AssetID]
		if s.Video != nil || s.Audio == nil || a.Stream != 0 || s.Audio.Stream != 0 ||
			s.Audio.Codec != "pcm_s16le" || s.Audio.SampleRate != SampleRate ||
			s.Audio.Channels != 2 || s.Audio.StartOffset != zero {
			return Plan{}, bad("mixed audio requires separate verified, zero-origin 48 kHz stereo PCM originals")
		}
	}
	return p, nil
}
