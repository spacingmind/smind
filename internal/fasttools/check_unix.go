//go:build !windows

package fasttools

import (
	"os/exec"
	"syscall"
)

// checkOwnProcessGroup puts a check command in its own process group, so a
// timeout kills the whole tree.
func checkOwnProcessGroup(cmd *exec.Cmd) { cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true} }

// checkKillTree kills a check command's process group.
func checkKillTree(cmd *exec.Cmd) error {
	if cmd.Process == nil {
		return nil
	}
	return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
}
