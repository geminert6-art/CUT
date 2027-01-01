//go:build !windows || !amd64 || !go1.25

package main

import "github.com/geminert6-art/cut/internal/trimtools"

func startWindowsTrimPilot([]string) error {
	return trimtools.ErrWindows
}

func startWindowsEffectsPilot([]string) error { return trimtools.ErrWindows }

func startWindowsLinkedPilot([]string) error { return trimtools.ErrWindows }

func startWindowsStyledLinkedPilot([]string) error { return trimtools.ErrWindows }
