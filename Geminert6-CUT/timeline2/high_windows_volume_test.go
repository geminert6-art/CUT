package timeline2

import (
	"math"
	"strings"
	"testing"
)

func TestHighPhysicalWindowsVolumeRoot(t *testing.T) {
	const root = `\\?\Volume{A25F903A-00cd-41f1-B377-e2161288cB8A}\`
	for _, s := range []string{root, root + `a\b`, root + "a\U0001f30c", strings.ToLower(root) + "project"} {
		want := s[:len(root)]
		got, err := highWindowsVolumeRoot(s)
		if err != nil || got != want {
			t.Fatalf("got %q, %v; want %q", got, err, want)
		}
	}
	for _, s := range []string{"", `C:\`, `\\server\share\`, `\\?\UNC\server\share`, root[:len(root)-1], root[:len(root)-2] + "/", strings.Replace(root, "A25", "G25", 1), strings.Replace(root, "-", "0", 1), root + "a\x00b", `\\.\Volume{A25F903A-00cd-41f1-B377-e2161288cB8A}\`} {
		if _, err := highWindowsVolumeRoot(s); err == nil {
			t.Errorf("not a GUID volume from a validated handle: %q", s)
		}
	}
}

func TestHighWindowsQuotaAccounting(t *testing.T) {
	for _, tc := range []struct {
		available, total, free uint64
		ok                     bool
	}{
		{0, 0, 1024, true}, {75, 100, 500, true}, {3 << 30, 4 << 30, 12 << 30, true},
		{math.MaxInt64, math.MaxUint64, math.MaxUint64, true},
		{math.MaxInt64 + 1, math.MaxUint64, math.MaxUint64, false},
		{101, 100, 500, false}, {101, 500, 100, false}, {1, 0, 0, false},
	} {
		got, err := highWindowsAvailable(tc.available, tc.total, tc.free)
		if (err == nil) != tc.ok || (tc.ok && got != int64(tc.available)) || (!tc.ok && got != 0) {
			t.Errorf("%+v got %d (%v)", tc, got, err)
		}
	}
}
