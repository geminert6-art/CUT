package stylev2

import (
	"bytes"
	"encoding/json"
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/geminert6-art/cut/timeline"
)

func captionTime(n, d int64) timeline.Time { t, _ := timeline.NewTime(n, d); return t }
func sampleTrack(t *testing.T) Track {
	t.Helper()
	b, e := os.ReadFile("testdata/styled-track.json")
	if e != nil {
		t.Fatal(e)
	}
	v, e := Decode(b, captionTime(2, 1))
	if e != nil {
		t.Fatal(e)
	}
	return v
}
func TestExactCuePatchAndUnchangedEffects(t *testing.T) {
	original := sampleTrack(t)
	c := original.Cues[0]
	duration := captionTime(2, 1)
	b, e := EditCue(original, duration, "change", c.ID, []byte(`{"text":"Second light","start":{"numerator":0,"denominator":1}}`))
	if e != nil {
		t.Fatal(e)
	}
	changed, e := Decode(b, duration)
	if e != nil || changed.Cues[0].Text != "Second light" || changed.Cues[0].Start != captionTime(0, 1) || changed.Cues[0].End != c.End || !reflect.DeepEqual(changed.Cues[0].Style, c.Style) || original.Cues[0].Text != "First light" {
		t.Fatalf("%#v %v", changed, e)
	}
	for _, input := range []string{`{"text":"a","text":"b"}`, `{"style":{"fontId":"other"}}`, `{"start":{"numerator":0,"numerator":1,"denominator":1}}`, `{"id":"none"}`, `{"text":null}`, `{}`, `{"end":{"numerator":1,"denominator":100}}`} {
		if _, e := EditCue(original, duration, "change", c.ID, []byte(input)); e == nil {
			t.Fatalf("accepted %s", input)
		}
	}
	c.ID = "10000000-0000-4000-8000-000000000138"
	overlap, _ := json.Marshal(c)
	if _, e = EditCue(original, duration, "add", c.ID, overlap); e == nil {
		t.Fatal("overlap accepted")
	}
	c.Start = captionTime(1, 1)
	c.End = captionTime(3, 2)
	full, _ := json.Marshal(c)
	b, e = EditCue(original, duration, "add", c.ID, full)
	if e != nil {
		t.Fatal(e)
	}
	added, _ := Decode(b, duration)
	if len(added.Cues) != 2 || added.Cues[0].ID != original.Cues[0].ID {
		t.Fatal("not ordered by time")
	}
	out, e := EditCue(added, duration, "delete", c.ID, nil)
	canon, _ := original.CanonicalBytes(duration)
	if e != nil || !bytes.Equal(canon, out) {
		t.Fatal("deletion changed other cue", e)
	}
}
func TestExtendedSidecarExplicitLossAndTiming(t *testing.T) {
	tr := sampleTrack(t)
	base, _ := json.Marshal(tr.Cues[0].Style)
	d := captionTime(14400, 1)
	for _, q := range []struct{ f, text string }{{"srt", "1\n03:00:00,200 --> 03:00:01,210\nNew light\n\n"}, {"vtt", "WEBVTT\n\n03:00:00.200 --> 03:00:01.210\nA &amp; B\n\n"}} {
		b, e := ImportPlain([]byte(q.text), q.f, base, d)
		if e != nil {
			t.Fatal(e)
		}
		doc, e := Decode(b, d)
		if e != nil || !reflect.DeepEqual(doc.Cues[0].Style, tr.Cues[0].Style) {
			t.Fatal("lost import styling", e)
		}
		ex, e := ExportPlain(doc, q.f, "exact", true, d)
		if e != nil || ex.Text != q.text || ex.RoundedBoundaries != 0 || ex.StylesIncluded {
			t.Fatal("plain roundtrip failed", ex, e)
		}
	}
	if _, e := ExportPlain(tr, "srt", "exact", true, d); e == nil {
		t.Fatal("sub-millisecond conversion silent")
	}
	if _, e := ExportPlain(tr, "srt", "nearest-ms", false, d); e == nil {
		t.Fatal("style loss unacknowledged")
	}
	ex, e := ExportPlain(tr, "srt", "nearest-ms", true, d)
	if e != nil || ex.RoundedBoundaries != 2 || !strings.Contains(ex.Text, "00:00:00,008 --> 00:00:00,042") {
		t.Fatal(ex, e)
	}
	for _, q := range []struct{ f, text string }{{"srt", "1\n00:00:00,110 --> 00:00:01,000\n<i>No</i>\n"}, {"vtt", "WEBVTT\n\nnamed\n00:00:00.100 --> 00:00:01.000\nNo\n"}, {"vtt", "WEBVTT\n\n00:00:00.100 --> 00:00:01.000 align:start\nNo\n"}, {"vtt", "WEBVTT\n\nSTYLE\n::cue{}\n"}} {
		if _, e := ImportPlain([]byte(q.text), q.f, base, d); e == nil {
			t.Fatalf("accepted unsupported %s", q.text)
		}
	}
	if _, e = ImportPlain([]byte(""), "srt", json.RawMessage(`{"fontId":"x"}`), d); e == nil {
		t.Fatal("incomplete style accepted on empty import")
	}
	tr.Cues[0].Start = captionTime(1, 5000)
	tr.Cues[0].End = captionTime(1, 4000)
	tr.Cues[0].Style.Animation.Keyframes = []Keyframe{}
	if _, e = ExportPlain(tr, "vtt", "nearest-ms", true, d); e == nil {
		t.Fatal("rounding silently deleted tiny cue")
	}
}
