package workspace

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/spacingmind/smind/internal/gitsafe"
)

// repoWorktreeLocks serializes git worktree mutations per repository.
// `git worktree add/remove` run concurrently in one repo can fail on Windows
// ("failed to read .git/worktrees/<name>/commondir: No error", exit 128): git
// reads the shared .git/worktrees admin directory while another process is
// still writing an entry in it. An orchestrator creating several tasks in one
// workspace at once hits it (3 of 25 runs of the concurrent-create test
// under load). The daemon is the only writer, so an in-process lock per repo
// path is enough; different repositories still run in parallel.
var repoWorktreeLocks sync.Map // cleaned repo path -> *sync.Mutex

// runWorktreeGit runs a `git worktree ...` command while holding repoPath's
// lock.
func runWorktreeGit(repoPath string, args ...string) error {
	defer lockRepoWorktrees(repoPath)()
	return runGit(repoPath, args...)
}

// lockRepoWorktrees takes repoPath's worktree lock and returns its unlock.
func lockRepoWorktrees(repoPath string) (unlock func()) {
	mu, _ := repoWorktreeLocks.LoadOrStore(filepath.Clean(repoPath), &sync.Mutex{})
	m := mu.(*sync.Mutex)
	m.Lock()
	return m.Unlock
}

// gitWorktreeAdd runs `git worktree add <worktreePath> -b <branch>` inside
// repoPath, creating a real git worktree checked out on a new branch.
func gitWorktreeAdd(repoPath, worktreePath, branch string) error {
	return runWorktreeGit(repoPath, "worktree", "add", worktreePath, "-b", branch)
}

// gitWorktreeAddFrom is gitWorktreeAdd with an explicit start point (e.g. a
// remote-tracking ref like "origin/develop") instead of branching off
// repoPath's current HEAD -- used by createPR to fork its clean
// smind/pr-task-<id> branch from the base branch rather than from whatever the
// workspace checkout happens to have checked out.
func gitWorktreeAddFrom(repoPath, worktreePath, branch, startPoint string) error {
	return runWorktreeGit(repoPath, "worktree", "add", worktreePath, "-b", branch, startPoint)
}

// checkpointCommitMessage marks the machine-generated commits ArchiveTask
// creates to preserve unreviewed work before a task's worktree is removed.
const checkpointCommitMessage = "smind: checkpoint before archive"

// gitWorktreeCheckpoint commits everything currently sitting uncommitted in
// worktreePath -- staged, unstaged, and untracked alike -- onto the branch
// the worktree has checked out, so the branch alone retains the full
// working-tree state and the worktree directory can then be removed without
// losing anything reviewable.
//
// Cleanliness is decided by `git status --porcelain`: an empty output is
// exactly the condition under which a following `git commit` would have
// nothing to record, so a worktree whose changes are all already committed
// (or that never had any) returns without creating an empty checkpoint
// commit. The status check is deliberately the same shape of check as
// taskDiff's full snapshot diff, but scoped to "is there anything to
// commit" rather than "what changed since base" -- only the former decides
// whether a commit is possible at all.
func gitWorktreeCheckpoint(worktreePath string) error {
	out, err := runGitOutput(worktreePath, "status", "--porcelain")
	if err != nil {
		return fmt.Errorf("read worktree status: %w", err)
	}
	if strings.TrimSpace(out) == "" {
		return nil
	}
	if err := runGit(worktreePath, "add", "-A"); err != nil {
		return fmt.Errorf("stage worktree changes: %w", err)
	}
	if err := runGit(worktreePath, "commit", "-m", checkpointCommitMessage); err != nil {
		return fmt.Errorf("commit checkpoint: %w", err)
	}
	return nil
}

// gitWorktreeRemove runs `git worktree remove <worktreePath> --force` inside
// repoPath. Callers must have checkpointed any reviewable work first --
// ArchiveTask does so via gitWorktreeCheckpoint -- after which --force only
// guards against refuse-to-remove edge cases (e.g. untracked-but-ignored
// leftovers, submodules) rather than silently discarding reviewable changes.
func gitWorktreeRemove(repoPath, worktreePath string, removable func(string) error) error {
	if err := removable(worktreePath); err != nil {
		return err
	}
	return runWorktreeGit(repoPath, "worktree", "remove", worktreePath, "--force")
}

// runGit shells out to the real git binary rather than using a Go git
// library: this project has no existing git-library dependency, and
// `git worktree` via os/exec is the simplest way to get real worktree
// semantics.
func runGit(repoPath string, args ...string) error {
	_, err := runGitOutputEnv(repoPath, nil, args...)
	return err
}

// runGitCtx is runGit with the caller's context: the subprocess is killed
// when ctx is done, and ctx's initiator mark decides the mode the call
// runs in (human or stripped).
func runGitCtx(ctx context.Context, repoPath string, args ...string) error {
	_, err := runGitOutputEnvCtx(ctx, repoPath, nil, args...)
	return err
}

// runGitOutput behaves like runGit but returns stdout instead of discarding
// it.
func runGitOutput(dir string, args ...string) (string, error) {
	return runGitOutputEnv(dir, nil, args...)
}

// runGitOutputEnv behaves like runGitOutput, but if env is non-nil it
// replaces the subprocess's environment (rather than inheriting the
// current process's, which is what a nil Env means to os/exec) -- used by
// taskDiff to point git at a throwaway index file via GIT_INDEX_FILE
// without touching the worktree's real one.
func runGitOutputEnv(dir string, env []string, args ...string) (string, error) {
	return runGitOutputEnvCtx(context.Background(), dir, env, args...)
}

// runGitOutputEnvCtx is runGitOutputEnv bounded by ctx: the git subprocess
// is killed (not merely waited on) when ctx is done, so a hung git can
// never outlive the caller's deadline. O1's provenance capture runs on the
// run's drive goroutine and must give up within its own timeout.
func runGitOutputEnvCtx(ctx context.Context, dir string, env []string, args ...string) (string, error) {
	stdout, stderr, err := execGit(ctx, dir, env, args...)
	if err != nil {
		return "", fmt.Errorf("git %v: %w: %s", args, err, stderr)
	}
	return stdout, nil
}

// execGit runs git in one of two modes, picked from ctx (the single choke
// point of every runGit* helper), and returns stdout and stderr separately,
// so a caller that must not leak argv (the PR actions) can build its error
// from stderr alone.
//
// Both modes start from gitsafe's baseline hardening (internal/gitsafe):
// core.fsmonitor is forced off (agent-editable repo config that git would
// execute as a program), diff-family subcommands carry --no-ext-diff
// --no-textconv (external diff and textconv are programs the repo's config
// can name), and the environment drops GIT_EXTERNAL_DIFF and carries
// GIT_PAGER=cat, GIT_TERMINAL_PROMPT=0 (a credential prompt must not hang
// the daemon) and GIT_OPTIONAL_LOCKS=0 (read-only commands must not take
// index.lock under a running agent). env != nil replaces the environment as
// before; gitsafe.Env handles the nil case (the daemon's own environment).
//
// The mode: a context marked human-initiated (WithHumanInitiated -- a
// direct Human click or CLI command) keeps exactly that baseline, so the
// repository's hooks, filters and drivers keep working. Every other context
// -- the daemon starting git on its own -- runs stripped
// (gitsafe.StrippedArgs/StrippedEnv), which neutralises those programs. A
// stripped call whose config scan fails returns an error without the argv
// (config values are never logged) and runs no git at all.
func execGit(ctx context.Context, dir string, env []string, args ...string) (stdout, stderr string, err error) {
	human := IsHumanInitiated(ctx)
	var argv []string
	if human {
		argv = gitsafe.Args(args...)
	} else {
		argv, err = gitsafe.StrippedArgs(ctx, dir, args...)
		if err != nil {
			return "", "", fmt.Errorf("git: %w", err)
		}
	}
	cmd := exec.CommandContext(ctx, "git", argv...)
	cmd.Dir = dir
	if human {
		cmd.Env = gitsafe.Env(env)
	} else {
		cmd.Env = gitsafe.StrippedEnv(env)
	}
	// CommandContext kills only git itself; a grandchild (an fsmonitor hook,
	// a credential helper) that outlives it keeps the stdout/stderr pipes
	// open and Run would wait for it indefinitely. WaitDelay bounds that
	// wait so a cancelled ctx really does return. It is set only for a ctx
	// that can be cancelled: WaitDelay also starts when git exits normally, so
	// under CPU starvation 500 ms can pass before the copy goroutines are
	// scheduled and a successful `git worktree add` came back as "WaitDelay
	// expired before I/O complete".
	if ctx.Done() != nil {
		cmd.WaitDelay = gitWaitDelay
	}
	var out, errb bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &errb
	err = cmd.Run()
	return out.String(), errb.String(), err
}

// gitWaitDelay is how long runGitOutputEnvCtx waits for git's output pipes
// to close after ctx is done and git has been killed.
const gitWaitDelay = 500 * time.Millisecond

// dirExists reports whether path exists and is a directory.
func dirExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}

// snapshotIndex copies the worktree's real index into a throwaway temp
// file, runs `git add -A` against that copy (via GIT_INDEX_FILE), and
// returns the env to give any further git invocation that should see the
// fully-snapshotted working-tree state. The caller must invoke the returned
// cleanup once done -- the temp index is this function's only side effect,
// and the worktree's real index (and its actual staged/unstaged state) is
// never touched. See taskDiff's doc comment for why a copy of the real
// index (rather than a fresh empty one) is the required starting point.
func snapshotIndex(worktreePath string) (env []string, cleanup func(), err error) {
	env, tmpPath, err := snapshotIndexCtx(context.Background(), worktreePath)
	if err != nil {
		return nil, nil, err
	}
	return env, func() { os.Remove(tmpPath) }, nil
}

// snapshotIndexCtx is snapshotIndex bounded by ctx; it returns the temp
// index path (the caller removes it). The real index path is read from the
// git dir without a git process when that resolves, else via rev-parse.
func snapshotIndexCtx(ctx context.Context, worktreePath string) (env []string, tmpPath string, err error) {
	var realIndexPath string
	if gd, ok := gitsafe.GitDir(worktreePath); ok {
		realIndexPath = filepath.Join(gd, "index")
	} else {
		out, err := runGitOutputEnvCtx(ctx, worktreePath, nil, "rev-parse", "--git-path", "index")
		if err != nil {
			return nil, "", fmt.Errorf("resolve index path: %w", err)
		}
		realIndexPath = strings.TrimSpace(out)
		if !filepath.IsAbs(realIndexPath) {
			realIndexPath = filepath.Join(worktreePath, realIndexPath)
		}
	}
	realIndex, err := os.ReadFile(realIndexPath)
	if err != nil {
		return nil, "", fmt.Errorf("read worktree index %q: %w", realIndexPath, err)
	}

	tmp, err := os.CreateTemp("", "smind-task-diff-index-")
	if err != nil {
		return nil, "", fmt.Errorf("create throwaway index: %w", err)
	}
	tmpPath = tmp.Name()
	if _, err := tmp.Write(realIndex); err != nil {
		tmp.Close()
		os.Remove(tmpPath)
		return nil, "", fmt.Errorf("write throwaway index: %w", err)
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmpPath)
		return nil, "", fmt.Errorf("write throwaway index: %w", err)
	}

	snapEnv := append(os.Environ(), "GIT_INDEX_FILE="+tmpPath)
	if _, err := runGitOutputEnvCtx(ctx, worktreePath, snapEnv, "add", "-A"); err != nil {
		os.Remove(tmpPath)
		return nil, "", fmt.Errorf("snapshot worktree into throwaway index: %w", err)
	}
	return snapEnv, tmpPath, nil
}

// taskDiff returns the unified diff of everything changed in worktreePath
// relative to base, the commit the task's branch forked from (the task's
// stored base_sha, ADR-0039 -- never recovered from the reflog):
// any real commits made on branch since it forked off its base, plus
// whatever is currently sitting uncommitted in the worktree (staged,
// unstaged, and untracked new files) -- combined into a single diff, as if
// everything were already committed. A worktree with no changes at all
// returns an empty string and no error.
//
// This is deliberately not `git diff <base>...HEAD` (committed changes
// only) plus a separate `git diff`/`git diff --cached` for uncommitted
// changes glued together: that would require stitching two independently-
// generated diffs (with their own, possibly inconsistent, hunk contexts)
// into one, and still wouldn't cover brand new untracked files, which
// neither `git diff` nor `git diff --cached` shows without staging them
// first. Instead this uses a single technique, verified against a real
// worktree with staged, unstaged, untracked, and actually-committed
// changes all present at once (see (removed 2026-12-09, see git history)'s
// Decisions section):
//
//  1. Take base, the task's stored base_sha.
//  2. Copy the worktree's real index into a throwaway temp file, then run
//     `git add -A` against *that* copy (via GIT_INDEX_FILE) so it ends up
//     holding a snapshot of the full current working-tree state --
//     including untracked files and deletions, which a fresh/empty index
//     could not detect since `git add -A` needs pre-existing tracked
//     entries to compare the working tree against. The real index (and
//     the caller's actual staged/unstaged state) is never touched.
//  3. `git diff --cached base` against that snapshot index produces one
//     unified diff: base's tree vs. the fully-snapshotted working tree,
//     which is exactly "everything this task has changed" a reviewer would
//     want to see, committed or not.
func taskDiff(worktreePath, base string) (string, error) {
	env, cleanup, err := snapshotIndex(worktreePath)
	if err != nil {
		return "", fmt.Errorf("snapshot worktree index: %w", err)
	}
	defer cleanup()

	diff, err := runGitOutputEnv(worktreePath, env, "-c", "core.quotepath=false", "diff", "--no-ext-diff", "--no-textconv", "--no-color", "--cached", base)
	if err != nil {
		return "", fmt.Errorf("diff against base %s: %w", base, err)
	}
	return diff, nil
}

// taskChangedFiles returns one entry per path in the same base→worktree
// snapshot diff taskDiff computes (`git diff --name-status` against the
// snapshot index -- identical computation, names-and-status instead of
// hunks), cross-referenced with `git status --porcelain` on the *real*
// index so each entry reports whether the file currently has anything
// staged. Status maps git's letter codes onto "added" (A), "modified"
// (M), "deleted" (D); any other code (e.g. R for renames) is carried
// through lowercased rather than collapsed, so callers never see a lie.
func taskChangedFiles(worktreePath, base string) ([]TaskFile, error) {
	env, cleanup, err := snapshotIndex(worktreePath)
	if err != nil {
		return nil, fmt.Errorf("snapshot worktree index: %w", err)
	}
	defer cleanup()

	out, err := runGitOutputEnv(worktreePath, env, "diff", "--no-ext-diff", "--no-textconv", "--name-status", "-z", "--cached", base)
	if err != nil {
		return nil, fmt.Errorf("diff names against base %s: %w", base, err)
	}

	staged, err := stagedPaths(worktreePath)
	if err != nil {
		return nil, err
	}

	return parseNameStatus(out, staged)
}

// parseNameStatus turns `diff --name-status -z` output into TaskFiles. -z
// because git otherwise quotes and octal-escapes any path that isn't plain
// ASCII ("b\303\241o.txt"), and the client would ask for a file of that name.
func parseNameStatus(out string, staged map[string]bool) ([]TaskFile, error) {
	files := make([]TaskFile, 0)
	fields := strings.Split(strings.TrimSuffix(out, "\x00"), "\x00")
	for i := 0; i < len(fields) && fields[i] != ""; i++ {
		code := fields[i]
		// A rename or copy names the old path, then the new one.
		if i++; code[0] == 'R' || code[0] == 'C' {
			i++
		}
		if i >= len(fields) {
			return nil, fmt.Errorf("parse name-status entry %q", code)
		}
		path := fields[i]
		var status string
		switch code[0] {
		case 'A':
			status = "added"
		case 'M':
			status = "modified"
		case 'D':
			status = "deleted"
		default:
			status = strings.ToLower(code)
		}
		files = append(files, TaskFile{Path: path, Status: status, Staged: staged[path]})
	}
	return files, nil
}

// taskFileDiff returns the unified diff for exactly one path of the same
// base→worktree snapshot diff taskDiff computes: the identical invocation
// with a pathspec appended, so a per-file view is always a consistent
// slice of the whole-task diff. A path with no changes yields "".
func taskFileDiff(worktreePath, base, path string) (string, error) {
	env, cleanup, err := snapshotIndex(worktreePath)
	if err != nil {
		return "", fmt.Errorf("snapshot worktree index: %w", err)
	}
	defer cleanup()

	diff, err := runGitOutputEnv(worktreePath, env, "-c", "core.quotepath=false", "diff", "--no-ext-diff", "--no-textconv", "--no-color", "--cached", base, "--", path)
	if err != nil {
		return "", fmt.Errorf("diff %q against base %s: %w", path, base, err)
	}
	return diff, nil
}

// taskStageFile stages (staged=true) or unstages (staged=false) a single
// path in the worktree's real index. The `--` separator keeps paths that
// look like options (or contain odd characters) from being interpreted as
// anything but a pathspec. ctx carries the initiator: a human-marked
// context runs the repository's clean filter (a git-lfs pointer stays a
// pointer), the default daemon context runs stripped.
func taskStageFile(ctx context.Context, worktreePath, path string, staged bool) error {
	var err error
	if staged {
		err = runGitCtx(ctx, worktreePath, "add", "--", path)
	} else {
		_, err = runGitOutputEnvCtx(ctx, worktreePath, nil, "restore", "--staged", "--", path)
	}
	return err
}

// stagedPaths returns the set of paths git status --porcelain reports as
// having a staged change: entries whose index column (the first of the two
// XY status characters) is anything other than ' ' (unmodified) or '?'
// (untracked -- an untracked file is by definition not staged, even though
// porcelain prints "??").
func stagedPaths(worktreePath string) (map[string]bool, error) {
	return stagedPathsCtx(context.Background(), worktreePath)
}

func stagedPathsCtx(ctx context.Context, worktreePath string) (map[string]bool, error) {
	out, err := runGitOutputEnvCtx(ctx, worktreePath, nil, "status", "--porcelain", "-z")
	if err != nil {
		return nil, fmt.Errorf("read worktree status: %w", err)
	}
	staged := make(map[string]bool)
	entries := strings.Split(out, "\x00")
	for i := 0; i < len(entries); i++ {
		entry := entries[i]
		if len(entry) < 4 {
			continue
		}
		x, y := entry[0], entry[1]
		if x != ' ' && x != '?' {
			staged[entry[3:]] = true
		}
		// The old path of a rename or copy follows as an entry of its own.
		if strings.IndexByte("RC", x) >= 0 || strings.IndexByte("RC", y) >= 0 {
			i++
		}
	}
	return staged, nil
}

// gitTaskCommit commits whatever is currently staged in the worktree's
// real index (plain `git commit -m` -- no -a, no implicit add) and returns
// the new commit's full SHA, subject (first line of message), and file
// count. An index with nothing staged returns ErrNothingStaged rather
// than letting git's "nothing to commit" stderr leak: that case is an
// expected, caller-presentable condition, not a plumbing failure. ctx
// carries the initiator: a human-marked context keeps the repository's
// pre-commit hook, the default (daemon) context runs stripped.
func gitTaskCommit(ctx context.Context, worktreePath, message string) (CommitResult, error) {
	names, err := runGitOutputEnvCtx(ctx, worktreePath, nil, "diff", "--no-ext-diff", "--no-textconv", "--cached", "--name-only")
	if err != nil {
		return CommitResult{}, fmt.Errorf("read staged files: %w", err)
	}
	var fileCount int
	for _, line := range strings.Split(strings.TrimSpace(names), "\n") {
		if line != "" {
			fileCount++
		}
	}
	if fileCount == 0 {
		return CommitResult{}, ErrNothingStaged
	}

	if err := runGitCtx(ctx, worktreePath, "commit", "-m", message); err != nil {
		return CommitResult{}, fmt.Errorf("commit: %w", err)
	}
	sha, err := runGitOutputEnvCtx(ctx, worktreePath, nil, "rev-parse", "HEAD")
	if err != nil {
		return CommitResult{}, fmt.Errorf("resolve new commit: %w", err)
	}
	subject := strings.SplitN(message, "\n", 2)[0]
	return CommitResult{
		Commit:  strings.TrimSpace(sha),
		Subject: subject,
		Files:   fileCount,
	}, nil
}

// shortstatRe parses `git diff --shortstat`'s single summary line. Each
// clause is optional and git omits the ones that are zero -- a pure
// addition prints "1 file changed, 12 insertions(+)" with no deletions
// clause at all -- so this matches each independently rather than
// expecting all three.
var shortstatRe = regexp.MustCompile(`(\d+) files? changed(?:, (\d+) insertions?\(\+\))?(?:, (\d+) deletions?\(-\))?`)

// taskDiffStat returns the file/insertion/deletion counts of exactly the
// diff taskDiff renders: the same base→snapshot-index computation, asked
// for --shortstat instead of hunks. Going through the snapshot index is
// what makes the counts include untracked files -- the ones an agent just
// created, which are usually the most interesting part of a task's diff
// and which a plain `git diff --shortstat` would miss entirely.
//
// A task with no changes yields three zeros and no error; git prints
// nothing at all in that case, which the regexp simply doesn't match.
func taskDiffStat(worktreePath, base string) (files, insertions, deletions int, err error) {
	env, cleanup, err := snapshotIndex(worktreePath)
	if err != nil {
		return 0, 0, 0, fmt.Errorf("snapshot worktree index: %w", err)
	}
	defer cleanup()

	out, err := runGitOutputEnv(worktreePath, env, "diff", "--no-ext-diff", "--no-textconv", "--shortstat", "--cached", base)
	if err != nil {
		return 0, 0, 0, fmt.Errorf("diff shortstat against base %s: %w", base, err)
	}

	return parseShortstat(out)
}

// parseShortstat reads `diff --shortstat` output.
func parseShortstat(out string) (files, insertions, deletions int, err error) {
	m := shortstatRe.FindStringSubmatch(out)
	if m == nil {
		return 0, 0, 0, nil
	}
	// Every capture is \d+ or empty, so Atoi's error can only mean the
	// clause was absent -- which is exactly the zero we want.
	files, _ = strconv.Atoi(m[1])
	insertions, _ = strconv.Atoi(m[2])
	deletions, _ = strconv.Atoi(m[3])
	return files, insertions, deletions, nil
}

// TrackedEnvFiles lists the git-tracked paths under dir that are named .env
// or .env.*, through the hardened runner. The pathspecs keep the output small
// on a large repo; the readiness check filters template names itself.
func TrackedEnvFiles(ctx context.Context, dir string) ([]string, error) {
	out, err := runGitOutputEnvCtx(ctx, dir, nil, "ls-files", "-z", "--",
		".env", ".env.*", ":(glob)**/.env", ":(glob)**/.env.*")
	if err != nil {
		return nil, err
	}
	var paths []string
	for _, p := range strings.Split(out, "\x00") {
		if p != "" {
			paths = append(paths, p)
		}
	}
	return paths, nil
}
