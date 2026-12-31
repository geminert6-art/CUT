// Package project verifies and creates bounded g6.project v1 containers.
// It never follows paths from a manifest or extracts archive members.
package project

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"strconv"
	"unicode/utf8"
)

const MaxManifest = 1 << 20
const MaxDocument = 8 << 20
const MaxPackage int64 = 1 << 30
const MaxMembers = 10000
const maxNodes = 120000
const maxDepth = 32
const maxString = 1 << 20
const maxInt = int64(9007199254740991)

func fail(s string) error { return fmt.Errorf("g6project: %s", s) }

// encoding/json deliberately repairs invalid surrogate escapes. Do not change source
// names, digests or metadata silently; require real Unicode scalar values instead.
func validEscapes(b []byte) bool {
	if !utf8.Valid(b) {
		return false
	}
	in := false
	for i := 0; i < len(b); i++ {
		if b[i] == '"' {
			in = !in
			continue
		}
		if !in || b[i] != '\\' {
			continue
		}
		i++
		if i >= len(b) {
			return false
		}
		if b[i] != 'u' {
			continue
		}
		if i+5 > len(b) {
			return false
		}
		v, e := strconv.ParseUint(string(b[i+1:i+5]), 16, 16)
		if e != nil {
			return false
		}
		i += 4
		if v >= 0xd800 && v <= 0xdbff {
			if i+7 > len(b) || b[i+1] != '\\' || b[i+2] != 'u' {
				return false
			}
			w, e := strconv.ParseUint(string(b[i+3:i+7]), 16, 16)
			if e != nil || w < 0xdc00 || w > 0xdfff {
				return false
			}
			i += 6
		} else if v >= 0xdc00 && v <= 0xdfff {
			return false
		}
	}
	return !in
}

func decode(b []byte, limit int) (map[string]any, error) {
	if len(b) > limit || !validEscapes(b) {
		return nil, fail("JSON size or Unicode")
	}
	d := json.NewDecoder(bytes.NewReader(b))
	d.UseNumber()
	n := 0
	var parse func(int) (any, error)
	parse = func(depth int) (any, error) {
		if depth > maxDepth || n >= maxNodes {
			return nil, fail("JSON complexity")
		}
		n++
		t, e := d.Token()
		if e != nil {
			return nil, fail("invalid JSON token")
		}
		switch v := t.(type) {
		case json.Delim:
			switch v {
			case '{':
				o := map[string]any{}
				for d.More() {
					k, e := d.Token()
					if e != nil {
						return nil, fail("invalid key")
					}
					s, ok := k.(string)
					if !ok || len(s) > 256 {
						return nil, fail("invalid key")
					}
					if _, has := o[s]; has {
						return nil, fail("duplicate JSON key")
					}
					o[s], e = parse(depth + 1)
					if e != nil {
						return nil, e
					}
				}
				end, e := d.Token()
				if e != nil || end != json.Delim('}') {
					return nil, fail("invalid object ending")
				}
				return o, nil
			case '[':
				a := []any{}
				for d.More() {
					x, e := parse(depth + 1)
					if e != nil {
						return nil, e
					}
					a = append(a, x)
				}
				end, e := d.Token()
				if e != nil || end != json.Delim(']') {
					return nil, fail("invalid array ending")
				}
				return a, nil
			}
			return nil, fail("invalid delimiter")
		case json.Number:
			x, e := v.Int64()
			if e != nil || x < -maxInt || x > maxInt || strconv.FormatInt(x, 10) != v.String() {
				return nil, fail("invalid exact integer")
			}
			return x, nil
		case string:
			if len(v) > maxString {
				return nil, fail("JSON string limit")
			}
			return v, nil
		case bool, nil:
			return t, nil
		}
		return nil, fail("JSON type")
	}
	x, e := parse(0)
	if e != nil {
		return nil, e
	}
	if _, e = d.Token(); e != io.EOF {
		return nil, fail("trailing JSON")
	}
	m, ok := x.(map[string]any)
	if !ok {
		return nil, fail("JSON object required")
	}
	return m, nil
}

func canonical(v any) []byte {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if e := enc.Encode(v); e != nil {
		panic("invalid internal canonical value")
	}
	return bytes.TrimSuffix(b.Bytes(), []byte{'\n'})
}
