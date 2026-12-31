package project

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
)

const dir = "../fixtures/"

var ctx = context.Background()

type record struct {
	Valid         bool
	LogicalSHA256 string
	PackageSHA256 string
	Bytes         int
}

func read(t *testing.T, p string) []byte {
	t.Helper()
	b, e := os.ReadFile(p)
	if e != nil {
		t.Fatal(e)
	}
	return b
}
func index(t *testing.T) map[string]record {
	t.Helper()
	d := map[string]record{}
	if e := json.Unmarshal(read(t, dir+"index.json"), &d); e != nil {
		t.Fatal(e)
	}
	return d
}
func fixture(t *testing.T, name string) []byte { return read(t, dir+name+".g6project") }
func contents(t *testing.T, b []byte) ([]byte, map[string][]byte) {
	t.Helper()
	r, e := zip.NewReader(bytes.NewReader(b), int64(len(b)))
	if e != nil {
		t.Fatal(e)
	}
	m := map[string][]byte{}
	for _, f := range r.File {
		rd, e := f.Open()
		if e != nil {
			t.Fatal(e)
		}
		m[f.Name], e = io.ReadAll(rd)
		rd.Close()
		if e != nil {
			t.Fatal(e)
		}
	}
	man := m["project.json"]
	delete(m, "project.json")
	return man, m
}
func source(m map[string][]byte) Source {
	return func(c context.Context, x Resource) (io.ReadCloser, error) {
		b, ok := m[x.Member]
		if !ok {
			return nil, fmt.Errorf("unexpected source %s", x.Member)
		}
		return io.NopCloser(bytes.NewReader(b)), nil
	}
}
func TestGoldenCorpus(t *testing.T) {
	for name, v := range index(t) {
		t.Run(name, func(t *testing.T) {
			b := fixture(t, name)
			if digest(b) != v.PackageSHA256 || len(b) != v.Bytes {
				t.Fatal("fixture digest changed")
			}
			r, e := Verify(ctx, bytes.NewReader(b), int64(len(b)))
			if !v.Valid {
				if e == nil {
					t.Fatal("accepted invalid bundle")
				}
				return
			}
			if e != nil || r.LogicalSHA256 != v.LogicalSHA256 {
				t.Fatalf("expected %s, got %s, %v", v.LogicalSHA256, r.LogicalSHA256, e)
			}
			man, m := contents(t, b)
			dst := filepath.Join(t.TempDir(), "out.g6project")
			out, e := WriteNew(ctx, dst, man, source(m))
			if e != nil || out.LogicalSHA256 != r.LogicalSHA256 {
				t.Fatalf("repack: %v", e)
			}
			first := read(t, dst)
			if !bytes.Contains(first[len(first)-98:], []byte{'P', 'K', 6, 6}) {
				t.Fatal("reference export lacks ZIP64 end")
			}
			out2 := dst + ".again"
			if _, e = WriteNew(ctx, out2, r.Manifest, source(m)); e != nil || !bytes.Equal(first, read(t, out2)) {
				t.Fatal("nondeterministic Go repack", e)
			}
			py := exec.Command("python3", "../interop/reference.py", dst)
			py.Env = append(os.Environ(), "PYTHONDONTWRITEBYTECODE=1")
			got, e := py.CombinedOutput()
			if e != nil || strings.TrimSpace(string(got)) != v.LogicalSHA256 {
				t.Fatalf("independent Python verifier: %s %v", got, e)
			}
		})
	}
}
func TestFixtureRegeneration(t *testing.T) {
	td := t.TempDir()
	p := exec.Command("python3", "../interop/make_fixtures.py", "--out", td)
	p.Env = append(os.Environ(), "PYTHONDONTWRITEBYTECODE=1")
	if b, e := p.CombinedOutput(); e != nil {
		t.Fatalf("%s: %v", b, e)
	}
	for _, nm := range append(listCaseNames(t), "index.json") {
		if !bytes.Equal(read(t, dir+nm), read(t, filepath.Join(td, nm))) {
			t.Fatalf("changed generator output: %s", nm)
		}
	}
}
func listCaseNames(t *testing.T) []string {
	var ns []string
	for nm := range index(t) {
		ns = append(ns, nm+".g6project")
	}
	return ns
}
func TestWriterNoOverwriteAndFailureCleanup(t *testing.T) {
	m, files := contents(t, fixture(t, "embedded"))
	td := t.TempDir()
	dst := filepath.Join(td, "existing")
	if e := os.WriteFile(dst, []byte("keep me"), 0600); e != nil {
		t.Fatal(e)
	}
	if _, e := WriteNew(ctx, dst, m, source(files)); e == nil || string(read(t, dst)) != "keep me" {
		t.Fatal("replaced existing target")
	}
	for _, test := range []struct {
		name string
		src  Source
	}{
		{"bad bytes", func(_ context.Context, x Resource) (io.ReadCloser, error) {
			return io.NopCloser(strings.NewReader("wrong")), nil
		}},
		{"overlong", func(_ context.Context, x Resource) (io.ReadCloser, error) {
			return io.NopCloser(io.MultiReader(bytes.NewReader(files[x.Member]), strings.NewReader("x"))), nil
		}},
		{"denied", func(_ context.Context, x Resource) (io.ReadCloser, error) { return nil, errors.New("denied") }},
		{"forgotten", nil},
	} {
		t.Run(test.name, func(t *testing.T) {
			if _, e := WriteNew(ctx, filepath.Join(td, "never"), m, test.src); e == nil {
				t.Fatal("published invalid source")
			}
		})
	}
	cancel, c := context.WithCancel(ctx)
	src := func(_ context.Context, x Resource) (io.ReadCloser, error) {
		c()
		return io.NopCloser(bytes.NewReader(files[x.Member])), nil
	}
	if _, e := WriteNew(cancel, filepath.Join(td, "cancelled"), m, src); !errors.Is(e, context.Canceled) {
		t.Fatalf("cancellation: %v", e)
	}
	records, e := os.ReadDir(td)
	if e != nil || len(records) != 1 || records[0].Name() != "existing" {
		t.Fatalf("left staging or output: %v", records)
	}
}
func TestDedupAndMissingAreNeverReadTwice(t *testing.T) {
	for _, nm := range []string{"duplicate-media-refs", "missing", "empty"} {
		m, files := contents(t, fixture(t, nm))
		seen := map[string]int{}
		src := func(c context.Context, x Resource) (io.ReadCloser, error) {
			seen[x.Member]++
			if !x.Document && nm == "duplicate-media-refs" && !strings.HasSuffix(x.ID, "0004") {
				t.Fatal("primary ID depends on descriptor order")
			}
			return source(files)(c, x)
		}
		r, e := WriteNew(ctx, filepath.Join(t.TempDir(), "ok"), m, src)
		if e != nil {
			t.Fatal(e)
		}
		for k, n := range seen {
			if n != 1 {
				t.Fatalf("read %q %d times", k, n)
			}
		}
		if len(seen) != len(files) {
			t.Fatal("source scope")
		}
		if nm == "missing" && (r.Missing != 1 || r.EmbeddedMedia != 0) {
			t.Fatal("missing count")
		}
		if nm == "duplicate-media-refs" && (r.Assets != 2 || r.EmbeddedMedia != 1) {
			t.Fatal("dedupe")
		}
	}
}
func TestLogicalIdentity(t *testing.T) {
	get := func(nm string) Catalog {
		b := fixture(t, nm)
		r, e := Verify(ctx, bytes.NewReader(b), int64(len(b)))
		if e != nil {
			t.Fatal(e)
		}
		return r
	}
	a, b := get("embedded"), get("missing")
	if a.LogicalSHA256 != b.LogicalSHA256 || a.PackageBytes == b.PackageBytes {
		t.Fatal("transport changed logical identity")
	}
	m, _ := decode(a.Manifest, MaxManifest)
	m["title"] = "another label"
	p, e := parseManifest(canonical(m))
	if e != nil || p.logical == a.LogicalSHA256 {
		t.Fatal("changed logical data ignored")
	}
	m, _ = decode(a.Manifest, MaxManifest)
	parents := []any{"00000000-0000-4000-8000-0000000000aa", "00000000-0000-4000-8000-0000000000bb"}
	m["parents"] = parents
	p, e = parseManifest(canonical(m))
	if e != nil {
		t.Fatal(e)
	}
	parents[0], parents[1] = parents[1], parents[0]
	p2, e := parseManifest(canonical(m))
	if e != nil || p.logical != p2.logical || !bytes.Equal(p.data, p2.data) {
		t.Fatal("order-dependent parents")
	}
}
func TestGuardedConcurrency(t *testing.T) {
	m, _ := contents(t, fixture(t, "empty"))
	dst := filepath.Join(t.TempDir(), "shared")
	var wins atomic.Int32
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, e := WriteNew(ctx, dst, m, nil)
			if e == nil {
				wins.Add(1)
			}
		}()
	}
	wg.Wait()
	if wins.Load() != 1 {
		t.Fatalf("winners: %d", wins.Load())
	}
	b := read(t, dst)
	if _, e := Verify(ctx, bytes.NewReader(b), int64(len(b))); e != nil {
		t.Fatal(e)
	}
}

type never struct{}

func (never) ReadAt([]byte, int64) (int, error) { panic("unbounded size read") }
func TestEarlySizeLimit(t *testing.T) {
	for _, n := range []int64{-1, 0, 1, 21, MaxPackage + 1, 1 << 62} {
		if _, e := Verify(ctx, never{}, n); e == nil {
			t.Fatal(n)
		}
	}
}
func TestBoundedJSON(t *testing.T) {
	for _, raw := range [][]byte{[]byte(`{"k":-0}`), []byte(`{"k":2.0}`), []byte(`{"k":1e7}`), []byte(`{"k":9007199254740992}`), []byte(`{"k":true}{}`), []byte(`{"k":"\udc01"}`), []byte(`{"k":"\ud801\u0000"}`), {123, 34, 97, 34, 58, 34, 255, 34, 125}, []byte(`{"a":` + strings.Repeat("[", 35) + "0" + strings.Repeat("]", 35) + "}"), []byte(`{"` + strings.Repeat("x", 257) + `":true}`), []byte(`{"a":[` + strings.Repeat("0,", maxNodes) + "0]}")} {
		if _, e := decode(raw, MaxDocument); e == nil {
			t.Fatal("accepted invalid JSON")
		}
	}
	a, e := decode([]byte(`{"U":"\ud83d\ude03","safe":9007199254740991}`), MaxManifest)
	if e != nil || a["U"] != "😃" {
		t.Fatal(a, e)
	}
}
func TestDefensiveSchema(t *testing.T) {
	b, _ := contents(t, fixture(t, "embedded"))
	for _, fn := range []func(map[string]any){func(m map[string]any) { m["title"] = "hello\n" }, func(m map[string]any) { m["title"] = "bad\u202e" }, func(m map[string]any) { m["revIsionId"] = m["revisionId"]; delete(m, "revisionId") }, func(m map[string]any) { m["parents"] = []any{m["revisionId"]} }, func(m map[string]any) { m["extensions"] = map[string]any{"org.label": "not an executable grant"} }, func(m map[string]any) { m["assets"].([]any)[0].(map[string]any)["mediaType"] = "not valid" }, func(m map[string]any) { m["documents"].([]any)[0].(map[string]any)["id"] = m["projectId"] }, func(m map[string]any) { m["documents"].([]any)[0].(map[string]any)["kind"] = "other.reference" }, func(m map[string]any) { m["assets"].([]any)[0].(map[string]any)["storage"] = "outside" }} {
		m, _ := decode(b, MaxManifest)
		fn(m)
		if _, e := parseManifest(canonical(m)); e == nil {
			t.Fatal("invalid manifest accepted")
		}
	}
}
func TestStreamingSource(t *testing.T) {
	m, _ := contents(t, fixture(t, "embedded"))
	meta, _ := decode(m, MaxManifest)
	meta["documents"] = []any{}
	x := meta["assets"].([]any)[0].(map[string]any)
	// 16 MiB synthetic source; reject any request above normal streaming chunk.
	const n = 16 << 20
	blob := bytes.Repeat([]byte{147}, n)
	x["sha256"] = digest(blob)
	x["bytes"] = int64(n)
	s := func(_ context.Context, _ Resource) (io.ReadCloser, error) {
		return io.NopCloser(smallReads{bytes.NewReader(blob)}), nil
	}
	dst := filepath.Join(t.TempDir(), "stream")
	r, e := WriteNew(ctx, dst, canonical(meta), s)
	if e != nil || r.PackageBytes < n {
		t.Fatal(e)
	}
}

type smallReads struct{ r io.Reader }

func (s smallReads) Read(b []byte) (int, error) {
	if len(b) > 65536 {
		return 0, errors.New("not streamed")
	}
	return s.r.Read(b)
}
func TestLexOrdering(t *testing.T) {
	m, files := contents(t, fixture(t, "embedded"))
	dst := filepath.Join(t.TempDir(), "new")
	if _, e := WriteNew(ctx, dst, m, source(files)); e != nil {
		t.Fatal(e)
	}
	r, e := zip.OpenReader(dst)
	if e != nil {
		t.Fatal(e)
	}
	defer r.Close()
	ns := []string{}
	for _, v := range r.File {
		ns = append(ns, v.Name)
		if v.Modified.Year() != 1980 || v.Method != zip.Store || v.Comment != "" || len(v.Extra) != 0 {
			t.Fatal("noncanonical ZIP metadata")
		}
	}
	if !sort.StringsAreSorted(ns) {
		t.Fatal(ns)
	}
}
func TestSelectedSnapshot(t *testing.T) {
	b := fixture(t, "duplicate-media-refs")
	snap, e := Open(ctx, bytes.NewReader(b), int64(len(b)))
	if e != nil {
		t.Fatal(e)
	}
	_, m := contents(t, b)
	cnt := 0
	for _, v := range []string{"00000000-0000-4000-8000-000000000003", "00000000-0000-4000-8000-000000000004", "00000000-0000-4000-8000-000000000005"} {
		var out bytes.Buffer
		if e = snap.CopyResource(ctx, v, &out); e != nil {
			t.Fatal(e)
		}
		found := false
		for _, bytesOf := range m {
			if bytes.Equal(out.Bytes(), bytesOf) {
				found = true
			}
		}
		if !found {
			t.Fatal("wrong selected bytes")
		}
		cnt++
	}
	if cnt != 3 {
		t.Fatal(cnt)
	}
	var dst bytes.Buffer
	if e = snap.CopyResource(ctx, "../../not-a-resource", &dst); e == nil || dst.Len() != 0 {
		t.Fatal("non-ID selection")
	}
	c1 := snap.Catalog()
	c1.Manifest[0] = 0
	if snap.Catalog().Manifest[0] == 0 {
		t.Fatal("exposed shared state")
	}
	b = fixture(t, "missing")
	snap, e = Open(ctx, bytes.NewReader(b), int64(len(b)))
	if e != nil {
		t.Fatal(e)
	}
	if e = snap.CopyResource(ctx, "00000000-0000-4000-8000-000000000004", &dst); !errors.Is(e, ErrMissing) || dst.Len() != 0 {
		t.Fatal("missing asset caused a read", e)
	}
	b = fixture(t, "embedded")
	snap, e = Open(ctx, bytes.NewReader(b), int64(len(b)))
	if e != nil {
		t.Fatal(e)
	}
	for _, z := range snap.a.by {
		if strings.HasPrefix(z.name, "media/") {
			b[z.start] ^= 1
		}
	}
	if e = snap.CopyResource(ctx, "00000000-0000-4000-8000-000000000004", &dst); e == nil {
		t.Fatal("stale backing bytes accepted")
	}
}
