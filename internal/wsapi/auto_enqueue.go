package wsapi

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"sync"
	"time"

	"github.com/spacingmind/smind/internal/crash"
	"github.com/spacingmind/smind/internal/forge"
	"github.com/spacingmind/smind/internal/mergegate"
	"github.com/spacingmind/smind/internal/store"
	"github.com/spacingmind/smind/internal/toolsets"
	"github.com/spacingmind/smind/internal/validation"
)

// Auto-enqueue on a validated head (#1420). The daemon's enqueuer passes over
// every live task whose newest validation passed and whose pull request is
// open. A PR that mergegate.Assess calls ready, in a workspace that has
// auto-enqueue on (the default; the Human turns it off per workspace), is
// re-read from the forge, checked for an OPEN DECISION and enqueued into the
// merge queue pinned to the validated head with expectedHeadOid. A head is
// tried once. Every enqueue, failed enqueue and skip leaves one audit row
// with the reason. With auto-enqueue off the merge_ready Inbox row stays for
// the Human's one-click enqueue. Nothing here merges directly.

// AutoEnqueueInterval is how often the enqueuer passes when nothing kicks it.
const AutoEnqueueInterval = time.Minute

// autoEnqueueSettle coalesces kicks (a verdict, a PR refresh) into one pass.
const autoEnqueueSettle = 5 * time.Second

// autoEnqueueActor names the daemon in the Inbox state of a row it resolved.
const autoEnqueueActor = "daemon:auto-enqueue"

type autoEnqueuer struct {
	db     *store.Store
	latest func() ([]validation.View, error)
	// pr is the task's cached PR snapshot (the gitstate poller's; it never
	// calls the forge).
	pr func(taskID int64) (*forge.PR, error)
	// integration is the workspace's integration branch (its default base).
	integration func(store.Workspace) string
	forge       func() forge.Provider
	// resolve marks the task's merge_ready Inbox row done after an enqueue;
	// nil does nothing.
	resolve func(key string)
	kick    chan struct{}

	mu sync.Mutex // one pass at a time
}

func newAutoEnqueuer(db *store.Store, latest func() ([]validation.View, error), pr func(int64) (*forge.PR, error), integration func(store.Workspace) string, forgeFn func() forge.Provider, resolve func(string)) *autoEnqueuer {
	return &autoEnqueuer{db: db, latest: latest, pr: pr, integration: integration, forge: forgeFn, resolve: resolve, kick: make(chan struct{}, 1)}
}

// Kick asks for a pass soon.
func (e *autoEnqueuer) Kick() {
	if e == nil {
		return
	}
	select {
	case e.kick <- struct{}{}:
	default:
	}
}

// autoEnqueueResult is what one pass did, for tests and the log.
type autoEnqueueResult struct {
	Enqueued []int // PR numbers
	Skipped  map[int]string
	Failed   map[int]string
}

// pass runs once over every candidate.
func (e *autoEnqueuer) pass(ctx context.Context) autoEnqueueResult {
	e.mu.Lock()
	defer e.mu.Unlock()
	res := autoEnqueueResult{Skipped: map[int]string{}, Failed: map[int]string{}}
	views, err := e.latest()
	if err != nil {
		log.Printf("auto-enqueue: list validations: %v", err)
		return res
	}
	type wsInfo struct {
		on          bool
		integration string
		err         error
	}
	workspaces := map[int64]wsInfo{}
	for _, v := range views {
		if ctx.Err() != nil {
			return res
		}
		if v.Status != validation.StatusPass || v.CommitSHA == "" {
			continue
		}
		p, err := e.pr(v.TaskID)
		if err != nil || p == nil || p.State != forge.PRStateOpen {
			continue
		}
		t, err := e.db.GetTask(v.TaskID)
		if err != nil || t.WorktreePath == nil || t.ArchivedAt != nil {
			continue
		}
		wi, ok := workspaces[t.WorkspaceID]
		if !ok {
			ws, err := e.db.GetWorkspace(t.WorkspaceID)
			if err != nil {
				wi.err = err
			} else {
				set, err := e.db.GetAutoEnqueue(ws.ID)
				wi.on, wi.err = set.Enabled, err
				if e.integration != nil {
					wi.integration = e.integration(ws)
				}
			}
			workspaces[t.WorkspaceID] = wi
		}
		if wi.err != nil {
			continue
		}
		head := p.HeadSha
		skip := func(why string) {
			res.Skipped[p.Number] = why
			e.audit(v.TaskID, p.Number, head, store.EnqueueOutcomeSkipped, why)
		}
		ready, why := mergegate.Assess(candidateOf(v, p, wi.integration))
		if !ready {
			skip(why)
			continue
		}
		if !wi.on {
			skip(mergegate.SkipAutoEnqueueOff)
			continue
		}
		if tried, err := e.db.EnqueueAttempted(v.TaskID, p.Number, v.CommitSHA); err != nil || tried {
			continue
		}
		var prov forge.Provider
		if e.forge != nil {
			prov = e.forge()
		}
		if prov == nil {
			continue // no forge now: try again on a later pass
		}
		if why, err := e.enqueue(ctx, prov, *t.WorktreePath, v, p.Number, wi.integration); err != nil {
			// A forge read that failed is transient; a refused enqueue is
			// final for this head.
			if why == "" {
				log.Printf("auto-enqueue: task %d PR #%d: %v", v.TaskID, p.Number, err)
				continue
			}
			res.Failed[p.Number] = why
			e.audit(v.TaskID, p.Number, v.CommitSHA, store.EnqueueOutcomeFailed, why)
			continue
		} else if why != "" {
			skip(why)
			continue
		}
		res.Enqueued = append(res.Enqueued, p.Number)
		e.audit(v.TaskID, p.Number, v.CommitSHA, store.EnqueueOutcomeEnqueued, "")
		if e.resolve != nil {
			e.resolve(fmt.Sprintf("merge_ready:%d:%s", v.TaskID, v.CommitSHA))
		}
	}
	return res
}

// enqueue re-reads the PR live and enqueues it. It returns ("", nil) on an
// enqueue, (why, nil) for a skip found on the live read, ("", err) for a
// transient forge read failure and (why, err) when the forge refused.
func (e *autoEnqueuer) enqueue(ctx context.Context, prov forge.Provider, dir string, v validation.View, number int, integration string) (string, error) {
	live, err := prov.PR(ctx, dir, number)
	if err != nil {
		return "", err
	}
	if ready, why := mergegate.Assess(candidateOf(v, &live, integration)); !ready {
		return why, nil
	}
	snap, err := prov.Get(ctx, dir, "pr", number, "")
	if err != nil {
		return "", err
	}
	if err := mergegate.Enqueue(snap.Body, v.CommitSHA); err != nil {
		return mergegate.SkipOpenDecisionTag, nil
	}
	if err := prov.EnqueuePR(ctx, dir, number, v.CommitSHA); err != nil {
		return trimReason(err.Error()), err
	}
	return "", nil
}

func (e *autoEnqueuer) audit(taskID int64, pr int, head, outcome, reason string) {
	if _, err := e.db.RecordEnqueueAudit(store.EnqueueAudit{TaskID: taskID, PRNumber: pr, HeadSHA: head, Outcome: outcome, Reason: reason}); err != nil {
		log.Printf("auto-enqueue: audit task %d PR #%d: %v", taskID, pr, err)
	}
}

// candidateOf builds the Assess input from a validation and a PR snapshot.
func candidateOf(v validation.View, p *forge.PR, integration string) mergegate.Candidate {
	c := mergegate.Candidate{
		ValidationReady: v.MergeReady, NotReadyReason: v.NotReadyReason, ValidatedSHA: v.CommitSHA,
		PRState: p.State, Draft: p.Draft, HeadSHA: p.HeadSha, HeadRef: p.HeadRef, BaseRef: p.BaseRef, Title: p.Title,
		IntegrationBranch: integration,
	}
	if p.Checks != nil {
		c.Checks = p.Checks.State
	}
	return c
}

func trimReason(s string) string {
	const max = 300
	if len(s) > max {
		return s[:max]
	}
	return s
}

// StartAutoEnqueue runs the enqueuer until StopAutoEnqueue (API.Close calls
// it): a pass every interval and one autoEnqueueSettle after a kick.
func (a *API) StartAutoEnqueue(interval time.Duration) {
	if a.autoEnqueue == nil || interval <= 0 {
		return
	}
	a.autoEnqueueMu.Lock()
	defer a.autoEnqueueMu.Unlock()
	if a.autoEnqueueStop != nil {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	a.autoEnqueueStop = func() { cancel(); <-done }
	e := a.autoEnqueue
	crash.Go("wsapi.autoEnqueue", func() {
		defer close(done)
		tick := time.NewTicker(interval)
		defer tick.Stop()
		var settle <-chan time.Time
		for {
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
				if a.Runs.ToolOn(toolsets.AutoEnqueue) {
					e.pass(ctx)
				}
			case <-e.kick:
				if settle == nil {
					settle = time.After(autoEnqueueSettle)
				}
			case <-settle:
				settle = nil
				if a.Runs.ToolOn(toolsets.AutoEnqueue) {
					e.pass(ctx)
				}
			}
		}
	})
}

// StopAutoEnqueue stops the enqueuer.
func (a *API) StopAutoEnqueue() {
	a.autoEnqueueMu.Lock()
	stop := a.autoEnqueueStop
	a.autoEnqueueStop = nil
	a.autoEnqueueMu.Unlock()
	if stop != nil {
		stop()
	}
}

// autoEnqueueAuditRows is how many audit rows task.enqueueAudit returns.
const autoEnqueueAuditRows = 50

// autoEnqueueHandlers are the setting's RPCs: workspace.autoEnqueue.get and
// task.enqueueAudit read; workspace.autoEnqueue.set is the Human's only (an
// agent cannot let the daemon enqueue its own PRs, or stop it).
func autoEnqueueHandlers(db *store.Store, integration func(store.Workspace) string, kick func()) map[string]handlerFunc {
	result := func(m string, set store.AutoEnqueueSetting) (any, error) {
		ws, err := db.GetWorkspace(set.WorkspaceID)
		if err != nil {
			return nil, autoEnqueueErr(m, err)
		}
		out := map[string]any{"setting": set, "default": store.DefaultAutoEnqueue}
		if integration != nil {
			out["integrationBranch"] = integration(ws)
		}
		return out, nil
	}
	return map[string]handlerFunc{
		"workspace.autoEnqueue.get": func(_ context.Context, _ *requestContext, raw json.RawMessage) (any, error) {
			const m = "workspace.autoEnqueue.get"
			var p struct {
				WorkspaceID int64 `json:"workspaceId"`
			}
			if err := goalParams(m, raw, &p); err != nil {
				return nil, err
			}
			if p.WorkspaceID <= 0 {
				return nil, &rpcCodeError{code: codeInvalid, msg: m + ": workspaceId is required"}
			}
			if _, err := db.GetWorkspace(p.WorkspaceID); err != nil {
				return nil, autoEnqueueErr(m, err)
			}
			set, err := db.GetAutoEnqueue(p.WorkspaceID)
			if err != nil {
				return nil, autoEnqueueErr(m, err)
			}
			return result(m, set)
		},
		"workspace.autoEnqueue.set": func(_ context.Context, rc *requestContext, raw json.RawMessage) (any, error) {
			const m = "workspace.autoEnqueue.set"
			if err := refuseAgent(m, rc); err != nil {
				return nil, err
			}
			var p struct {
				WorkspaceID int64 `json:"workspaceId"`
				Enabled     *bool `json:"enabled"`
			}
			if err := goalParams(m, raw, &p); err != nil {
				return nil, err
			}
			if p.WorkspaceID <= 0 || p.Enabled == nil {
				return nil, &rpcCodeError{code: codeInvalid, msg: m + ": workspaceId and enabled are required"}
			}
			set, err := db.SetAutoEnqueue(p.WorkspaceID, *p.Enabled, inboxActor(rc))
			if err != nil {
				return nil, autoEnqueueErr(m, err)
			}
			if *p.Enabled && kick != nil {
				kick()
			}
			return result(m, set)
		},
		"task.enqueueAudit": func(_ context.Context, _ *requestContext, raw json.RawMessage) (any, error) {
			const m = "task.enqueueAudit"
			var p struct {
				TaskID int64 `json:"taskId"`
			}
			if err := goalParams(m, raw, &p); err != nil {
				return nil, err
			}
			rows, err := db.ListEnqueueAudit(p.TaskID, autoEnqueueAuditRows)
			if err != nil {
				return nil, autoEnqueueErr(m, err)
			}
			return map[string]any{"rows": rows}, nil
		},
	}
}

func autoEnqueueErr(m string, err error) error {
	if errors.Is(err, sql.ErrNoRows) {
		return &rpcCodeError{code: codeNotFound, msg: m + ": no such workspace"}
	}
	return fmt.Errorf("%s: %w", m, err)
}
