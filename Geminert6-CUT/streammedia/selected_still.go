package streammedia

import (
	"context"
	"github.com/geminert6-art/cut/stillmedia"
	"github.com/geminert6-art/cut/timeline2"
	"io"
	"os"
	"path/filepath"
)

// The original still is never sent to FFmpeg as a synthetic video. Its
// logical editing clock is distinct from the actual one-raster receipt.
func DecodeSelectedStill(ctx context.Context, asset DirectAsset, s timeline2.Still) (*stillmedia.Image, error) {
	if ctx == nil || s.Validate() != nil || !filepath.IsAbs(asset.Path) || filepath.Clean(asset.Path) != asset.Path || asset.Bytes < 1 || asset.Bytes > stillmedia.MaxBytes || !validDigest(asset.SHA256) || !validDigest(asset.StillRGBASHA256) {
		return nil, directFail("explicit verified still source required")
	}
	before, e := os.Lstat(asset.Path)
	if e != nil || !before.Mode().IsRegular() || before.Size() != asset.Bytes {
		return nil, directFail("still source identity differs")
	}
	f, e := os.Open(asset.Path)
	if e != nil {
		return nil, e
	}
	defer f.Close()
	opened, e := f.Stat()
	if e != nil || !sameFile(before, opened) {
		return nil, directFail("still source identity changed")
	}
	b, e := io.ReadAll(io.LimitReader(f, asset.Bytes+1))
	if e != nil || int64(len(b)) != asset.Bytes {
		return nil, directFail("still byte count differs")
	}
	im, e := stillmedia.DecodeContext(ctx, b)
	if e != nil {
		return nil, e
	}
	info := im.Info()
	if im.Verify(asset.SHA256, asset.StillRGBASHA256) != nil || info.Format != s.Format || info.Width != s.Width || info.Height != s.Height || info.HasAlpha != s.HasAlpha {
		return nil, directFail("still raster receipt differs")
	}
	after, e := f.Stat()
	named, x := os.Lstat(asset.Path)
	if e != nil || x != nil || !sameFile(before, after) || !sameFile(before, named) {
		return nil, directFail("still original changed during decode")
	}
	return im, ctx.Err()
}
