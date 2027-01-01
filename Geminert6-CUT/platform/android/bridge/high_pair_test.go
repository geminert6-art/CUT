package cutnative

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
	"testing"
)

type pairSetup struct {
	store                                 *HighPairStore
	stage                                 *HighPairStage
	pathO, pathV, pathA, shaO, shaV, shaA string
}

func mkPair(t *testing.T) pairSetup {
	t.Helper()
	s, e := OpenHighPairStore(filepath.Join(t.TempDir(), "qa"))
	if e != nil {
		t.Fatal(e)
	}
	stage, e := s.MakeStage()
	if e != nil {
		t.Fatal(e)
	}
	a, e := stage.OriginalPath()
	if e != nil {
		t.Fatal(e)
	}
	v, e := stage.VideoPath()
	if e != nil {
		t.Fatal(e)
	}
	p, e := stage.PcmPath()
	if e != nil {
		t.Fatal(e)
	}
	write := func(path string, data []byte) string {
		if e := os.WriteFile(path, data, 0600); e != nil {
			t.Fatal(e)
		}
		d := sha256.Sum256(data)
		return hex.EncodeToString(d[:])
	}
	// Broker bytes only: native demux/decode/encode remain separate tests.
	return pairSetup{s, stage, a, v, p, write(a, []byte("synthetic-original-not-codec")), write(v, []byte("synthetic-video-derivative")), write(p, make([]byte, 96*1600*4))}
}
func (x pairSetup) commit() (*HighPairProject, error) {
	return x.stage.Commit(96, 153600, x.shaO, x.shaV, x.shaA)
}
func TestPairedV2TrimReopenAndLineage(t *testing.T) {
	s := mkPair(t)
	p, e := s.commit()
	if e != nil {
		t.Fatal(e)
	}
	read := func(v string, e error) pairView {
		if e != nil {
			t.Fatal(e)
		}
		var q pairView
		if e = json.Unmarshal([]byte(v), &q); e != nil {
			t.Fatal(e)
		}
		return q
	}
	before := read(p.State())
	v := read(p.Trim(before.Revision, 8, 48))
	if v.Frames != 96 || v.FirstSample != 12800 || v.EndSample != 76800 || v.OutputFrames != 40 || v.OutputSamples != 64000 || v.Revision == before.Revision || v.SourceRevision != before.SourceRevision {
		t.Fatal(v)
	}
	again, e := OpenHighPairStore(s.store.root)
	if e != nil {
		t.Fatal(e)
	}
	q, e := again.Open(p.id)
	if e != nil {
		t.Fatal(e)
	}
	if reopen := read(q.State()); reopen != v {
		t.Fatal(reopen, v)
	}
	if _, e = p.Files(before.Revision); e == nil {
		t.Fatal("stale")
	}
	if _, e = p.Files(v.Revision); e != nil {
		t.Fatal(e)
	}
	if _, e = p.Trim(v.Revision, 48, 8); e == nil {
		t.Fatal("backward trim")
	}
	if _, e = p.Trim(v.Revision, 8, 97); e == nil {
		t.Fatal("end")
	}
	if after := read(p.State()); after != v {
		t.Fatal("changed on refusal")
	}
	hash, n, e := hashed(filepath.Join(p.dir(), "original.mp4"), pairMaxBytes)
	if e != nil || hash != s.shaO || n < 1 {
		t.Fatal("original not preserved")
	}
	{
		f := filepath.Join(p.dir(), "audio.pcm")
		h, e := os.OpenFile(f, os.O_RDWR, 0600)
		if e != nil {
			t.Fatal(e)
		}
		if _, e = h.WriteAt([]byte{1}, 27); e != nil {
			t.Fatal(e)
		}
		h.Close()
	}
	if _, e = q.Files(v.Revision); e == nil {
		t.Fatal("corrupt companion")
	}
	if _, e = p.Trim(v.Revision, 1, 3); e == nil {
		t.Fatal("trim with changed companion")
	}
	if err := s.stage.Discard(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(p.dir()); err != nil {
		t.Fatal("published project deleted")
	}
}
func TestPairedV2RefusedPublication(t *testing.T) {
	s := mkPair(t)
	if _, e := s.stage.Commit(96, 153599, s.shaO, s.shaV, s.shaA); e == nil {
		t.Fatal("wrong sample clock")
	}
	if _, e := s.stage.Commit(96, 153600, s.shaA, s.shaV, s.shaA); e == nil {
		t.Fatal("wrong original SHA")
	}
	if e := os.Link(s.pathV, s.pathV+".link"); e != nil {
		t.Fatal(e)
	}
	if _, e := s.commit(); e == nil {
		t.Fatal("extra link")
	}
	if e := os.Remove(s.pathV + ".link"); e != nil {
		t.Fatal(e)
	}
	if e := os.Chmod(s.pathA, 0644); e != nil {
		t.Fatal(e)
	}
	if _, e := s.commit(); e == nil {
		t.Fatal("open permissions")
	}
	entries, e := os.ReadDir(filepath.Join(s.store.root, "projects"))
	if e != nil || len(entries) != 0 {
		t.Fatal("partial collection")
	}
	if e := s.stage.Discard(); e != nil {
		t.Fatal(e)
	}
	if _, e := os.Stat(s.stage.dir()); !os.IsNotExist(e) {
		t.Fatal("stage retained")
	}
}
func TestPairedV2CannotOpenOtherLanes(t *testing.T) {
	r := filepath.Join(t.TempDir(), "existing")
	if _, e := OpenHighStore(r); e != nil {
		t.Fatal(e)
	}
	if _, e := OpenHighPairStore(r); e == nil {
		t.Fatal("silent store")
	}
	s := mkPair(t)
	if _, e := OpenHighStore(s.store.root); e == nil {
		t.Fatal("paired collection opened as silent")
	}
}
func TestPairedV2TwoHandlesCannotCommitSameSelection(t *testing.T) {
	s := mkPair(t)
	p, e := s.commit()
	if e != nil {
		t.Fatal(e)
	}
	raw, e := p.State()
	if e != nil {
		t.Fatal(e)
	}
	var v pairView
	if json.Unmarshal([]byte(raw), &v) != nil {
		t.Fatal("state")
	}
	a, e := OpenHighPairStore(s.store.root)
	if e != nil {
		t.Fatal(e)
	}
	p2, e := a.Open(p.id)
	if e != nil {
		t.Fatal(e)
	}
	var wg sync.WaitGroup
	errs := make(chan error, 2)
	for i, h := range []*HighPairProject{p, p2} {
		wg.Add(1)
		go func(i int, h *HighPairProject) {
			defer wg.Done()
			_, e := h.Trim(v.Revision, int64(i+2), 21)
			errs <- e
		}(i, h)
	}
	wg.Wait()
	close(errs)
	good := 0
	for e := range errs {
		if e == nil {
			good++
		}
	}
	if good != 1 {
		t.Fatal(good)
	}
}

func TestPairedV2ReceiptCannotRebindExistingJournal(t *testing.T) {
	s := mkPair(t)
	p, e := s.commit()
	if e != nil {
		t.Fatal(e)
	}
	var r pairRecord
	path := filepath.Join(p.dir(), "source.json")
	if e = readJSON(path, 4096, &r); e != nil {
		t.Fatal(e)
	}
	// Even replacing a self-consistent receipt (including derived asset IDs)
	// must not grant the old immutable source journal to another original.
	d := sha256.Sum256([]byte("other"))
	r.OriginalSHA = hex.EncodeToString(d[:])
	r.VideoAsset = r.asset("video")
	r.AudioAsset = r.asset("audio")
	b, e := json.Marshal(r)
	if e != nil {
		t.Fatal(e)
	}
	if e = os.WriteFile(path, b, 0600); e != nil {
		t.Fatal(e)
	}
	if _, e = p.State(); e == nil {
		t.Fatal("source receipt substituted into different paired journal")
	}
}

func TestPairedV2SelectionRevisionBindsExactTrim(t *testing.T) {
	s := mkPair(t)
	p, e := s.commit()
	if e != nil {
		t.Fatal(e)
	}
	_, v, e := p.state()
	if e != nil {
		t.Fatal(e)
	}
	if _, e = p.Trim(v.Revision, 8, 48); e != nil {
		t.Fatal(e)
	}
	_, v, e = p.state()
	if e != nil {
		t.Fatal(e)
	}
	path := filepath.Join(p.dir(), "selection.json")
	var sel pairSelection
	if e = readJSON(path, 4096, &sel); e != nil {
		t.Fatal(e)
	}
	// A different, in-bounds selection of equal duration must not qualify
	// under the original revision. Checking range / counts alone is insufficient.
	sel.First++
	sel.End++
	raw, e := json.Marshal(sel)
	if e != nil {
		t.Fatal(e)
	}
	if e = os.WriteFile(path, raw, 0600); e != nil {
		t.Fatal(e)
	}
	if _, e = p.Files(v.Revision); e == nil {
		t.Fatal("old revision accepted new trim")
	}
	if _, e = p.State(); e == nil {
		t.Fatal("selection corrupted without revision change")
	}
}
