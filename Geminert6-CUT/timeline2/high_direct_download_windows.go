//go:build windows && (amd64 || arm64) && go1.25

package timeline2

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
)

// WindowsMediaDownload is the exact read handle that passed the digest
// check, not a pathname to reopen. The matching receipt is locked too.
type WindowsMediaDownload struct{ file, receipt *os.File }

func (r *WindowsMediaDownload) Read(b []byte) (int, error)         { return r.file.Read(b) }
func (r *WindowsMediaDownload) Seek(o int64, w int) (int64, error) { return r.file.Seek(o, w) }
func (r *WindowsMediaDownload) Close() error                       { return errors.Join(r.file.Close(), r.receipt.Close()) }

// OpenCommittedDirectDownload applies only to the pinned directory returned
// by a successful no-replace publish. Keep the first lease for the lifetime
// of its token. Each GET/HEAD independently locks and rechecks both named
// members and serves only the returned, already hashed handle.
func (d *WindowsHighStorage) OpenCommittedDirectDownload(ctx context.Context, id string, media WindowsMediaEvidence, receipt []byte) (*WindowsMediaDownload, error) {
	if ctx == nil || ctx.Err() != nil || d == nil || !uuid.MatchString(id) || filepath.Base(d.path) != id || filepath.Base(filepath.Dir(d.path)) != "exports" || media.Name != "output.mp4" || !validMediaProof(media) {
		return nil, bad("protected direct output identity required")
	}
	names, e := highMediaNames(d)
	if e != nil || len(names) != 2 || !(names[0] == "output.mp4" && names[1] == "receipt.json" || names[0] == "receipt.json" && names[1] == "output.mp4") {
		return nil, bad("protected output manifest differs")
	}
	r, _, e := readExactMediaReceipt(d, receipt)
	if e != nil {
		return nil, e
	}
	f, _, e := verifyWindowsMedia(ctx, d, media, nil)
	if e != nil {
		r.Close()
		return nil, e
	}
	if e = d.check(); e != nil {
		f.Close()
		r.Close()
		return nil, e
	}
	return &WindowsMediaDownload{file: f, receipt: r}, nil
}

// DirectExportUsage is a strict admission check, not a cleanup operation.
// Count both committed members using protected handles. Unexpected,
// uncommitted, oversized or too many outputs stop the next job.
func (d *WindowsHighStorage) DirectExportUsage(maxCount int, maxFile int64) (int, int64, error) {
	if d == nil || maxCount < 1 || maxCount > 64 || maxFile < 1 || maxFile > HighAssetFileLimit {
		return 0, 0, bad("direct export accounting bounds")
	}
	if e := d.mediaRoot(true); e != nil {
		return 0, 0, e
	}
	scan, e := wWalk(d.path, wDirUse)
	if e != nil {
		return 0, 0, e
	}
	defer scan.Close()
	ident, e := wInfo(scan, true)
	if e != nil || !wSame(ident, d.id) || wPrivate(scan, d.user, true) != nil {
		return 0, 0, bad("direct export collection identity")
	}
	entries, e := scan.ReadDir(maxCount + 1)
	if e != nil && e != io.EOF {
		return 0, 0, e
	}
	if len(entries) > maxCount {
		return 0, 0, bad("direct export retention limit")
	}
	var total int64
	for _, entry := range entries {
		if !entry.IsDir() || entry.Type()&os.ModeSymlink != 0 || !uuid.MatchString(entry.Name()) {
			return 0, 0, bad("unconfirmed direct export retained")
		}
		c, e := d.OpenChild(entry.Name())
		if e != nil {
			return 0, 0, e
		}
		n, e := func() (int64, error) {
			defer c.Close()
			names, e := highMediaNames(c)
			if e != nil || len(names) != 2 {
				return 0, bad("incomplete direct export retained")
			}
			var n int64
			for _, leaf := range names {
				limit := maxFile
				if leaf == "receipt.json" {
					limit = HighMetadataLimit
				} else if leaf != "output.mp4" {
					return 0, bad("unexpected export member")
				}
				f, stat, e := c.OpenRegular(leaf, limit)
				if e != nil {
					return 0, e
				}
				if e = f.Close(); e != nil {
					return 0, e
				}
				if stat.Size() < 1 {
					return 0, bad("empty committed export member")
				}
				n += stat.Size()
			}
			return n, c.check()
		}()
		if e != nil {
			return 0, 0, e
		}
		total += n
	}
	return len(entries), total, d.check()
}
