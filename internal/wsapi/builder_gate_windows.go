//go:build windows

package wsapi

import "os/exec"

// gateOwnProcessGroup is a no-op on Windows (the gate is a POSIX `sh -c`
// command; a missing sh surfaces as a run error).
func gateOwnProcessGroup(cmd *exec.Cmd) {}

// gateKillTree kills the gate command's process.
func gateKillTree(cmd *exec.Cmd) { _ = cmd.Process.Kill() }
