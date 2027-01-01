package trimtools

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"fmt"
	"testing"
)

func archive(t *testing.T, names []string) ([]byte, string) {
	t.Helper()
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	for _, n := range names {
		w, e := z.Create(n)
		if e != nil {
			t.Fatal(e)
		}
		if _, e = w.Write([]byte("synthetic " + n)); e != nil {
			t.Fatal(e)
		}
	}
	if e := z.Close(); e != nil {
		t.Fatal(e)
	}
	return b.Bytes(), fmt.Sprintf("%x", sha256.Sum256(b.Bytes()))
}
func TestPublisherGateAndToolPair(t *testing.T) {
	a, b := bin+"ffmpeg.exe", bin+"ffprobe.exe"
	v, pin := archive(t, []string{a, b, "ignored/docs"})
	if _, e := Approved(bytes.NewReader(v), int64(len(v))); e == nil {
		t.Fatal("unapproved archive accepted")
	}
	p, e := approved(bytes.NewReader(v), int64(len(v)), pin)
	if e != nil {
		t.Fatal(e)
	}
	x, y := []byte("synthetic "+a), []byte("synthetic "+b)
	if !p.FFmpeg.Matches(bytes.NewReader(x), int64(len(x))) || !p.FFprobe.Matches(bytes.NewReader(y), int64(len(y))) {
		t.Fatal("exact executables refused")
	}
	for _, d := range [][]byte{[]byte("wrong"), append(append([]byte{}, x...), 0), x[:len(x)-1], append([]byte{'x'}, x[1:]...)} {
		if p.FFmpeg.Matches(bytes.NewReader(d), int64(len(x))) {
			t.Fatal("changed material accepted")
		}
	}
	for _, ns := range [][]string{{a}, {b}, {a, a, b}, {"other/ffmpeg.exe", b}, {a, bin + "FFPROBE.EXE"}} {
		raw, pin := archive(t, ns)
		if _, e := approved(bytes.NewReader(raw), int64(len(raw)), pin); e == nil {
			t.Fatal("bad entries", ns)
		}
	}
	for _, v := range []int64{-1, 0, MaxArchive + 1} {
		if _, e := Approved(nil, v); e == nil {
			t.Fatal("invalid size")
		}
	}
}
