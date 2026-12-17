//go:build !windows

package main

import (
	"os"
	"os/exec"
	"syscall"
)

// startDetachedDaemon starts `<exe> serve` from a login shell, so the daemon
// gets the Human's full environment (PATH, toolchains, provider settings)
// and not the update's own. It runs in a new session with no terminal and
// outlives this process; the daemon writes its own daemon.log.
func startDetachedDaemon(exe string) error {
	shell := os.Getenv("SHELL")
	if shell == "" {
		shell = "/bin/sh"
	}
	// "$0" is exe, passed as an argument so no quoting is needed.
	cmd := exec.Command(shell, "-l", "-c", `exec "$0" serve`, exe)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	null, err := os.OpenFile(os.DevNull, os.O_RDWR, 0)
	if err != nil {
		return err
	}
	defer func() { _ = null.Close() }()
	cmd.Stdin, cmd.Stdout, cmd.Stderr = null, null, null
	if err := cmd.Start(); err != nil {
		return err
	}
	return cmd.Process.Release()
}
