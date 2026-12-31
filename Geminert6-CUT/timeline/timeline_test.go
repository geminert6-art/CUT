package timeline

import (
	"bytes"
	"encoding/json"
	"errors"
	"math/rand"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func must(t *testing.T, e error) {
	t.Helper()
	if e != nil {
		t.Fatal(e)
	}
}
func fixtureBytes(t *testing.T, d Document) []byte {
	t.Helper()
	b, e := d.Bytes()
	must(t, e)
	return b
}
func TestTwelveSecondAcceptance(t *testing.T) {
	d := AcceptanceFixture()
	p, e := d.Plan()
	must(t, e)
	if p.Frames != 360 || p.Samples != 576000 {
		t.Fatalf("unexpected count %+v", p)
	}
	for i, s := range p.Segments {
		if s.OutputEndFrame != []int64{90, 240, 360}[i] || s.OutputEndSample != []int64{144000, 384000, 576000}[i] {
			t.Fatal("wrong boundary")
		}
		for n := s.OutputFirstFrame; n < s.OutputEndFrame; n++ {
			f, e := SourceFrameAt(s, *d.Sources[i].Video, n, d.FrameRate)
			must(t, e)
			if f != s.SourceFirstFrame+n-s.OutputFirstFrame {
				t.Fatalf("wrong source frame %d", f)
			}
		}
	}
	for _, s := range p.Segments {
		if s.OriginalAudio == nil || s.OriginalAudio.SourceEndSample-s.OriginalAudio.SourceStartSample != s.OutputEndSample-s.OutputFirstSample {
			t.Fatal("audio cut mismatch")
		}
	}
	raw := fixtureBytes(t, d)
	again, e := Parse(raw)
	must(t, e)
	if !bytes.Equal(raw, fixtureBytes(t, again)) {
		t.Fatal("noncanonical")
	}
}
func TestFractionalTwoMinutes(t *testing.T) {
	d := FractionalFixture()
	p, e := d.Plan()
	must(t, e)
	if p.Frames != 3600 || p.Samples != 5765760 {
		t.Fatalf("fractional drift: %d/%d", p.Frames, p.Samples)
	}
	expected := []int64{1923522, 3845442, 5765760}
	for i, s := range p.Segments {
		if s.OutputEndSample != expected[i] {
			t.Fatalf("bad cumulative sample rounding %d != %d", s.OutputEndSample, expected[i])
		}
	}
	for i, s := range p.Segments {
		f, e := SourceFrameAt(s, *d.Sources[i].Video, s.OutputEndFrame-1, d.FrameRate)
		must(t, e)
		if f != s.SourceEndFrame-1 {
			t.Fatal("lost fractional end frame")
		}
	}
}
func TestRationalValidity(t *testing.T) {
	for _, r := range []Time{{1, 0}, {0, 2}, {2, 2}, {1, -1}, {maxInt + 1, 1}, {1, maxDenominator + 1}} {
		if r.Valid() {
			t.Fatalf("accepted unreduced/invalid time %v", r)
		}
	}
	q, e := NewTime(2002, 60000)
	must(t, e)
	if q != (Time{1001, 30000}) {
		t.Fatal(q)
	}
	q, e = q.Add(Time{1001, 30000})
	must(t, e)
	if q != (Time{1001, 15000}) {
		t.Fatal(q)
	}
	if _, e = NewTime(maxInt, 1); e != nil {
		t.Fatal(e)
	}
	if _, e = (Time{maxInt, 1}).Add(Time{1, 1}); e == nil {
		t.Fatal("overflow accepted")
	}
}
func TestTransactionalEdits(t *testing.T) {
	d := AcceptanceFixture()
	baseline := fixtureBytes(t, d)
	id := d.Clips[0].ID
	if e := d.Trim(id, Time{0, 0}, Time{1, 1}); e == nil {
		t.Fatal("bad trim accepted")
	}
	if !bytes.Equal(baseline, fixtureBytes(t, d)) {
		t.Fatal("failed edit mutated")
	}
	must(t, d.Trim(id, Time{1, 1}, Time{3, 1}))
	p, e := d.Plan()
	must(t, e)
	if p.Frames != 330 {
		t.Fatal("trim not applied")
	}
	must(t, d.Split(id, Time{2, 1}, fixtureID(500)))
	p, e = d.Plan()
	must(t, e)
	if p.Frames != 330 || len(d.Clips) != 4 || d.Clips[0].End != d.Clips[1].Start || d.Clips[1].ID != fixtureID(500) {
		t.Fatal("split changed duration/order")
	}
	must(t, d.Reorder(id, 3))
	if d.Clips[3].ID != id {
		t.Fatal("reorder not applied")
	}
	must(t, d.Audio(id, true, -7000))
	p, e = d.Plan()
	must(t, e)
	if p.Segments[3].OriginalAudio != nil {
		t.Fatal("mute leaked original track")
	}
	must(t, d.Audio(id, false, -7000))
	p, e = d.Plan()
	must(t, e)
	if p.Segments[3].OriginalAudio.GainMilliDB != -7000 {
		t.Fatal("gain lost")
	}
	if e := d.Split(id, d.Clips[3].Start, fixtureID(510)); e == nil {
		t.Fatal("split at start accepted")
	}
	must(t, d.Remove(id))
	if len(d.Clips) != 3 {
		t.Fatal("remove failed")
	}
}
func TestVFRRotationAndSilence(t *testing.T) {
	d := AcceptanceFixture()
	v := d.Sources[0].Video
	v.Timing = "vfr"
	v.FrameRate = nil
	v.PTS = []Time{{0, 1}, {1, 2}, {1, 1}, {4, 3}, {2, 1}, {3, 1}, {7, 2}}
	v.Rotation = 90
	d.Sources[0].Audio = nil
	p, e := d.Plan()
	must(t, e)
	s := p.Segments[0]
	if s.Rotation != 90 || s.OriginalAudio != nil || s.SourceFirstFrame != 1 || s.SourceEndFrame != 6 {
		t.Fatalf("VFR selection %+v", s)
	}
	for n := s.OutputFirstFrame; n < s.OutputEndFrame; n++ {
		f, e := SourceFrameAt(s, *v, n, d.FrameRate)
		must(t, e)
		if f < 1 || f >= 6 {
			t.Fatal("discarded VFR frame chosen")
		}
	}
	v.PTS[2] = v.PTS[1]
	if e := d.Validate(); e == nil {
		t.Fatal("duplicate PTS")
	}
}
func TestVoiceoverAndOffsets(t *testing.T) {
	d := AcceptanceFixture()
	voice := Source{AssetID: fixtureID(99), Audio: &Audio{5, "pcm_s16le", 2, 48000, Time{0, 1}, Time{3, 1}}}
	d.Sources = append(d.Sources, voice)
	must(t, d.SetVoiceover(&Voiceover{voice.AssetID, Time{1, 1}, Time{3, 1}, Time{2, 1}, false, -3000}))
	d.Sources[0].Audio.StartOffset = Time{1, 1}
	p, e := d.Plan()
	must(t, e)
	a := p.Segments[0].OriginalAudio
	if a.OutputStartSample != 24000 || a.SourceStartSample != 0 {
		t.Fatal("audio offset incorrect")
	}
	if p.Voiceover == nil || p.Voiceover.OutputStartSample != 96000 || p.Voiceover.OutputEndSample != 192000 || p.Voiceover.SourceStartSample != 48000 || p.Voiceover.Stream != 5 {
		t.Fatal("voiceover incorrect")
	}
	d.Voiceover.Muted = true
	p, e = d.Plan()
	must(t, e)
	if p.Voiceover != nil {
		t.Fatal("muted voiceover emitted")
	}
	d.Voiceover.Muted = false
	before := fixtureBytes(t, d)
	x := *d.Voiceover
	x.At = Time{11, 1}
	if e := d.SetVoiceover(&x); e == nil || !bytes.Equal(before, fixtureBytes(t, d)) {
		t.Fatal("voiceover extends silently")
	}
}
func TestRejectInvalidDocuments(t *testing.T) {
	raw := string(fixtureBytes(t, AcceptanceFixture()))
	cases := map[string]string{
		"duplicate":           strings.Replace(raw, `"schemaMajor":1`, `"schemaMajor":1,"schemaMajor":1`, 1),
		"unknown track":       strings.Replace(raw, `"schemaMajor":1`, `"schemaMajor":1,"tracks":[]`, 1),
		"unknown clip member": strings.Replace(raw, `"muted":false`, `"muted":false,"hiddenTrack":1`, 1),
		"integer exponent":    strings.Replace(raw, `"sampleRate":48000`, `"sampleRate":48e3`, 1),
		"omitted boolean":     strings.Replace(raw, `,"muted":false`, "", 1),
		"case alias":          strings.Replace(raw, `"schemaMajor"`, `"SchemaMajor"`, 1),
		"path":                strings.Replace(raw, fixtureID(1), "/private/origin.mov", 1),
		"wrong profile":       strings.Replace(raw, Profile, "cut.baseline.2", 1),
		"trailing":            raw + "{}",
		"null":                strings.Replace(raw, `"muted":false`, `"muted":null`, 1),
		"out of range":        strings.Replace(raw, `"gainMilliDb":0`, `"gainMilliDb":12001`, 1),
		"unreduced":           strings.Replace(raw, `"denominator":1,"numerator":30`, `"denominator":2,"numerator":60`, 1),
	}
	for n, v := range cases {
		t.Run(n, func(t *testing.T) {
			if v == raw {
				t.Fatal("ineffective test mutation")
			}
			if _, e := Parse([]byte(v)); e == nil {
				t.Fatal("invalid accepted")
			}
		})
	}
	for i, mut := range []func(*Document){func(d *Document) { d.Clips[0].End = Time{7, 1} }, func(d *Document) { d.Clips[0].Start = Time{1, 7} }, func(d *Document) { d.Sources[1].AssetID = d.Sources[0].AssetID }, func(d *Document) { d.Clips[1].ID = d.Clips[0].ID }, func(d *Document) { d.Sources[0].Audio.Stream = 0 }, func(d *Document) { d.FrameRate = Time{60, 1} }, func(d *Document) { d.Clips[0].Start = Time{1, 30000}; d.Clips[0].End = Time{2, 30000} }} {
		d := AcceptanceFixture()
		mut(&d)
		if e := d.Validate(); e == nil {
			t.Fatalf("invalid source/clip %d accepted", i)
		}
	}
}
func TestExportAdmissionAndOutputEvidence(t *testing.T) {
	d := AcceptanceFixture()
	h := HostProfile{true, true, true, true, true, true, true}
	expected := map[string]string{}
	probes := []AssetProbe{}
	for _, s := range d.Sources {
		expected[s.AssetID] = strings.Repeat("a", 64)
		probes = append(probes, AssetProbe{s.AssetID, expected[s.AssetID], true, s.Video, s.Audio})
	}
	p, e := d.RequireExport(expected, probes, h)
	must(t, e)
	q := OutputEvidence{"h264", "aac", "mp4", 1, 1, 0, 1280, 720, 0, 48000, Time{30, 1}, 360, 576000, true, true, true}
	must(t, p.CheckOutput(q))
	q.OtherTracks = 1
	if e = p.CheckOutput(q); e == nil {
		t.Fatal("extra track accepted")
	}
	q.OtherTracks = 0
	q.NoHiddenSourceSamples = false
	if p.CheckOutput(q) == nil {
		t.Fatal("hidden frames accepted")
	}
	q.NoHiddenSourceSamples = true
	q.PresentedAudioSamples -= 1025
	if p.CheckOutput(q) == nil {
		t.Fatal("bad sample count accepted")
	}
	probes[0].Sha256 = ""
	if _, e = d.RequireExport(expected, probes, h); e == nil {
		t.Fatal("wrong relink accepted")
	}
	probes[0].Sha256 = expected[probes[0].AssetID]
	h.PhysicallyCuts = false
	if _, e = d.RequireExport(expected, probes, h); e == nil {
		t.Fatal("edit-list-only export approved")
	}
}
func TestJournalRecoveryUndoRedoAndStaleWrite(t *testing.T) {
	root := filepath.Join(t.TempDir(), "project")
	d := AcceptanceFixture()
	j, e := Init(root, "", d)
	must(t, e)
	initial := j.Head()
	old, e := Open(root)
	must(t, e)
	must(t, j.Apply(func(n *Document) error { return n.Trim(n.Clips[0].ID, Time{1, 1}, Time{3, 1}) }))
	second := j.Head()
	if second.Sequence != 2 || second.Parents[0] != initial.RevisionID || second.RevisionID == initial.RevisionID {
		t.Fatal("revision lineage")
	}
	e = old.Apply(func(n *Document) error { return n.Reorder(n.Clips[0].ID, 2) })
	if e == nil || old.Head().Sequence != 1 {
		t.Fatal("stale write overwrote committed edit")
	}
	e = j.Apply(func(n *Document) error { n.Clips = nil; return errors.New("fixture failure") })
	if e == nil || j.Head().RevisionID != second.RevisionID {
		t.Fatal("callback failure changed head")
	}
	must(t, os.WriteFile(filepath.Join(root, ".cut-stage-interrupted"), []byte("partial"), 0600))
	j, e = Open(root)
	must(t, e)
	must(t, j.Undo())
	u := j.Head()
	if !bytes.Equal(u.Timeline, initial.Timeline) || u.Parents[0] != second.RevisionID {
		t.Fatal("undo did not create child preserving original")
	}
	j, e = Open(root)
	must(t, e)
	must(t, j.Redo())
	if !bytes.Equal(j.Head().Timeline, second.Timeline) {
		t.Fatal("redo after reopen lost")
	}
	must(t, j.Undo())
	must(t, j.Apply(func(n *Document) error { return n.Audio(n.Clips[0].ID, true, 0) }))
	if j.Redo() == nil {
		t.Fatal("redo not cleared after edit")
	}
	oldBytes, e := os.ReadFile(filepath.Join(root, name(1)))
	must(t, e)
	parsed, e := parseSnapshot(oldBytes)
	must(t, e)
	if !reflect.DeepEqual(parsed, initial) {
		t.Fatal("initial revision overwritten")
	}
	// Last record corruption must be rejected, not quietly revert to prior head.
	f := filepath.Join(root, name(j.Head().Sequence))
	raw, e := os.ReadFile(f)
	must(t, e)
	var s Snapshot
	must(t, json.Unmarshal(raw, &s))
	s.Timeline = initial.Timeline
	b, e := json.Marshal(s)
	must(t, e)
	must(t, os.WriteFile(f, b, 0600))
	if _, e = Open(root); e == nil {
		t.Fatal("corrupt head accepted")
	}
}
func TestJournalNoClobberAndMutationResistance(t *testing.T) {
	base := t.TempDir()
	root := filepath.Join(base, "project")
	j, e := Init(root, "", AcceptanceFixture())
	must(t, e)
	if _, e = Init(root, "", AcceptanceFixture()); e == nil {
		t.Fatal("init replaced existing store")
	}
	head := j.Head()
	head.Timeline[0] = '?'
	if j.Head().Timeline[0] != '{' {
		t.Fatal("caller mutated source")
	}
	// A directory occupies the next commit path: simulate failed publication.
	must(t, os.Mkdir(filepath.Join(root, name(2)), 0700))
	old := j.Head()
	if e = j.Apply(func(d *Document) error { return d.Reorder(d.Clips[0].ID, 2) }); e == nil || j.Head().RevisionID != old.RevisionID {
		t.Fatal("failed publish changed head")
	}
	if _, e = Open(root); e == nil {
		t.Fatal("malformed generation silently ignored")
	}
}
func TestRandomSplitsPreserveTiming(t *testing.T) {
	rng := rand.New(rand.NewSource(787))
	for i := 0; i < 300; i++ {
		d := AcceptanceFixture()
		idx := rng.Intn(3)
		clip := d.Clips[idx]
		v := d.Sources[idx].Video
		s, e := d.Plan()
		must(t, e)
		q := s.Segments[idx]
		f := q.SourceFirstFrame + 1 + int64(rng.Intn(int(q.SourceEndFrame-q.SourceFirstFrame-1)))
		at, err := Frames(f, *v.FrameRate)
		must(t, err)
		must(t, d.Split(clip.ID, at, fixtureID(i+1000)))
		p, err := d.Plan()
		must(t, err)
		if p.Frames != s.Frames || p.Samples != s.Samples {
			t.Fatal("split changed cumulative time")
		}
		must(t, d.Reorder(clip.ID, len(d.Clips)-1))
		p, err = d.Plan()
		must(t, err)
		if p.Frames != s.Frames || p.Samples != s.Samples {
			t.Fatal("reorder changed cumulative time")
		}
	}
}
func FuzzDocumentNeverPanics(f *testing.F) {
	b, _ := AcceptanceFixture().Bytes()
	f.Add(b)
	f.Add([]byte(`{"schemaMajor":1}`))
	f.Fuzz(func(t *testing.T, x []byte) {
		if len(x) > 1<<20 {
			t.Skip()
		}
		d, e := Parse(x)
		if e != nil {
			return
		}
		out, e := d.Bytes()
		must(t, e)
		_, e = Parse(out)
		must(t, e)
		if len(d.Clips) > 0 {
			_, e = d.Plan()
			must(t, e)
		}
	})
}
