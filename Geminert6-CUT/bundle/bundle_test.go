package bundle

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/geminert6-art/cut/timeline"
	format "github.com/geminert6-art/suite-format/project"
)

const demo = "../../Geminert6-Suite-Format-Demo/"
const clipA = "00000000-0000-4000-8000-000000000101"
const assetC = "00000000-0000-4000-8000-000000000003"

var ctx = context.Background()

func data(t *testing.T, p string) []byte {
	t.Helper()
	b, e := os.ReadFile(p)
	if e != nil {
		t.Fatal(e)
	}
	return b
}
func manifest(t *testing.T, c format.Catalog) Manifest {
	t.Helper()
	var m Manifest
	if e := json.Unmarshal(c.Manifest, &m); e != nil {
		t.Fatal(e)
	}
	return m
}
func TestRealRoundTrip(t *testing.T) {
	for _, name := range []string{"cut-12s", "cut-12s-missing-c"} {
		t.Run(name, func(t *testing.T) {
			path := demo + name + ".g6project"
			prior, e := Inspect(ctx, path)
			if e != nil {
				t.Fatal(e)
			}
			root := t.TempDir()
			w, e := Import(ctx, path, filepath.Join(root, "edit"))
			if e != nil {
				t.Fatal(e)
			}
			defer w.Close()
			s, e := w.Status(ctx)
			if e != nil {
				t.Fatal(e)
			}
			missing := strings.HasSuffix(name, "missing-c")
			if s.RevisionID != prior.RevisionID || s.ProjectID != prior.ProjectID || s.FullExportBlocked != missing || !s.DecoderQualificationRequired {
				t.Fatal(s)
			}
			unchanged := filepath.Join(root, "same.g6project")
			again, e := w.Pack(ctx, unchanged)
			if e != nil || again.LogicalSHA256 != prior.LogicalSHA256 || !bytes.Equal(data(t, path), data(t, unchanged)) {
				t.Fatal("unchanged roundtrip", e)
			}
			var copied bytes.Buffer
			e = w.CopyOriginal(ctx, assetC, &copied)
			if missing {
				if !errors.Is(e, format.ErrMissing) || copied.Len() != 0 {
					t.Fatal("missing original was read", e)
				}
			} else {
				if e != nil || sha(copied.Bytes()) != manifest(t, prior).Assets[2].SHA256 {
					t.Fatal("receipt bytes differ", e)
				}
			}
			if e = w.Apply(func(d *timeline.Document) error {
				return d.Trim(clipA, timeline.Time{Numerator: 1, Denominator: 1}, timeline.Time{Numerator: 3, Denominator: 1})
			}); e != nil {
				t.Fatal(e)
			}
			out := filepath.Join(root, "updated.g6project")
			edited, e := w.Pack(ctx, out)
			if e != nil {
				t.Fatal(e)
			}
			before, after := manifest(t, prior), manifest(t, edited)
			if edited.LogicalSHA256 == prior.LogicalSHA256 || edited.ProjectID != prior.ProjectID || edited.RevisionID == prior.RevisionID || len(after.Parents) != 1 || after.Parents[0] != before.RevisionID || !equalAssets(before.Assets, after.Assets) {
				t.Fatal("portable revision or original receipts changed incorrectly")
			}
			receiver, e := Import(ctx, out, filepath.Join(root, "receiver"))
			if e != nil {
				t.Fatal(e)
			}
			defer receiver.Close()
			rs, e := receiver.Status(ctx)
			if e != nil || rs.RevisionID != edited.RevisionID || rs.FullExportBlocked != missing || rs.Parents[0] != prior.RevisionID {
				t.Fatal("receiver failed to preserve revision", rs, e)
			}
			j, e := timeline.Open(receiver.JournalDirectory())
			if e != nil {
				t.Fatal(e)
			}
			d, e := j.Document()
			if e != nil || d.Clips[0].Start != (timeline.Time{Numerator: 1, Denominator: 1}) {
				t.Fatal("edited timeline did not reopen", e)
			}
		})
	}
}
func equalAssets(a, b []Asset) bool {
	x, _ := json.Marshal(a)
	y, _ := json.Marshal(b)
	return bytes.Equal(x, y)
}
func TestNoClobberAndCancellation(t *testing.T) {
	root := t.TempDir()
	old := filepath.Join(root, "already")
	if e := os.Mkdir(old, 0700); e != nil {
		t.Fatal(e)
	}
	note := filepath.Join(old, "existing.txt")
	if e := os.WriteFile(note, []byte("existing"), 0600); e != nil {
		t.Fatal(e)
	}
	if _, e := Import(ctx, demo+"cut-12s.g6project", old); e == nil || string(data(t, note)) != "existing" {
		t.Fatal("existing workspace changed")
	}
	w, e := Import(ctx, demo+"cut-12s.g6project", filepath.Join(root, "new"))
	if e != nil {
		t.Fatal(e)
	}
	defer w.Close()
	if _, e = w.Pack(ctx, note); e == nil || string(data(t, note)) != "existing" {
		t.Fatal("existing output changed")
	}
	c, cancel := context.WithCancel(ctx)
	cancel()
	dst := filepath.Join(root, "never")
	if _, e := Import(c, demo+"cut-12s.g6project", dst); !errors.Is(e, context.Canceled) {
		t.Fatal(e)
	}
	if _, e = os.Stat(dst); !os.IsNotExist(e) {
		t.Fatal("canceled import created workspace")
	}
	if _, e = w.Pack(c, dst); !errors.Is(e, context.Canceled) {
		t.Fatal(e)
	}
	if _, e = os.Stat(dst); !os.IsNotExist(e) {
		t.Fatal("canceled pack created output")
	}
}
func TestLocalHostPackNew(t *testing.T) {
	root := t.TempDir()
	sel, e := selectProject(ctx, demo+"cut-12s-missing-c.g6project")
	if e != nil {
		t.Fatal(e)
	}
	defer sel.f.Close()
	j, e := timeline.Init(filepath.Join(root, "local"), "", sel.doc)
	if e != nil {
		t.Fatal(e)
	}
	head := j.Head()
	document, e := timeline.NewID()
	if e != nil {
		t.Fatal(e)
	}
	called := map[string]int{}
	source := func(c context.Context, a Asset) (io.ReadCloser, error) {
		called[a.ID]++
		var b bytes.Buffer
		if e := sel.snapshot.CopyResource(c, a.ID, &b); e != nil {
			return nil, e
		}
		return io.NopCloser(bytes.NewReader(b.Bytes())), nil
	}
	dest := filepath.Join(root, "new.g6project")
	out, e := PackNew(ctx, dest, "New local CUT capture", document, head, sel.m.Assets, source)
	if e != nil {
		t.Fatal(e)
	}
	m := manifest(t, out)
	if m.ProjectID != head.ProjectID || m.RevisionID != head.RevisionID || m.Documents[0].ID != document || out.Missing != 1 || len(called) != 2 || called[assetC] != 0 || !equalAssets(m.Assets, sel.m.Assets) {
		t.Fatal("local host capture did not preserve selected receipt identities")
	}
	w, e := Import(ctx, dest, filepath.Join(root, "receiver"))
	if e != nil {
		t.Fatal(e)
	}
	defer w.Close()
	s, e := w.Status(ctx)
	if e != nil || !s.FullExportBlocked || s.RevisionID != head.RevisionID {
		t.Fatal(s, e)
	}
}
func TestRoutineSourceMismatch(t *testing.T) {
	root := t.TempDir()
	sel, e := selectProject(ctx, demo+"cut-12s.g6project")
	if e != nil {
		t.Fatal(e)
	}
	defer sel.f.Close()
	j, e := timeline.Init(filepath.Join(root, "working"), "", sel.doc)
	if e != nil {
		t.Fatal(e)
	}
	docid, e := timeline.NewID()
	if e != nil {
		t.Fatal(e)
	}
	dst := filepath.Join(root, "wrong.g6project")
	source := func(c context.Context, a Asset) (io.ReadCloser, error) {
		return io.NopCloser(strings.NewReader("different selected bytes")), nil
	}
	if _, e = PackNew(ctx, dst, "Mismatch test", docid, j.Head(), sel.m.Assets, source); e == nil {
		t.Fatal("wrong source bytes accepted")
	}
	if _, e = os.Stat(dst); !os.IsNotExist(e) {
		t.Fatal("unverified project published")
	}
}
func TestUndoAndFurtherAncestry(t *testing.T) {
	root := t.TempDir()
	w, e := Import(ctx, demo+"cut-12s.g6project", filepath.Join(root, "working"))
	if e != nil {
		t.Fatal(e)
	}
	defer w.Close()
	if e = w.Apply(func(d *timeline.Document) error {
		return d.Trim(clipA, timeline.Time{Numerator: 1, Denominator: 1}, timeline.Time{Numerator: 3, Denominator: 1})
	}); e != nil {
		t.Fatal(e)
	}
	a, e := w.Pack(ctx, filepath.Join(root, "first.g6project"))
	if e != nil {
		t.Fatal(e)
	}
	if e = w.Apply(func(d *timeline.Document) error { return d.Audio(clipA, true, -3000) }); e != nil {
		t.Fatal(e)
	}
	b, e := w.Pack(ctx, filepath.Join(root, "second.g6project"))
	if e != nil {
		t.Fatal(e)
	}
	j, e := timeline.Open(w.JournalDirectory())
	if e != nil {
		t.Fatal(e)
	}
	if e = j.Undo(); e != nil {
		t.Fatal(e)
	}
	c, e := w.Pack(ctx, filepath.Join(root, "undo.g6project"))
	if e != nil {
		t.Fatal(e)
	}
	if manifest(t, b).Parents[0] != a.RevisionID || manifest(t, c).Parents[0] != b.RevisionID || c.RevisionID == a.RevisionID || manifest(t, c).Documents[0].SHA256 != manifest(t, a).Documents[0].SHA256 {
		t.Fatal("undo/child ancestry failed")
	}
}
func TestRejectUntypedEnvelope(t *testing.T) {
	dest := filepath.Join(t.TempDir(), "never")
	if _, e := Import(ctx, "../../Geminert6-Suite-Format/fixtures/embedded.g6project", dest); e == nil {
		t.Fatal("non-timeline package accepted as editor project")
	}
}
