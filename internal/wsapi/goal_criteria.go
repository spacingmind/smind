package wsapi

// goal_criteria.go -- the goal criteria runner (#1576). A goal whose criteria
// read "script:<name>" is measured by <workspace root>/.smind/criteria/<name>,
// run from the Human-owned workspace checkout (never a task worktree) with
// the builder gate's scrubbed environment. The daemon runs it on a schedule
// (StartGoalCriteria) and the Human on demand (goal.runCriteria); every run is
// stored, a pass marks an active goal met, and a failure after met raises a
// regressed decision in the Inbox.
//
//	goal.runCriteria     {id}         -> {result, goal, met, regressed?} HUMAN-ONLY
//	goal.criteriaResults {id, limit?} -> {results}

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"time"

	"github.com/spacingmind/smind/internal/crash"
	"github.com/spacingmind/smind/internal/goal"
	"github.com/spacingmind/smind/internal/store"
	"github.com/spacingmind/smind/internal/toolsets"
	"github.com/spacingmind/smind/internal/workspace"
)

const (
	criteriaTimeout   = 10 * time.Minute
	criteriaTailBytes = 3000
	// CriteriaInterval is how often the daemon measures goals.
	CriteriaInterval = time.Hour
)

// criteriaScriptRunner runs a criteria script; tests replace it.
type criteriaScriptRunner func(ctx context.Context, root, script string, timeout time.Duration) (gateRunResult, error)

// criteriaRunner measures goals.
type criteriaRunner struct {
	db *store.Store
	// checkout is the Human-owned workspace root a goal is measured in.
	checkout func(goalID int64) (string, error)
	run      criteriaScriptRunner

	mu   sync.Mutex
	busy map[int64]bool
}

func newCriteriaRunner(wm *workspace.Manager, db *store.Store) *criteriaRunner {
	return &criteriaRunner{db: db, checkout: goalCheckout(wm, db), run: runCriteriaScript, busy: map[int64]bool{}}
}

// goalCheckout resolves a goal's checkout: the path of its workspace.
func goalCheckout(wm *workspace.Manager, db *store.Store) func(goalID int64) (string, error) {
	place := goalWorkspace(wm, db)
	return func(goalID int64) (string, error) {
		ws, err := place(goalID)
		if err != nil {
			return "", err
		}
		return ws.Path, nil
	}
}

// goalWorkspace resolves a goal's workspace: the workspace of the tasks
// linked to it. The goal must be linked to tasks of exactly one workspace.
func goalWorkspace(wm *workspace.Manager, db *store.Store) func(goalID int64) (store.Workspace, error) {
	return func(goalID int64) (store.Workspace, error) {
		links, err := db.ListGoalTaskLinks(goalID)
		if err != nil {
			return store.Workspace{}, err
		}
		wsIDs := map[int64]bool{}
		for _, l := range links {
			t, err := wm.GetTask(l.TaskID)
			if err != nil {
				continue
			}
			wsIDs[t.WorkspaceID] = true
		}
		if len(wsIDs) != 1 {
			return store.Workspace{}, fmt.Errorf("%w: goal %d is linked to tasks in %d workspaces; link it to tasks of one workspace so the daemon knows where its work goes", goal.ErrInvalid, goalID, len(wsIDs))
		}
		for id := range wsIDs {
			return wm.GetWorkspace(id)
		}
		return store.Workspace{}, nil
	}
}

// errCriteriaBusy refuses a second run of one goal's criteria while one runs.
var errCriteriaBusy = errors.New("the goal's criteria are already running")

// measure runs goalID's criteria script once and records the result.
func (c *criteriaRunner) measure(ctx context.Context, goalID int64, trigger string) (store.CriteriaOutcome, error) {
	g, err := c.db.GetGoal(goalID)
	if err != nil {
		return store.CriteriaOutcome{}, err
	}
	crit, err := goal.ParseCriteria(g.Criteria)
	if err != nil {
		return store.CriteriaOutcome{}, err
	}
	if crit.Kind != goal.CriteriaScript {
		return store.CriteriaOutcome{}, fmt.Errorf("%w: goal %d has no criteria script (criteria must read script:<name>, a file in %s)", goal.ErrInvalid, goalID, goal.CriteriaDir)
	}
	c.mu.Lock()
	if c.busy[goalID] {
		c.mu.Unlock()
		return store.CriteriaOutcome{}, fmt.Errorf("%w: %v", goal.ErrInvalid, errCriteriaBusy)
	}
	c.busy[goalID] = true
	c.mu.Unlock()
	defer func() {
		c.mu.Lock()
		delete(c.busy, goalID)
		c.mu.Unlock()
	}()
	root, err := c.checkout(goalID)
	if err != nil {
		return store.CriteriaOutcome{}, err
	}
	if err := checkCriteriaScript(root, crit); err != nil {
		return store.CriteriaOutcome{}, err
	}
	start := time.Now()
	res, err := c.run(ctx, root, crit.Path(), criteriaTimeout)
	if err != nil {
		return store.CriteriaOutcome{}, fmt.Errorf("goal criteria: cannot run %s: %w", crit.Path(), err)
	}
	r := store.CriteriaResult{
		GoalID: goalID, Trigger: trigger, Script: crit.Path(),
		State:    goal.ClassifyCriteria(res.ExitCode, res.TimedOut),
		Value:    goal.CriteriaValue(res.Output),
		ExitCode: res.ExitCode, DurationMs: time.Since(start).Milliseconds(),
		OutputTail: tailOf(res.Output, criteriaTailBytes),
	}
	if res.TimedOut {
		r.Value = nil
		r.OutputTail = tailOf("timed out after "+criteriaTimeout.String()+"\n"+res.Output, criteriaTailBytes)
	}
	return c.db.RecordCriteriaResult(r)
}

// checkCriteriaScript refuses a script that is missing, is not a regular
// file, or is reached through a symlink: the file run must be the one in
// the checkout's own CriteriaDir.
func checkCriteriaScript(root string, crit goal.Criterion) error {
	if root == "" {
		return fmt.Errorf("%w: the goal has no checkout", goal.ErrInvalid)
	}
	realRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		return fmt.Errorf("%w: checkout %s: %v", goal.ErrInvalid, root, err)
	}
	dir := filepath.Join(root, filepath.FromSlash(goal.CriteriaDir))
	realDir, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return fmt.Errorf("%w: %s is missing in the checkout", goal.ErrInvalid, goal.CriteriaDir)
	}
	if realDir != filepath.Join(realRoot, filepath.FromSlash(goal.CriteriaDir)) {
		return fmt.Errorf("%w: %s must be a directory of the checkout, not a link", goal.ErrInvalid, goal.CriteriaDir)
	}
	fi, err := os.Lstat(filepath.Join(dir, crit.Name))
	if err != nil {
		return fmt.Errorf("%w: criteria script %s is missing in the checkout", goal.ErrInvalid, crit.Path())
	}
	if !fi.Mode().IsRegular() {
		return fmt.Errorf("%w: criteria script %s must be a regular file, not a link", goal.ErrInvalid, crit.Path())
	}
	return nil
}

// runCriteriaScript runs `sh <script>` in root under timeout, in its own
// process group, with the gate's scrubbed environment and a HOME and TMPDIR
// in a fresh temp directory outside the checkout (removed afterwards).
func runCriteriaScript(ctx context.Context, root, script string, timeout time.Duration) (gateRunResult, error) {
	scratch, err := os.MkdirTemp("", "smind-criteria-")
	if err != nil {
		return gateRunResult{}, err
	}
	defer os.RemoveAll(scratch)
	home := filepath.Join(scratch, "home")
	tmp := filepath.Join(scratch, "tmp")
	for _, d := range []string{home, tmp} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			return gateRunResult{}, err
		}
	}
	cctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	cmd := exec.Command("sh", script)
	cmd.Dir = root
	cmd.Env = gateEnv(os.Environ(), tmp, home)
	var buf capBuffer
	cmd.Stdout, cmd.Stderr = &buf, &buf
	killTree, release, err := gateStart(cmd)
	if err != nil {
		return gateRunResult{}, err
	}
	defer release()
	done := make(chan error, 1)
	crash.GoThen("wsapi.criteriaWait", func() { done <- cmd.Wait() }, func() { done <- errors.New("criteria wait panicked") })
	select {
	case err := <-done:
		return gateRunResult{ExitCode: exitCodeOf(err), Output: buf.String()}, nil
	case <-cctx.Done():
		killTree()
		<-done
		return gateRunResult{ExitCode: -1, Output: buf.String(), TimedOut: cctx.Err() == context.DeadlineExceeded}, nil
	}
}

// measureAll runs the criteria of every goal the schedule measures. Errors
// are logged; one goal's failure never stops the others.
func (c *criteriaRunner) measureAll(ctx context.Context) {
	gs, err := c.db.ListCriteriaGoals()
	if err != nil {
		log.Printf("goal criteria: list goals: %v", err)
		return
	}
	for _, g := range gs {
		if ctx.Err() != nil {
			return
		}
		if _, err := c.measure(ctx, g.ID, store.CriteriaTriggerSchedule); err != nil {
			log.Printf("goal criteria: goal %d: %v", g.ID, err)
		}
	}
}

// goalCriteriaHandlers are the criteria RPCs.
func goalCriteriaHandlers(c *criteriaRunner) map[string]handlerFunc {
	return map[string]handlerFunc{
		"goal.runCriteria": func(ctx context.Context, rc *requestContext, raw json.RawMessage) (any, error) {
			const m = "goal.runCriteria"
			if err := refuseAgent(m, rc); err != nil {
				return nil, err
			}
			var p struct {
				ID int64 `json:"id"`
			}
			if err := goalParams(m, raw, &p); err != nil {
				return nil, err
			}
			out, err := c.measure(ctx, p.ID, store.CriteriaTriggerHuman)
			if err != nil {
				return nil, goalErr(m, err)
			}
			return out, nil
		},
		"goal.criteriaResults": func(_ context.Context, _ *requestContext, raw json.RawMessage) (any, error) {
			const m = "goal.criteriaResults"
			var p struct {
				ID    int64 `json:"id"`
				Limit int   `json:"limit"`
			}
			if err := goalParams(m, raw, &p); err != nil {
				return nil, err
			}
			if _, err := c.db.GetGoal(p.ID); err != nil {
				return nil, goalErr(m, err)
			}
			rs, err := c.db.ListCriteriaResults(p.ID, p.Limit)
			if err != nil {
				return nil, goalErr(m, err)
			}
			return map[string]any{"results": rs}, nil
		},
	}
}

// StartGoalCriteria measures goals every interval until StopGoalCriteria
// (API.Close calls it). The first pass runs after one interval, so a daemon
// start does not run every script at once. Safe to call once.
func (a *API) StartGoalCriteria(interval time.Duration) {
	if a.criteria == nil || interval <= 0 {
		return
	}
	a.criteriaMu.Lock()
	defer a.criteriaMu.Unlock()
	if a.criteriaStop != nil {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	a.criteriaStop = func() { cancel(); <-done }
	crash.Go("wsapi.goalCriteria", func() {
		defer close(done)
		tick := time.NewTicker(interval)
		defer tick.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
				if a.Runs.ToolOn(toolsets.Goals) {
					a.criteria.measureAll(ctx)
				}
			}
		}
	})
}

// StopGoalCriteria stops the criteria schedule.
func (a *API) StopGoalCriteria() {
	a.criteriaMu.Lock()
	stop := a.criteriaStop
	a.criteriaStop = nil
	a.criteriaMu.Unlock()
	if stop != nil {
		stop()
	}
}
