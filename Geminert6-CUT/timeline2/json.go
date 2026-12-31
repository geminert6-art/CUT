package timeline2

import (
	"bytes"
	"encoding/json"
	"io"
	"strconv"
	"unicode/utf8"
)

func scalarEscapes(b []byte) bool {
	in := false
	for i := 0; i < len(b); i++ {
		if !in {
			if b[i] == '"' {
				in = true
			}
			continue
		}
		if b[i] == '"' {
			in = false
			continue
		}
		if b[i] != '\\' {
			continue
		}
		i++
		if i >= len(b) {
			return false
		}
		if b[i] != 'u' {
			continue
		}
		if i+4 >= len(b) {
			return false
		}
		u, e := strconv.ParseUint(string(b[i+1:i+5]), 16, 16)
		if e != nil {
			return false
		}
		i += 4
		if u >= 0xd800 && u <= 0xdbff {
			if i+6 >= len(b) || b[i+1] != '\\' || b[i+2] != 'u' {
				return false
			}
			v, e := strconv.ParseUint(string(b[i+3:i+7]), 16, 16)
			if e != nil || v < 0xdc00 || v > 0xdfff {
				return false
			}
			i += 6
		} else if u >= 0xdc00 && u <= 0xdfff {
			return false
		}
	}
	return !in
}
func parseObject(b []byte) (map[string]any, error) { return parseObjectLimits(b, MaxDocument, 160000) }
func parseObjectLimits(b []byte, maxBytes, maxValues int) (map[string]any, error) {
	if len(b) > maxBytes || !utf8.Valid(b) || !scalarEscapes(b) {
		return nil, bad("document size or UTF-8 scalar")
	}
	d := json.NewDecoder(bytes.NewReader(b))
	d.UseNumber()
	count := 0
	var node func(int) (any, error)
	node = func(depth int) (any, error) {
		count++
		if depth > 32 || count > maxValues {
			return nil, bad("JSON complexity")
		}
		t, e := d.Token()
		if e != nil {
			return nil, e
		}
		switch x := t.(type) {
		case json.Delim:
			if x == '{' {
				o := map[string]any{}
				for d.More() {
					k, e := d.Token()
					if e != nil {
						return nil, e
					}
					key, ok := k.(string)
					if !ok || len(key) > 256 {
						return nil, bad("invalid JSON key")
					}
					if _, ok := o[key]; ok {
						return nil, bad("duplicate JSON key")
					}
					o[key], e = node(depth + 1)
					if e != nil {
						return nil, e
					}
				}
				z, e := d.Token()
				if e != nil || z != json.Delim('}') {
					return nil, bad("object end")
				}
				return o, nil
			}
			if x == '[' {
				a := []any{}
				for d.More() {
					v, e := node(depth + 1)
					if e != nil {
						return nil, e
					}
					a = append(a, v)
				}
				z, e := d.Token()
				if e != nil || z != json.Delim(']') {
					return nil, bad("array end")
				}
				return a, nil
			}
			return nil, bad("unexpected delimiter")
		case json.Number:
			n, e := x.Int64()
			if e != nil || n > maxSafe || n < -maxSafe || strconv.FormatInt(n, 10) != x.String() {
				return nil, bad("expected exact integer")
			}
			return n, nil
		case string:
			if len(x) > 1<<20 {
				return nil, bad("string bound")
			}
			return x, nil
		case bool, nil:
			return x, nil
		default:
			return nil, bad("invalid JSON value")
		}
	}
	v, e := node(0)
	if e != nil {
		return nil, e
	}
	if _, e := d.Token(); e != io.EOF {
		return nil, bad("trailing JSON")
	}
	o, ok := v.(map[string]any)
	if !ok {
		return nil, bad("root object required")
	}
	return o, nil
}
func canonical(v any) ([]byte, error) {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if e := enc.Encode(v); e != nil {
		return nil, e
	}
	return bytes.TrimSuffix(b.Bytes(), []byte{'\n'}), nil
}
func (d Document) Bytes() ([]byte, error) {
	if e := d.Validate(); e != nil {
		return nil, e
	}
	raw, e := json.Marshal(d)
	if e != nil {
		return nil, e
	}
	o, e := parseObject(raw)
	if e != nil {
		return nil, e
	}
	return canonical(o)
}
func Parse(b []byte) (Document, error) {
	var d Document
	o, e := parseObject(b)
	if e != nil {
		return d, e
	}
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	if e = dec.Decode(&d); e != nil {
		return Document{}, e
	}
	out, e := d.Bytes()
	if e != nil {
		return Document{}, e
	}
	raw, e := canonical(o)
	if e != nil || !bytes.Equal(out, raw) {
		return Document{}, bad("missing, noncanonical or unrecognized document members")
	}
	return d, nil
}
