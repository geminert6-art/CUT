//go:build windows && (amd64 || arm64) && go1.25

package timeline2

import (
	"bytes"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"testing"
)

func openWinStorageTest(t *testing.T, path string) *WindowsHighStorage {
	t.Helper()
	d, err := OpenWindowsHighStorage(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.Close() })
	return d
}

func TestWindowsHighStorageNativeQuotaMetadataAndReader(t *testing.T) {
	path := winTestParent(t)
	d := openWinStorageTest(t, path)
	if n, err := d.AvailableBytes(); err != nil || n < 0 {
		t.Fatalf("account volume capacity %d: %v", n, err)
	}
	raw := []byte("CUT storage qualification\n")
	if err := d.PublishMetadata("FORMAT", raw); err != nil {
		t.Fatal(err)
	}
	if err := d.PublishMetadata("FORMAT", []byte("different record")); !errors.Is(err, os.ErrExist) {
		t.Fatalf("publication must not replace an existing record: %v", err)
	}
	if f, _, err := d.OpenRegular("FORMAT", int64(len(raw)-1)); err == nil {
		f.Close()
		t.Fatal("size limit missing")
	}
	for _, s := range []string{"", "../FORMAT", `other\FORMAT`, "wrong.txt", "FORMAT:stream"} {
		if f, _, err := d.OpenRegular(s, 256); err == nil {
			f.Close()
			t.Fatal("unlisted leaf accepted")
		}
		if err := d.PublishMetadata(s, raw); err == nil {
			t.Fatal("unlisted metadata accepted")
		}
	}
	f, fi, err := d.OpenRegular("FORMAT", int64(len(raw)))
	if err != nil {
		t.Fatal(err)
	}
	buf, err := io.ReadAll(f)
	if err != nil || fi.Size() != int64(len(raw)) || !bytes.Equal(buf, raw) {
		f.Close()
		t.Fatalf("immutable readback differs: %v", err)
	}
	// A bounded read handle must pin the bytes against a concurrent writer.
	const shareViolation = syscall.Errno(32)
	if w, e := os.OpenFile(filepath.Join(path, "FORMAT"), os.O_WRONLY, 0); !errors.Is(e, shareViolation) {
		if w != nil {
			w.Close()
		}
		f.Close()
		t.Fatalf("concurrent write was not denied: %v", e)
	}
	if err = f.Close(); err != nil {
		t.Fatal(err)
	}
	alias := filepath.Join(path, "ordinary-alias")
	if err = os.Link(filepath.Join(path, "FORMAT"), alias); err != nil {
		t.Fatal(err)
	}
	if f, _, err := d.OpenRegular("FORMAT", 256); err == nil {
		f.Close()
		t.Fatal("multiple-link artifact accepted")
	}
	if err = os.Remove(alias); err != nil {
		t.Fatal(err)
	}
	if f, _, err := d.OpenRegular("FORMAT", 256); err != nil {
		t.Fatal(err)
	} else {
		f.Close()
	}
	if err = d.PublishMetadata("receipt.json", nil); err == nil {
		t.Fatal("empty metadata")
	}
	if err = d.PublishMetadata("receipt.json", make([]byte, (1<<20)+1)); err == nil {
		t.Fatal("oversize metadata")
	}
}

func TestWindowsHighStorageIdentityAndPrivatePolicy(t *testing.T) {
	parent := winTestParent(t)
	raw := filepath.Join(parent, "project")
	if err := CreatePrivateJournalParent(raw); err != nil {
		t.Fatal(err)
	}
	d := openWinStorageTest(t, raw)
	inherited := filepath.Join(parent, "inherited")
	if err := os.Mkdir(inherited, 0700); err != nil {
		t.Fatal(err)
	}
	if unexpected, err := OpenWindowsHighStorage(inherited); err == nil {
		unexpected.Close()
		t.Fatal("protected DACL required")
	}
	if err := os.Rename(raw, filepath.Join(parent, "previous")); err != nil {
		t.Fatal(err)
	}
	if err := CreatePrivateJournalParent(raw); err != nil {
		t.Fatal(err)
	}
	if n, err := d.AvailableBytes(); err == nil || n != 0 {
		t.Fatal("accepted replaced account directory", n, err)
	}
	if err := d.PublishMetadata("FORMAT", []byte("do not publish")); err == nil {
		t.Fatal("modified replacement")
	}
	newDir := openWinStorageTest(t, raw)
	if _, _, err := newDir.OpenRegular("FORMAT", 1024); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("fresh dir unexpectedly modified", err)
	}
	for _, p := range []string{".", "C:relative", `\\host\share`, filepath.VolumeName(raw) + `\`, raw + `\..\previous`} {
		if d, err := OpenWindowsHighStorage(p); err == nil {
			d.Close()
			t.Fatal("ambiguous or root path accepted", p)
		}
	}
}

// Force ordinary process death at each native metadata publication boundary.
// This tests a fresh process/reopen after termination, not physical power loss.
func TestWindowsHighStorageProcessExit(t *testing.T) {
	mode := os.Getenv("CUT_HIGH_STORE_CHILD")
	if mode == "staged" || mode == "renamed" {
		path := os.Getenv("CUT_HIGH_STORE_TEST_DIR")
		d, err := OpenWindowsHighStorage(path)
		if err != nil {
			t.Fatal(err)
		}
		err = d.publishMetadata("project.json", []byte("durable metadata test"), func(renamed bool) {
			if (mode == "renamed") == renamed {
				os.Exit(38)
			}
		})
		t.Fatal("native boundary not reached", err)
	}
	for _, mode := range []string{"staged", "renamed"} {
		t.Run(mode, func(t *testing.T) {
			path := winTestParent(t)
			cmd := exec.Command(os.Args[0], "-test.run=^TestWindowsHighStorageProcessExit$")
			cmd.Env = append(os.Environ(), "CUT_HIGH_STORE_CHILD="+mode, "CUT_HIGH_STORE_TEST_DIR="+path)
			output, err := cmd.CombinedOutput()
			var exit *exec.ExitError
			if !errors.As(err, &exit) || exit.ExitCode() != 38 {
				t.Fatalf("child status %v, %s", err, output)
			}
			d := openWinStorageTest(t, path)
			f, _, err := d.OpenRegular("project.json", 64)
			if mode == "staged" {
				if f != nil {
					f.Close()
				}
				if !errors.Is(err, os.ErrNotExist) {
					t.Fatal("unpublished stage became visible as committed data", err)
				}
				// The prior process did not clean up. Its orphan cannot replace
				// the destination or prevent a fresh atomic installation.
				if err := d.PublishMetadata("project.json", []byte("fresh metadata")); err != nil {
					t.Fatal(err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			defer f.Close()
			b, err := io.ReadAll(f)
			if err != nil || string(b) != "durable metadata test" {
				t.Fatal("process exit recovery mismatch", err)
			}
		})
	}
}

// An ordinary directory symlink is sufficient to exercise the no-reparse
// walk. Windows policies may forbid creating it in the first place; native
// qualification must record that case as untested, not as a passing check.
func TestWindowsHighStorageNoLinkedDirectory(t *testing.T) {
	parent := winTestParent(t)
	actual := filepath.Join(parent, "target")
	if err := CreatePrivateJournalParent(actual); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(parent, "shortcut")
	if err := os.Symlink(actual, link); err != nil {
		if errors.Is(err, syscall.ERROR_PRIVILEGE_NOT_HELD) {
			t.Skip("runner lacks permission for the optional NTFS directory-link fixture")
		}
		t.Fatal(err)
	}
	if d, err := OpenWindowsHighStorage(link); err == nil {
		d.Close()
		t.Fatal("directory link accepted")
	}
	sub := filepath.Join(actual, "child")
	if err := CreatePrivateJournalParent(sub); err != nil {
		t.Fatal(err)
	}
	if d, err := OpenWindowsHighStorage(filepath.Join(link, "child")); err == nil {
		d.Close()
		t.Fatal("linked ancestor accepted")
	}
}
