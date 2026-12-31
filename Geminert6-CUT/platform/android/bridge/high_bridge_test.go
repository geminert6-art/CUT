package cutnative

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestHighPrivateV2Selection(t *testing.T) {
	// Storage test only. Java's native decoder gate is separately exercised
	// by Android instrumentation; synthetic bytes here prove no codec claims.
	root := filepath.Join(t.TempDir(), "v2")
	s, err := OpenHighStore(root)
	if err != nil {
		t.Fatal(err)
	}
	stage, err := s.MakeImportStage()
	if err != nil {
		t.Fatal(err)
	}
	data := []byte("synthetic broker bytes, not a video")
	sum := sha256.Sum256(data)
	digest := hex.EncodeToString(sum[:])
	if err = os.WriteFile(stage, data, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = s.ImportVideo(stage, "No", 1920, 1080, 240, 3_456_001, digest); err == nil {
		t.Fatal("duration bound")
	}
	if _, err = s.ImportVideo(stage, "No", 1920, 1080, 240, 3_456_000, hex.EncodeToString(make([]byte, 32))); err == nil {
		t.Fatal("digest mismatch")
	}
	id, err := s.ImportVideo(stage, "Demo", 1920, 1080, 240, 3_456_000, digest)
	if err != nil {
		t.Fatal(err)
	}
	p, err := s.Open(id)
	if err != nil {
		t.Fatal(err)
	}
	decode := func(raw string, e error) highVideoState {
		t.Helper()
		if e != nil {
			t.Fatal(e)
		}
		var st highVideoState
		if e = json.Unmarshal([]byte(raw), &st); e != nil {
			t.Fatal(e)
		}
		return st
	}
	before := decode(p.State())
	if before.End != 3_456_000 || before.First != 0 || before.SourceRevision != before.Revision {
		t.Fatal(before)
	}
	after := decode(p.Trim(before.Revision, 121, 358))
	if after.First != 121 || after.End != 358 || after.SourceRevision != before.SourceRevision || after.Revision == before.Revision {
		t.Fatal(after)
	}
	if _, err = p.Trim(before.Revision, 2, 4); err == nil {
		t.Fatal("stale trim")
	}
	if _, err = p.Trim(after.Revision, 1, 3_456_001); err == nil {
		t.Fatal("selection bounds")
	}
	if _, err = p.Original(before.Revision); err == nil {
		t.Fatal("stale render")
	}
	reopened, err := OpenHighStore(root)
	if err != nil {
		t.Fatal(err)
	}
	p, err = reopened.Open(id)
	if err != nil {
		t.Fatal(err)
	}
	current := decode(p.State())
	if current.Revision != after.Revision || current.First != 121 || current.End != 358 {
		t.Fatal(current)
	}
	file, err := p.Original(current.Revision)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(file, []byte("changed"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = p.Original(current.Revision); err == nil {
		t.Fatal("changed bytes accepted")
	}
}

func TestHighRefusesR0Collection(t *testing.T) {
	root := filepath.Join(t.TempDir(), "v1")
	if _, err := OpenStore(root); err != nil {
		t.Fatal(err)
	}
	if _, err := OpenHighStore(root); err == nil {
		t.Fatal("R0 collection admitted as V2")
	}
}
