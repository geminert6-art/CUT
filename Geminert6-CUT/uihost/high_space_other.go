//go:build (!linux || android) && (!windows || (!amd64 && !arm64) || !go1.25)

package main

import "errors"

func highFree(path string) (int64, error) {
	return 0, errors.New("High-profile development storage check unavailable")
}
