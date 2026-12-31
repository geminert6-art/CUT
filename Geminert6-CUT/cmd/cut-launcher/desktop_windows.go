//go:build windows

package main

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"time"
	"unsafe"
)

func configureHost(c *exec.Cmd) {
	c.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
}
func openEditor(address string) error {
	// Prefer the real installed Edge app-mode wrapper; no extension or download.
	for _, key := range []string{"ProgramFiles(x86)", "ProgramFiles"} {
		base := os.Getenv(key)
		if !filepath.IsAbs(base) {
			continue
		}
		exe := filepath.Join(base, "Microsoft", "Edge", "Application", "msedge.exe")
		if !regular(exe) {
			continue
		}
		c := exec.Command(exe, "--app="+address, "--new-window")
		if e := c.Start(); e == nil {
			go func() { _ = c.Wait() }()
			return nil
		}
	}
	verb, e := syscall.UTF16PtrFromString("open")
	if e != nil {
		return e
	}
	uri, e := syscall.UTF16PtrFromString(address)
	if e != nil {
		return e
	}
	shell := syscall.NewLazyDLL("shell32.dll").NewProc("ShellExecuteW")
	r, _, _ := shell.Call(0, uintptr(unsafe.Pointer(verb)), uintptr(unsafe.Pointer(uri)), 0, 0, 1)
	if r <= 32 {
		return errors.New("Windows could not open the editor")
	}
	return nil
}
func showLaunchError(text string) {
	title, _ := syscall.UTF16PtrFromString("CUT")
	message, _ := syscall.UTF16PtrFromString(text)
	if message != nil {
		proc := syscall.NewLazyDLL("user32.dll").NewProc("MessageBoxW")
		_, _, _ = proc.Call(0, uintptr(unsafe.Pointer(message)), uintptr(unsafe.Pointer(title)), 0x10)
	}
}
func shutdownHost(c *exec.Cmd, stopped <-chan error) error { // Windows normally exits through the editor's Quit action.
	select {
	case e := <-stopped:
		return e
	case <-time.After(5 * time.Second):
		return errors.New("Use Quit CUT inside the editor to end the local host safely")
	}
}
