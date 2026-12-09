//go:build !windows

package wsapi

import (
	"os/exec"
	"syscall"
)

// gateOwnProcessGroup puts the gate command in its own process group, so a
// timeout kills the whole tree.
func gateOwnProcessGroup(cmd *exec.Cmd) { cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true} }

// gateKillTree kills the gate command's process group.
func gateKillTree(cmd *exec.Cmd) { _ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
