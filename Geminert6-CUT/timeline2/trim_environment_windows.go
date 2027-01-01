//go:build windows && amd64 && go1.25

package timeline2

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"unsafe"

	"github.com/geminert6-art/cut/internal/trimtools"
)

// Private application host lease. Only the two fixed names of already
// extracted local executables are admitted; no download, install or PATH probe.
type WindowsTrimEnvironment struct {
	FFmpeg, FFprobe, Collection, System32 string
	Root                                  *WindowsHighStorage
	Fresh                                 bool
	pins                                  []*os.File
}

func (e *WindowsTrimEnvironment) Close() {
	for i := len(e.pins) - 1; i >= 0; i-- {
		e.pins[i].Close()
	}
	e.pins = nil
	if e.Root != nil {
		e.Root.Close()
		e.Root = nil
	}
}

// Hold each named directory against rename for the life of path-based tool
// subprocesses; reject every reparse point and substituted/network volume.
func trimPinDirs(raw string, final uint32) ([]*os.File, error) {
	p, parts, e := wPath(raw)
	if e != nil || len(parts) == 0 {
		return nil, bad("ordinary fixed local folders required")
	}
	root, e := wWalk(p[:3], wAttr|wTraverse)
	if e != nil {
		return nil, e
	}
	fs := []*os.File{root}
	for i, part := range parts {
		access := uint32(wAttr | wTraverse | wSync)
		if i == len(parts)-1 {
			access = final | wSync
		}
		child, x := wOpenRelative(fs[len(fs)-1], part, access, syscall.FILE_SHARE_READ|syscall.FILE_SHARE_WRITE, wOpen, true, 0)
		if x == nil {
			fs = append(fs, child)
			_, x = wInfo(child, true)
		}
		if x != nil {
			for _, f := range fs {
				f.Close()
			}
			return nil, x
		}
	}
	return fs, nil
}
func winTrimFolders() (string, string, error) {
	var system [32768]uint16
	n, _, _ := wK32.NewProc("GetSystemDirectoryW").Call(uintptr(unsafe.Pointer(&system[0])), uintptr(len(system)))
	if n == 0 || n >= uintptr(len(system)) {
		return "", "", bad("Windows system folder unavailable")
	}
	s := syscall.UTF16ToString(system[:n])
	if _, _, e := wPath(s); e != nil {
		return "", "", e
	}
	// SHGetFolderPathW maps CSIDL_LOCAL_APPDATA to the current user's
	// FOLDERID_LocalAppData (current path). It never trusts LOCALAPPDATA.
	var folder [260]uint16
	r, _, _ := syscall.NewLazyDLL(filepath.Join(s, "shell32.dll")).NewProc("SHGetFolderPathW").Call(0, 0x001c, 0, 0, uintptr(unsafe.Pointer(&folder[0])))
	if int32(r) < 0 {
		return "", "", bad("OS local app data folder unavailable")
	}
	p := syscall.UTF16ToString(folder[:])
	if _, _, e := wPath(p); e != nil {
		return "", "", e
	}
	return s, p, nil
}
func trimCheckMedia(e *WindowsTrimEnvironment, archive, ff, probe string) error {
	for _, p := range []string{archive, ff, probe} {
		if _, _, x := wPath(p); x != nil || p != filepath.Clean(p) {
			return bad("explicit absolute local media paths required")
		}
	}
	if filepath.Base(ff) != "ffmpeg.exe" || filepath.Base(probe) != "ffprobe.exe" || filepath.Dir(ff) != filepath.Dir(probe) || !strings.EqualFold(filepath.Ext(archive), ".zip") {
		return bad("approved ZIP and sibling ffmpeg.exe/ffprobe.exe required")
	}
	ad, x := wWalk(filepath.Dir(archive), wAttr|wTraverse)
	if x != nil {
		return x
	}
	defer ad.Close()
	af, x := wOpenRelative(ad, filepath.Base(archive), wGenericRead, syscall.FILE_SHARE_READ, wOpen, false, 0)
	if x != nil {
		return x
	}
	defer af.Close()
	ai, x := wInfo(af, false)
	if x != nil || wSize(ai) > uint64(trimtools.MaxArchive) {
		return bad("invalid selected archive")
	}
	identity, x := trimtools.Approved(af, int64(wSize(ai)))
	if x != nil {
		return x
	}
	fs, x := trimPinDirs(filepath.Dir(ff), wGenericRead|wTraverse)
	if x != nil {
		return x
	}
	e.pins = append(e.pins, fs...)
	d := fs[len(fs)-1]
	user, x := wCurrentSID()
	if x != nil {
		return x
	}
	if x = wPrivate(d, user, false); x != nil {
		return bad("media tools must be in an ordinary private current-user directory")
	}
	// Static build: reject extra DLLs, plugins, config files and subdirectories.
	ls, x := d.ReadDir(4)
	if x != nil && !errors.Is(x, io.EOF) {
		return x
	}
	if len(ls) < 2 || len(ls) > 3 {
		return bad("use a clean extracted bin directory")
	}
	for _, de := range ls {
		if (de.Name() != "ffmpeg.exe" && de.Name() != "ffprobe.exe" && de.Name() != "ffplay.exe") || !de.Type().IsRegular() {
			return bad("unexpected media-tool directory member")
		}
	}
	for _, v := range []struct {
		name string
		want trimtools.File
	}{{ff, identity.FFmpeg}, {probe, identity.FFprobe}} {
		f, x := wOpenRelative(d, filepath.Base(v.name), wGenericRead, syscall.FILE_SHARE_READ, wOpen, false, 0)
		if x != nil {
			return x
		}
		e.pins = append(e.pins, f)
		i, x := wInfo(f, false)
		if x != nil || wPrivate(f, user, false) != nil || wSize(i) > uint64(trimtools.MaxTool) || !v.want.Matches(f, int64(wSize(i))) {
			return bad("local executable differs from verified publisher archive or is not private")
		}
	}
	e.FFmpeg, e.FFprobe = ff, probe
	return nil
}

const trimFolder = "Geminert6-CUT-Windows-Trim-Pilot-v1"
const effectsRoomFolder = "Geminert6-CUT-Windows-Effects-Room-v1"
const linkedRoomFolder = "Geminert6-CUT-Windows-Linked-Edit-Room-v1"
const styledLinkedRoomFolder = "Geminert6-CUT-Windows-Styled-Linked-Room-v1"

func OpenWindowsTrimEnvironment(archive, ff, probe string) (*WindowsTrimEnvironment, error) {
	return openWindowsPilotEnvironment(archive, ff, probe, trimFolder)
}

// Same pinned-media and ordinary-handle policy, fixed different folder and
// independent zero-share session lease. Refuse elevation/effective admin
// before any tool provisioning, project write or session bind.
func OpenWindowsEffectsEnvironment(archive, ff, probe string) (*WindowsTrimEnvironment, error) {
	if err := standardEffectsToken(); err != nil {
		return nil, err
	}
	return openWindowsPilotEnvironment(archive, ff, probe, effectsRoomFolder)
}

// Linked Room applies the identical non-elevated, confirmed non-admin
// policy as Effects Room but a third distinct fixed collection and lease.
func OpenWindowsLinkedEnvironment(archive, ff, probe string) (*WindowsTrimEnvironment, error) {
	if err := standardEffectsToken(); err != nil {
		return nil, err
	}
	return openWindowsPilotEnvironment(archive, ff, probe, linkedRoomFolder)
}
func OpenWindowsStyledLinkedEnvironment(archive, ff, probe string) (*WindowsTrimEnvironment, error) {
	if e := standardEffectsToken(); e != nil {
		return nil, e
	}
	return openWindowsPilotEnvironment(archive, ff, probe, styledLinkedRoomFolder)
}
func standardEffectsToken() error {
	sys, _, e := winTrimFolders()
	if e != nil {
		return errors.Join(trimtools.ErrStandardUser, e)
	}
	proc, e := syscall.GetCurrentProcess()
	if e != nil {
		return trimtools.ErrStandardUser
	}
	var tok syscall.Token
	if e = syscall.OpenProcessToken(proc, syscall.TOKEN_QUERY, &tok); e != nil {
		return trimtools.ErrStandardUser
	}
	defer tok.Close()
	var elevated, n uint32
	if e = syscall.GetTokenInformation(tok, syscall.TokenElevation, (*byte)(unsafe.Pointer(&elevated)), 4, &n); e != nil || n != 4 || elevated != 0 {
		return trimtools.ErrStandardUser
	}
	// CheckTokenMembership distinguishes an API refusal from a confirmed
	// false member result. No token duplication, impersonation or ACL change.
	sid, e := syscall.StringToSid("S-1-5-32-544")
	if e != nil {
		return trimtools.ErrStandardUser
	}
	check := syscall.NewLazyDLL(filepath.Join(sys, "advapi32.dll")).NewProc("CheckTokenMembership")
	if check.Find() != nil {
		return trimtools.ErrStandardUser
	}
	var member uint32
	ok, _, _ := check.Call(0, uintptr(unsafe.Pointer(sid)), uintptr(unsafe.Pointer(&member)))
	runtime.KeepAlive(sid)
	if ok == 0 || member != 0 {
		return trimtools.ErrStandardUser
	}
	return nil
}

func openWindowsPilotEnvironment(archive, ff, probe, folder string) (*WindowsTrimEnvironment, error) {
	if folder != trimFolder && folder != effectsRoomFolder && folder != linkedRoomFolder && folder != styledLinkedRoomFolder {
		return nil, bad("unknown application pilot directory")
	}

	// An x64 executable alone is not proof of a native x64 OS (Windows
	// also emulates x64 applications on ARM64). Decline non-native or unknown.
	wow := wK32.NewProc("IsWow64Process2")
	if wow.Find() != nil {
		return nil, trimtools.ErrWindows
	}
	self, x := syscall.GetCurrentProcess()
	if x != nil {
		return nil, x
	}
	var processMachine, nativeMachine uint16
	successMachine, _, _ := wow.Call(uintptr(self), uintptr(unsafe.Pointer(&processMachine)), uintptr(unsafe.Pointer(&nativeMachine)))
	if successMachine == 0 || processMachine != 0 || nativeMachine != 0x8664 {
		return nil, trimtools.ErrWindows
	}
	e := new(WindowsTrimEnvironment)
	success := false
	defer func() {
		if !success {
			e.Close()
		}
	}()
	// All tool checks precede all application storage writes.
	if x := trimCheckMedia(e, archive, ff, probe); x != nil {
		return nil, errors.Join(trimtools.ErrMedia, x)
	}
	s, base, x := winTrimFolders()
	if x != nil {
		return nil, x
	}
	fs, x := trimPinDirs(base, wDirUse)
	if x != nil {
		return nil, x
	}
	e.pins = append(e.pins, fs...)
	p := fs[len(fs)-1]
	user, x := wCurrentSID()
	if x != nil {
		return nil, x
	}
	if x = wPrivate(p, user, false); x != nil {
		return nil, bad("LocalAppData does not provide a private current-user parent")
	}
	// Claim only our fixed new child; never secure or convert an existing directory.
	sd, x := wPrivateDescriptor(user, true)
	if x != nil {
		return nil, x
	}
	defer syscall.LocalFree(syscall.Handle(sd))
	share := uint32(syscall.FILE_SHARE_READ | syscall.FILE_SHARE_WRITE)
	f, x := wOpenRelative(p, folder, wDirUse, share, wOpen, true, 0)
	if errors.Is(x, os.ErrNotExist) {
		f, x = wOpenRelative(p, folder, wDirUse, share, wCreateNew, true, sd)
		e.Fresh = x == nil
	}
	if x != nil {
		return nil, x
	}
	e.pins = append(e.pins, f)
	id, x := wInfo(f, true)
	if x != nil || wPrivate(f, user, true) != nil {
		return nil, bad("existing trim folder is not a protected ordinary current-user directory")
	}
	// A second process has a different Go mutex. One zero-byte, strictly
	// private marker is opened with no sharing for the lifetime of this host,
	// so two instances cannot race a saved revision or a render publication.
	// Existing collections must already have the exact marker; never add it to
	// or rewrite an unrecognized existing folder. The OS drops the lease on exit.
	lockDisp := uint32(wOpen)
	var lockSD uintptr
	if e.Fresh {
		lockDisp = wCreateNew
		lockSD, x = wPrivateDescriptor(user, false)
		if x != nil {
			return nil, x
		}
		defer syscall.LocalFree(syscall.Handle(lockSD))
	}
	lock, x := wOpenRelative(f, "pilot-session.lock", wGenericRead, 0, lockDisp, false, lockSD)
	if x != nil {
		return nil, bad("trim room is already open, or its private lock is unavailable")
	}
	e.pins = append(e.pins, lock)
	li, x := wInfo(lock, false)
	if x != nil || wSize(li) != 0 || wPrivate(lock, user, true) != nil {
		return nil, bad("unrecognized private pilot lock")
	}
	e.Collection = filepath.Join(base, folder)
	e.System32 = s
	e.Root, x = OpenWindowsHighStorage(e.Collection)
	if x != nil {
		return nil, x
	}
	if !wSame(id, e.Root.id) {
		return nil, bad("trim folder identity changed")
	}
	runtime.KeepAlive(f)
	success = true
	return e, nil
}
