//go:build unix

package sshtarget

import (
	"os"
	"os/exec"
	"syscall"
)

// MaybeExec turns this process into the ssh pipe to the remote agent when
// ExecEnv is set: call it first thing in main. It reports handled=false for a
// normal smind invocation; when handled and it returns, the exec failed. Exec
// keeps the pid, so the spawner's pipes and process group carry over.
func MaybeExec() (handled bool, err error) {
	spec, ok := os.LookupEnv(ExecEnv)
	if !ok {
		return false, nil
	}
	argv, err := LaunchArgv(spec, os.Args[1:])
	if err != nil {
		return true, err
	}
	bin, err := exec.LookPath(argv[0])
	if err != nil {
		return true, err
	}
	return true, syscall.Exec(bin, argv, withoutEnv(os.Environ(), ExecEnv))
}
