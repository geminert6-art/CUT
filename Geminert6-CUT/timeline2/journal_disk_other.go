//go:build !go1.25 || (!linux && !windows) || (android && !amd64 && !arm64) || (windows && !amd64 && !arm64)

package timeline2

import "context"

func InitJournal(ctx context.Context, path, project, workspace string, d Document) (*Journal, error) {
	return nil, bad("V2 native journal adapter not qualified")
}
func OpenJournal(ctx context.Context, path string) (*Journal, error) {
	return nil, bad("V2 native journal adapter not qualified")
}
