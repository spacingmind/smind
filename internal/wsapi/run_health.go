package wsapi

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/spacingmind/smind/internal/connectivity"
	"github.com/spacingmind/smind/internal/runhealth"
	"github.com/spacingmind/smind/internal/store"
)

// handleRunHealth answers run.health (#1351): every running run with its wall
// age, minutes since its last event, rate-limit retry count and verdicts.
// Read-only: it reads the store and calls no provider. A human sees every run;
// an identified agent connection sees only the runs of its own task and its
// descendants.
//
// Params (all optional): staleMinutes and overdueMinutes override the live
// thresholds for this call; overdueMinutes applies to every run, whatever its
// size. connectivityHosts, when set, adds the daemon's provider-host
// reachability (#1387) to the report.
func handleRunHealth(db *store.Store, limits *runhealth.Limits, connectivityHosts func() []connectivity.HostState) handlerFunc {
	return func(_ context.Context, rc *requestContext, raw json.RawMessage) (any, error) {
		var p struct {
			StaleMinutes   *int `json:"staleMinutes"`
			OverdueMinutes *int `json:"overdueMinutes"`
		}
		if len(raw) > 0 {
			if err := json.Unmarshal(raw, &p); err != nil {
				return nil, fmt.Errorf("run.health: invalid params: %w", err)
			}
		}
		t := limits.Get()
		if p.StaleMinutes != nil {
			if *p.StaleMinutes < 1 {
				return nil, &rpcCodeError{code: codeInvalid, msg: "run.health: staleMinutes must be >= 1"}
			}
			t.Stale = time.Duration(*p.StaleMinutes) * time.Minute
		}
		if p.OverdueMinutes != nil {
			if *p.OverdueMinutes < 1 {
				return nil, &rpcCodeError{code: codeInvalid, msg: "run.health: overdueMinutes must be >= 1"}
			}
			d := time.Duration(*p.OverdueMinutes) * time.Minute
			t.OverdueS, t.OverdueM, t.OverdueL, t.OverdueValid = d, d, d, d
		}
		scoped := rc != nil && rc.runScoped
		if scoped && rc.ident.taskID == 0 {
			return nil, forbidden("run.health: no task identity")
		}
		facts, err := db.ListRunHealth()
		if err != nil {
			return nil, fmt.Errorf("run.health: %w", err)
		}
		if scoped {
			inScope := map[int64]bool{}
			kept := facts[:0]
			for _, f := range facts {
				ok, seen := inScope[f.TaskID]
				if !seen {
					ok = f.TaskID == rc.ident.taskID || inTaskSubtree(db, rc.ident.taskID, f.TaskID)
					inScope[f.TaskID] = ok
				}
				if ok {
					kept = append(kept, f)
				}
			}
			facts = kept
		}
		names := map[int64]string{}
		for _, f := range facts {
			if f.ProfileID == 0 {
				continue
			}
			if _, seen := names[f.ProfileID]; seen {
				continue
			}
			if prof, err := db.GetAgentProfile(f.ProfileID); err == nil {
				names[f.ProfileID] = prof.Name
			} else {
				names[f.ProfileID] = ""
			}
		}
		rep := runhealth.Report{Runs: runhealth.Build(facts, names, time.Now(), t)}
		rep.Host = hostBlock(db)
		if connectivityHosts != nil {
			rep.Connectivity = connectivityHosts()
		}
		return rep, nil
	}
}

// inTaskSubtree reports whether target is a strict descendant of ancestor,
// walking parent_task_id up from target (bounded and cycle-safe). A store
// error counts as outside (fail closed).
func inTaskSubtree(db *store.Store, ancestor, target int64) bool {
	seen := map[int64]bool{target: true}
	cur := target
	for i := 0; i < subtreeHopLimit; i++ {
		t, err := db.GetTask(cur)
		if err != nil || t.ParentTaskID == nil || *t.ParentTaskID == 0 {
			return false
		}
		parent := *t.ParentTaskID
		if parent == ancestor {
			return true
		}
		if seen[parent] {
			return false
		}
		seen[parent] = true
		cur = parent
	}
	return false
}

// hostBlock builds the host section from the newest persisted sample (#1459).
// It only reads the store, so run.health stays read-only; no sample, or any
// read or decode problem, is "unknown", never an error.
func hostBlock(db *store.Store) runhealth.HostBlock {
	row, err := db.LatestHostSample()
	if err != nil {
		return runhealth.HostBlock{State: runhealth.HostUnknown}
	}
	free := []runhealth.FreeSpace{}
	if err := json.Unmarshal([]byte(row.FreeJSON), &free); err != nil || free == nil {
		free = []runhealth.FreeSpace{}
	}
	return runhealth.HostBlock{State: runhealth.HostOK, Sample: &runhealth.HostSample{
		TakenAt: row.TakenAt, Load1: row.Load1, Load15: row.Load15,
		LogicalCPU: row.LogicalCPU, DiskTPS: row.DiskTPS, FreeSpace: free,
	}}
}
