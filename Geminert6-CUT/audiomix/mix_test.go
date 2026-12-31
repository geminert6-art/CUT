package audiomix

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"github.com/geminert6-art/cut/timeline"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func sl(id string, srcA, srcB, outA, outB int64, g int) *timeline.AudioSlice {
	return &timeline.AudioSlice{AssetID: id, Stream: 0, SourceStartSample: srcA, SourceEndSample: srcB, OutputStartSample: outA, OutputEndSample: outB, GainMilliDB: g}
}
func pcm(samples [][2]int16) []byte {
	b := make([]byte, len(samples)*4)
	for i, p := range samples {
		binary.LittleEndian.PutUint16(b[i*4:], uint16(p[0]))
		binary.LittleEndian.PutUint16(b[i*4+2:], uint16(p[1]))
	}
	return b
}
func TestActualSamplePlacementGainAndClip(t *testing.T) {
	p := timeline.Plan{SampleRate: 48000, Samples: 8, Segments: []timeline.Segment{{OutputFirstSample: 0, OutputEndSample: 4, OriginalAudio: sl("original", 2, 4, 1, 3, 0)}, {OutputFirstSample: 4, OutputEndSample: 8}}, Voiceover: sl("voice", 4, 8, 2, 6, 0)}
	read := func(_ context.Context, s timeline.AudioSlice) ([]byte, error) {
		switch s.AssetID {
		case "original":
			return pcm([][2]int16{{1000, -1000}, {30000, -30000}}), nil
		case "voice":
			return pcm([][2]int16{{10000, -10000}, {1000, -1000}, {2000, -2000}, {3000, -3000}}), nil
		}
		return nil, errors.New("unexpected source")
	}
	var out bytes.Buffer
	st, e := Render(context.Background(), p, read, &out)
	want := pcm([][2]int16{{0, 0}, {1000, -1000}, {32767, -32768}, {1000, -1000}, {2000, -2000}, {3000, -3000}, {0, 0}, {0, 0}})
	if e != nil || !bytes.Equal(want, out.Bytes()) || st.Samples != 8 || st.ClippedChannelSamples != 2 {
		t.Fatal(st, e, out.Bytes())
	}
	p.Voiceover.GainMilliDB = -6000
	p.Segments[0].OriginalAudio.GainMilliDB = -6000
	out.Reset()
	st, e = Render(context.Background(), p, read, &out)
	if e != nil || st.ClippedChannelSamples != 0 {
		t.Fatal(st, e)
	}
	plus := int16(binary.LittleEndian.Uint16(out.Bytes()[8:]))
	minus := int16(binary.LittleEndian.Uint16(out.Bytes()[10:]))
	if plus != 20047 || minus != -20047 {
		t.Fatalf("unexpected real gain sum %d/%d", plus, minus)
	}
}
func TestExactSliceAndCancellation(t *testing.T) {
	p := timeline.Plan{SampleRate: 48000, Samples: 4, Segments: []timeline.Segment{{OutputFirstSample: 0, OutputEndSample: 4, OriginalAudio: sl("a", 0, 4, 0, 4, 0)}}}
	read := func(_ context.Context, _ timeline.AudioSlice) ([]byte, error) { return []byte{1, 2, 3}, nil }
	if _, e := Render(context.Background(), p, read, io.Discard); e == nil {
		t.Fatal("bad source length accepted")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, e := Render(ctx, p, read, io.Discard); !errors.Is(e, context.Canceled) {
		t.Fatal(e)
	}
	p.Segments[0].OutputFirstSample = 1
	if _, e := Render(context.Background(), p, read, io.Discard); e == nil {
		t.Fatal("noncontiguous plan accepted")
	}
}
func TestOriginalAndVoiceFromValidatedTimelinePlan(t *testing.T) {
	d := timeline.AcceptanceFixture()
	id, e := timeline.NewID()
	if e != nil {
		t.Fatal(e)
	}
	a := timeline.Source{AssetID: id, Audio: &timeline.Audio{Stream: 0, Codec: "pcm_s16le", Channels: 2, SampleRate: 48000, StartOffset: timeline.Time{Numerator: 0, Denominator: 1}, Duration: timeline.Time{Numerator: 1, Denominator: 1}}}
	d.Sources = append(d.Sources, a)
	d.Voiceover = &timeline.Voiceover{AssetID: id, Start: timeline.Time{Numerator: 0, Denominator: 1}, End: timeline.Time{Numerator: 1, Denominator: 1}, At: timeline.Time{Numerator: 2, Denominator: 1}}
	p, e := d.Plan()
	if e != nil {
		t.Fatal(e)
	}
	var out bytes.Buffer
	read := func(_ context.Context, s timeline.AudioSlice) ([]byte, error) {
		b := make([]byte, 4*(s.SourceEndSample-s.SourceStartSample))
		if s.AssetID == id {
			binary.LittleEndian.PutUint16(b[:2], 8000)
		}
		return b, nil
	}
	st, e := Render(context.Background(), p, read, &out)
	if e != nil || st.Samples != 576000 || len(out.Bytes()) != 576000*4 || binary.LittleEndian.Uint16(out.Bytes()[96000*4:]) != 8000 {
		t.Fatal(st, e)
	}
}

// Actual lossy AAC mux check uses generated click pulses only (no music).
func TestActualMixedMovieMux(t *testing.T) {
	ff, e := exec.LookPath("ffmpeg")
	if e != nil {
		t.Skip("separate FFmpeg unavailable")
	}
	fp, e := exec.LookPath("ffprobe")
	if e != nil {
		t.Skip("separate FFprobe unavailable")
	}
	p := timeline.Plan{SampleRate: 48000, Samples: 96000, Segments: []timeline.Segment{{OutputFirstSample: 0, OutputEndSample: 48000, OriginalAudio: sl("base", 0, 48000, 0, 48000, 0)}, {OutputFirstSample: 48000, OutputEndSample: 96000}}, Voiceover: sl("voice", 0, 24000, 48000, 72000, -6000)}
	read := func(_ context.Context, x timeline.AudioSlice) ([]byte, error) {
		b := make([]byte, (x.SourceEndSample-x.SourceStartSample)*4)
		for i := 9600; i < 9840; i++ {
			binary.LittleEndian.PutUint16(b[i*4:], 10000)
			v := int16(-10000)
			binary.LittleEndian.PutUint16(b[i*4+2:], uint16(v))
		}
		return b, nil
	}
	dir := t.TempDir()
	raw := filepath.Join(dir, "mix.pcm")
	f, e := os.Create(raw)
	if e != nil {
		t.Fatal(e)
	}
	st, e := Render(context.Background(), p, read, f)
	ce := f.Close()
	if e != nil || ce != nil || st.Samples != 96000 {
		t.Fatal(st, e, ce)
	}
	dest := filepath.Join(dir, "mixed.mp4")
	b, e := exec.Command(ff, "-v", "error", "-nostdin", "-n", "-f", "lavfi", "-i", "color=c=gray:s=160x90:r=30:d=2", "-f", "s16le", "-ar", "48000", "-ac", "2", "-i", raw, "-map", "0:v", "-map", "1:a", "-c:v", "libx264", "-c:a", "aac", "-b:a", "160k", "-t", "2", dest).CombinedOutput()
	if e != nil {
		t.Fatalf("actual mux failed: %v %s", e, b)
	}
	frames, e := exec.Command(fp, "-v", "error", "-count_frames", "-select_streams", "v:0", "-show_entries", "stream=nb_read_frames", "-of", "csv=p=0", dest).Output()
	if e != nil || strings.TrimSpace(string(frames)) != "60" {
		t.Fatal("decoded video frame count", string(frames), e)
	}
	decoded, e := exec.Command(ff, "-v", "error", "-i", dest, "-map", "0:a:0", "-f", "s16le", "-").Output()
	if e != nil || len(decoded)/4 < 96000-1024 || len(decoded)/4 > 96000+1024 {
		t.Fatal("decoded audio duration", len(decoded)/4, e)
	}
	peak := func(lo, hi int) (int, int) {
		best, where := 0, -1
		for i := lo; i < hi; i++ {
			x := int(int16(binary.LittleEndian.Uint16(decoded[i*4 : i*4+2])))
			if x < 0 {
				x = -x
			}
			if x > best {
				best, where = x, i
			}
		}
		return best, where
	}
	a, pa := peak(9400, 10000)
	v, pv := peak(57400, 58000)
	silent, _ := peak(76000, 90000)
	if a < 6000 || v < 2500 || v > a || silent > 128 || pa < 9500 || pa > 9900 || pv < 57500 || pv > 57900 {
		t.Fatalf("AAC timing/gain/silence mismatch: base %d@%d voice %d@%d silent %d", a, pa, v, pv, silent)
	}
	t.Logf("actual mixed mp4: 60 decoded frames; %d audio samples; pulse peaks %d@%d and %d@%d, later silence %d", len(decoded)/4, a, pa, v, pv, silent)
}
