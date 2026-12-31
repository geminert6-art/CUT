//go:build !linux || android

package main

import "errors"

func highFree(path string) (int64, error) {
	return 0, errors.New("High-profile development storage check unavailable")
}
