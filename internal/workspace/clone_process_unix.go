//go:build !windows

package workspace

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"time"

	"github.com/spacingmind/smind/internal/crash"
	"github.com/spacingmind/smind/internal/gitsafe"
	"golang.org/x/sys/unix"
)

func runClone(ctx context.Context, stage *os.File, args, env []string, out io.Writer) error {
	cmd, err := cloneProcess(stage, args)
	if err != nil {
		return err
	}
	cmd.Env, cmd.Stdout, cmd.Stderr = env, out, out
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.WaitDelay = 2 * time.Second
	if err := cmd.Start(); err != nil {
		return err
	}
	pid := cmd.Process.Pid
	done := make(chan error, 1)
	crash.GoThen("workspace.cloneWait", func() { done <- cmd.Wait() }, func() { done <- errors.New("clone wait panicked") })
	select {
	case err := <-done:
		if syscall.Kill(-pid, 0) == nil {
			_ = syscall.Kill(-pid, syscall.SIGKILL)
			waitProcessGroupGone(pid)
		}
		return err
	case <-ctx.Done():
		_ = syscall.Kill(-pid, syscall.SIGKILL)
		<-done
		waitProcessGroupGone(pid)
		return ctx.Err()
	}
}

// waitProcessGroupGone polls briefly until every descendant in the killed
// process group has exited so late writes cannot race staging cleanup.
func waitProcessGroupGone(pgid int) {
	deadline := time.Now().Add(500 * time.Millisecond)
	for {
		if err := syscall.Kill(-pgid, 0); errors.Is(err, syscall.ESRCH) {
			return
		}
		if time.Now().After(deadline) {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func cloneDefaultBranch(ctx context.Context, stage *os.File, env []string) (string, error) {
	args, _, err := gitsafe.CloneCommand(ctx, "/", "rev-parse", "--verify", "HEAD^{commit}")
	if err != nil {
		return "", err
	}
	run := func(args []string) ([]byte, error) {
		var out bytes.Buffer
		err := runClone(ctx, stage, args, env, &out)
		return out.Bytes(), err
	}
	if _, err = run(args); err != nil {
		return "", err
	}
	args = args[:len(args)-3]
	out, err := run(append(args, "symbolic-ref", "--short", "HEAD"))
	return strings.TrimSpace(string(out)), err
}

// Go's exec.Cmd has no descriptor-based working directory on macOS. This
// narrowly scoped re-exec shim fchdirs the inherited directory before exec;
// the parent never changes its process-wide working directory. The shim
// shares the operation's new process group and is replaced by git itself.
const cloneShim = "--smind-internal-clone-fchdir"

func init() {
	if len(os.Args) < 3 || os.Args[1] != cloneShim {
		return
	}
	if unix.Fchdir(3) != nil {
		os.Exit(126)
	}
	_ = unix.Close(3)
	if unix.Exec(os.Args[2], append([]string{"git"}, os.Args[3:]...), os.Environ()) != nil {
		os.Exit(126)
	}
}
func cloneProcess(stage *os.File, args []string) (*exec.Cmd, error) {
	self, err := os.Executable()
	if err != nil {
		return nil, err
	}
	git, err := exec.LookPath("git")
	if err != nil {
		return nil, err
	}
	cmd := exec.Command(self, append([]string{cloneShim, git}, args...)...)
	cmd.ExtraFiles = []*os.File{stage}
	return cmd, nil
}
