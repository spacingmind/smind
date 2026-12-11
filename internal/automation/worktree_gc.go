package automation

import (
	"errors"
	"fmt"
	"log"
	"sort"
	"time"

	"github.com/spacingmind/smind/internal/store"
)

// Worktree GC (#1425): on the engine's tick, archive finished tasks and free
// their worktrees. It is OFF until a human sets automations.worktreeGc, runs
// only while the automation kill switch is on and the engine is not paused,
// and every decision, archive or skip, is audited with its reason.
const (
	// gcInterval is the minimum time between two sweeps.
	gcInterval = 30 * time.Minute
	// gcMinIdle is how long a task must have been untouched before it is
	// collected: a finished task a human may still be reading stays put.
	gcMinIdle = time.Hour
	// gcMaxArchives bounds one sweep.
	gcMaxArchives = 10
	// gcMaxLookups bounds the forge lookups one sweep may spend (each goes
	// through the git state service's own floor and budget, and is cached).
	gcMaxLookups = 3
)

// GCFacts is what the GC reads about one task: local git and the cached PR
// snapshot, never a forge call.
type GCFacts struct {
	// HasWorktree is false when there is no checkout to reclaim (in-place,
	// worktree-none, gitless): the GC leaves such tasks alone.
	HasWorktree bool
	// Merged is "merged", "unmerged" or "unknown".
	Merged string
	// PRState is the cached PR's state (open, merged, closed), "" when none.
	PRState string
	// AheadOfBase counts commits beyond the integration branch (nil: unknown).
	AheadOfBase *int
}

// GCHost is the workspace side of the GC; the daemon adapter lives in cmd/smind
// and the tests use a fake. Archive runs the #1405 archive guard itself and
// refuses (never forces) when it would lose work; it deletes the task's branch
// only when the branch holds no commit of its own.
type GCHost interface {
	Facts(taskID int64) (GCFacts, error)
	// LookupPR is the one bounded forge lookup for a task that otherwise
	// qualifies but has no known PR; it returns the PR state afterwards.
	LookupPR(taskID int64) string
	Archive(taskID int64) (deletedBranch bool, err error)
	// Cleanup retries the worktree cleanup of a task the GC archived whose
	// cleanup failed (store.ErrCleanupPending). It never re-decides the archive
	// and never forces.
	Cleanup(taskID int64) error
}

type gcState struct {
	last     time.Time
	lastSkip map[int64]string
}

// SweepWorktreeGC runs one GC pass now (tests and a future manual trigger);
// the tick runs it on gcInterval. It honours the kill switch and the config.
func (e *Engine) SweepWorktreeGC() {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.gcSweepLocked(e.d.Config(), e.d.Now().UTC(), true)
}

func (e *Engine) gcSweepLocked(cfg Config, now time.Time, force bool) {
	if e.d.GC == nil || !cfg.Enabled || cfg.Paused || !cfg.WorktreeGC {
		return
	}
	if !force && !e.gc.last.IsZero() && now.Sub(e.gc.last) < gcInterval {
		return
	}
	e.gc.last = now
	if e.gc.lastSkip == nil {
		e.gc.lastSkip = map[int64]string{}
	}
	ids, err := e.d.Store.ListActiveTaskIDs()
	if err != nil {
		log.Printf("worktree gc: list tasks: %v", err)
		return
	}
	if !cfg.WorktreeGCDryRun {
		e.gcRetryCleanups(now)
	}
	targets := e.gcAutomationTargets()
	// Highest id first: children are created after their parents, so a tree is
	// collected leaf-first inside one pass.
	sort.Slice(ids, func(i, j int) bool { return ids[i] > ids[j] })
	live := make(map[int64]bool, len(ids))
	archives, lookups := 0, 0
	for _, id := range ids {
		live[id] = true
		if archives >= gcMaxArchives {
			break
		}
		decision, reason := e.gcDecide(id, targets, now, &lookups)
		dry := cfg.WorktreeGCDryRun
		switch decision {
		case store.GCWouldArchive:
			if dry {
				if e.gc.lastSkip[id] != "dry:"+reason {
					e.gc.lastSkip[id] = "dry:" + reason
					e.gcAudit(id, store.GCWouldArchive, reason, true, now)
				}
				continue
			}
			deleted, err := e.d.GC.Archive(id)
			if errors.Is(err, store.ErrTaskKept) {
				e.gcSkip(id, "keep: marked by a human during the sweep, never collected", now)
				continue
			}
			if errors.Is(err, store.ErrCleanupPending) {
				// The task row is archived (a decision never retried); only the
				// worktree cleanup is pending and later sweeps retry it.
				archives++
				delete(e.gc.lastSkip, id)
				e.gcAudit(id, store.GCArchived, reason+"; worktree cleanup pending, will retry: "+err.Error(), false, now)
				continue
			}
			if err != nil {
				e.gcSkip(id, "archive refused: "+err.Error(), now)
				continue
			}
			archives++
			delete(e.gc.lastSkip, id)
			if deleted {
				reason += "; branch deleted (it had no commits of its own)"
			}
			e.gcAudit(id, store.GCArchived, reason, false, now)
		default:
			e.gcSkip(id, reason, now)
		}
	}
	for id := range e.gc.lastSkip {
		if !live[id] {
			delete(e.gc.lastSkip, id)
		}
	}
	if now.Sub(e.lastGCPrune) > 24*time.Hour {
		e.lastGCPrune = now
		if _, err := e.d.Store.PruneWorktreeGCAudit(now.Add(-auditRetention)); err != nil {
			log.Printf("worktree gc: prune audit: %v", err)
		}
	}
}

// gcRetryCleanups retries the worktree cleanup of tasks the GC archived whose
// cleanup failed. The archive is never re-decided and nothing is forced; every
// attempt is audited with its result. A task a human has since marked keep is
// left alone.
func (e *Engine) gcRetryCleanups(now time.Time) {
	ids, err := e.d.Store.ListGCCleanupPending()
	if err != nil {
		log.Printf("worktree gc: list pending cleanups: %v", err)
		return
	}
	for i, id := range ids {
		if i >= gcMaxArchives {
			break
		}
		if kept, err := e.d.Store.TaskKept(id); err != nil || kept {
			continue
		}
		if err := e.d.GC.Cleanup(id); err != nil {
			e.gcAudit(id, store.GCCleanupFailed, "retry of the worktree cleanup failed, will retry: "+err.Error(), false, now)
			continue
		}
		e.gcAudit(id, store.GCCleanupDone, "retry of the worktree cleanup succeeded", false, now)
	}
}

// gcAutomationTargets is the set of tasks an automation targets: archiving one
// would pause that automation, so the GC never does.
func (e *Engine) gcAutomationTargets() map[int64]bool {
	out := map[int64]bool{}
	auts, err := e.d.Store.ListAutomations()
	if err != nil {
		return out
	}
	for _, a := range auts {
		if a.TargetTaskID != nil {
			out[*a.TargetTaskID] = true
		}
	}
	return out
}

// gcDecide runs the ladder for one task. It returns store.GCWouldArchive when
// every condition holds, else store.GCSkipped with the first reason that failed.
func (e *Engine) gcDecide(id int64, targets map[int64]bool, now time.Time, lookups *int) (string, string) {
	skip := func(format string, a ...any) (string, string) { return store.GCSkipped, fmt.Sprintf(format, a...) }
	t, err := e.d.Store.GetTask(id)
	if err != nil {
		return skip("task unreadable: %v", err)
	}
	if t.ArchivedAt != nil {
		return skip("already archived")
	}
	kept, err := e.d.Store.TaskKept(id)
	if err != nil || kept {
		if err != nil {
			return skip("keep marker unreadable: %v", err)
		}
		return skip("keep: marked by a human, never collected")
	}
	if targets[id] {
		return skip("target task of an automation")
	}
	children, err := e.d.Store.ListTasksByParent(id)
	if err != nil {
		return skip("children unreadable: %v", err)
	}
	for _, c := range children {
		if c.ArchivedAt == nil {
			return skip("has an active child task (#%d); collected leaf-first", c.ID)
		}
	}
	if idle := now.Sub(t.UpdatedAt); idle < gcMinIdle {
		return skip("touched %s ago (minimum idle %s)", idle.Round(time.Minute), gcMinIdle)
	}
	finished, err := e.treeFinishedForArchive(id)
	if err != nil {
		return skip("cannot tell whether its tree is idle: %v", err)
	}
	if !finished {
		return skip("its tree has a running or waiting run, a queued prompt, or a pending permission or question")
	}
	f, err := e.d.GC.Facts(id)
	if err != nil {
		return skip("git state unavailable: %v", err)
	}
	if !f.HasWorktree {
		return skip("no worktree to reclaim")
	}
	if f.PRState == "open" {
		return skip("its pull request is open")
	}
	landed := f.PRState == "merged" || f.PRState == "closed" || f.Merged == "merged" || (f.AheadOfBase != nil && *f.AheadOfBase == 0)
	if !landed && f.PRState == "" && *lookups < gcMaxLookups {
		*lookups++
		switch e.d.GC.LookupPR(id) {
		case "merged", "closed":
			landed = true
		case "open":
			return skip("its pull request is open")
		}
	}
	if !landed {
		if f.AheadOfBase == nil {
			return skip("cannot tell whether it has commits beyond the integration branch")
		}
		return skip("no merged or closed pull request and %d commit(s) beyond the integration branch", *f.AheadOfBase)
	}
	return store.GCWouldArchive, "tree idle, pull request merged or closed or nothing beyond the integration branch"
}

// gcSkip audits a skip once per (task, reason): the same answer on the next
// sweep is not repeated.
func (e *Engine) gcSkip(id int64, reason string, now time.Time) {
	if e.gc.lastSkip[id] == reason {
		return
	}
	e.gc.lastSkip[id] = reason
	e.gcAudit(id, store.GCSkipped, reason, false, now)
}

func (e *Engine) gcAudit(id int64, decision, reason string, dry bool, now time.Time) {
	if err := e.d.Store.InsertWorktreeGCAudit(store.WorktreeGCAudit{TaskID: id, Decision: decision, Reason: reason, DryRun: dry, CreatedAt: now}); err != nil {
		log.Printf("worktree gc: audit task %d: %v", id, err)
	}
	log.Printf("worktree gc: task %d %s%s: %s", id, decision, map[bool]string{true: " (dry run)"}[dry], reason)
}
