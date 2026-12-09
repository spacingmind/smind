package runs

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"log"
	"sync"
	"time"

	"github.com/spacingmind/smind/internal/store"
	"github.com/spacingmind/smind/internal/workspace"
)

// turnCaptureTimeout bounds one snapshot. It is separate from the 3s
// provenance read so a slow tree does not change that capture, and a hung
// git still cannot stall the run past this limit.
const defaultTurnCaptureTimeout = 8 * time.Second

// turnUndoMu is the lock ADR-0057 requires around the re-check and the
// writes, so two undos cannot interleave and a check cannot go stale
// inside this process.
var turnUndoMu sync.Mutex

// UndoOptions is turn.undo's request.
type UndoOptions struct {
	DryRun        bool
	ConfirmShared bool
	Actor         string
}

// UndoPath is one file in the answer. No file contents are included.
type UndoPath struct {
	Path   string `json:"path"`
	Action string `json:"action,omitempty"`
	Reason string `json:"reason,omitempty"`
}

// UndoResult is the dry run and the real undo. Outcome is "restored",
// "dry_run", or "refused". Reason is the refusal code, or "partially_undone"
// when a previous undo stopped halfway and this call can finish it.
type UndoResult struct {
	Outcome string     `json:"outcome"`
	Reason  string     `json:"reason,omitempty"`
	DryRun  bool       `json:"dryRun"`
	Partial bool       `json:"partial,omitempty"`
	Paths   []UndoPath `json:"paths"`
}

func (reg *Registry) captureTimeout() time.Duration {
	if reg != nil && reg.turnCaptureTimeout > 0 {
		return reg.turnCaptureTimeout
	}
	return defaultTurnCaptureTimeout
}

// captureTurnTree anchors the worktree at the start or end of a user run.
// Failure logs one line and leaves the run's status alone.
func (reg *Registry) captureTurnTree(parent context.Context, r *run, atStart bool) {
	if r == nil || r.worktree == "" || r.purpose != "" || reg == nil || reg.st == nil {
		return
	}
	if trees, err := reg.st.GetTurnTrees(r.id); err == nil && trees.Status == "too_large" {
		return
	}
	ctx, cancel := context.WithTimeout(parent, reg.captureTimeout())
	defer cancel()
	side := "before"
	if !atStart {
		side = "after"
	}
	cap, err := workspace.CaptureWorktreeTree(ctx, r.worktree, r.id, side)
	if err != nil {
		if parent.Err() == nil {
			log.Printf("runs: turn tree: run %s: %v", r.id, err)
		}
		return
	}
	if cap.TooLarge {
		if err := reg.st.SetTurnTreeTooLarge(r.id); err != nil {
			log.Printf("runs: turn tree: run %s: %v", r.id, err)
		}
		return
	}
	var werr error
	if atStart {
		werr = reg.st.SetTurnTreeBefore(r.id, cap.SHA)
	} else {
		werr = reg.st.SetTurnTreeAfter(r.id, cap.SHA)
	}
	if werr != nil {
		log.Printf("runs: turn tree: run %s: %v", r.id, werr)
	}
}

// UndoTurn restores the files one turn changed, or lists why it will not.
// It never rewrites git history, the index, HEAD, or the chat.
func (reg *Registry) UndoTurn(ctx context.Context, runID string, opt UndoOptions) (UndoResult, error) {
	turnUndoMu.Lock()
	defer turnUndoMu.Unlock()
	if opt.Actor == "" {
		opt.Actor = "human"
	}
	row, err := reg.st.GetRun(runID)
	if err != nil {
		return UndoResult{}, err
	}
	if _, err := reg.st.GetTurnUndo(runID); err == nil {
		return undoRefused("already_undone", nil), nil
	} else if !errors.Is(err, sql.ErrNoRows) {
		return UndoResult{}, err
	}
	trees, err := reg.st.GetTurnTrees(runID)
	if err != nil {
		return UndoResult{}, err
	}
	if trees.Status == "too_large" {
		return undoRefused("too_large", nil), nil
	}
	if trees.Before == "" || trees.After == "" || trees.Status != "ok" {
		return undoRefused("no_record", nil), nil
	}
	running, err := reg.st.TaskHasRunningRun(row.TaskID)
	if err != nil {
		return UndoResult{}, err
	}
	if running || row.Status == string(StatusRunning) {
		return undoRefused("run_active", nil), nil
	}
	end := time.Now().UTC()
	if row.FinishedAt != nil {
		end = *row.FinishedAt
	}
	overlap, err := reg.st.RunOverlapsAnother(row.TaskID, row.ID, row.StartedAt, end)
	if err != nil {
		return UndoResult{}, err
	}
	if overlap && !opt.ConfirmShared {
		return undoRefused("shared_worktree", nil), nil
	}
	if row.BaseSHA != nil && row.HeadSHA != nil && *row.BaseSHA != "" && *row.HeadSHA != "" && *row.BaseSHA != *row.HeadSHA {
		return undoRefused("turn_committed", nil), nil
	}
	task, err := reg.st.GetTask(row.TaskID)
	if err != nil {
		return UndoResult{}, err
	}
	if task.IsGitless() || task.WorktreePath == nil || *task.WorktreePath == "" {
		return undoRefused("no_record", nil), nil
	}
	ws, err := reg.st.GetWorkspace(task.WorkspaceID)
	if err != nil {
		return UndoResult{}, err
	}
	if ws.Vcs == store.VcsNone {
		return undoRefused("no_record", nil), nil
	}
	dir := *task.WorktreePath
	head, err := workspace.GitHead(ctx, dir)
	if err != nil {
		return undoRefused("head_moved", nil), nil
	}
	if row.HeadSHA == nil || *row.HeadSHA == "" || head != *row.HeadSHA {
		return undoRefused("head_moved", nil), nil
	}
	entries, err := workspace.DiffTurnTrees(ctx, dir, trees.Before, trees.After)
	if err != nil {
		return UndoResult{}, err
	}
	paths, secret := planUndo(ctx, dir, entries)
	if secret {
		return undoRefused("secret_path", secretPaths(paths)), nil
	}
	for _, p := range paths {
		if p.Reason != "" {
			return undoRefused(p.Reason, paths), nil
		}
	}
	partial := false
	var pending []workspace.TreeEntry
	byPath := map[string]workspace.TreeEntry{}
	for _, e := range entries {
		byPath[e.Path] = e
	}
	for _, p := range paths {
		if p.Action == "already_before" {
			partial = true
			continue
		}
		pending = append(pending, byPath[p.Path])
	}
	res := UndoResult{Outcome: "dry_run", DryRun: true, Partial: partial && len(pending) > 0, Paths: paths}
	if res.Partial {
		res.Reason = "partially_undone"
	}
	if opt.DryRun {
		return res, nil
	}
	// Re-check every path under the same lock before any write.
	again, secretAgain := planUndo(ctx, dir, entries)
	if secretAgain {
		return undoRefused("secret_path", secretPaths(again)), nil
	}
	for _, p := range again {
		if p.Reason != "" {
			return undoRefused(p.Reason, again), nil
		}
	}
	for _, ent := range pending {
		if err := workspace.RestoreEntry(ctx, dir, ent); err != nil {
			return UndoResult{}, err
		}
	}
	files, _ := json.Marshal(pathNames(paths))
	if err := reg.st.InsertTurnUndo(store.TurnUndo{
		RunID: runID, Actor: opt.Actor, FilesJSON: string(files), Outcome: "undone",
	}); err != nil {
		return UndoResult{}, err
	}
	res.Outcome = "restored"
	res.DryRun = false
	return res, nil
}

func undoRefused(reason string, paths []UndoPath) UndoResult {
	if paths == nil {
		paths = []UndoPath{}
	}
	return UndoResult{Outcome: "refused", Reason: reason, Paths: paths}
}

func secretPaths(paths []UndoPath) []UndoPath {
	var out []UndoPath
	for _, p := range paths {
		if p.Reason == "secret_path" {
			out = append(out, p)
		}
	}
	return out
}

func pathNames(paths []UndoPath) []string {
	out := make([]string, 0, len(paths))
	for _, p := range paths {
		out = append(out, p.Path)
	}
	return out
}

// planUndo classifies each path. A non-empty Reason on any path refuses
// the whole undo and means nothing is written. secret is true when any
// path is a credential file: the caller lists only those and skips the rest.
func planUndo(ctx context.Context, dir string, entries []workspace.TreeEntry) ([]UndoPath, bool) {
	var paths []UndoPath
	secret := false
	for _, e := range entries {
		if workspace.IsSecretPath(e.Path) {
			secret = true
			paths = append(paths, UndoPath{Path: e.Path, Reason: "secret_path"})
			continue
		}
		if !workspace.SupportedEntryMode(e.BeforeMode, e.BeforeSHA) || !workspace.SupportedEntryMode(e.AfterMode, e.AfterSHA) {
			paths = append(paths, UndoPath{Path: e.Path, Reason: "unsupported"})
			continue
		}
		if _, err := workspace.GuardPath(dir, e.Path); err != nil {
			paths = append(paths, UndoPath{Path: e.Path, Reason: "outside_worktree"})
			continue
		}
		matchAfter, err := workspace.PathMatchesBlob(ctx, dir, e.AfterMode, e.AfterSHA, e.Path)
		if err != nil {
			paths = append(paths, UndoPath{Path: e.Path, Reason: "outside_worktree"})
			continue
		}
		if matchAfter {
			action := "restore"
			if workspace.BlobAbsent(e.BeforeSHA) {
				action = "delete"
			} else if workspace.BlobAbsent(e.AfterSHA) {
				action = "recreate"
			}
			paths = append(paths, UndoPath{Path: e.Path, Action: action})
			continue
		}
		matchBefore, err := workspace.PathMatchesBlob(ctx, dir, e.BeforeMode, e.BeforeSHA, e.Path)
		if err != nil {
			paths = append(paths, UndoPath{Path: e.Path, Reason: "outside_worktree"})
			continue
		}
		if matchBefore {
			paths = append(paths, UndoPath{Path: e.Path, Action: "already_before"})
			continue
		}
		paths = append(paths, UndoPath{Path: e.Path, Reason: "changed_since"})
	}
	return paths, secret
}
