package main

import (
	"time"

	"github.com/spacingmind/smind/internal/runs"
	"github.com/spacingmind/smind/internal/wake"
	"github.com/spacingmind/smind/internal/wsapi"
)

// wireWakeReconcile builds the wake detector the daemon uses. table may be
// nil, in which case a context-based liveness table is used.
func wireWakeReconcile(api *wsapi.API, now func() time.Time, table runs.ProcessTable) *wake.Detector {
	if now == nil {
		now = time.Now
	}
	if table == nil {
		table = runs.ContextProcessTable{Reg: api.Runs}
	}
	wakeDet := wake.New(2*time.Minute, now, func(reason string) {
		api.Runs.Reconcile(reason, table)
	})
	return wakeDet
}
