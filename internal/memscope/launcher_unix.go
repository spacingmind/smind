//go:build unix

package memscope

import (
	"os"
	"syscall"
)

// MaybeExec turns this process into the scoped command when ExecEnv is set:
// call it first thing in main. It reports handled=false (and does nothing)
// for a normal smind invocation; when it is handled and returns, the exec
// failed and err says why. Exec keeps the pid, so the spawner's process
// group and pipes carry over to the scoped command.
func MaybeExec() (handled bool, err error) {
	spec, ok := os.LookupEnv(ExecEnv)
	if !ok {
		return false, nil
	}
	argv, err := launchArgv(spec, os.Args[1:])
	if err != nil {
		return true, err
	}
	return true, syscall.Exec(argv[0], argv, withoutEnv(os.Environ(), ExecEnv))
}
