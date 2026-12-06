//go:build !windows

package runs

import "syscall"

// ProcessAlivePID reports whether the OS process with pid is still alive.
// ESRCH means dead; EPERM means alive (owned by another user).
func ProcessAlivePID(pid int) bool {
	if pid <= 0 {
		return true
	}
	err := syscall.Kill(pid, 0)
	return err == nil || err == syscall.EPERM
}
