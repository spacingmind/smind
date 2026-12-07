package workspace

import (
	"context"
	"fmt"
	"strings"
)

// TaskFile is one entry in a task's changed-files list: a path that differs
// between the task's base commit and its worktree, the kind of change it
// represents, and whether the file currently has changes staged in the
// worktree's real index (per git status --porcelain's index column).
type TaskFile struct {
	Path   string `json:"path"`
	Status string `json:"status"`
	Staged bool   `json:"staged"`
}

// CommitResult describes a commit made via Manager.CommitTask: the new
// commit's full SHA, its subject line (first line of the message, before
// any trailers), and how many files it recorded.
type CommitResult struct {
	Commit  string `json:"commit"`
	Subject string `json:"subject"`
	Files   int    `json:"files"`
}

// ErrNothingStaged is returned by CommitTask when the worktree's index has
// nothing staged -- the one commit failure callers must be able to present
// as a clean "stage something first" message rather than a git stderr
// leak. (A staged-but-identical-to-HEAD file is still "nothing" to git
// itself; both cases surface here.)
var ErrNothingStaged = fmt.Errorf("nothing staged to commit")

// TaskFiles returns the task's changed files: one entry per path in the
// same base→worktree diff Manager.Diff computes, cross-referenced with the
// worktree's real index state so each entry says whether it's staged.
// A task with no changes returns an empty slice, not an error.
func (m *Manager) TaskFiles(id int64) ([]TaskFile, error) {
	return m.TaskFilesCtx(context.Background(), id)
}

// TaskFilesCtx is TaskFiles bounded by ctx (a cancelled request kills git),
// sharing one snapshot index per worktree with the diffs that follow.
func (m *Manager) TaskFilesCtx(ctx context.Context, id int64) ([]TaskFile, error) {
	if m.taskGitless(id) {
		return nil, ErrNoVCS
	}
	wt, base, err := m.taskWorktreeBase(id)
	if err != nil {
		return nil, err
	}
	ctx, cancel := withGitTimeout(ctx)
	defer cancel()
	files, err := taskChangedFilesCtx(ctx, wt, base)
	if err != nil {
		return nil, fmt.Errorf("task files %d: %w", id, err)
	}
	return files, nil
}

// TaskFileDiff returns the unified diff for exactly one path of the task's
// base→worktree diff (the same computation Manager.Diff runs, sliced by
// path -- no new git invocation shape). A path with no changes returns an
// empty string, not an error.
func (m *Manager) TaskFileDiff(id int64, path string) (string, error) {
	return m.TaskFileDiffCtx(context.Background(), id, path)
}

// TaskFileDiffCtx is TaskFileDiff bounded by ctx: concurrent calls for the
// same task and path share one git pipeline.
func (m *Manager) TaskFileDiffCtx(ctx context.Context, id int64, path string) (string, error) {
	if m.taskGitless(id) {
		return "", ErrNoVCS
	}
	wt, base, err := m.taskWorktreeBase(id)
	if err != nil {
		return "", err
	}
	ctx, cancel := withGitTimeout(ctx)
	defer cancel()
	diff, err := taskFileDiffCtx(ctx, wt, base, path)
	if err != nil {
		return "", fmt.Errorf("task file diff %d %q: %w", id, path, err)
	}
	return diff, nil
}

// TaskStageAs stages (staged=true, `git add -- <path>`) or unstages
// (staged=false, `git restore --staged -- <path>`) a single file in the
// task worktree's real index. Unlike Diff/TaskFiles/TaskFileDiff's
// throwaway snapshot index, this is a real mutation -- that's the point.
// ctx carries the initiator: a human-marked context (WithHumanInitiated)
// runs the repository's clean filter, the default context runs stripped.
func (m *Manager) TaskStageAs(ctx context.Context, id int64, path string, staged bool) error {
	if m.taskGitless(id) {
		return ErrNoVCS
	}
	wt, _, err := m.taskWorktree(id)
	if err != nil {
		return err
	}
	if err := taskStageFile(ctx, wt, path, staged); err != nil {
		return fmt.Errorf("task stage %d %q: %w", id, path, err)
	}
	return nil
}

// TaskStage is TaskStageAs with a daemon-initiated (stripped) context.
func (m *Manager) TaskStage(id int64, path string, staged bool) error {
	if m.taskGitless(id) {
		return ErrNoVCS
	}
	return m.TaskStageAs(context.Background(), id, path, staged)
}

// CommitTaskAs commits exactly what is currently staged in the task
// worktree's index -- no -a, no implicit `git add`. The message is written
// by the caller (ADR 0006: the daemon never generates commit messages).
// ctx carries the initiator: a human-marked context (WithHumanInitiated)
// keeps the repository's pre-commit hook, the default (daemon) context
// runs stripped.
//
// author is "human" (message used verbatim) or "agent" (message gains
// `Smind-Agent: <agent>` and `Smind-Task: <id>` trailers per ADR 0006;
// agent must then be non-empty). Returns ErrNothingStaged when the index
// has nothing staged.
func (m *Manager) CommitTaskAs(ctx context.Context, id int64, message, author, agent string) (CommitResult, error) {
	if m.taskGitless(id) {
		return CommitResult{}, ErrNoVCS
	}
	wt, _, err := m.taskWorktree(id)
	if err != nil {
		return CommitResult{}, err
	}
	if strings.TrimSpace(message) == "" {
		return CommitResult{}, fmt.Errorf("commit task %d: message is empty", id)
	}

	fullMessage := message
	switch author {
	case "human":
	case "agent":
		if agent == "" {
			return CommitResult{}, fmt.Errorf("commit task %d: agent commits require an agent (provider) name", id)
		}
		fullMessage = message + "\n\nSmind-Agent: " + agent + "\nSmind-Task: " + fmt.Sprint(id)
	default:
		return CommitResult{}, fmt.Errorf("commit task %d: author must be \"human\" or \"agent\", got %q", id, author)
	}

	result, err := gitTaskCommit(ctx, wt, fullMessage)
	if err != nil {
		return CommitResult{}, fmt.Errorf("commit task %d: %w", id, err)
	}
	return result, nil
}

// CommitTask is CommitTaskAs with a daemon-initiated (stripped) context:
// the runner's agent commit and every other pre-existing caller stay
// stripped.
func (m *Manager) CommitTask(id int64, message, author, agent string) (CommitResult, error) {
	if m.taskGitless(id) {
		return CommitResult{}, ErrNoVCS
	}
	return m.CommitTaskAs(context.Background(), id, message, author, agent)
}

// taskWorktree resolves id's worktree path and branch -- the fields every
// git-touching task operation needs.
func (m *Manager) taskWorktree(id int64) (worktreePath, branch string, err error) {
	if m.taskGitless(id) {
		return "", "", ErrNoVCS
	}
	t, err := m.store.GetTask(id)
	if err != nil {
		return "", "", fmt.Errorf("task %d: %w", id, err)
	}
	if t.WorktreePath == nil || t.Branch == nil {
		return "", "", fmt.Errorf("task %d: task has no worktree", id)
	}
	return *t.WorktreePath, *t.Branch, nil
}

// taskWorktreeBase resolves id's worktree path and stored base commit, or
// ErrBaseUnknown when the base was never recorded (ADR-0039).
func (m *Manager) taskWorktreeBase(id int64) (worktreePath, base string, err error) {
	if m.taskGitless(id) {
		return "", "", ErrNoVCS
	}
	t, err := m.store.GetTask(id)
	if err != nil {
		return "", "", fmt.Errorf("task %d: %w", id, err)
	}
	if t.WorktreePath == nil || t.Branch == nil {
		return "", "", fmt.Errorf("task %d: task has no worktree", id)
	}
	base, err = taskBaseSha(t)
	if err != nil {
		return "", "", fmt.Errorf("task %d: %w", id, err)
	}
	return *t.WorktreePath, base, nil
}

// TaskDiffStat returns the size of id's base→worktree diff (the same
// computation task.diff uses) or the typed base_unknown error when the task's
// base commit was never recorded. gitstate consumes it through an interface.
func (m *Manager) TaskDiffStat(id int64) (files, insertions, deletions int, err error) {
	if m.taskGitless(id) {
		return 0, 0, 0, ErrNoVCS
	}
	wt, base, err := m.taskWorktreeBase(id)
	if err != nil {
		return 0, 0, 0, err
	}
	ctx, cancel := withGitTimeout(context.Background())
	defer cancel()
	return taskDiffStatCtx(ctx, wt, base)
}
