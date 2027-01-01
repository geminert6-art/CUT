package main

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/geminert6-art/cut/streammedia"
	"github.com/geminert6-art/cut/timeline2"
)

func TestPairedReceiptRequiresExplicitNativeProfile(t *testing.T) {
	rate := timeline2.PilotOutput().FrameRate
	s := timeline2.Source{AssetID: "10000000-0000-4000-8000-000000000901", Video: &timeline2.Video{Stream: 0, Codec: "h264", Width: 1280, Height: 720, Color: "bt709", BitDepth: 8, PixelAspect: tm(1, 1), TimeBase: tm(1, 30000), DurationTicks: 48000, FrameCount: 48, Timing: "cfr", FrameRate: &rate}, Audio: &timeline2.Audio{Stream: 1, Codec: "aac", Channels: 2, SampleRate: 48000, StartOffset: tm(0, 1), DurationSamples: 76800}}
	r := highReceipt{Format: highReceiptFormat, Label: "Paired fixture", Source: s, SHA256: strings.Repeat("a", 64), Bytes: 1000, PCM: &streammedia.PCMEvidence{Samples: 76800, Bytes: 307200, SHA256: strings.Repeat("b", 64)}}
	b, e := json.Marshal(r)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = decodeHighReceipt(b, s); e == nil {
		t.Fatal("ordinary profile admitted combined source")
	}
	if _, e = decodeHighReceiptProfile(b, s, true); e != nil {
		t.Fatal("explicit paired receipt rejected", e)
	}
	for _, f := range []func(*highReceipt){func(r *highReceipt) { r.PCM = nil }, func(r *highReceipt) { r.PCM.Samples-- }, func(r *highReceipt) { r.Bytes = streammedia.NativePairedSourceBytes + 1 }, func(r *highReceipt) { r.Normalized = &highNormalized{} }, func(r *highReceipt) { r.StillProof = nil; r.Source.Audio.Codec = "pcm_s16le" }} {
		var bad highReceipt
		if e = json.Unmarshal(b, &bad); e != nil {
			t.Fatal(e)
		}
		f(&bad)
		raw, e := json.Marshal(bad)
		if e != nil {
			t.Fatal(e)
		}
		if _, e = decodeHighReceiptProfile(raw, bad.Source, true); e == nil {
			t.Fatal("invalid paired receipt accepted")
		}
	}
}

func TestPairedTrimRequestExactKeys(t *testing.T) {
	id := func(n string) string { return "10000000-0000-4000-8000-00000000090" + n }
	p := timeline2.PairedPilotTrim{AssetID: id("1"), VideoTrackID: id("2"), AudioTrackID: id("3"), VideoClipID: id("4"), AudioClipID: id("5"), GroupID: id("6"), FirstFrame: 0, EndFrameExclusive: 48}
	raw, e := json.Marshal(p)
	if e != nil {
		t.Fatal(e)
	}
	got, e := parsePairedTrim(raw)
	if e != nil || got != p {
		t.Fatal(got, e)
	}
	for _, replacement := range []string{`"firstFrame":null`, `"firstFrame":0.0`, `"firstFrame":0,"firstFrame":1`, `"firstFrame":-0`, `"firstFrame":0,"path":"forbidden"`} {
		b := strings.Replace(string(raw), `"firstFrame":0`, replacement, 1)
		if _, e = parsePairedTrim([]byte(b)); e == nil {
			t.Fatal("ambiguous paired request accepted")
		}
	}
}
