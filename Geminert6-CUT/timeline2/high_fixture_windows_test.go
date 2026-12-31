//go:build windows && (amd64 || arm64) && go1.25

package timeline2

import (
	"os"
	"path/filepath"
	"testing"
)

func TestWindowsHighStorageQualificationBootstrap(t *testing.T) {
	// Go's test harness chooses the existing directory and may use a
	// different default owner than the process account. The helper requires
	// an ordinary local directory, no reparse point, and a new private child.
	harness := t.TempDir()
	parent, err := wWalk(harness, wDirUse)
	if err != nil {
		t.Fatal(err)
	}
	defer parent.Close()
	prior, err := wInfo(parent, true)
	if err != nil {
		t.Fatal(err)
	}
	path, err := MakeWindowsHighQualificationParent(harness)
	if err != nil {
		t.Fatal(err)
	}
	if path != filepath.Join(harness, "private") {
		t.Fatal("fixture created unexpected child")
	}
	d, err := OpenWindowsHighStorage(path)
	if err != nil {
		t.Fatal("created child failed unchanged strict native storage guard", err)
	}
	defer d.Close()
	after, err := wInfo(parent, true)
	if err != nil || !wSame(prior, after) {
		t.Fatal("fixture parent identity changed", err)
	}
	// Bootstrap is for an empty fresh harness, not an existing workspace.
	if _, err = MakeWindowsHighQualificationParent(harness); err == nil {
		t.Fatal("existing private root reused")
	}
	x, err := d.CreateChild("projects")
	if err != nil {
		t.Fatal(err)
	}
	defer x.Close()
	nonempty := t.TempDir()
	sentinel := filepath.Join(nonempty, "keep.txt")
	if err = os.WriteFile(sentinel, []byte("untouched"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = MakeWindowsHighQualificationParent(nonempty); err == nil {
		t.Fatal("nonempty fixture parent accepted")
	}
	if b, err := os.ReadFile(sentinel); err != nil || string(b) != "untouched" {
		t.Fatal("existing harness content affected", err)
	}
	if _, err = os.Stat(filepath.Join(nonempty, "private")); !os.IsNotExist(err) {
		t.Fatal("unexpected modification of nonempty harness", err)
	}
}
