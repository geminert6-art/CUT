// Package raster prepares licensed, local subtitle ink once per cue. It does not
// search system fonts, fetch network resources, invoke a shell, or bundle a font.
package raster

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"github.com/geminert6-art/cut/captions/stylev2"
	"image"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

const DejaVuID = "dejavu-sans"
const DejaVuSHA = "57f73e11f51999432bf7ab22ce55b6f945d5eca1bf824404cfa9ec2e3718c84e"
const DejaVuLicense = "Bitstream Vera / DejaVu public-domain changes"
const maxTile = 2 << 20
const maxProbe = 3 << 20

// Face contains the actual explicitly installed font file, not a system family name.
type Face struct {
	ID      string
	Bytes   []byte
	Receipt stylev2.FontReceipt
}

// Layer is immutable after preparation and safe to reuse across distinct frames.
type Layer struct {
	cue     stylev2.Cue
	w, h    int
	tile    *image.RGBA
	logical image.Rectangle
}
type line struct {
	width, top, bottom int
	pix                []byte
}

func round(a, b int) int {
	if a < 0 {
		return -round(-a, b)
	}
	return (a + b/2) / b
}
func coord(base, bps int) int { return round(base*bps, 10000) }
func em(size, m int) int      { return round(size*m, 1000) }
func qualified(f Face, id string) bool {
	if len(f.Bytes) != 759720 || !f.Receipt.Qualified || f.ID != DejaVuID || f.ID != id || f.Receipt.SHA256 != DejaVuSHA || f.Receipt.License != DejaVuLicense {
		return false
	}
	sum := sha256.Sum256(f.Bytes)
	return hex.EncodeToString(sum[:]) == DejaVuSHA
}
func cleanLines(s string) ([]string, error) {
	lines := strings.Split(s, "\n")
	for _, l := range lines {
		if strings.TrimSpace(l) != l || l == "" {
			return nil, errors.New("raster: empty or padded line not qualified")
		}
		for _, c := range l {
			if !(c >= 0x20 && c <= 0x7e || c >= 0xa1 && c <= 0xff && c != 0xad) {
				return nil, errors.New("raster: character is outside the qualified LTR face set")
			}
		}
	}
	return lines, nil
}

// Prepare validates the cue and creates a transparent tile scaled to the given
// output canvas. Overlong lines fail explicitly; they are never clipped or wrapped.
func Prepare(ctx context.Context, ffmpegPath string, face Face, cue stylev2.Cue, width, height int) (*Layer, error) {
	return prepare(ctx, ffmpegPath, face, cue, width, height, nil)
}

// The protected Windows adapter is the only additional factory. The ordinary
// default continues to prepare exactly as before. The factory pins generated
// read-only caption inputs for the entire FFmpeg call.
type lineScope func(context.Context, []byte, []byte, func(string, string, string) error) error

func prepare(ctx context.Context, ffmpegPath string, face Face, cue stylev2.Cue, width, height int, scope lineScope) (*Layer, error) {
	if ctx == nil {
		return nil, errors.New("raster: context required")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if width < 1 || height < 1 || width > 4096 || height > 4096 || width*height > 4096*2304 {
		return nil, errors.New("raster: canvas exceeds UHD budget")
	}
	if !filepath.IsAbs(ffmpegPath) {
		return nil, errors.New("raster: select a local FFmpeg executable explicitly")
	}
	if err := (stylev2.Track{Version: 2, Cues: []stylev2.Cue{cue}}).Validate(cue.End); err != nil {
		return nil, err
	}
	s := cue.Style
	if len(face.Bytes) != 759720 {
		return nil, errors.New("raster: exact licensed face not qualified")
	}
	face.Bytes = append([]byte(nil), face.Bytes...)
	if !qualified(face, s.FontID) {
		return nil, errors.New("raster: exact licensed face not qualified")
	}
	if s.Position.Direction == "rtl" {
		return nil, errors.New("raster: RTL is not qualified")
	}
	ls, err := cleanLines(cue.Text)
	if err != nil {
		return nil, err
	}
	sz := max(1, coord(height, s.FontSizeBps))
	mw := max(1, coord(width, s.Position.MaxWidthBps))
	if sz > 384 {
		return nil, errors.New("raster: font size exceeds qualification")
	}
	if s.Outline.Enabled && em(sz, s.Outline.WidthMilliEm) > 8 || s.Shadow.Enabled && em(sz, s.Shadow.BlurMilliEm) > 24 {
		return nil, errors.New("raster: outline or blur exceeds qualification")
	}
	var dir string
	if scope == nil {
		dir, err = os.MkdirTemp("", "cut-caption-")
		if err != nil {
			return nil, err
		}
		defer os.RemoveAll(dir)
		if err = os.WriteFile(filepath.Join(dir, "face.ttf"), face.Bytes, 0600); err != nil {
			return nil, err
		}
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	var lines []line
	for _, l := range ls {
		var p line
		var e error
		if scope == nil {
			p, e = renderLine(ctx, dir, ffmpegPath, l, sz, mw)
		} else {
			e = scope(ctx, face.Bytes, []byte(l), func(work, font, text string) error {
				var x error
				p, x = renderLineFiles(ctx, work, ffmpegPath, font, text, sz, mw)
				return x
			})
		}
		if e != nil {
			return nil, e
		}
		lines = append(lines, p)
	}
	tile, logical, err := compose(ctx, lines, s, sz)
	if err != nil {
		return nil, err
	}
	cue.Style.Animation.Keyframes = append([]stylev2.Keyframe(nil), cue.Style.Animation.Keyframes...)
	return &Layer{cue: cue, w: width, h: height, tile: tile, logical: logical}, nil
}

// FFmpeg only sees a private fixed textfile and fontfile. User text never enters
// a path, filter expression or argument; even a literal %{...} stays literal.
func renderLine(ctx context.Context, dir, ffmpegPath, txt string, sz, mw int) (line, error) {
	if (mw+2*(sz+4))*(3*sz+12) > maxProbe {
		return line{}, errors.New("raster: line probe exceeds budget")
	}
	if e := os.WriteFile(filepath.Join(dir, "line.txt"), []byte(txt), 0600); e != nil {
		return line{}, e
	}
	return renderLineFiles(ctx, dir, ffmpegPath, "face.ttf", "line.txt", sz, mw)
}

// Only the two fixed legacy leaf names or strict generated protected stage
// paths may enter a filter expression. Authored text is always file data;
// it never becomes a filter/filename, even for literal %{...} text.
func renderLineFiles(ctx context.Context, dir, ffmpegPath, font, text string, sz, mw int) (line, error) {
	if !approvedCaptionPath(font, "face.ttf") || !approvedCaptionPath(text, "line.txt") || ((font != "face.ttf" || text != "line.txt") && !filepath.IsAbs(dir)) {
		return line{}, errors.New("raster: caption file scope differs")
	}
	pad := sz + 4
	w := mw + 2*pad
	h := 3*sz + 12
	base := 2*sz + 4
	if w*h > maxProbe {
		return line{}, errors.New("raster: line probe exceeds budget")
	}
	filter := fmt.Sprintf("color=c=black:s=%dx%d:d=1,format=gray,lut=y=0,drawtext=fontfile=%s:textfile=%s:expansion=none:fontcolor=white:fontsize=%d:y_align=baseline:y=%d:x='if(lte(tw,%d),%d,w+%d)'", w, h, font, text, sz, base, mw, pad, pad)
	cmd := exec.CommandContext(ctx, ffmpegPath, "-cpucount", "1", "-nostdin", "-hide_banner", "-loglevel", "error", "-filter_threads", "1", "-filter_complex_threads", "1", "-f", "lavfi", "-i", filter, "-frames:v", "1", "-threads:v", "1", "-f", "rawvideo", "-pix_fmt", "gray", "pipe:1")
	cmd.Dir = dir
	pipe, e := cmd.StdoutPipe()
	if e != nil {
		return line{}, e
	}
	if e = cmd.Start(); e != nil {
		return line{}, e
	}
	p := make([]byte, w*h)
	_, e = io.ReadFull(pipe, p)
	var extra [1]byte
	if e == nil {
		n, end := io.ReadFull(pipe, extra[:])
		if n != 0 || end != io.EOF {
			e = errors.New("raster: excess mask output")
		}
	}
	_ = pipe.Close()
	wait := cmd.Wait()
	if ctx.Err() != nil {
		return line{}, ctx.Err()
	}
	if e != nil || wait != nil || len(p) != w*h {
		return line{}, errors.New("raster: local FFmpeg drawtext did not produce the bounded grayscale mask")
	}
	x0, y0, x1, y1 := w, h, -1, -1
	for y := 0; y < h; y++ {
		for x, v := range p[y*w : (y+1)*w] {
			if v > 0 {
				x0 = min(x0, x)
				x1 = max(x1, x)
				y0 = min(y0, y)
				y1 = max(y1, y)
			}
		}
	}
	if x1 < x0 || x0 == 0 || x1 == w-1 || y0 == 0 || y1 == h-1 || x1-x0+1 > mw {
		return line{}, errors.New("raster: line does not fit the specified width or has no ink")
	}
	bw := x1 - x0 + 1
	bh := y1 - y0 + 1
	out := make([]byte, bw*bh)
	for j := 0; j < bh; j++ {
		copy(out[j*bw:(j+1)*bw], p[(j+y0)*w+x0:(j+y0)*w+x1+1])
	}
	return line{bw, y0 - base, y1 + 1 - base, out}, nil
}

var protectedCaptionRel = regexp.MustCompile(`^\.media-[0-9a-f]{8}-[0-9a-f]{4}-[1-8][0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}/(face\.ttf|line\.txt)$`)

func approvedCaptionPath(path, leaf string) bool {
	return path == leaf || (strings.HasSuffix(path, "/"+leaf) && protectedCaptionRel.MatchString(path))
}
