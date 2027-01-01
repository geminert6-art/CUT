//go:build windows && (amd64 || arm64) && go1.25

package main

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"

	"github.com/geminert6-art/cut/timeline2"
)

type windowsHighCollection struct {
	root, projects  *timeline2.WindowsHighStorage
	path            string
	cache           map[string]*windowsHighProject
	effects, paired bool
}
type windowsHighProject struct {
	proj, assets    *timeline2.WindowsHighStorage
	path            string
	effects, paired bool
}

// Not used by main.go, the installed launcher or any public runtime switch.
// Only native internal-package qualification may call this constructor.
func newWindowsHighWorkspaceForTests(path string, t mediaTools) (*highWorkspace, error) {
	if !filepath.IsAbs(path) || filepath.Clean(path) != path || filepath.Base(path) != "high-profile" {
		return nil, errors.New("private native qualification collection required")
	}
	root, err := timeline2.OpenWindowsHighStorage(path)
	fresh := false
	if errors.Is(err, os.ErrNotExist) {
		if err = timeline2.CreatePrivateJournalParent(path); err != nil {
			return nil, err
		}
		root, err = timeline2.OpenWindowsHighStorage(path)
		fresh = true
	}
	if err != nil {
		return nil, err
	}
	return initWindowsHighCollection(root, path, t, fresh, highMarker)
}

func initWindowsHighCollection(root *timeline2.WindowsHighStorage, path string, t mediaTools, fresh bool, marker string) (*highWorkspace, error) {
	var err error
	c := &windowsHighCollection{root: root, path: path, cache: map[string]*windowsHighProject{}, effects: marker == windowsEffectsMarker || marker == windowsEffectsRoomMarker || marker == windowsStyledLinkedRoomMarker, paired: marker == windowsPairedMarker || marker == windowsLinkedRoomMarker || marker == windowsStyledLinkedRoomMarker}
	accepted := false
	defer func() {
		if !accepted {
			c.Close()
		}
	}()
	if fresh {
		if err = root.PublishMetadata("FORMAT", []byte(marker)); err != nil {
			return nil, err
		}
		c.projects, err = root.CreateChild("projects")
	} else {
		c.projects, err = root.OpenChild("projects")
	}
	if err != nil {
		return nil, err
	}
	b, err := readNativeHighMetadata(root, "FORMAT", 128)
	if err != nil || string(b) != marker {
		return nil, errors.New("native high collection marker differs")
	}
	if err = c.Check(); err != nil {
		return nil, err
	}
	accepted = true
	return &highWorkspace{root: path, native: c, tools: t, importRequests: map[string]*highImport{}, renderRequests: map[string]*highRender{}}, nil
}

func readNativeHighMetadata(d *timeline2.WindowsHighStorage, leaf string, max int64) ([]byte, error) {
	f, i, err := d.OpenRegular(leaf, max)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, max+1))
	if err != nil || int64(len(b)) != i.Size() {
		return nil, errors.New("protected bounded metadata changed")
	}
	if e := d.Check(); e != nil {
		return nil, e
	}
	return b, nil
}

func (c *windowsHighCollection) Check() error {
	if c == nil || c.root == nil || c.projects == nil {
		return errors.New("closed native collection")
	}
	if err := c.root.Check(); err != nil {
		return err
	}
	return c.projects.Check()
}
func (c *windowsHighCollection) Close() {
	for id, p := range c.cache {
		_ = p.assets.Close()
		_ = p.proj.Close()
		delete(c.cache, id)
	}
	if c.projects != nil {
		_ = c.projects.Close()
	}
	if c.root != nil {
		_ = c.root.Close()
	}
	c.root, c.projects = nil, nil
}
func (c *windowsHighCollection) ProjectIDs(limit int) ([]string, error) {
	if err := c.Check(); err != nil {
		return nil, err
	}
	return c.projects.ProjectIDs(limit)
}
func (c *windowsHighCollection) Project(id string) (nativeHighProject, error) {
	if !assetID.MatchString(id) {
		return nil, errors.New("invalid private project ID")
	}
	if err := c.Check(); err != nil {
		return nil, err
	}
	if p := c.cache[id]; p != nil {
		if err := p.Check(); err != nil {
			return nil, err
		}
		return p, nil
	}
	if len(c.cache) >= maxProjects {
		return nil, errors.New("native project handle bound")
	}
	proj, err := c.projects.OpenChild(id)
	if err != nil {
		return nil, err
	}
	as, err := proj.OpenChild("assets")
	if err != nil {
		proj.Close()
		return nil, err
	}
	p := &windowsHighProject{proj: proj, assets: as, path: filepath.Join(c.path, "projects", id), effects: c.effects, paired: c.paired}
	if err = p.Check(); err != nil {
		as.Close()
		proj.Close()
		return nil, err
	}
	c.cache[id] = p
	return p, nil
}
func (c *windowsHighCollection) CreateProject(id string, metadata []byte) (nativeHighProject, error) {
	if !assetID.MatchString(id) || len(metadata) < 1 || len(metadata) > maxReceipt {
		return nil, errors.New("invalid native project metadata")
	}
	if err := c.Check(); err != nil {
		return nil, err
	}
	proj, err := c.projects.CreateChild(id)
	if err != nil {
		return nil, err
	}
	defer proj.Close()
	as, err := proj.CreateChild("assets")
	if err != nil {
		return nil, err
	}
	as.Close()
	if err = proj.PublishMetadata("project.json", metadata); err != nil {
		return nil, err
	}
	return c.Project(id)
}
func (p *windowsHighProject) Check() error {
	if err := p.proj.Check(); err != nil {
		return err
	}
	return p.assets.Check()
}
func (p *windowsHighProject) ReadMeta() ([]byte, error) {
	if err := p.Check(); err != nil {
		return nil, err
	}
	return readNativeHighMetadata(p.proj, "project.json", maxReceipt)
}
func (p *windowsHighProject) Usage() (int64, error) {
	if err := p.Check(); err != nil {
		return 0, err
	}
	assets, e := p.protectedInputsUsage()
	if e != nil {
		return 0, e
	}
	_, retained, e := p.directFootprint()
	if e != nil || assets > highMaxProject-retained {
		return 0, errors.New("native project storage unavailable")
	}
	return assets + retained, nil
}
func (p *windowsHighProject) LoadRecord(ctx context.Context, src timeline2.Source) (*highRecord, error) {
	if !assetID.MatchString(src.AssetID) {
		return nil, errors.New("asset ID")
	}
	if err := p.Check(); err != nil {
		return nil, err
	}
	dir, err := p.assets.OpenChild(src.AssetID)
	if err != nil {
		return nil, err
	}
	b, err := readNativeHighMetadata(dir, "receipt.json", maxReceipt)
	_ = dir.Close()
	if err != nil {
		return nil, err
	}
	r, err := decodeHighReceiptProfile(b, src, p.paired)
	if err != nil || r.Normalized != nil {
		return nil, errors.New("unqualified native normalized source")
	}
	// Experimental gate admits original + receipt only; unexpected derivatives
	// are not silently accepted by the manifest. Later platform qualification
	// can extend this with protected derivative copies and verified tools.
	proof := []timeline2.HighAssetFile{
		{Name: "original.mp4", Bytes: r.Bytes, SHA256: r.SHA256},
		{Name: "receipt.json", Bytes: int64(len(b)), SHA256: digestBytes(b)},
	}
	verified, err := p.assets.OpenVerifiedAsset(ctx, src.AssetID, proof)
	if err != nil {
		return nil, err
	}
	f, info, err := verified.OpenRegular("original.mp4", r.Bytes)
	if f != nil {
		f.Close()
	}
	verified.Close()
	if err != nil {
		return nil, err
	}
	rec := &highRecord{Receipt: r, Info: info, Dir: filepath.Join(p.path, "assets", src.AssetID)}
	rec.nativeAvailable = func() bool {
		if p.Check() != nil {
			return false
		}
		d, e := p.assets.OpenChild(src.AssetID)
		if e != nil {
			return false
		}
		defer d.Close()
		rf, i, e := d.OpenRegular("original.mp4", r.Bytes)
		if rf != nil {
			rf.Close()
		}
		return e == nil && highIdentity(i, info) && p.Check() == nil
	}
	return rec, nil
}

type windowsHighUpload struct {
	tx           *timeline2.WindowsAssetTransaction
	releaseProbe func()
}

func (p *windowsHighProject) BeginImport(asset string, total int64) (nativeHighUpload, highUploadWriter, error) {
	if err := p.Check(); err != nil {
		return nil, nil, err
	}
	tx, err := p.assets.BeginAsset(asset)
	if err != nil {
		return nil, nil, err
	}
	w, err := tx.StartOriginalUpload(total)
	if err != nil {
		_ = tx.Abort()
		return nil, nil, err
	}
	return &windowsHighUpload{tx: tx}, w, nil
}
func (u *windowsHighUpload) SealOriginal(ctx context.Context) (digest string, info os.FileInfo, locked *os.File, path string, err error) {
	identity, f, i, e := u.tx.SealUploadedOriginal(ctx)
	if e != nil {
		return "", nil, nil, "", e
	}
	u.releaseProbe, e = u.tx.HoldOriginalProbeAncestors()
	if e != nil {
		f.Close()
		return "", nil, nil, "", e
	}
	path, e = u.tx.QualifiedOriginalPath()
	if e != nil {
		f.Close()
		u.releaseProbe()
		u.releaseProbe = nil
		return "", nil, nil, "", e
	}
	return identity.SHA256, i, f, path, nil
}
func (u *windowsHighUpload) Commit(ctx context.Context, b []byte) error {
	p := timeline2.HighAssetFile{Name: "receipt.json", Bytes: int64(len(b)), SHA256: digestBytes(b)}
	if err := u.tx.Put(ctx, p, bytes.NewReader(b)); err != nil {
		return err
	}
	d, err := u.tx.Commit(ctx)
	if d != nil {
		_ = d.Close()
	}
	return err
}
func (u *windowsHighUpload) Abort() error {
	err := u.tx.Abort()
	if u.releaseProbe != nil {
		u.releaseProbe()
		u.releaseProbe = nil
	}
	return err
}
