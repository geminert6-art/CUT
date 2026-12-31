//go:build windows && (amd64 || arm64) && go1.25

package main

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestWindowsHighStorageHostStillGated(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "unqualified")
	if _, err := newHighWorkspace(dir, mediaTools{}); err == nil {
		t.Fatal("unqualified high-profile host was enabled")
	}
	if _, err := os.Lstat(dir); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("disabled native host must not create a directory", err)
	}
	if n, err := highFree(dir); err == nil || n != 0 {
		t.Fatal("missing local directory must fail closed", n, err)
	}
	if n, err := highFree(`\\host\share\project`); err == nil || n != 0 {
		t.Fatal("UNC directory accepted", n, err)
	}
}
