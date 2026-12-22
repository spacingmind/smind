//go:build windows

package wsapi

import (
	"os/exec"

	"github.com/spacingmind/smind/internal/winjob"
)

// gateStart starts the gate command (a POSIX `sh` command; a missing sh
// surfaces as a run error) inside a kill-on-close Job Object, the Windows form
// of the unix process group: killing only sh would leave its children running
// and holding the output pipe, so Wait would not return until they exit.
// release closes the Job once Wait returned, which also ends any process the
// command left behind.
func gateStart(cmd *exec.Cmd) (killTree, release func(), err error) {
	job, err := winjob.Start(cmd, 0)
	if err != nil {
		return nil, nil, err
	}
	killTree = func() {
		job.Close()
		_ = cmd.Process.Kill()
	}
	return killTree, job.Close, nil
}
