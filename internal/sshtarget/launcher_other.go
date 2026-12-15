//go:build !unix

package sshtarget

import (
	"errors"
	"os"
	"os/exec"
)

// MaybeExec runs ssh as a child with this process's stdio and exits with its
// status when ExecEnv is set.
func MaybeExec() (handled bool, err error) {
	spec, ok := os.LookupEnv(ExecEnv)
	if !ok {
		return false, nil
	}
	argv, err := LaunchArgv(spec, os.Args[1:])
	if err != nil {
		return true, err
	}
	cmd := exec.Command(argv[0], argv[1:]...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	cmd.Env = withoutEnv(os.Environ(), ExecEnv)
	if err := cmd.Run(); err != nil {
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			os.Exit(ee.ExitCode())
		}
		return true, err
	}
	os.Exit(0)
	return true, nil
}
