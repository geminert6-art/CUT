package project

import (
	"bytes"
	"context"
	"encoding/binary"
	"io"
	"regexp"
	"sort"
)

var le = binary.LittleEndian

func u16(b []byte, i int) uint16    { return le.Uint16(b[i:]) }
func u32(b []byte, i int) uint32    { return le.Uint32(b[i:]) }
func u64(b []byte, i int) uint64    { return le.Uint64(b[i:]) }
func p16(b []byte, i int, n uint16) { le.PutUint16(b[i:], n) }
func p32(b []byte, i int, n uint32) { le.PutUint32(b[i:], n) }
func p64(b []byte, i int, n uint64) { le.PutUint64(b[i:], n) }

type member struct {
	name                string
	offset, start, size int64
	crc                 uint32
	tm, date, flag      uint16
}
type archive struct {
	r  io.ReaderAt
	by map[string]member
}

func fixed(r io.ReaderAt, off int64, n int, end int64) ([]byte, error) {
	if off < 0 || int64(n) > end-off || n < 0 || n > 256 {
		return nil, fail("invalid archive boundary")
	}
	b := make([]byte, n)
	if n == 0 {
		return b, nil
	}
	if _, e := r.ReadAt(b, off); e != nil {
		return nil, fail("truncated archive")
	}
	return b, nil
}

const max32 = 0xffffffff
const max16 = 0xffff

func sizes(raw []uint32, extra []byte) ([]int64, error) {
	need := 0
	for _, v := range raw {
		if v == max32 {
			need++
		}
	}
	if need == 0 {
		if len(extra) != 0 {
			return nil, fail("unexpected ZIP extra")
		}
	} else if len(extra) != 4+need*8 || u16(extra, 0) != 1 || int(u16(extra, 2)) != need*8 {
		return nil, fail("invalid ZIP64 extra")
	} else {
		extra = extra[4:]
	}
	out := make([]int64, 0, len(raw))
	for _, v := range raw {
		x := uint64(v)
		if v == max32 {
			x = u64(extra, 0)
			extra = extra[8:]
		}
		if x > uint64(MaxPackage) {
			return nil, fail("ZIP size or offset exceeds profile")
		}
		out = append(out, int64(x))
	}
	return out, nil
}

var docName = regexp.MustCompile(`^docs/([a-f0-9-]{36})\.json$`)
var medName = regexp.MustCompile(`^media/([a-f0-9]{2})/([a-f0-9]{64})$`)

func nameOK(s string) bool {
	if s == "project.json" {
		return true
	}
	if a := docName.FindStringSubmatch(s); a != nil {
		return uuid.MatchString(a[1])
	}
	if a := medName.FindStringSubmatch(s); a != nil {
		return a[1] == a[2][:2]
	}
	return false
}
func container(c context.Context, r io.ReaderAt, size int64) (*archive, error) {
	if size < 22 || size > MaxPackage {
		return nil, fail("package size")
	}
	end, e := fixed(r, size-22, 22, size)
	if e != nil {
		return nil, e
	}
	if u32(end, 0) != 0x06054b50 || u16(end, 4) != 0 || u16(end, 6) != 0 || u16(end, 20) != 0 {
		return nil, fail("invalid ZIP end record")
	}
	n1, n2 := uint64(u16(end, 8)), uint64(u16(end, 10))
	cs, co := uint64(u32(end, 12)), uint64(u32(end, 16))
	tail := size - 22
	if n1 == max16 || n2 == max16 || cs == max32 || co == max32 {
		loc, e := fixed(r, tail-20, 20, tail)
		if e != nil {
			return nil, e
		}
		if u32(loc, 0) != 0x07064b50 || u32(loc, 4) != 0 || u32(loc, 16) != 1 || u64(loc, 8) > uint64(size) {
			return nil, fail("ZIP64 locator")
		}
		zo := int64(u64(loc, 8))
		if zo+56 != tail-20 {
			return nil, fail("ZIP64 end boundary")
		}
		z, e := fixed(r, zo, 56, tail-20)
		if e != nil {
			return nil, e
		}
		if u32(z, 0) != 0x06064b50 || u64(z, 4) != 44 || u16(z, 14) > 45 || u32(z, 16) != 0 || u32(z, 20) != 0 {
			return nil, fail("ZIP64 end record")
		}
		vals := []uint64{n1, n2, cs, co}
		for i, ix := range []int{24, 32, 40, 48} {
			x := u64(z, ix)
			sent := uint64(max32)
			if i < 2 {
				sent = max16
			}
			if vals[i] != sent && vals[i] != x {
				return nil, fail("conflicting ZIP end records")
			}
			vals[i] = x
		}
		n1, n2, cs, co = vals[0], vals[1], vals[2], vals[3]
		tail = zo
	}
	if n1 != n2 || n1 < 1 || n1 > MaxMembers || co > uint64(tail) || cs != uint64(tail)-co || cs > n1*(46+73+28) {
		return nil, fail("central directory bounds")
	}
	a := &archive{r: r, by: map[string]member{}}
	ordered := make([]member, 0, n1)
	p := int64(co)
	for i := uint64(0); i < n1; i++ {
		if err := c.Err(); err != nil {
			return nil, err
		}
		b, e := fixed(r, p, 46, tail)
		if e != nil {
			return nil, e
		}
		host := b[5]
		flags := u16(b, 8)
		attrs := u32(b, 38)
		mode := attrs >> 16
		if u32(b, 0) != 0x02014b50 || (host != 0 && host != 3 && host != 10 && host != 19) || u16(b, 6) > 45 || (flags != 0 && flags != 0x800) || u16(b, 10) != 0 || u16(b, 32) != 0 || u16(b, 34) != 0 || u16(b, 36) != 0 || attrs&0xffff&^uint32(0x20) != 0 || mode&^uint32(0100777) != 0 || ((host == 0 || host == 10) && mode != 0) {
			return nil, fail("unsupported ZIP entry metadata")
		}
		nl, el := int(u16(b, 28)), int(u16(b, 30))
		if nl < 1 || nl > 73 || el > 28 {
			return nil, fail("entry header limits")
		}
		name, e := fixed(r, p+46, nl, tail)
		if e != nil {
			return nil, e
		}
		extra, e := fixed(r, p+46+int64(nl), el, tail)
		if e != nil {
			return nil, e
		}
		sz, e := sizes([]uint32{u32(b, 24), u32(b, 20), u32(b, 42)}, extra)
		if e != nil {
			return nil, e
		}
		if sz[0] != sz[1] {
			return nil, fail("STORE size mismatch")
		}
		nm := string(name)
		if !nameOK(nm) {
			return nil, fail("noncanonical member name")
		}
		if _, ok := a.by[nm]; ok {
			return nil, fail("duplicate ZIP member")
		}
		ent := member{nm, sz[2], 0, sz[0], u32(b, 16), u16(b, 12), u16(b, 14), flags}
		a.by[nm] = ent
		ordered = append(ordered, ent)
		p += 46 + int64(nl+el)
	}
	if p != tail {
		return nil, fail("unclaimed directory bytes")
	}
	sort.Slice(ordered, func(i, j int) bool { return ordered[i].offset < ordered[j].offset })
	p = 0
	for _, m := range ordered {
		if err := c.Err(); err != nil {
			return nil, err
		}
		if m.offset != p {
			return nil, fail("overlap or unclaimed bytes")
		}
		b, e := fixed(r, p, 30, int64(co))
		if e != nil {
			return nil, e
		}
		if u32(b, 0) != 0x04034b50 || u16(b, 4) > 45 || u16(b, 6) != m.flag || u16(b, 8) != 0 || u16(b, 10) != m.tm || u16(b, 12) != m.date || u32(b, 14) != m.crc || int(u16(b, 26)) != len(m.name) || u16(b, 28) > 20 {
			return nil, fail("local header mismatch")
		}
		name, e := fixed(r, p+30, len(m.name), int64(co))
		if e != nil || !bytes.Equal(name, []byte(m.name)) {
			return nil, fail("local name mismatch")
		}
		el := int(u16(b, 28))
		extra, e := fixed(r, p+30+int64(len(name)), el, int64(co))
		if e != nil {
			return nil, e
		}
		sz, e := sizes([]uint32{u32(b, 22), u32(b, 18)}, extra)
		if e != nil || sz[0] != m.size || sz[1] != m.size {
			return nil, fail("local sizes mismatch")
		}
		m.start = p + 30 + int64(len(name)+el)
		if m.size > int64(co)-m.start {
			return nil, fail("member data bounds")
		}
		p = m.start + m.size
		a.by[m.name] = m
	}
	if p != int64(co) {
		return nil, fail("unclaimed archive bytes")
	}
	return a, nil
}
