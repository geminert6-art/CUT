//go:build !windows || !amd64 || !go1.25

package main

import "errors"

func runWindowsTrimPilot([]string) error {
	return errors.New("the opt-in trim pilot requires native Windows x64")
}
