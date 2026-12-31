package project

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"hash/crc32"
	"io"
	"os"
	"sort"
)

// Summary is released only after every declared byte has verified.
type Summary struct {
	ProjectID     string `json:"projectId"`
	RevisionID    string `json:"revisionId"`
	Title         string `json:"title"`
	LogicalSHA256 string `json:"logicalSha256"`
	Documents     int    `json:"documents"`
	Assets        int    `json:"assets"`
	Missing       int    `json:"missing"`
	EmbeddedMedia int    `json:"embeddedMedia"`
	PackageBytes  int64  `json:"packageBytes"`
}

// Catalog exposes inert metadata, not maps to a local file system or launch actions.
type Catalog struct {
	Summary
	Manifest []byte `json:"-"`
}
type aware struct {
	context.Context
	r io.Reader
}

func (a aware) Read(b []byte) (int, error) {
	if e := a.Err(); e != nil {
		return 0, e
	}
	return a.r.Read(b)
}
func readJSON(c context.Context, a *archive, m member, max int64) ([]byte, error) {
	if m.size > max {
		return nil, fail("JSON member limit")
	}
	b := make([]byte, int(m.size))
	_, e := io.ReadFull(aware{c, io.NewSectionReader(a.r, m.start, m.size)}, b)
	if e != nil {
		return nil, e
	}
	if crc32.ChecksumIEEE(b) != m.crc {
		return nil, fail("CRC mismatch")
	}
	return b, nil
}

// Verify accepts a stable seekable snapshot. Once external files change it must be
// called again. It opens no files and takes no action based on member contents.
func Verify(c context.Context, r io.ReaderAt, n int64) (Catalog, error) {
	return verify(c, r, n, nil)
}
func verify(c context.Context, r io.ReaderAt, n int64, retain *Snapshot) (Catalog, error) {
	var out Catalog
	if e := c.Err(); e != nil {
		return out, e
	}
	a, e := container(c, r, n)
	if e != nil {
		return out, e
	}
	m, ok := a.by["project.json"]
	if !ok {
		return out, fail("missing project.json")
	}
	b, e := readJSON(c, a, m, MaxManifest)
	if e != nil {
		return out, e
	}
	man, e := parseManifest(b)
	if e != nil {
		return out, e
	}
	if len(a.by) != len(man.members)+1 {
		return out, fail("missing or unlisted members")
	}
	buf := make([]byte, 64<<10)
	for nm, x := range man.members {
		if e := c.Err(); e != nil {
			return out, e
		}
		ent, ok := a.by[nm]
		if !ok || ent.size != x.Bytes {
			return out, fail("member absent or size mismatch")
		}
		if x.Document {
			v, e := readJSON(c, a, ent, MaxDocument)
			if e != nil {
				return out, e
			}
			if digest(v) != x.Digest {
				return out, fail("document digest mismatch")
			}
			if _, e := decode(v, MaxDocument); e != nil {
				return out, e
			}
		} else {
			h := sha256.New()
			crc := crc32.NewIEEE()
			nr, e := io.CopyBuffer(io.MultiWriter(h, crc), aware{c, io.NewSectionReader(r, ent.start, ent.size)}, buf)
			if e != nil {
				return out, e
			}
			if nr != ent.size || crc.Sum32() != ent.crc || hex.EncodeToString(h.Sum(nil)) != x.Digest {
				return out, fail("media length or integrity mismatch")
			}
		}
	}
	if e := c.Err(); e != nil {
		return out, e
	}
	out.Summary = Summary{s(man.m, "projectId"), s(man.m, "revisionId"), s(man.m, "title"), man.logical, man.docs, man.assets, man.missing, len(man.members) - man.docs, n}
	out.Manifest = man.data
	if retain != nil {
		retain.initialize(a, man, out)
	}
	return out, nil
}

// Source opens explicitly supplied byte streams for a generated logical resource.
// Missing assets are never requested; multiple references to one digest share a stream.
type Source func(context.Context, Resource) (io.ReadCloser, error)

func fullWrite(w io.Writer, b []byte) error {
	n, e := w.Write(b)
	if e == nil && n != len(b) {
		e = io.ErrShortWrite
	}
	return e
}
func local(m member) []byte {
	b := make([]byte, 30)
	p32(b, 0, 0x04034b50)
	p16(b, 4, 20)
	p16(b, 12, 33)
	p32(b, 14, m.crc)
	p32(b, 18, uint32(m.size))
	p32(b, 22, uint32(m.size))
	p16(b, 26, uint16(len(m.name)))
	return append(b, []byte(m.name)...)
}
func cent(m member) []byte {
	b := make([]byte, 46)
	p32(b, 0, 0x02014b50)
	p16(b, 4, 20)
	p16(b, 6, 20)
	p16(b, 14, 33)
	p32(b, 16, m.crc)
	p32(b, 20, uint32(m.size))
	p32(b, 24, uint32(m.size))
	p16(b, 28, uint16(len(m.name)))
	p32(b, 42, uint32(m.offset))
	return append(b, []byte(m.name)...)
}
func zipEnd(off, size int64, n int) []byte {
	z := make([]byte, 56)
	p32(z, 0, 0x06064b50)
	p64(z, 4, 44)
	p16(z, 12, 45)
	p16(z, 14, 45)
	p64(z, 24, uint64(n))
	p64(z, 32, uint64(n))
	p64(z, 40, uint64(size))
	p64(z, 48, uint64(off))
	loc := make([]byte, 20)
	p32(loc, 0, 0x07064b50)
	p64(loc, 8, uint64(off+size))
	p32(loc, 16, 1)
	end := make([]byte, 22)
	p32(end, 0, 0x06054b50)
	p16(end, 8, max16)
	p16(end, 10, max16)
	p32(end, 12, max32)
	p32(end, 16, max32)
	return append(append(z, loc...), end...)
}
func create(c context.Context, f *os.File, p *parsed, source Source) (int64, error) {
	by := map[string]Resource{"project.json": {Member: "project.json", Bytes: int64(len(p.data)), Digest: digest(p.data)}}
	for nm, x := range p.members {
		by[nm] = x
	}
	names := make([]string, 0, len(by))
	budget := int64(98)
	for nm, x := range by {
		names = append(names, nm)
		budget += x.Bytes + 76 + 2*int64(len(nm))
	}
	if budget > MaxPackage {
		return 0, fail("complete package exceeds size limit")
	}
	sort.Strings(names)
	es := make([]member, 0, len(names))
	pos := int64(0)
	buf := make([]byte, 64<<10)
	for _, nm := range names {
		if e := c.Err(); e != nil {
			return 0, e
		}
		x := by[nm]
		m := member{name: nm, size: x.Bytes, offset: pos}
		header := local(m)
		if e := fullWrite(f, header); e != nil {
			return 0, e
		}
		var rd io.ReadCloser
		var e error
		if nm == "project.json" {
			rd = io.NopCloser(bytes.NewReader(p.data))
		} else {
			if source == nil {
				return 0, fail("explicit source required")
			}
			rd, e = source(c, x)
			if e != nil {
				return 0, e
			}
			if rd == nil {
				return 0, fail("source returned no stream")
			}
		}
		h := sha256.New()
		crc := crc32.NewIEEE()
		var doc bytes.Buffer
		var sink io.Writer = io.MultiWriter(f, h, crc)
		if x.Document {
			sink = io.MultiWriter(sink, &doc)
		}
		nr, e := io.CopyBuffer(sink, io.LimitReader(aware{c, rd}, x.Bytes+1), buf)
		ce := rd.Close()
		if e != nil {
			return 0, e
		}
		if ce != nil {
			return 0, ce
		}
		if nr != x.Bytes || hex.EncodeToString(h.Sum(nil)) != x.Digest {
			return 0, fail("source length or hash mismatch")
		}
		if x.Document {
			if _, e := decode(doc.Bytes(), MaxDocument); e != nil {
				return 0, e
			}
		}
		m.crc = crc.Sum32()
		var v [4]byte
		le.PutUint32(v[:], m.crc)
		if _, e = f.WriteAt(v[:], pos+14); e != nil {
			return 0, e
		}
		es = append(es, m)
		pos += int64(len(header)) + nr
	}
	co := pos
	for _, m := range es {
		h := cent(m)
		if e := fullWrite(f, h); e != nil {
			return 0, e
		}
		pos += int64(len(h))
	}
	end := zipEnd(co, pos-co, len(es))
	if e := fullWrite(f, end); e != nil {
		return 0, e
	}
	return pos + int64(len(end)), nil
}
