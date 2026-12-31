package history

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"

	"github.com/geminert6-art/cut/timeline"
	"github.com/geminert6-art/cut/timeline2"
)

// After first open, an independent marker prevents a lost/empty companion
// directory being mistaken for a previously unedited project on restart.
func Open(ctx context.Context, projectDir, project, workspace, timelineRev string, d timeline.Time) (*Journal, error) {
	if ctx == nil || !filepath.IsAbs(projectDir) || !id.MatchString(project) || !id.MatchString(workspace) || !id.MatchString(timelineRev) || !checkDuration(d) {
		return nil, errors.New("invalid styled caption scope")
	}
	if e := ctx.Err(); e != nil {
		return nil, e
	}
	marker := filepath.Join(projectDir, "styled-captions-v2.required")
	body := []byte(format + "\n" + project + "\n" + workspace + "\n")
	required, e := checkMarker(marker, body)
	if e != nil {
		return nil, e
	}
	_, e = os.Lstat(filepath.Join(projectDir, "styled-captions-v2"))
	create := os.IsNotExist(e)
	if e != nil && !create {
		return nil, e
	}
	if required && create {
		return nil, errors.New("required styled caption history missing; restore backup")
	}
	log, e := timeline2.OpenCaptionRecords(projectDir, create)
	if e != nil {
		return nil, e
	}
	success := false
	defer func() {
		if !success {
			_ = log.Close()
		}
	}()
	j := &Journal{log: log, project: project, workspace: workspace, known: map[string]bool{}}
	count, e := log.Count()
	if e != nil {
		return nil, e
	}
	if count > MaxRevisions || (required && count == 0) {
		return nil, errors.New("invalid styled caption history")
	}
	if count == 0 {
		if e = j.publish(ctx, timelineRev, d, "init", empty); e != nil {
			return nil, e
		}
	} else {
		for n := 1; n <= count; n++ {
			if e = ctx.Err(); e != nil {
				return nil, e
			}
			b, e := log.Read(n)
			if e != nil {
				return nil, e
			}
			r, m, e := j.verifyRecord(b)
			if e != nil {
				return nil, e
			}
			j.accept(r, m, len(b))
		}
	}
	if _, e = j.summary(timelineRev, d); e != nil {
		return nil, e
	}
	if !required {
		if e = publishMarker(marker, body); e != nil {
			return nil, e
		}
	}
	success = true
	return j, nil
}
func checkMarker(name string, expected []byte) (bool, error) {
	li, e := os.Lstat(name)
	if os.IsNotExist(e) {
		return false, nil
	}
	if e != nil || !li.Mode().IsRegular() || li.Size() != int64(len(expected)) {
		return false, errors.New("invalid required caption marker")
	}
	f, e := os.Open(name)
	if e != nil {
		return false, e
	}
	defer f.Close()
	st, e := f.Stat()
	if e != nil || !os.SameFile(st, li) {
		return false, errors.New("caption marker identity changed")
	}
	b, e := io.ReadAll(io.LimitReader(f, int64(len(expected))+1))
	if e != nil || !bytes.Equal(b, expected) {
		return false, errors.New("caption marker scope differs")
	}
	return true, nil
}
func publishMarker(name string, b []byte) error {
	f, e := os.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if os.IsExist(e) {
		_, e = checkMarker(name, b)
		return e
	}
	if e != nil {
		return e
	}
	n, e := f.Write(b)
	if e == nil && n != len(b) {
		e = io.ErrShortWrite
	}
	if e == nil {
		e = f.Sync()
	}
	e = errors.Join(e, f.Close())
	if e != nil {
		return e
	}
	if runtime.GOOS == "windows" {
		return nil
	}
	dir, e := os.Open(filepath.Dir(name))
	if e != nil {
		return e
	}
	return errors.Join(dir.Sync(), dir.Close())
}
