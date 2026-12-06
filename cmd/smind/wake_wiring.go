package main

import (
	"time"

	"github.com/spacingmind/smind/internal/runs"
	"github.com/spacingmind/smind/internal/taskrunner"
	"github.com/spacingmind/smind/internal/wake"
	"github.com/spacingmind/smind/internal/wsapi"
)

// wireWakeReconcile builds the wake detector the daemon uses. table may be
// nil, in which case a PID-based table backed by reg and runner is used.
func wireWakeReconcile(api *wsapi.API, runner *taskrunner.Runner, now func() time.Time, table runs.ProcessTable) *wake.Detector {
	if now == nil {
		now = time.Now
	}
	if table == nil {
		table = runs.PIDProcessTable{
			Reg: api.Runs,
			PIDFor: func(runID string) int {
				if runner == nil {
					return 0
				}
				return runner.RunPID(api.Runs.RunChatID(runID))
			},
		}
	}
	wakeDet := wake.New(2*time.Minute, now, func(reason string) {
		api.Runs.Reconcile(reason, table)
	})
	return wakeDet
}
