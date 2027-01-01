//go:build windows && (amd64 || arm64) && go1.25

package raster

import (
	"context"
	"errors"

	"github.com/geminert6-art/cut/captions/stylev2"
	"github.com/geminert6-art/cut/timeline2"
)

// This explicit protected adapter never uses ordinary temporary text files.
// The qualified face, text, and raster math are unchanged; each fixed
// relative font/text filename is generated from a sealed NTFS stage.
func PrepareWindowsProtected(ctx context.Context, ffmpegPath string, face Face, cue stylev2.Cue, width, height int, jobs *timeline2.WindowsHighStorage) (*Layer, error) {
	if jobs == nil {
		return nil, errors.New("raster: protected jobs required")
	}
	return prepare(ctx, ffmpegPath, face, cue, width, height, jobs.WithWindowsCaptionFiles)
}
