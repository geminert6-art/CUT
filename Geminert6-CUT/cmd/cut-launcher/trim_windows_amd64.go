//go:build windows && amd64 && go1.25

package main

import (
	"context"
	"errors"
	"github.com/geminert6-art/cut/internal/trimtools"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"syscall"
	"unicode/utf16"
	"unsafe"
)

// Ofn is the documented 64-bit OPENFILENAMEW; the caller passes a work
// buffer, never a writable project path or shell command.
type ofn struct {
	Size                 uint32
	Owner, Instance      uintptr
	Filter, Custom       *uint16
	MaxCustom, Index     uint32
	File                 *uint16
	MaxFile              uint32
	FileTitle            *uint16
	MaxTitle             uint32
	Initial, Title       *uint16
	Flags                uint32
	Offset, Ext          uint16
	DefaultExt           *uint16
	CustData, Hook       uintptr
	Template             *uint16
	Reserved             uintptr
	ReservedNum, FlagsEx uint32
}

func pilotSystemDir() (string, error) {
	var b [32768]uint16
	n, _, _ := syscall.NewLazyDLL("kernel32.dll").NewProc("GetSystemDirectoryW").Call(uintptr(unsafe.Pointer(&b[0])), uintptr(len(b)))
	if n == 0 || n >= uintptr(len(b)) {
		return "", errors.New("Windows system folder unavailable")
	}
	return syscall.UTF16ToString(b[:n]), nil
}
func pickPilotFile(system, title, filter string) (string, error) {
	var b [32768]uint16
	f := utf16.Encode([]rune(filter + "\x00\x00"))
	t, _ := syscall.UTF16PtrFromString(title)
	o := ofn{Filter: &f[0], Index: 1, File: &b[0], MaxFile: uint32(len(b)), Title: t, Flags: 0x02000000 | 0x80000 | 0x1000 | 0x800 | 8 | 4}
	o.Size = uint32(unsafe.Sizeof(o))
	if o.Size != 152 {
		return "", errors.New("unsupported Windows file picker layout")
	}
	comdlg := syscall.NewLazyDLL(filepath.Join(system, "comdlg32.dll"))
	ok, _, _ := comdlg.NewProc("GetOpenFileNameW").Call(uintptr(unsafe.Pointer(&o)))
	runtime.KeepAlive(f)
	runtime.KeepAlive(t)
	if ok == 0 {
		why, _, _ := comdlg.NewProc("CommDlgExtendedError").Call()
		if why != 0 {
			return "", errors.New("the Windows selection dialog failed; the separate pilot also supports explicit local paths")
		}
		return "", context.Canceled
	}
	p := syscall.UTF16ToString(b[:])
	if !filepath.IsAbs(p) || p != filepath.Clean(p) {
		return "", errors.New("an ordinary absolute file selection is required")
	}
	return p, nil
}
func openTrimEditor(system, address string) error {
	shell := syscall.NewLazyDLL(filepath.Join(system, "shell32.dll"))
	for _, id := range []uintptr{0x002a, 0x0026} {
		var b [260]uint16
		r, _, _ := shell.NewProc("SHGetFolderPathW").Call(0, id, 0, 0, uintptr(unsafe.Pointer(&b[0])))
		if int32(r) < 0 {
			continue
		}
		base := syscall.UTF16ToString(b[:])
		if !filepath.IsAbs(base) {
			continue
		}
		p := filepath.Join(base, "Microsoft", "Edge", "Application", "msedge.exe")
		if !regular(p) {
			continue
		}
		c := exec.Command(p, "--app="+address, "--new-window")
		c.Dir = system
		if e := c.Start(); e != nil {
			continue
		}
		return c.Process.Release()
	}
	return errors.New("Microsoft Edge must be installed locally to open the Windows trim pilot")
}
func runWindowsTrimPilot(args []string) error    { return runWindowsPrivatePilot(args, "trim") }
func runWindowsEffectsPilot(args []string) error { return runWindowsPrivatePilot(args, "effects") }
func runWindowsLinkedPilot(args []string) error  { return runWindowsPrivatePilot(args, "linked") }
func runWindowsStyledLinkedPilot(args []string) error {
	return runWindowsPrivatePilot(args, "styled-linked")
}
func runWindowsPrivatePilot(args []string, pilot string) error {
	mode, scope, title := "--windows-trim-pilot", trimtools.Scope, "CUT Trim"
	switch pilot {
	case "trim":
	case "effects":
		mode, scope, title = "--windows-effects-pilot", trimtools.EffectsScope, "CUT Effects Room"
	case "linked":
		mode, scope, title = "--windows-linked-pilot", trimtools.LinkedScope, "CUT Linked Edit Room"
	case "styled-linked":
		mode, scope, title = "--windows-styled-linked-pilot", trimtools.StyledLinkedScope, "CUT Styled Linked Room"
	default:
		return errors.New("Unknown private pilot")
	}
	system, e := pilotSystemDir()
	if e != nil {
		return e
	}
	if len(args) == 0 {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		ole := syscall.NewLazyDLL(filepath.Join(system, "ole32.dll"))
		hr, _, _ := ole.NewProc("CoInitializeEx").Call(0, 6)
		if int32(hr) < 0 {
			return errors.New("Windows file dialogs are unavailable; use the explicit trim-pilot file paths")
		}
		defer ole.NewProc("CoUninitialize").Call()
		a, e := pickPilotFile(system, title+" — authorize the original verified Gyan FFmpeg 7.1.1 full-build ZIP", "Release archive (*.zip)\x00*.zip")
		if e != nil {
			return e
		}
		f, e := pickPilotFile(system, title+" — authorize extracted ffmpeg.exe and its sibling ffprobe.exe", "Expected tool (ffmpeg.exe)\x00ffmpeg.exe")
		if e != nil {
			return e
		}
		args = []string{"--approved-media-archive", a, "--ffmpeg", f, "--ffprobe", filepath.Join(filepath.Dir(f), "ffprobe.exe")}
	}
	if _, _, _, e = trimtools.Arguments(args); e != nil {
		return e
	}
	host, _, e := installedPaths()
	if e != nil {
		return e
	}
	if !filepath.IsAbs(host) || !regular(host) {
		return errors.New("installed local CUT host not found")
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	return launchHost(ctx, host, append([]string{mode}, args...), func(url string) error { return openTrimEditor(system, url) }, scope)
}
