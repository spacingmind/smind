//go:build windows

package main

import (
	"os/exec"
	"syscall"
)

// startDetachedDaemon starts `<exe> serve` detached from this console.
// Windows has no login shell: the daemon inherits this process's environment.
func startDetachedDaemon(exe string) error {
	const detachedProcess = 0x00000008
	cmd := exec.Command(exe, "serve")
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: syscall.CREATE_NEW_PROCESS_GROUP | detachedProcess}
	if err := cmd.Start(); err != nil {
		return err
	}
	return cmd.Process.Release()
}
