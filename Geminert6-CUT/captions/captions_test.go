package captions

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func fixture(t *testing.T) Track {
	t.Helper()
	x, e := Empty().Insert(Cue{500, 1400, "First scene.\nA second line."}, 3000)
	if e != nil {
		t.Fatal(e)
	}
	x, e = x.Insert(Cue{1400, 2500, "Second scene."}, 3000)
	if e != nil {
		t.Fatal(e)
	}
	return x
}
func TestRoundTripAndBoundaries(t *testing.T) {
	x := fixture(t)
	for _, f := range []string{"srt", "vtt"} {
		b, e := x.Sidecar(f, 3000)
		if e != nil {
			t.Fatal(e)
		}
		y, e := ParseSidecar(b, f, 3000)
		if e != nil || !reflect.DeepEqual(x, y) {
			t.Fatalf("%s roundtrip %v %+v", f, e, y)
		}
	}
	b, e := x.Encode(3000)
	if e != nil {
		t.Fatal(e)
	}
	y, e := Decode(b, 3000)
	if e != nil || !reflect.DeepEqual(x, y) {
		t.Fatal(e, y)
	}
	for _, q := range []struct {
		ms   int64
		want string
	}{{499, ""}, {500, "First scene.\nA second line."}, {1399, "First scene.\nA second line."}, {1400, "Second scene."}, {2499, "Second scene."}, {2500, ""}} {
		c, ok := x.At(q.ms)
		if ok != (q.want != "") || c.Text != q.want {
			t.Fatalf("wrong half-open caption at %d", q.ms)
		}
	}
}
func TestTransactionalEditing(t *testing.T) {
	x := fixture(t)
	if y, e := x.Insert(Cue{1300, 1500, "overlap"}, 3000); e == nil || !reflect.DeepEqual(x, y) {
		t.Fatal("overlap did not preserve original")
	}
	if y, e := x.Replace(0, Cue{0, 1600, "overlap"}, 3000); e == nil || !reflect.DeepEqual(x, y) {
		t.Fatal("invalid replacement changed original")
	}
	y, e := x.Replace(0, Cue{0, 1400, "revised"}, 3000)
	if e != nil || y.Cues[0].Text != "revised" || x.Cues[0].Text == "revised" {
		t.Fatal("replacement not independent")
	}
	y, e = y.Remove(1, 3000)
	if e != nil || len(y.Cues) != 1 || len(x.Cues) != 2 {
		t.Fatal("remove failed")
	}
	y, e = y.Remove(0, 3000)
	if e != nil || len(y.Cues) != 0 || y.Cues == nil {
		t.Fatal("empty track failed")
	}
}
func TestPlainTextAndInvalidCaptions(t *testing.T) {
	x, e := Empty().Insert(Cue{0, 1000, "Use < and > & plain quotes '"}, 2000)
	if e != nil {
		t.Fatal(e)
	}
	b, e := x.Sidecar("vtt", 2000)
	if e != nil || !strings.Contains(string(b), "&lt;") {
		t.Fatal("VTT escape missing")
	}
	y, e := ParseSidecar(b, "vtt", 2000)
	if e != nil || !reflect.DeepEqual(x, y) {
		t.Fatal(e, y)
	}
	if _, e = x.Sidecar("srt", 2000); e == nil {
		t.Fatal("SRT ambiguous tags not rejected")
	}
	bad := []string{"WEBVTT\n\n00:00:00.000 --> 00:00:01.000 align:start\nWords\n", "WEBVTT\n\nSTYLE\n::cue {color:red}\n", "WEBVTT\n\n00:00:00.000 --> 00:00:01.000\n<b>Styled</b>\n", "WEBVTT\n\n00:00:00.000 --> 00:00:04.000\nToo long\n", "WEBVTT\n\n00:00:00.000 --> 00:00:01.000\nA\n\n00:00:00.999 --> 00:00:02.000\nB\n"}
	for _, s := range bad {
		if _, e = ParseSidecar([]byte(s), "vtt", 2000); e == nil {
			t.Fatalf("invalid accepted: %q", s)
		}
	}
	if _, e = Decode([]byte(`{"version":1,"cues":[],"unknown":true}`), 2000); e == nil {
		t.Fatal("unknown key accepted")
	}
	if _, e = Decode([]byte(`{"version":1,"cues":[]}{} `), 2000); e == nil {
		t.Fatal("trailing content accepted")
	}
	if _, e = ParseSidecar([]byte("\xef\xbb\xbf1\r\n00:00:00,000 --> 00:00:01,000\r\nText\r\n"), "srt", 2000); e != nil {
		t.Fatal(e)
	}
}

// Real FFmpeg/ffprobe checks confirm a standard external editor/media tool
// parses generated captions and muxes both timings correctly.
func TestActualCaptionMux(t *testing.T) {
	ff, e := exec.LookPath("ffmpeg")
	if e != nil {
		t.Skip("separate FFmpeg unavailable")
	}
	fp, e := exec.LookPath("ffprobe")
	if e != nil {
		t.Skip("separate FFprobe unavailable")
	}
	x := fixture(t)
	dir := t.TempDir()
	for _, f := range []string{"srt", "vtt"} {
		b, e := x.Sidecar(f, 3000)
		if e != nil {
			t.Fatal(e)
		}
		sub := filepath.Join(dir, "caption."+f)
		if e = os.WriteFile(sub, b, 0600); e != nil {
			t.Fatal(e)
		}
		video := filepath.Join(dir, "clip-"+f+".mkv")
		out, e := exec.Command(ff, "-v", "error", "-nostdin", "-n", "-f", "lavfi", "-i", "testsrc2=size=160x90:rate=30:duration=3", "-i", sub, "-map", "0:v:0", "-map", "1:s:0", "-c:v", "libx264", "-preset", "fast", "-c:s", "srt", video).CombinedOutput()
		if e != nil {
			t.Fatalf("media mux failed %v %s", e, out)
		}
		out, e = exec.Command(fp, "-v", "error", "-select_streams", "s:0", "-show_packets", "-show_entries", "packet=pts_time,duration_time", "-of", "json", video).Output()
		if e != nil {
			t.Fatal(e)
		}
		var q struct {
			Packets []struct {
				PTS      string `json:"pts_time"`
				Duration string `json:"duration_time"`
			} `json:"packets"`
		}
		if e = json.Unmarshal(out, &q); e != nil || len(q.Packets) != 2 || q.Packets[0].PTS != "0.500000" || q.Packets[0].Duration != "0.900000" || q.Packets[1].PTS != "1.400000" || q.Packets[1].Duration != "1.100000" {
			t.Fatalf("%s caption packet mismatch: %s (%v)", f, out, e)
		}
		t.Logf("%s actual mux timing %s/%s and %s/%s", f, q.Packets[0].PTS, q.Packets[0].Duration, q.Packets[1].PTS, q.Packets[1].Duration)
	}
}
