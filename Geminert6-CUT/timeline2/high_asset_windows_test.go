//go:build windows && (amd64 || arm64) && go1.25

package timeline2

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"syscall"
	"testing"
)

func winAssetParent(t *testing.T) *WindowsHighStorage {
	t.Helper()
	p := openWinStorageTest(t, winTestParent(t))
	as, err := p.CreateChild("assets")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = as.Close() })
	return as
}

func putWinAsset(t *testing.T, tx *WindowsAssetTransaction, items map[string][]byte) []HighAssetFile {
	t.Helper()
	ps := []HighAssetFile{}
	for name, b := range items {
		proof := highProofFor(name, b)
		if err := tx.Put(context.Background(), proof, bytes.NewReader(b)); err != nil {
			t.Fatalf("Put %s: %v", name, err)
		}
		ps = append(ps, proof)
	}
	return ps
}

func checkWinAsset(t *testing.T, asset *WindowsHighStorage, items map[string][]byte) {
	t.Helper()
	for name, want := range items {
		r, _, e := asset.OpenRegular(name, int64(len(want)))
		if e != nil {
			t.Fatal(e)
		}
		got, e := io.ReadAll(r)
		r.Close()
		if e != nil || !bytes.Equal(got, want) {
			t.Fatalf("asset bytes %s differ: %v", name, e)
		}
	}
}

func TestWindowsHighAssetWholeDirectory(t *testing.T) {
	ctx := context.Background()
	assets := winAssetParent(t)
	if child, e := assets.CreateChild("projects/../assets"); e == nil {
		child.Close()
		t.Fatal("bad child name")
	}
	if child, e := assets.OpenChild("not an ID"); e == nil {
		child.Close()
		t.Fatal("bad child name")
	}
	id := recID(110)
	tx, err := assets.BeginAsset(id)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Abort()
	data := map[string][]byte{
		"original.mp4":   bytes.Repeat([]byte{12, 31, 92, 44}, (1<<18)+1),
		"normalized.wav": []byte("canonical test PCM fixture bytes"),
		"receipt.json":   []byte("{}"),
		"proxy.wav":      []byte("proxy fixture bytes"),
		"proxy.json":     []byte("{}"),
	}
	ps := putWinAsset(t, tx, data)
	if _, e := assets.OpenChild(id); !errors.Is(e, os.ErrNotExist) {
		t.Fatal("partial asset became visible", e)
	}
	stages, e := assets.AssetStages()
	if e != nil || !reflect.DeepEqual(stages, []string{tx.StageID()}) {
		t.Fatal(stages, e)
	}
	if e = assets.RecoverAssetStage(tx.StageID()); !errors.Is(e, syscall.Errno(32)) {
		t.Fatal("active stage delete lease was not respected", e)
	}
	dest, e := tx.Commit(ctx)
	if e != nil {
		t.Fatal(e)
	}
	checkWinAsset(t, dest, data)
	if e = dest.Close(); e != nil {
		t.Fatal(e)
	}
	stages, e = assets.AssetStages()
	if e != nil || len(stages) != 0 {
		t.Fatal("published stage still visible", stages, e)
	}
	if e = tx.Abort(); e != nil {
		t.Fatal("Abort must not remove committed", e)
	}
	dest, e = assets.OpenVerifiedAsset(ctx, id, ps)
	if e != nil {
		t.Fatal(e)
	}
	checkWinAsset(t, dest, data)
	_ = dest.Close()
	// A separate transaction with the exact same destination must never replace it.
	conflict, e := assets.BeginAsset(id)
	if e != nil {
		t.Fatal(e)
	}
	defer conflict.Abort()
	putWinAsset(t, conflict, map[string][]byte{"original.mp4": []byte("new and forbidden"), "receipt.json": []byte("{}")})
	if v, e := conflict.Commit(ctx); !errors.Is(e, os.ErrExist) {
		if v != nil {
			v.Close()
		}
		t.Fatal("directory publication replaced destination or wrong error", e)
	}
	if e = conflict.Abort(); e != nil {
		t.Fatal(e)
	}
	dest, e = assets.OpenVerifiedAsset(ctx, id, ps)
	if e != nil {
		t.Fatal("original asset lost", e)
	}
	checkWinAsset(t, dest, data)
	_ = dest.Close()
}

func TestWindowsHighAssetRejectCorruptionAndOrphans(t *testing.T) {
	ctx := context.Background()
	assets := winAssetParent(t)
	id := recID(111)
	tx, e := assets.BeginAsset(id)
	if e != nil {
		t.Fatal(e)
	}
	p := highProofFor("original.mp4", []byte("correct"))
	if e = tx.Put(ctx, p, bytes.NewReader([]byte("corrupt"))); e == nil {
		t.Fatal("bad input digest")
	}
	if v, e := tx.Commit(ctx); e == nil {
		v.Close()
		t.Fatal("poisoned transaction")
	}
	if e = tx.Abort(); e != nil {
		t.Fatal(e)
	}
	if v, e := assets.OpenChild(id); !errors.Is(e, os.ErrNotExist) {
		if v != nil {
			v.Close()
		}
		t.Fatal("failed transaction published", e)
	}
	tx, e = assets.BeginAsset(id)
	if e != nil {
		t.Fatal(e)
	}
	putWinAsset(t, tx, map[string][]byte{"original.mp4": []byte("correct")})
	if v, e := tx.Commit(ctx); e == nil {
		v.Close()
		t.Fatal("missing receipt")
	}
	c, cancel := context.WithCancel(ctx)
	cancel()
	if e = tx.Put(c, highProofFor("receipt.json", []byte("{}")), bytes.NewReader([]byte("{}"))); !errors.Is(e, context.Canceled) {
		t.Fatal("cancelled input unexpectedly wrote", e)
	}
	putWinAsset(t, tx, map[string][]byte{"receipt.json": []byte("{}")})
	if v, e := tx.Commit(c); !errors.Is(e, context.Canceled) {
		if v != nil {
			v.Close()
		}
		t.Fatal("cancelled publication", e)
	}
	if e = tx.Abort(); e != nil {
		t.Fatal(e)
	}

	// A stage left by a stopped process. Explicit recovery rejects every
	// unrecognized file and every extra hard link before deleting known files.
	tx, e = assets.BeginAsset(id)
	if e != nil {
		t.Fatal(e)
	}
	putWinAsset(t, tx, map[string][]byte{"original.mp4": []byte("original"), "receipt.json": []byte("{}")})
	stage := tx.StageID()
	stagePath := tx.stage.path
	if e = tx.stage.Close(); e != nil {
		t.Fatal(e)
	} // emulate closed old process
	extra := filepath.Join(stagePath, "unrecognized-user-file")
	if e = os.WriteFile(extra, []byte("keep"), 0600); e != nil {
		t.Fatal(e)
	}
	if e = assets.RecoverAssetStage(stage); e == nil {
		t.Fatal("unknown member removed")
	}
	if _, e = os.Stat(filepath.Join(stagePath, "original.mp4")); e != nil {
		t.Fatal("preflight did not preserve stage", e)
	}
	if b, e := os.ReadFile(extra); e != nil || string(b) != "keep" {
		t.Fatal("unrecognized file modified", e)
	}
	if e = os.Remove(extra); e != nil {
		t.Fatal(e)
	}
	outside := filepath.Join(assets.path, "external-original")
	if e = os.Link(filepath.Join(stagePath, "original.mp4"), outside); e != nil {
		t.Fatal(e)
	}
	if e = assets.RecoverAssetStage(stage); e == nil {
		t.Fatal("linked artifact accepted")
	}
	if b, e := os.ReadFile(outside); e != nil || string(b) != "original" {
		t.Fatal("linked outside original affected", e)
	}
	if e = os.Remove(outside); e != nil {
		t.Fatal(e)
	}
	if e = assets.RecoverAssetStage(stage); e != nil {
		t.Fatal(e)
	}
	if _, e = os.Lstat(stagePath); !errors.Is(e, os.ErrNotExist) {
		t.Fatal("orphan recovery incomplete", e)
	}
	if e = assets.RecoverAssetStage("../original"); e == nil {
		t.Fatal("path traversal cleanup")
	}
}

func TestWindowsHighAssetProcessExit(t *testing.T) {
	ctx := context.Background()
	id := recID(112)
	data := map[string][]byte{"original.mp4": []byte("crash-boundary-original"), "receipt.json": []byte("{}")}
	mode := os.Getenv("CUT_NATIVE_ASSET_CHILD")
	if mode == "staged" || mode == "renamed" {
		as, e := OpenWindowsHighStorage(os.Getenv("CUT_NATIVE_ASSET_ROOT"))
		if e != nil {
			t.Fatal(e)
		}
		tx, e := as.BeginAsset(id)
		if e != nil {
			t.Fatal(e)
		}
		putWinAsset(t, tx, data)
		_, e = tx.commit(ctx, func(renamed bool) {
			if (mode == "renamed") == renamed {
				os.Exit(39)
			}
		})
		t.Fatal("did not reach publication boundary", e)
	}
	for _, mode := range []string{"staged", "renamed"} {
		t.Run(mode, func(t *testing.T) {
			as := winAssetParent(t)
			cmd := exec.Command(os.Args[0], "-test.run=^TestWindowsHighAssetProcessExit$")
			cmd.Env = append(os.Environ(), "CUT_NATIVE_ASSET_CHILD="+mode, "CUT_NATIVE_ASSET_ROOT="+as.path)
			b, e := cmd.CombinedOutput()
			var exit *exec.ExitError
			if !errors.As(e, &exit) || exit.ExitCode() != 39 {
				t.Fatalf("child did not reach stage %s: %v, %s", mode, e, b)
			}
			ps := []HighAssetFile{}
			for n, v := range data {
				ps = append(ps, highProofFor(n, v))
			}
			stages, e := as.AssetStages()
			if e != nil {
				t.Fatal(e)
			}
			if mode == "staged" {
				if len(stages) != 1 {
					t.Fatal("private stage missing", stages)
				}
				if child, e := as.OpenChild(id); !errors.Is(e, os.ErrNotExist) {
					if child != nil {
						child.Close()
					}
					t.Fatal("unpublished directory exposed", e)
				}
				if e = as.RecoverAssetStage(stages[0]); e != nil {
					t.Fatal(e)
				}
				tx, e := as.BeginAsset(id)
				if e != nil {
					t.Fatal(e)
				}
				defer tx.Abort()
				putWinAsset(t, tx, data)
				d, e := tx.Commit(ctx)
				if e != nil {
					t.Fatal(e)
				}
				d.Close()
			} else if len(stages) != 0 {
				t.Fatal("renamed stage still listed")
			}
			d, e := as.OpenVerifiedAsset(ctx, id, ps)
			if e != nil {
				t.Fatal(e)
			}
			defer d.Close()
			checkWinAsset(t, d, data)
		})
	}
}

func TestWindowsHighAssetParentReplacement(t *testing.T) {
	ctx := context.Background()
	root := winAssetParent(t)
	tx, e := root.BeginAsset(recID(113))
	if e != nil {
		t.Fatal(e)
	}
	defer func() { _ = tx.stage.Close() }()
	ps := putWinAsset(t, tx, map[string][]byte{"original.mp4": []byte("guarded"), "receipt.json": []byte("{}")})
	// Directory rename with an open no-delete stage can itself be refused
	// by NTFS. That is a legitimate additional guard; do not weaken it.
	if e = os.Rename(root.path, root.path+"-prior"); e != nil {
		if !errors.Is(e, syscall.Errno(32)) && !errors.Is(e, syscall.ERROR_ACCESS_DENIED) {
			t.Fatal(e)
		}
		if e = tx.Abort(); e != nil {
			t.Fatal(e)
		}
		return
	}
	if e = CreatePrivateJournalParent(root.path); e != nil {
		t.Fatal(e)
	}
	if child, e := tx.Commit(ctx); e == nil {
		child.Close()
		t.Fatal("replacement root written")
	}
	other, e := OpenWindowsHighStorage(root.path)
	if e != nil {
		t.Fatal(e)
	}
	defer other.Close()
	if child, e := other.OpenVerifiedAsset(ctx, recID(113), ps); !errors.Is(e, os.ErrNotExist) {
		if child != nil {
			child.Close()
		}
		t.Fatal("unexpected recovery in replacement root", e)
	}
}

func TestWindowsHighAssetChunkIngress(t *testing.T) {
	ctx := context.Background()
	as := winAssetParent(t)
	id := recID(114)
	tx, e := as.BeginAsset(id)
	if e != nil {
		t.Fatal(e)
	}
	defer tx.Abort()
	data := []byte("original browser chunk")
	w, e := tx.StartOriginalUpload(int64(len(data)))
	if e != nil {
		t.Fatal(e)
	}
	if _, e = w.Write(data[:3]); e != nil {
		t.Fatal(e)
	}
	if e = w.Sync(); e == nil {
		t.Fatal("incomplete upload synced")
	}
	if _, e = w.Write(data); e == nil {
		t.Fatal("oversized chunk accepted")
	}
	if _, e = w.Write(data[3:]); e != nil {
		t.Fatal(e)
	}
	if e = w.Sync(); e != nil {
		t.Fatal(e)
	}
	if e = w.Close(); e != nil {
		t.Fatal(e)
	}
	proof, locked, _, e := tx.SealUploadedOriginal(ctx)
	if e != nil {
		t.Fatal(e)
	}
	if proof != highProofFor("original.mp4", data) {
		locked.Close()
		t.Fatal("received vs independent stream digest mismatch", proof)
	}
	release, e := tx.HoldOriginalProbeAncestors()
	if e != nil {
		locked.Close()
		t.Fatal(e)
	}
	defer release()
	path, e := tx.QualifiedOriginalPath()
	if e != nil {
		locked.Close()
		t.Fatal(e)
	}
	if actual, e := os.ReadFile(path); e != nil || !bytes.Equal(actual, data) {
		locked.Close()
		t.Fatal("locked actual source read", e)
	}
	if f, e := os.OpenFile(path, os.O_WRONLY, 0600); e == nil {
		f.Close()
		locked.Close()
		t.Fatal("external write while locked")
	}
	if e = os.Rename(path, path+"-moved"); e == nil {
		locked.Close()
		t.Fatal("locked path rename")
	}
	if e = locked.Close(); e != nil {
		t.Fatal(e)
	}
	ps := putWinAsset(t, tx, map[string][]byte{"receipt.json": []byte("{}")})
	ps = append(ps, proof)
	d, e := tx.Commit(ctx)
	if e != nil {
		t.Fatal(e)
	}
	d.Close()
	d, e = as.OpenVerifiedAsset(ctx, id, ps)
	if e != nil {
		t.Fatal(e)
	}
	defer d.Close()
	checkWinAsset(t, d, map[string][]byte{"original.mp4": data})
	if n, e := as.MeasureAssets(1024); e != nil || n != int64(len(data)+2) {
		t.Fatal("asset accounting differs", n, e)
	}
}
