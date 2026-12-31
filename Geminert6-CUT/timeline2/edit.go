package timeline2

import (
	"crypto/sha256"
	"encoding/hex"
	"math/big"
	"sort"
)

type Edit func(*Document) error

func (d Document) Digest() (string, error) {
	b, e := d.Bytes()
	if e != nil {
		return "", e
	}
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:]), nil
}
func (d Document) Apply(expected string, edit Edit) (Document, error) {
	if edit == nil {
		return Document{}, bad("missing edit")
	}
	b, e := d.Bytes()
	if e != nil {
		return Document{}, e
	}
	h := sha256.Sum256(b)
	if hex.EncodeToString(h[:]) != expected {
		return Document{}, bad("stale document digest")
	}
	n, e := Parse(b)
	if e != nil {
		return Document{}, e
	}
	if e = edit(&n); e != nil {
		return Document{}, e
	}
	b, e = n.Bytes()
	if e != nil {
		return Document{}, e
	}
	return Parse(b)
}
func findTrack(d *Document, id string) (int, error) {
	for i, t := range d.Tracks {
		if t.ID == id {
			return i, nil
		}
	}
	return -1, bad("unknown track")
}
func findClip(d *Document, id string) (int, int, error) {
	for i, t := range d.Tracks {
		for j, c := range t.Clips {
			if c.ID == id {
				return i, j, nil
			}
		}
	}
	return -1, -1, bad("unknown clip")
}
func editableClip(d *Document, id string) (int, int, error) {
	i, j, e := findClip(d, id)
	if e != nil {
		return i, j, e
	}
	if d.Tracks[i].Locked {
		return -1, -1, bad("track locked")
	}
	if d.Tracks[i].Clips[j].LinkGroup != "" {
		return -1, -1, bad("linked edits need explicit group operations")
	}
	return i, j, nil
}
func sortClips(t *Track) {
	sort.SliceStable(t.Clips, func(i, j int) bool { return t.Clips[i].At.Cmp(t.Clips[j].At) < 0 })
}
func SetDuration(duration Time) Edit {
	return func(d *Document) error { d.Duration = duration; return nil }
}
func SetOutput(output Output) Edit { return func(d *Document) error { d.Output = output; return nil } }
func AddSource(source Source) Edit {
	source.Still = cloneStill(source.Still)
	return func(d *Document) error { d.Sources = append(d.Sources, source); return nil }
}
func AddTrack(id, kind, name string) Edit {
	return func(d *Document) error {
		d.Tracks = append(d.Tracks, Track{ID: id, Kind: kind, Name: name, Enabled: true, Clips: []Clip{}})
		return nil
	}
}
func TrackEnabled(id string, enabled bool) Edit {
	return func(d *Document) error {
		i, e := findTrack(d, id)
		if e != nil {
			return e
		}
		if d.Tracks[i].Locked {
			return bad("track locked")
		}
		d.Tracks[i].Enabled = enabled
		return nil
	}
}
func TrackLocked(id string, locked bool) Edit {
	return func(d *Document) error {
		i, e := findTrack(d, id)
		if e != nil {
			return e
		}
		d.Tracks[i].Locked = locked
		return nil
	}
}
func RenameTrack(id, name string) Edit {
	return func(d *Document) error {
		i, e := findTrack(d, id)
		if e != nil {
			return e
		}
		if d.Tracks[i].Locked {
			return bad("track locked")
		}
		d.Tracks[i].Name = name
		return nil
	}
}
func InsertClip(trackID string, c Clip) Edit {
	c.Ramp = cloneRamp(c.Ramp)
	if c.Video != nil {
		n := c.Video.normalized()
		c.Video = &n
	}
	return func(d *Document) error {
		i, e := findTrack(d, trackID)
		if e != nil {
			return e
		}
		if d.Tracks[i].Locked {
			return bad("track locked")
		}
		if c.LinkGroup != "" {
			return bad("linked insertion not implemented")
		}
		if !bounded(c.At) {
			return bad("invalid placement")
		}
		d.Tracks[i].Clips = append(d.Tracks[i].Clips, c)
		sortClips(&d.Tracks[i])
		return nil
	}
}
func RemoveClip(id string) Edit {
	return func(d *Document) error {
		i, j, e := editableClip(d, id)
		if e != nil {
			return e
		}
		t := &d.Tracks[i]
		t.Clips = append(t.Clips[:j], t.Clips[j+1:]...)
		return nil
	}
}
func MoveClip(id, trackID string, at Time) Edit {
	return func(d *Document) error {
		i, j, e := editableClip(d, id)
		if e != nil {
			return e
		}
		k, e := findTrack(d, trackID)
		if e != nil {
			return e
		}
		if d.Tracks[k].Locked || d.Tracks[k].Kind != d.Tracks[i].Kind || !bounded(at) {
			return bad("invalid move or locked track")
		}
		c := d.Tracks[i].Clips[j]
		c.At = at
		d.Tracks[i].Clips = append(d.Tracks[i].Clips[:j], d.Tracks[i].Clips[j+1:]...)
		d.Tracks[k].Clips = append(d.Tracks[k].Clips, c)
		sortClips(&d.Tracks[k])
		return nil
	}
}
func TrimClip(id string, start, end Time) Edit {
	return func(d *Document) error {
		i, j, e := editableClip(d, id)
		if e != nil {
			return e
		}
		c := &d.Tracks[i].Clips[j]
		if c.Ramp != nil {
			return bad("clear speed ramp before trimming its source selection")
		}
		c.Start = start
		c.End = end
		return nil
	}
}
func SetSpeed(id string, speed Time) Edit {
	return func(d *Document) error {
		i, j, e := editableClip(d, id)
		if e != nil {
			return e
		}
		if d.Tracks[i].Clips[j].Ramp != nil {
			return bad("clear speed ramp before setting constant playback speed")
		}
		d.Tracks[i].Clips[j].Speed = speed
		return nil
	}
}
func SetClipEnabled(id string, enabled bool) Edit {
	return func(d *Document) error {
		i, j, e := editableClip(d, id)
		if e != nil {
			return e
		}
		d.Tracks[i].Clips[j].Enabled = enabled
		return nil
	}
}
func SplitClip(id, newID string, at Time) Edit {
	return func(d *Document) error {
		i, j, e := editableClip(d, id)
		if e != nil {
			return e
		}
		c := d.Tracks[i].Clips[j]
		if c.Ramp != nil {
			return bad("clear speed ramp before splitting its source curve")
		}
		if c.Video != nil && c.Video.Motion != nil {
			return bad("split with clip-relative motion requires removing or rebasing its keys first")
		}
		if c.Audio != nil && (c.Audio.FadeIn != zero || c.Audio.FadeOut != zero || c.Audio.Spatial != nil) {
			return bad("split with clip-relative fades or spatial automation is not qualified; remove effects first")
		}
		end, e := c.destEnd()
		if e != nil || !bounded(at) || at.Cmp(c.At) <= 0 || at.Cmp(end) >= 0 {
			return bad("split outside clip")
		}
		offset := new(big.Rat).Sub(at.Rat(), c.At.Rat())
		offset.Mul(offset, c.Speed.Rat())
		offset.Add(offset, c.Start.Rat())
		split, e := rational(offset)
		if e != nil {
			return e
		}
		left, right := c, c
		left.End = split
		right.Start = split
		right.At = at
		right.ID = newID
		t := &d.Tracks[i]
		t.Clips[j] = left
		t.Clips = append(t.Clips, Clip{})
		copy(t.Clips[j+2:], t.Clips[j+1:])
		t.Clips[j+1] = right
		return nil
	}
}
