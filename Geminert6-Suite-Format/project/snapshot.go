package project

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"hash/crc32"
	"io"
)

var ErrMissing = errors.New("g6project: requested original is declared missing")

// Snapshot is an already verified, stable reader owned by its caller. Sharing the
// handle across callers does not grant any filesystem or application permissions.
type Snapshot struct {
	a        *archive
	catalog  Catalog
	selected map[string]Resource
}

func (snap *Snapshot) initialize(a *archive, p *parsed, out Catalog) {
	snap.a = a
	snap.catalog = out
	snap.selected = make(map[string]Resource, p.docs+p.assets)
	for _, x := range p.members {
		if x.Document {
			snap.selected[x.ID] = x
		}
	}
	for _, v := range p.m["assets"].([]any) {
		m := v.(map[string]any)
		id, h := s(m, "id"), s(m, "sha256")
		nm := ""
		if s(m, "storage") == "embedded" {
			nm = mediaName(h)
		}
		snap.selected[id] = Resource{id, nm, h, m["bytes"].(int64), false}
	}
}

// Open verifies all contents before returning a snapshot. r must stay open and
// stable for the entire lifetime of the handle. It is never closed by this package.
func Open(c context.Context, r io.ReaderAt, n int64) (*Snapshot, error) {
	s := new(Snapshot)
	_, e := verify(c, r, n, s)
	if e != nil {
		return nil, e
	}
	return s, nil
}
func (s *Snapshot) Catalog() Catalog {
	v := s.catalog
	v.Manifest = append([]byte(nil), v.Manifest...)
	return v
}

// CopyResource streams exactly one explicitly selected document or asset by its ID.
// A missing declaration returns ErrMissing without touching w. Do NOT commit a
// caller-owned sink until nil is returned: a stale source or interrupted read can
// leave unverified partial output in that sink. This method never opens a path.
func (s *Snapshot) CopyResource(c context.Context, id string, w io.Writer) error {
	if e := c.Err(); e != nil {
		return e
	}
	if w == nil {
		return fail("explicit destination stream required")
	}
	x, ok := s.selected[id]
	if !ok {
		return fail("unknown resource ID")
	}
	if x.Member == "" {
		return ErrMissing
	}
	m := s.a.by[x.Member]
	h := sha256.New()
	crc := crc32.NewIEEE()
	out := io.MultiWriter(w, h, crc)
	n, e := io.CopyBuffer(out, aware{c, io.NewSectionReader(s.a.r, m.start, m.size)}, make([]byte, 64<<10))
	if e != nil {
		return e
	}
	if n != x.Bytes || crc.Sum32() != m.crc || hex.EncodeToString(h.Sum(nil)) != x.Digest {
		return fail("selected resource changed or corrupted")
	}
	return c.Err()
}
