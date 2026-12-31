package timeline

import (
	"crypto/rand"
	"fmt"
)

func NewID() (string, error) {
	var b [16]byte
	if _, e := rand.Read(b[:]); e != nil {
		return "", e
	}
	b[6] = (b[6] & 15) | 64
	b[8] = (b[8] & 63) | 128
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16]), nil
}
func (d Document) index(id string) (int, error) {
	for i, c := range d.Clips {
		if c.ID == id {
			return i, nil
		}
	}
	return -1, bad("unknown clip")
}

// Each edit is transactional, including edits made without a Journal. Never
// mutate this copy's backing arrays or pointers before validation.
func (d *Document) change(f func(*Document) error) error {
	n, e := d.clone()
	if e != nil {
		return e
	}
	if e = f(&n); e != nil {
		return e
	}
	if _, e = n.Bytes(); e != nil {
		return e
	}
	*d = n
	return nil
}
func (d *Document) Trim(id string, start, end Time) error {
	return d.change(func(n *Document) error {
		i, e := n.index(id)
		if e != nil {
			return e
		}
		n.Clips[i].Start = start
		n.Clips[i].End = end
		return nil
	})
}
func (d *Document) Split(id string, at Time, newID string) error {
	return d.change(func(n *Document) error {
		i, e := n.index(id)
		if e != nil {
			return e
		}
		c := n.Clips[i]
		if !at.Valid() || at.Cmp(c.Start) <= 0 || at.Cmp(c.End) >= 0 {
			return bad("split not strictly inside clip")
		}
		n.Clips[i].End = at
		c.Start = at
		c.ID = newID
		n.Clips = append(n.Clips, Clip{})
		copy(n.Clips[i+2:], n.Clips[i+1:])
		n.Clips[i+1] = c
		return nil
	})
}
func (d *Document) Reorder(id string, newIndex int) error {
	return d.change(func(n *Document) error {
		i, e := n.index(id)
		if e != nil {
			return e
		}
		if newIndex < 0 || newIndex >= len(n.Clips) {
			return bad("invalid destination index")
		}
		c := n.Clips[i]
		if newIndex < i {
			copy(n.Clips[newIndex+1:i+1], n.Clips[newIndex:i])
		} else if newIndex > i {
			copy(n.Clips[i:newIndex], n.Clips[i+1:newIndex+1])
		}
		n.Clips[newIndex] = c
		return nil
	})
}
func (d *Document) Audio(id string, muted bool, gain int) error {
	return d.change(func(n *Document) error {
		i, e := n.index(id)
		if e != nil {
			return e
		}
		n.Clips[i].Muted = muted
		n.Clips[i].GainMilliDB = gain
		return nil
	})
}
func (d *Document) SetVoiceover(v *Voiceover) error {
	return d.change(func(n *Document) error {
		if v == nil {
			n.Voiceover = nil
		} else {
			copy := *v
			n.Voiceover = &copy
		}
		return nil
	})
}
func (d *Document) Append(c Clip) error {
	return d.change(func(n *Document) error { n.Clips = append(n.Clips, c); return nil })
}
func (d *Document) Remove(id string) error {
	return d.change(func(n *Document) error {
		i, e := n.index(id)
		if e != nil {
			return e
		}
		copy(n.Clips[i:], n.Clips[i+1:])
		n.Clips = n.Clips[:len(n.Clips)-1]
		return nil
	})
}
