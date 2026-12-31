package timeline2

import (
	"context"
	"errors"
	"path/filepath"
)

// CaptionRecords reuses CUT's native private, immutable, no-replace publication
// adapter. Only a fixed companion directory is exposed; this is not an API to
// read or write user-supplied filenames or modify the timeline journal.
type CaptionRecords struct{ s journalStore }

func OpenCaptionRecords(projectDir string, create bool) (*CaptionRecords, error) {
	if !filepath.IsAbs(projectDir) || filepath.Clean(projectDir) != projectDir {
		return nil, errors.New("private project directory required")
	}
	s, err := captionDisk(filepath.Join(projectDir, "styled-captions-v2"), create)
	if err != nil {
		return nil, err
	}
	return &CaptionRecords{s: s}, nil
}
func (r *CaptionRecords) Count() (int, error)          { return r.s.count() }
func (r *CaptionRecords) Read(n int) ([]byte, error)   { return r.s.read(n) }
func (r *CaptionRecords) Append(n int, b []byte) error { return r.s.publish(n, b) }
func (r *CaptionRecords) Close() error                 { return r.s.close() }
func (r *CaptionRecords) VerifyPrefix(n int) error {
	count, e := r.s.count()
	if e != nil || n != count {
		return errors.New("caption log changed; reopen")
	}
	if c, ok := r.s.(interface{ checkPrefix(int) error }); ok {
		return c.checkPrefix(n)
	}
	return errors.New("caption log lacks native identity checks")
}

// HistoryDuration previews a timeline history operation without publishing it.
// The actual undo/redo must still compare the exact same revision.
func (j *Journal) HistoryDuration(ctx context.Context, expected string, redo bool) (Time, error) {
	j.mu.Lock()
	defer j.mu.Unlock()
	if ctx == nil {
		return Time{}, bad("missing context")
	}
	if err := j.expected(expected); err != nil {
		return Time{}, err
	}
	stack := j.undo
	if redo {
		stack = j.redo
	}
	if len(stack) == 0 {
		return Time{}, bad("no available history")
	}
	b, e := j.materialize(ctx, stack[len(stack)-1])
	if e != nil {
		return Time{}, e
	}
	d, e := Parse(b)
	return d.Duration, e
}
