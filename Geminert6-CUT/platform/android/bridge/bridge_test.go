package cutnative

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/geminert6-art/cut/timeline"
)

// The Go broker is tested with deterministic synthetic receipt data. No test
// here claims to have run Android MediaCodec or a real Android filesystem.
func testStore(t *testing.T) *Store {
	t.Helper()
	s, e := OpenStore(filepath.Join(t.TempDir(), "cut"))
	if e != nil {
		t.Fatal(e)
	}
	return s
}
func newWorking(t *testing.T, s *Store) *Project {
	t.Helper()
	id, e := s.Create("Field cut")
	if e != nil {
		t.Fatal(e)
	}
	p, e := s.Open(id)
	if e != nil {
		t.Fatal(e)
	}
	return p
}
func proof(frames int64) probe {
	return probe{Width: 1280, Height: 720, Frames: frames, VideoStream: 0, AudioStream: 1, AudioChannels: 2, AudioSamples: frames * 1600, AudioCodec: "aac"}
}
func addSynthetic(t *testing.T, s *Store, p *Project, label, payload string, pr probe) string {
	t.Helper()
	stage, e := s.MakeStage(false)
	if e != nil {
		t.Fatal(e)
	}
	defer s.RemoveStage(stage)
	if e = os.WriteFile(stage, []byte(payload), 0600); e != nil {
		t.Fatal(e)
	}
	b, _ := json.Marshal(pr)
	if e = p.AddVideo(stage, label, string(b)); e != nil {
		t.Fatal(e)
	}
	st := stateFor(t, p)
	return st.Document.Sources[len(st.Document.Sources)-1].AssetID
}
func stateFor(t *testing.T, p *Project) projectState {
	t.Helper()
	str, e := p.State()
	if e != nil {
		t.Fatal(e)
	}
	var st projectState
	if e = json.Unmarshal([]byte(str), &st); e != nil {
		t.Fatal(e)
	}
	return st
}
func TestNativePortableBrokerRoundTrip(t *testing.T) {
	s := testStore(t)
	p := newWorking(t, s)
	a := addSynthetic(t, s, p, "Forest.mp4", "synthetic receipt A", proof(96))
	b := addSynthetic(t, s, p, "Coast.mp4", "synthetic receipt B", proof(60))
	st := stateFor(t, p)
	if len(st.Document.Clips) != 2 || len(st.Assets) != 2 {
		t.Fatal(st)
	}
	id := st.Document.Clips[0].ID
	if e := p.Trim(id, 7, 79); e != nil {
		t.Fatal(e)
	}
	if e := p.Split(id, 37); e != nil {
		t.Fatal(e)
	}
	st = stateFor(t, p)
	second := st.Document.Clips[1].ID
	if e := p.Reorder(second, 0); e != nil {
		t.Fatal(e)
	}
	if e := p.Audio(second, true, 0); e != nil {
		t.Fatal(e)
	}
	if e := p.Audio(id, false, -3000); e != nil {
		t.Fatal(e)
	}
	saved := stateFor(t, p)
	if e := p.Undo(); e != nil {
		t.Fatal(e)
	}
	if e := p.Redo(); e != nil {
		t.Fatal(e)
	}
	reopened, e := s.Open(p.localID)
	if e != nil {
		t.Fatal(e)
	}
	actual := stateFor(t, reopened)
	if !reflect.DeepEqual(saved.Document, actual.Document) {
		t.Fatal("journal restart or redo changed portable document")
	}
	orig, e := p.Original(a)
	if e != nil {
		t.Fatal(e)
	}
	if bytes, e := os.ReadFile(orig); e != nil || string(bytes) != "synthetic receipt A" {
		t.Fatal("original changed", e)
	}
	qa, qb := proof(96), proof(60)
	qa.ID = a
	qb.ID = b
	nativeProof, _ := json.Marshal([]probe{qa, qb})
	admitted, e := p.Admit(string(nativeProof))
	if e != nil {
		t.Fatal(e)
	}
	var plan struct {
		Revision string        `json:"revision"`
		Plan     timeline.Plan `json:"plan"`
	}
	if e = json.Unmarshal([]byte(admitted), &plan); e != nil {
		t.Fatal(e)
	}
	if plan.Plan.Frames != 132 || plan.Plan.Samples != 132*1600 || plan.Plan.Segments[0].OriginalAudio != nil || plan.Plan.Segments[1].OriginalAudio == nil || plan.Plan.Segments[1].OriginalAudio.GainMilliDB != -3000 {
		t.Fatal(plan)
	}
	// Contract only: these evidence counts are synthetic, not a device decode.
	if e = p.VerifyOutput(plan.Revision, 132, 132*1600); e != nil {
		t.Fatal(e)
	}
	if e = p.VerifyOutput(plan.Revision, 131, 132*1600); e == nil {
		t.Fatal("wrong count accepted")
	}
	if e = p.Audio(id, true, 0); e != nil {
		t.Fatal(e)
	}
	if e = p.VerifyOutput(plan.Revision, 132, 132*1600); e == nil {
		t.Fatal("stale render accepted")
	}
	portable, e := s.MakeStage(true)
	if e != nil {
		t.Fatal(e)
	}
	if e = p.Pack(portable); e != nil {
		t.Fatal(e)
	}
	shaBefore, e := s.StageDigest(portable)
	if e != nil {
		t.Fatal(e)
	}
	if e = p.Pack(portable); e == nil {
		t.Fatal("replaced an existing portable bundle")
	}
	if shaAfter, e := s.StageDigest(portable); e != nil || shaBefore != shaAfter {
		t.Fatal("existing pack changed", e)
	}
	imp, e := s.ImportPackage(portable)
	if e != nil {
		t.Fatal(e)
	}
	copied, e := s.Open(imp)
	if e != nil {
		t.Fatal(e)
	}
	if !reflect.DeepEqual(stateFor(t, p).Document, stateFor(t, copied).Document) {
		t.Fatal("portable cross-session edits changed")
	}
	if e = copied.Trim(id, 8, 36); e != nil {
		t.Fatal(e)
	}
	repack, e := s.MakeStage(true)
	if e != nil {
		t.Fatal(e)
	}
	if e = copied.Pack(repack); e != nil {
		t.Fatal(e)
	}
	importedPath, e := copied.Original(a)
	if e != nil {
		t.Fatal(e)
	}
	if bytes, e := os.ReadFile(importedPath); e != nil || string(bytes) != "synthetic receipt A" {
		t.Fatal("embedded original differs", e)
	}
	if e = copied.AddVideo(portable, "Not permitted", "{}"); e == nil {
		t.Fatal("portable imported original changed")
	}
}
func TestNativeBrokerRejectsWrongProofMissingAndExternalPath(t *testing.T) {
	s := testStore(t)
	p := newWorking(t, s)
	a := addSynthetic(t, s, p, "A", "synthetic receipt", proof(30))
	qa := proof(31)
	qa.ID = a
	js, _ := json.Marshal([]probe{qa})
	if _, e := p.Admit(string(js)); e == nil {
		t.Fatal("wrong native frame digest proof admitted")
	}
	qa = proof(30)
	qa.ID = a
	js, _ = json.Marshal([]probe{qa})
	if _, e := p.Admit(string(js)); e != nil {
		t.Fatal(e)
	}
	path, e := p.Original(a)
	if e != nil {
		t.Fatal(e)
	}
	if e = os.WriteFile(path, []byte("changed data"), 0600); e != nil {
		t.Fatal(e)
	}
	if _, e = p.Admit(string(js)); e == nil {
		t.Fatal("changed original admitted")
	}
	if _, e = p.Original(a); e == nil {
		t.Fatal("changed original previewed")
	}
	if len(stateFor(t, p).Missing) != 1 {
		t.Fatal("missing original not shown")
	}
	outside := filepath.Join(t.TempDir(), "external")
	if e = os.WriteFile(outside, []byte("keep"), 0600); e != nil {
		t.Fatal(e)
	}
	if e = s.RemoveStage(outside); e == nil {
		t.Fatal("accepted arbitrary removal")
	}
	if e = p.Pack(outside); e == nil {
		t.Fatal("accepted arbitrary destination")
	}
	if _, e = s.ImportPackage(outside); e == nil {
		t.Fatal("accepted arbitrary import")
	}
	if b, e := os.ReadFile(outside); e != nil || string(b) != "keep" {
		t.Fatal("external data changed")
	}
	if _, e = p.Original("../external"); e == nil {
		t.Fatal("traversal accepted")
	}
}
func TestStageRecoveryBoundedAndProofProfile(t *testing.T) {
	s := testStore(t)
	keep, e := s.MakeStage(false)
	if e != nil {
		t.Fatal(e)
	}
	old, e := s.MakeStage(false)
	if e != nil {
		t.Fatal(e)
	}
	if e = os.WriteFile(keep, []byte("verified"), 0600); e != nil {
		t.Fatal(e)
	}
	outside := filepath.Join(t.TempDir(), "original")
	if e = os.WriteFile(outside, []byte("untouched"), 0600); e != nil {
		t.Fatal(e)
	}
	link, e := s.MakeStage(true)
	if e != nil {
		t.Fatal(e)
	}
	if e = os.Symlink(outside, link); e != nil {
		t.Fatal(e)
	}
	if e = s.SweepStages(keep); e != nil {
		t.Fatal(e)
	}
	if _, e = os.Lstat(old); !os.IsNotExist(e) {
		t.Fatal("old stage retained", e)
	}
	if b, e := os.ReadFile(keep); e != nil || string(b) != "verified" {
		t.Fatal("pending save removed", e)
	}
	if b, e := os.ReadFile(outside); e != nil || string(b) != "untouched" {
		t.Fatal("linked original changed", e)
	}
	if _, e = s.StageDigest(link); e == nil {
		t.Fatal("linked file accepted")
	}
	if e = s.RemoveStage(link); e == nil {
		t.Fatal("linked path accepted")
	}
	if l := safeLabel(strings.Repeat("★", 100)); len(l) > 256 {
		t.Fatal("nonportable title")
	}
	p := newWorking(t, s)
	proof := proof(30)
	proof.Width = 1920
	b, _ := json.Marshal(proof)
	if e = p.AddVideo(keep, "wrong geometry", string(b)); e == nil {
		t.Fatal("unsupported source geometry admitted")
	}
	if count := len(stateFor(t, p).Document.Clips); count != 0 {
		t.Fatal("invalid import changed timeline")
	}
	if _, e = (&Store{}).MakeStage(false); e == nil {
		t.Fatal("empty store created a stage")
	}
	if _, e = (&Project{}).State(); e == nil {
		t.Fatal("empty project accepted")
	}
}
