package streammedia

import (
	"bytes"
	"encoding/binary"
	"testing"
)

func TestTrimMP4ContainerEvidence(t *testing.T) {
	b := make([]byte, 64)
	binary.BigEndian.PutUint32(b, 20)
	copy(b[4:8], "ftyp")
	copy(b[8:12], "iso6")
	if !trimMP4Header(bytes.NewReader(b), 64) {
		t.Fatal("approved MP4")
	}
	for _, x := range []string{"qt  ", "mif1", "M4A "} {
		c := append([]byte(nil), b...)
		copy(c[8:12], x)
		if trimMP4Header(bytes.NewReader(c), 64) {
			t.Fatal("outside video MP4 family", x)
		}
	}
	for _, n := range []uint32{0, 1, 8, 17, 68, 4100} {
		c := append([]byte(nil), b...)
		binary.BigEndian.PutUint32(c, n)
		if trimMP4Header(bytes.NewReader(c), 64) {
			t.Fatal("bad type box length", n)
		}
	}
	if trimMP4Header(bytes.NewReader(b), 4194305) || trimMP4Header(bytes.NewReader(b[:8]), 64) {
		t.Fatal("invalid receipt size")
	}
}
