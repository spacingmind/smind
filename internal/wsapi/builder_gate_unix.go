//go:build !windows

package wsapi

import (
	"os/exec"
	"syscall"
)

// gateStart starts the gate command in its own process group and returns how
// to kill the whole tree (a timeout) and how to release it once Wait returned
// (nothing to release on unix).
func gateStart(cmd *exec.Cmd) (killTree, release func(), err error) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		return nil, nil, err
	}
	killTree = func() { _ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	return killTree, func() {}, nil
}
