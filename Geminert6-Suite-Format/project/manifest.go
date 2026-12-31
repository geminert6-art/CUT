package project

import (
	"crypto/sha256"
	"encoding/hex"
	"regexp"
	"sort"
	"strings"
	"unicode"
)

var uuid = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[1-8][0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)
var hash = regexp.MustCompile(`^[a-f0-9]{64}$`)
var mime = regexp.MustCompile(`^[a-z][a-z0-9.+-]{0,31}/[a-z0-9][a-z0-9.+-]{0,63}$`)
var feature = regexp.MustCompile(`^[a-z][a-z0-9-]{0,30}(\.[a-z][a-z0-9-]{0,30}){1,4}$`)

type Resource struct {
	ID, Member, Digest string
	Bytes              int64
	Document           bool
}
type parsed struct {
	m                     map[string]any
	members               map[string]Resource
	docs, assets, missing int
	logical               string
	data                  []byte
}

func fields(m map[string]any, required string, optional ...string) bool {
	ks := strings.Fields(required)
	allowed := map[string]bool{}
	for _, k := range ks {
		allowed[k] = true
		if _, ok := m[k]; !ok {
			return false
		}
	}
	for _, k := range optional {
		allowed[k] = true
	}
	for k := range m {
		if !allowed[k] {
			return false
		}
	}
	return true
}
func s(m map[string]any, k string) string { x, _ := m[k].(string); return x }
func integer(m map[string]any, k string, min, max int64) bool {
	x, ok := m[k].(int64)
	return ok && x >= min && x <= max
}
func label(v string, n int) bool {
	if len(v) == 0 || len(v) > n {
		return false
	}
	for _, r := range v {
		if unicode.IsControl(r) || (r >= 0x202a && r <= 0x202e) || (r >= 0x2066 && r <= 0x2069) {
			return false
		}
	}
	return true
}
func mediaName(h string) string { return "media/" + h[:2] + "/" + h }
func digest(b []byte) string    { x := sha256.Sum256(b); return hex.EncodeToString(x[:]) }
func parseManifest(b []byte) (*parsed, error) {
	m, e := decode(b, MaxManifest)
	if e != nil {
		return nil, e
	}
	if !fields(m, "format major minor projectId revisionId parents title ownerApp documents assets requiredFeatures", "extensions") {
		return nil, fail("manifest fields")
	}
	if s(m, "format") != "g6.project" || !integer(m, "major", 1, 1) || !integer(m, "minor", 0, 65535) {
		return nil, fail("unsupported format or version")
	}
	if s(m, "ownerApp") != "cut" || !label(s(m, "title"), 256) {
		return nil, fail("title or unsupported owner")
	}
	ids := map[string]bool{}
	acceptID := func(id string) bool {
		if !uuid.MatchString(id) || ids[id] {
			return false
		}
		ids[id] = true
		return true
	}
	if !acceptID(s(m, "projectId")) || !acceptID(s(m, "revisionId")) {
		return nil, fail("project or revision ID")
	}
	p := &parsed{m: m, members: map[string]Resource{}}
	parents, ok := m["parents"].([]any)
	if !ok || len(parents) > 2 {
		return nil, fail("parent count")
	}
	for _, v := range parents {
		str, ok := v.(string)
		if !ok || !acceptID(str) {
			return nil, fail("parent ID")
		}
	}
	sort.Slice(parents, func(i, j int) bool { return parents[i].(string) < parents[j].(string) })
	req, ok := m["requiredFeatures"].([]any)
	if !ok || len(req) != 0 {
		return nil, fail("unsupported required features")
	}
	if ext, has := m["extensions"]; has {
		o, ok := ext.(map[string]any)
		if !ok || len(o) > 64 {
			return nil, fail("extensions")
		}
		for k, v := range o {
			if _, ok := v.(bool); !ok || !feature.MatchString(k) {
				return nil, fail("extension shape")
			}
		}
	}
	stores := map[string]string{}
	sizes := map[string]int64{}
	logicalAssets := []any{}
	total := int64(0)
	for _, group := range []string{"documents", "assets"} {
		a, ok := m[group].([]any)
		if !ok || len(a) > 9999 {
			return nil, fail("resource count")
		}
		for _, v := range a {
			o, ok := v.(map[string]any)
			if !ok {
				return nil, fail("descriptor type")
			}
			id, h := s(o, "id"), s(o, "sha256")
			if !acceptID(id) || !hash.MatchString(h) || !integer(o, "bytes", 0, MaxPackage) {
				return nil, fail("resource identifier, digest or size")
			}
			size := o["bytes"].(int64)
			name := ""
			doc := group == "documents"
			if doc {
				if !fields(o, "id kind schemaMajor sha256 bytes") || s(o, "kind") != "cut.timeline" || !integer(o, "schemaMajor", 1, 1) || size < 2 || size > MaxDocument {
					return nil, fail("unsupported or invalid document")
				}
				name = "docs/" + id + ".json"
				p.docs++
			} else {
				if !fields(o, "id label mediaType bytes sha256 storage") || !label(s(o, "label"), 256) || !mime.MatchString(s(o, "mediaType")) {
					return nil, fail("asset fields")
				}
				st := s(o, "storage")
				if st != "missing" && st != "embedded" {
					return nil, fail("asset storage")
				}
				if prev, ok := stores[h]; ok && (prev != st || sizes[h] != size) {
					return nil, fail("inconsistent shared asset")
				}
				stores[h] = st
				sizes[h] = size
				p.assets++
				if st == "missing" {
					p.missing++
					continue
				}
				name = mediaName(h)
			}
			if old, has := p.members[name]; !has {
				total += size
				if total > MaxPackage {
					return nil, fail("declared package budget")
				}
				p.members[name] = Resource{id, name, h, size, doc}
			} else if id < old.ID {
				old.ID = id
				p.members[name] = old
			}
		}
		sort.Slice(a, func(i, j int) bool { return s(a[i].(map[string]any), "id") < s(a[j].(map[string]any), "id") })
		if group == "assets" {
			for _, v := range a {
				o := map[string]any{}
				for k, x := range v.(map[string]any) {
					if k != "storage" {
						o[k] = x
					}
				}
				logicalAssets = append(logicalAssets, o)
			}
		}
	}
	if len(p.members)+1 > MaxMembers {
		return nil, fail("member count")
	}
	p.data = canonical(m)
	if len(p.data) > MaxManifest {
		return nil, fail("canonical manifest too large")
	}
	logical := map[string]any{}
	for k, x := range m {
		logical[k] = x
	}
	logical["assets"] = logicalAssets
	p.logical = digest(canonical(logical))
	return p, nil
}

// PlanSources gives the exact streams an export will request; declarations are
// not verified trust. Paths never come from the manifest. Missing media is omitted.
func PlanSources(b []byte) ([]Resource, error) {
	p, e := parseManifest(b)
	if e != nil {
		return nil, e
	}
	a := make([]Resource, 0, len(p.members))
	for _, v := range p.members {
		a = append(a, v)
	}
	sort.Slice(a, func(i, j int) bool { return a[i].Member < a[j].Member })
	return a, nil
}
