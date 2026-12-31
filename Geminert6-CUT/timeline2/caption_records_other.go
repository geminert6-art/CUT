//go:build !go1.25 || (!linux && !windows) || (android && !amd64 && !arm64) || (windows && !amd64 && !arm64)

package timeline2

func captionDisk(path string, create bool) (journalStore, error) {
	return nil, bad("no qualified private caption storage")
}
