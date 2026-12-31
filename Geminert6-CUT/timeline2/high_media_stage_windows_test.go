//go:build windows && (amd64 || arm64) && go1.25

package timeline2

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"testing"
)

func winMediaParent(t *testing.T, name string) *WindowsHighStorage {
	t.Helper()
	p := openWinStorageTest(t, winTestParent(t))
	d, e := p.CreateChild(name)
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() { _ = d.Close() })
	return d
}
func stageSyntheticMedia(t *testing.T, s *WindowsMediaStage, data []byte) WindowsMediaEvidence {
	t.Helper()
	// Actual bounded write-through writes in uneven chunks; these synthetic
	// bytes are just storage test fixtures, not encoded media claims.
	for j := 0; j < len(data); {
		n := min(len(data)-j, 777)
		k, e := s.Write(data[j : j+n])
		if e != nil || k != n {
			t.Fatal("stage write", k, e)
		}
		j += n
	}
	proof, e := s.Seal(context.Background())
	if e != nil {
		t.Fatal(e)
	}
	sum := sha256.Sum256(data)
	if proof.Bytes != int64(len(data)) || proof.SHA256 != hex.EncodeToString(sum[:]) {
		t.Fatal("sealed evidence differs", proof)
	}
	return proof
}
func TestWindowsHighMediaProtectedDerivative(t *testing.T) {
	ctx := context.Background()
	project := openWinStorageTest(t, winTestParent(t))
	jobs, e := project.CreateChild("jobs")
	if e != nil {
		t.Fatal(e)
	}
	defer jobs.Close()
	assets, e := project.CreateChild("assets")
	if e != nil {
		t.Fatal(e)
	}
	defer assets.Close()
	if stage, e := jobs.BeginDerivativeStage("../normalized.wav", 2048); e == nil {
		stage.Abort()
		t.Fatal("arbitrary path accepted")
	}
	s, e := jobs.BeginDerivativeStage("normalized.wav", 65<<10)
	if e != nil {
		t.Fatal(e)
	}
	defer s.Abort()
	if e = jobs.RecoverMediaStage(s.StageID()); !errors.Is(e, syscall.Errno(32)) {
		t.Fatal("active media stage lease not respected", e)
	}
	data := bytes.Repeat([]byte{5, 11, 26, 55}, 1025)
	proof := stageSyntheticMedia(t, s, data)
	probe, e := s.OpenProbe(ctx)
	if e != nil {
		t.Fatal(e)
	}
	observed, e := os.ReadFile(probe.Path())
	if e != nil || !bytes.Equal(observed, data) {
		probe.Close()
		t.Fatal("qualified pathname bytes", e)
	}
	if f, e := os.OpenFile(probe.Path(), os.O_WRONLY, 0600); e == nil {
		f.Close()
		probe.Close()
		t.Fatal("probe path write accepted")
	}
	if e = os.Rename(probe.Path(), probe.Path()+"-moved"); e == nil {
		probe.Close()
		t.Fatal("probe path rename accepted")
	}
	if _, e = s.OpenProbe(ctx); e == nil {
		probe.Close()
		t.Fatal("concurrent probe accepted")
	}
	if e = probe.Close(); e != nil {
		t.Fatal(e)
	}
	if probe.Path() != "" {
		t.Fatal("closed probe path retained")
	}
	tx, e := assets.BeginAsset(recID(140))
	if e != nil {
		t.Fatal(e)
	}
	defer tx.Abort()
	original := []byte("selected original storage bytes")
	ps := putWinAsset(t, tx, map[string][]byte{"original.mp4": original, "receipt.json": []byte("{}")})
	foreignAssets := winAssetParent(t)
	foreign, e := foreignAssets.BeginAsset(recID(144))
	if e != nil {
		t.Fatal(e)
	}
	defer foreign.Abort()
	putWinAsset(t, foreign, map[string][]byte{"original.mp4": original})
	if e = s.CopyQualifiedDerivative(ctx, foreign, proof); e == nil {
		t.Fatal("derivative copied between projects")
	}
	wrong := proof
	wrong.Bytes--
	if e = s.CopyQualifiedDerivative(ctx, tx, wrong); e == nil {
		t.Fatal("different derivative proof accepted")
	}
	if e = s.CopyQualifiedDerivative(ctx, tx, proof); e != nil {
		t.Fatal(e)
	}
	ps = append(ps, HighAssetFile{Name: proof.Name, Bytes: proof.Bytes, SHA256: proof.SHA256})
	d, e := tx.Commit(ctx)
	if e != nil {
		t.Fatal(e)
	}
	d.Close()
	d, e = assets.OpenVerifiedAsset(ctx, recID(140), ps)
	if e != nil {
		t.Fatal(e)
	}
	defer d.Close()
	checkWinAsset(t, d, map[string][]byte{"original.mp4": original, "normalized.wav": data})
	if e = s.Abort(); e != nil {
		t.Fatal(e)
	}
	if names, e := jobs.MediaStages(32); e != nil || len(names) != 0 {
		t.Fatal(names, e)
	}
	// Normalized MP4 can be stored/probed, but the existing asset manifest
	// has not been extended; it must be refused instead of mislabelled.
	video, e := jobs.BeginDerivativeStage("normalized.mp4", 256)
	if e != nil {
		t.Fatal(e)
	}
	defer video.Abort()
	v := stageSyntheticMedia(t, video, []byte("test movie bytes"))
	other, e := assets.BeginAsset(recID(141))
	if e != nil {
		t.Fatal(e)
	}
	defer other.Abort()
	putWinAsset(t, other, map[string][]byte{"original.mp4": original})
	if e = video.CopyQualifiedDerivative(ctx, other, v); e == nil {
		t.Fatal("unqualified normalized MP4 manifest accepted")
	}
}

func TestWindowsHighMediaExportAtomicVerification(t *testing.T) {
	ctx := context.Background()
	ex := winMediaParent(t, "exports")
	id := recID(142)
	data := bytes.Repeat([]byte{7, 42, 17}, 4097)
	receipt := []byte("{\"test\":\"synthetic storage receipt\"}")
	s, e := ex.BeginExportStage(id, int64(len(data)))
	if e != nil {
		t.Fatal(e)
	}
	defer s.Abort()
	proof := stageSyntheticMedia(t, s, data)
	if _, e = ex.OpenChild(id); !errors.Is(e, os.ErrNotExist) {
		t.Fatal("partial export visible", e)
	}
	wrong := proof
	wrong.Bytes--
	if d, e := s.CommitExport(ctx, wrong, receipt); e == nil {
		d.Close()
		t.Fatal("wrong qualification accepted")
	}
	p, e := s.OpenProbe(ctx)
	if e != nil {
		t.Fatal(e)
	}
	if d, e := s.CommitExport(ctx, proof, receipt); e == nil {
		d.Close()
		p.Close()
		t.Fatal("commit during active proof")
	}
	f, e := io.ReadAll(p)
	if e != nil || !bytes.Equal(f, data) {
		p.Close()
		t.Fatal("probe readback", e)
	}
	p.Close()
	d, e := s.CommitExport(ctx, proof, receipt)
	if e != nil {
		t.Fatal(e)
	}
	d.Close()
	if e = s.Abort(); e != nil {
		t.Fatal("abort published output", e)
	}
	d, e = ex.OpenVerifiedMediaExport(ctx, id, proof, receipt)
	if e != nil {
		t.Fatal(e)
	}
	defer d.Close()
	reader, _, e := d.OpenRegular("output.mp4", proof.Bytes)
	if e != nil {
		t.Fatal(e)
	}
	actual, e := io.ReadAll(reader)
	reader.Close()
	if e != nil || !bytes.Equal(actual, data) {
		t.Fatal("completed output bytes", e)
	}
	if _, e = ex.OpenVerifiedMediaExport(ctx, id, proof, []byte("bad receipt")); e == nil {
		t.Fatal("different receipt accepted")
	}
	conflict, e := ex.BeginExportStage(id, 100)
	if e != nil {
		t.Fatal(e)
	}
	defer conflict.Abort()
	other := stageSyntheticMedia(t, conflict, []byte("other"))
	if next, e := conflict.CommitExport(ctx, other, receipt); !errors.Is(e, os.ErrExist) {
		if next != nil {
			next.Close()
		}
		t.Fatal("existing export conflict", e)
	}
	if e = conflict.Abort(); e != nil {
		t.Fatal(e)
	}
	prior, e := ex.OpenVerifiedMediaExport(ctx, id, proof, receipt)
	if e != nil {
		t.Fatal("previous verified output lost", e)
	}
	prior.Close()
}

func TestWindowsHighMediaOrphanRefusals(t *testing.T) {
	ctx := context.Background()
	jobs := winMediaParent(t, "jobs")
	s, e := jobs.BeginDerivativeStage("proxy.mp4", 8)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = s.Write([]byte("123456789")); e == nil {
		t.Fatal("overflowing stage write accepted")
	}
	if _, e = s.Seal(ctx); e == nil {
		t.Fatal("oversized stage sealed")
	}
	if e = s.Abort(); e != nil {
		t.Fatal(e)
	}
	s, e = jobs.BeginDerivativeStage("proxy.wav", 64)
	if e != nil {
		t.Fatal(e)
	}
	stageSyntheticMedia(t, s, []byte("test"))
	// Simulate a closed interrupted stage without app cleanup.
	path, id := s.stage.path, s.StageID()
	if e = s.stage.Close(); e != nil {
		t.Fatal(e)
	}
	unknown := filepath.Join(path, "user-original")
	if e = os.WriteFile(unknown, []byte("keep"), 0600); e != nil {
		t.Fatal(e)
	}
	if e = jobs.RecoverMediaStage(id); e == nil {
		t.Fatal("unknown orphan member removed")
	}
	if b, e := os.ReadFile(unknown); e != nil || string(b) != "keep" {
		t.Fatal("unknown file touched", e)
	}
	if e = os.Remove(unknown); e != nil {
		t.Fatal(e)
	}
	outside := filepath.Join(filepath.Dir(jobs.path), "linked-original")
	if e = os.Link(filepath.Join(path, "proxy.wav"), outside); e != nil {
		t.Fatal(e)
	}
	if e = jobs.RecoverMediaStage(id); e == nil {
		t.Fatal("linked orphan accepted")
	}
	if b, e := os.ReadFile(outside); e != nil || string(b) != "test" {
		t.Fatal("outside original affected", e)
	}
	if e = os.Remove(outside); e != nil {
		t.Fatal(e)
	}
	names, e := jobs.MediaStages(16)
	if e != nil || len(names) != 1 || names[0] != id {
		t.Fatal("orphan enumeration", names, e)
	}
	if e = jobs.RecoverMediaStage(id); e != nil {
		t.Fatal(e)
	}
	if _, e = os.Lstat(path); !errors.Is(e, os.ErrNotExist) {
		t.Fatal("orphan retained", e)
	}
}

func TestWindowsHighMediaExportProcessExit(t *testing.T) {
	ctx := context.Background()
	id := recID(143)
	data := []byte("native output boundary bytes")
	receipt := []byte("{\"test\":1}")
	mode := os.Getenv("CUT_NATIVE_MEDIA_CHILD")
	if mode == "staged" || mode == "renamed" {
		d, e := OpenWindowsHighStorage(os.Getenv("CUT_NATIVE_MEDIA_ROOT"))
		if e != nil {
			t.Fatal(e)
		}
		s, e := d.BeginExportStage(id, 64)
		if e != nil {
			t.Fatal(e)
		}
		p := stageSyntheticMedia(t, s, data)
		_, e = s.commitExport(ctx, p, receipt, func(renamed bool) {
			if (mode == "renamed") == renamed {
				os.Exit(40)
			}
		})
		t.Fatal("did not reach media publication boundary", e)
	}
	for _, mode := range []string{"staged", "renamed"} {
		t.Run(mode, func(t *testing.T) {
			ex := winMediaParent(t, "exports")
			cmd := exec.Command(os.Args[0], "-test.run=^TestWindowsHighMediaExportProcessExit$")
			cmd.Env = append(os.Environ(), "CUT_NATIVE_MEDIA_CHILD="+mode, "CUT_NATIVE_MEDIA_ROOT="+ex.path)
			log, e := cmd.CombinedOutput()
			var exit *exec.ExitError
			if !errors.As(e, &exit) || exit.ExitCode() != 40 {
				t.Fatal("media boundary not reached", e, string(log))
			}
			sum := sha256.Sum256(data)
			p := WindowsMediaEvidence{Name: "output.mp4", Bytes: int64(len(data)), SHA256: hex.EncodeToString(sum[:])}
			stages, e := ex.MediaStages(16)
			if e != nil {
				t.Fatal(e)
			}
			if mode == "staged" {
				if len(stages) != 1 {
					t.Fatal(stages)
				}
				if d, e := ex.OpenChild(id); !errors.Is(e, os.ErrNotExist) {
					if d != nil {
						d.Close()
					}
					t.Fatal("staged result published", e)
				}
				if e = ex.RecoverMediaStage(stages[0]); e != nil {
					t.Fatal(e)
				}
				s, e := ex.BeginExportStage(id, 64)
				if e != nil {
					t.Fatal(e)
				}
				defer s.Abort()
				p = stageSyntheticMedia(t, s, data)
				d, e := s.CommitExport(ctx, p, receipt)
				if e != nil {
					t.Fatal(e)
				}
				d.Close()
			} else if len(stages) != 0 {
				t.Fatal(stages)
			}
			d, e := ex.OpenVerifiedMediaExport(ctx, id, p, receipt)
			if e != nil {
				t.Fatal(e)
			}
			defer d.Close()
		})
	}
}
