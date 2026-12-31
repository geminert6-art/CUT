package timeline2

import (
	"errors"
	"math"
	"strings"
)

// Extract only the volume GUID root from GetFinalPathNameByHandleW output.
// Never pass a drive alias or an untrusted caller path into the quota query.
func highWindowsVolumeRoot(s string) (string, error) {
	const p = `\\?\Volume{`
	const n = len(p) + 36 + 2
	if len(s) < n || !strings.EqualFold(s[:len(p)], p) || s[n-2:n] != `}\` || strings.IndexByte(s, 0) != -1 {
		return "", errors.New("qualified local volume identity unavailable")
	}
	for i, c := range []byte(s[len(p) : len(p)+36]) {
		if i == 8 || i == 13 || i == 18 || i == 23 {
			if c == '-' {
				continue
			}
		} else if (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F') || (c >= '0' && c <= '9') {
			continue
		}
		return "", errors.New("invalid physical volume identity")
	}
	return s[:n], nil
}

// available and quotaTotal are for the calling account. Volume-wide free may
// legitimately exceed quotaTotal. Do not substitute totalFree for available.
func highWindowsAvailable(available, quotaTotal, totalFree uint64) (int64, error) {
	if available > math.MaxInt64 || available > quotaTotal || available > totalFree {
		return 0, errors.New("available storage outside supported range")
	}
	return int64(available), nil
}
