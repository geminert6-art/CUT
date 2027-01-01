//go:build windows && (amd64 || arm64) && go1.25

package timeline2

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"path/filepath"
	"strings"
	"unicode/utf8"
)

const (
	windowsCaptionFontBytes int64 = 759720
	windowsCaptionLineBytes int64 = 4096
)

func captionScratchLeafBound(name string) int64 {
	switch name {
	case "face.ttf":
		return windowsCaptionFontBytes
	case "line.txt":
		return windowsCaptionLineBytes
	default:
		return 0
	}
}
func captionScratchReadAllowed(d *WindowsHighStorage, name string, maxBytes int64) bool {
	if d == nil || maxBytes < 1 || maxBytes > captionScratchLeafBound(name) {
		return false
	}
	leaf := filepath.Base(d.path)
	return filepath.Base(filepath.Dir(d.path)) == "jobs" && strings.HasPrefix(leaf, highMediaStagePrefix) && uuid.MatchString(strings.TrimPrefix(leaf, highMediaStagePrefix))
}

// WithWindowsCaptionFiles supplies only two fixed, independently hashed,
// protected read-only stages beneath the already authorized jobs collection.
// Both NTFS leases and all ancestry pins remain live through use. There is
// no text/font in ordinary TEMP, no caller-directed destination, no general
// scratch-file API, and explicit media-stage recovery knows these exact tiny
// members. Caller must already reserve aggregate caption scratch and use one
// line at a time. Generated relative names are safe fixed FFmpeg inputs.
func (d *WindowsHighStorage) WithWindowsCaptionFiles(ctx context.Context, font, line []byte, use func(dir, fontRel, lineRel string) error) (err error) {
	if ctx == nil || ctx.Err() != nil || int64(len(font)) != windowsCaptionFontBytes || len(line) < 1 || int64(len(line)) > windowsCaptionLineBytes || !utf8.Valid(line) || bytes.IndexByte(line, 0) >= 0 || use == nil {
		return bad("bounded protected caption bytes, context and lease use required")
	}
	if e := d.mediaRoot(false); e != nil {
		return e
	}
	names := [2]string{"face.ttf", "line.txt"}
	contents := [2][]byte{bytes.Clone(font), bytes.Clone(line)}
	var stages [2]*WindowsMediaStage
	var probes [2]*WindowsMediaProbe
	var ev [2]WindowsMediaEvidence
	var relative [2]string
	defer func() {
		for i := len(stages) - 1; i >= 0; i-- {
			if stages[i] != nil {
				err = errors.Join(err, stages[i].Abort())
			}
		}
	}()
	for i, name := range names {
		if e := ctx.Err(); e != nil {
			return e
		}
		s, e := d.newMediaStage(name, "", int64(len(contents[i])))
		if e != nil {
			return e
		}
		stages[i] = s
		n, e := s.Write(contents[i])
		if e != nil {
			return e
		}
		if n != len(contents[i]) {
			return io.ErrShortWrite
		}
		ev[i], e = s.Seal(ctx)
		sum := sha256.Sum256(contents[i])
		if e != nil {
			return e
		}
		if ev[i] != (WindowsMediaEvidence{Name: name, Bytes: int64(len(contents[i])), SHA256: hex.EncodeToString(sum[:])}) {
			return bad("sealed protected caption identity differs")
		}
		probes[i], e = s.OpenProbe(ctx)
		if e != nil {
			return e
		}
		path := probes[i].Path()
		leaf := filepath.Base(filepath.Dir(path))
		if filepath.Base(path) != name || filepath.Dir(filepath.Dir(path)) != d.path || leaf != highMediaStagePrefix+s.StageID() || !uuid.MatchString(s.StageID()) || !captionScratchReadAllowed(s.stage, name, ev[i].Bytes) {
			return bad("generated protected caption path scope differs")
		}
		relative[i] = leaf + "/" + name
	}
	if e := ctx.Err(); e != nil {
		return e
	}
	if e := d.check(); e != nil {
		return e
	}
	if e := use(d.path, relative[0], relative[1]); e != nil {
		return e
	}
	if e := ctx.Err(); e != nil {
		return e
	}
	// Independent digest readback while locked against writers/deleters;
	// no zero-trust pathname reopen occurs here.
	for i, p := range probes {
		if p == nil || p.closed || stages[i].check() != nil {
			return bad("protected caption lease changed")
		}
		if e := digestWindowsMedia(ctx, p.f, ev[i]); e != nil {
			return e
		}
	}
	return d.check()
}
