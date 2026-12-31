package timeline2

import (
	"context"
	"encoding/json"
	"github.com/geminert6-art/cut/timeline"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"testing"
)

func audioST(n int64) Time { v, _ := timeline.NewTime(n, 48000); return v }
func audioEditDoc() Document {
	d := recDoc(1280, 720, 60, sec(30), sec(30))
	for i := 0; i < 2; i++ {
		asset := recID(71 + i)
		d.Sources = append(d.Sources, Source{AssetID: asset, Audio: &Audio{Stream: 0, Codec: "pcm_s16le", Channels: 2, SampleRate: 48000, StartOffset: zero, DurationSamples: 48000}})
		c := Clip{ID: recID(81 + i), AssetID: asset, At: audioST(int64(i) * 12000), Start: zero, End: audioST(24000), Speed: one, Enabled: true, Audio: &AudioEdit{GainMilliDB: -6000, PanPermille: 500, FadeIn: audioST(4800), FadeOut: audioST(2400), RateMode: "none"}}
		d.Tracks = append(d.Tracks, Track{ID: recID(91 + i), Name: "Audio", Kind: "audio", Enabled: true, Clips: []Clip{c}})
	}
	return d
}
func TestAudioExactTypedPlanEffectsAndStrictLegacy(t *testing.T) {
	d := audioEditDoc()
	p, e := d.AudioMixPlan()
	if e != nil {
		t.Fatal(e)
	}
	if len(p.Audio) != 2 || p.Audio[0].PanPermille != 500 || p.Audio[0].FadeInSamples != 4800 || p.Audio[0].FadeOutSamples != 2400 || p.Audio[0].OutputEndSample != 24000 || p.Audio[1].OutputStartSample != 12000 || p.Audio[1].GainMilliDB != -6000 {
		t.Fatal(p.Audio)
	}
	if _, e = d.DirectVisualCutPlan(); e != nil {
		t.Fatal(e)
	}
	if _, e = d.DirectCutPlan(); e == nil {
		t.Fatal("legacy path silently discarded mix effects")
	}
	c := d.Tracks[1].Clips[0]
	a := *c.Audio
	a.Muted = true
	a.GainMilliDB = 12000
	a.PanPermille = -1000
	cmd := Command{Op: "set-audio", ClipID: c.ID, Audio: &a}
	b, e := cmd.Bytes()
	if e != nil {
		t.Fatal(e)
	}
	parsed, e := ParseCommand(b)
	if e != nil || !reflect.DeepEqual(parsed, cmd) {
		t.Fatal(e, parsed)
	}
	edit, e := parsed.edit()
	if e != nil {
		t.Fatal(e)
	}
	pin, e := d.Digest()
	if e != nil {
		t.Fatal(e)
	}
	updated, e := d.Apply(pin, edit)
	if e != nil || *updated.Tracks[1].Clips[0].Audio != a || d.Tracks[1].Clips[0].Audio.Muted {
		t.Fatal(e)
	}
	pp, e := updated.Plan()
	if e != nil || !pp.Audio[0].Muted {
		t.Fatal(pp.Audio, e)
	}
	for _, mutate := range []func(*AudioEdit){
		func(a *AudioEdit) { a.GainMilliDB = 12001 }, func(a *AudioEdit) { a.GainMilliDB = -60001 }, func(a *AudioEdit) { a.PanPermille = 1001 }, func(a *AudioEdit) { a.FadeOut = Time{Numerator: 1, Denominator: 999} }, func(a *AudioEdit) { a.FadeIn = audioST(24000) }, func(a *AudioEdit) { a.RateMode = "pitch" },
	} {
		bad := *c.Audio
		mutate(&bad)
		if _, e = d.Apply(pin, SetAudio(c.ID, bad)); e == nil {
			t.Fatalf("accepted invalid audio edit %+v", bad)
		}
	}
	if _, e = d.Apply(pin, SetAudio(d.Tracks[0].Clips[0].ID, a)); e == nil {
		t.Fatal("wrong clip kind accepted")
	}
	if _, e = d.Apply(pin, TrimClip(c.ID, zero, audioST(1000))); e == nil {
		t.Fatal("trim discarded fades")
	}
	if _, e = d.Apply(pin, SplitClip(c.ID, recID(111), audioST(12000))); e == nil {
		t.Fatal("split silently duplicated a fade")
	}
	badDoc := audioEditDoc()
	badDoc.Tracks[1].Locked = true
	lockPin, e := badDoc.Digest()
	if e != nil {
		t.Fatal(e)
	}
	if _, e = badDoc.Apply(lockPin, SetAudio(c.ID, a)); e == nil {
		t.Fatal("edited locked audio track")
	}
	same := audioEditDoc()
	same.Tracks[1].Clips[0].Audio = &AudioEdit{FadeIn: zero, FadeOut: zero, RateMode: "none"}
	same.Tracks[2].Clips[0].Audio = &AudioEdit{FadeIn: zero, FadeOut: zero, RateMode: "none"}
	if q, e := same.Plan(); e != nil {
		t.Fatal(e)
	} else {
		v, _ := json.Marshal(q.Audio[0])
		var m map[string]any
		_ = json.Unmarshal(v, &m)
		if _, ok := m["panPermille"]; ok {
			t.Fatal("old zero effect plan bytes changed")
		}
	}
}
func TestAudioCommandPersistentUndoRedo(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("native Linux timeline journal")
	}
	ctx := context.Background()
	dir := t.TempDir()
	if e := os.Chmod(dir, 0700); e != nil {
		t.Fatal(e)
	}
	d := audioEditDoc()
	j, e := InitJournal(ctx, filepath.Join(dir, "journal"), recID(220), recID(221), d)
	if e != nil {
		t.Fatal(e)
	}
	h, e := j.Head()
	if e != nil {
		t.Fatal(e)
	}
	changed := *d.Tracks[1].Clips[0].Audio
	changed.PanPermille = -331
	changed.Muted = true
	next, e := j.Apply(ctx, h.RevisionID, Command{Op: "set-audio", ClipID: d.Tracks[1].Clips[0].ID, Audio: &changed})
	if e != nil {
		t.Fatal(e)
	}
	j.Close()
	j, e = OpenJournal(ctx, filepath.Join(dir, "journal"))
	if e != nil {
		t.Fatal(e)
	}
	defer j.Close()
	now, e := j.Document()
	if e != nil || *now.Tracks[1].Clips[0].Audio != changed {
		t.Fatal("effects lost on reopen", e)
	}
	u, e := j.Undo(ctx, next.RevisionID)
	if e != nil || u.DocumentSHA256 != h.DocumentSHA256 {
		t.Fatal("effects undo", e)
	}
	r, e := j.Redo(ctx, u.RevisionID)
	if e != nil || r.DocumentSHA256 != next.DocumentSHA256 || r.RevisionID == next.RevisionID {
		t.Fatal("effects redo", e)
	}
}
