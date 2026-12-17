//go:build windows

package fasttools

import "os/exec"

// checkOwnProcessGroup is a no-op on Windows: the command itself is killed.
func checkOwnProcessGroup(*exec.Cmd) {}

// checkKillTree kills the check command's process.
func checkKillTree(cmd *exec.Cmd) error {
	if cmd.Process == nil {
		return nil
	}
	return cmd.Process.Kill()
}
