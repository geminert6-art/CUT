//go:build !windows

package main

import (
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"time"
)

func configureHost(c *exec.Cmd) {}
func openEditor(address string) error {
	var c *exec.Cmd
	if runtime.GOOS == "darwin" {
		c = exec.Command("/usr/bin/open", address)
	} else {
		c = exec.Command("xdg-open", address)
	}
	return c.Run()
}
func showLaunchError(s string) { fmt.Fprintln(os.Stderr, "CUT:", s) }
func shutdownHost(c *exec.Cmd, stopped <-chan error) error {
	_ = c.Process.Signal(os.Interrupt)
	select {
	case e := <-stopped:
		return e
	case <-time.After(10 * time.Second):
		return fmt.Errorf("CUT host is still closing; use Quit CUT inside the editor")
	}
}
