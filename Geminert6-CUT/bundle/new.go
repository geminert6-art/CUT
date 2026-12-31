package bundle

import (
	"bytes"
	"context"
	"encoding/json"
	"io"

	"github.com/geminert6-art/cut/timeline"
	format "github.com/geminert6-art/suite-format/project"
)

// AssetSource is provided by the host's list of explicitly selected originals.
// It must return exactly the bytes described by the corresponding receipt; the
// format writer checks length and digest again. Missing assets are never opened.
type AssetSource func(context.Context, Asset) (io.ReadCloser, error)

// PackNew captures a local journal revision that did not originate in a portable
// envelope. The host persists a stable project title and document UUID with its
// workspace and supplies selected original receipts (not filesystem locators).
// Existing portable destinations are never replaced.
func PackNew(c context.Context, approvedNewPath, title, documentUUID string, head timeline.Snapshot, assets []Asset, source AssetSource) (format.Catalog, error) {
	if e := c.Err(); e != nil {
		return format.Catalog{}, e
	}
	if approvedNewPath == "" {
		return format.Catalog{}, bad("explicit new output required")
	}
	doc, e := timeline.Parse(head.Timeline)
	if e != nil {
		return format.Catalog{}, e
	}
	normalized, e := doc.Bytes()
	if e != nil || sha(normalized) != head.DocumentSHA256 || !bytes.Equal(normalized, head.Timeline) {
		return format.Catalog{}, bad("working document digest differs")
	}
	originals := append([]Asset{}, assets...)
	m := Manifest{Format: "g6.project", Major: 1, Minor: 0, ProjectID: head.ProjectID, RevisionID: head.RevisionID, Parents: append([]string{}, head.Parents...), Title: title, OwnerApp: "cut", Documents: []Descriptor{{documentUUID, "cut.timeline", 1, sha(normalized), int64(len(normalized))}}, Assets: originals, RequiredFeatures: []string{}}
	if e = sourceCatalog(m, doc); e != nil {
		return format.Catalog{}, e
	}
	raw, e := json.Marshal(m)
	if e != nil {
		return format.Catalog{}, e
	}
	by := map[string]Asset{}
	for _, a := range originals {
		by[a.ID] = a
	}
	selected := func(c context.Context, r format.Resource) (io.ReadCloser, error) {
		if e := c.Err(); e != nil {
			return nil, e
		}
		if r.Document {
			if r.ID != documentUUID {
				return nil, bad("unexpected timeline")
			}
			return io.NopCloser(bytes.NewReader(normalized)), nil
		}
		a, ok := by[r.ID]
		if !ok || a.Storage != "embedded" || a.SHA256 != r.Digest || a.Bytes != r.Bytes || source == nil {
			return nil, bad("selected original receipt unavailable")
		}
		return source(c, a)
	}
	return format.WriteNew(c, approvedNewPath, raw, selected)
}
