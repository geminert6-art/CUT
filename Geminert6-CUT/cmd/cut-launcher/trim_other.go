//go:build !windows || !amd64 || !go1.25

package main

import "errors"

func runWindowsTrimPilot([]string) error {
	return errors.New("the opt-in trim pilot requires native Windows x64")
}

func runWindowsEffectsPilot([]string) error {
	return errors.New("Effects Room requires native Windows x64")
}

func runWindowsLinkedPilot([]string) error {
	return errors.New("Linked Edit Room requires native Windows x64")
}

func runWindowsStyledLinkedPilot([]string) error {
	return errors.New("Styled Linked Room requires native Windows x64")
}
