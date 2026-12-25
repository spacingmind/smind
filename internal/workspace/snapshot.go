package workspace

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/spacingmind/smind/internal/gitsafe"
)

// Shared index snapshots (#1373). task.files, task.diff and every
// task.fileDiff of one worktree used to rebuild their own snapshot index
// (copy the index, `git add -A`). Now one snapshot per worktree PATH is
// built once and shared by concurrent and immediately repeated reads.
//
// Isolation: the key is the cleaned worktree path, so one task's snapshot is
// never served for another worktree; the snapshot holds the working tree
// only, never a base, so each caller still runs its own `diff --cached
// <base>`. Freshness: a snapshot is shared only while a reader still holds
// it (in flight) and the real index and HEAD are unchanged (stat). Once the
// last holder releases, the next read rebuilds, so a sequential read after a
// worktree edit (untracked files change neither the index nor HEAD) always
// sees it.

const (
	// gitRequestTimeout bounds one read pipeline when the caller has no
	// deadline of its own.
	gitRequestTimeout = 30 * time.Second
)

type snapshot struct {
	wt      string
	id      uint64
	env     []string
	tmp     string
	stamp   string
	born    time.Time
	ready   chan struct{}
	err     error
	refs    int
	dropped bool
}

var (
	snapMu    sync.Mutex
	snaps     = map[string]*snapshot{}
	snapSeq   atomic.Uint64
	snapNow   = time.Now
	snapBuild = buildSnapshot // test seam
)

// snapStamp fingerprints the real index and HEAD of wt, "" when the git dir
// cannot be resolved without git (then nothing is shared).
func snapStamp(wt string) string {
	gd, ok := gitsafe.GitDir(wt)
	if !ok {
		return ""
	}
	var b strings.Builder
	for _, n := range []string{"index", "HEAD"} {
		if fi, err := os.Stat(filepath.Join(gd, n)); err == nil {
			fmt.Fprintf(&b, "%s:%d:%d;", n, fi.Size(), fi.ModTime().UnixNano())
		} else {
			fmt.Fprintf(&b, "%s:none;", n)
		}
	}
	return b.String()
}

func (s *snapshot) drop() { // snapMu held
	s.dropped = true
	if snaps[s.wt] == s {
		delete(snaps, s.wt)
	}
	if s.refs == 0 && s.tmp != "" {
		os.Remove(s.tmp)
	}
}

// acquireSnapshot returns the shared snapshot of wt (building it when none
// is fresh) and a release func the caller must call.
func acquireSnapshot(ctx context.Context, wt string) (*snapshot, func(), error) {
	wt = filepath.Clean(wt)
	for {
		stamp := snapStamp(wt)
		snapMu.Lock()
		s := snaps[wt]
		if s != nil && s.err == nil && isClosed(s.ready) && (stamp == "" || stamp != s.stamp || s.refs == 0) {
			s.drop()
			s = nil
		}
		if s != nil && stamp == "" {
			s = nil // unresolvable git dir: never share
		}
		builder := false
		if s == nil {
			s = &snapshot{wt: wt, id: snapSeq.Add(1), stamp: stamp, born: snapNow(), ready: make(chan struct{})}
			if stamp != "" {
				snaps[wt] = s
			}
			builder = true
		}
		s.refs++
		snapMu.Unlock()

		release := func() {
			snapMu.Lock()
			s.refs--
			if s.refs == 0 {
				s.drop() // last holder: unshare and remove the temp index
			}
			snapMu.Unlock()
		}
		if builder {
			env, tmp, err := snapBuild(ctx, wt)
			snapMu.Lock()
			s.env, s.tmp, s.err = env, tmp, err
			if err != nil {
				s.drop()
			}
			snapMu.Unlock()
			close(s.ready)
			if err != nil {
				release()
				return nil, nil, err
			}
			return s, release, nil
		}
		select {
		case <-s.ready:
		case <-ctx.Done():
			release()
			return nil, nil, ctx.Err()
		}
		if s.err != nil {
			release()
			// The builder's own cancellation must not fail a live caller.
			if (errors.Is(s.err, context.Canceled) || errors.Is(s.err, context.DeadlineExceeded)) && ctx.Err() == nil {
				continue
			}
			return nil, nil, s.err
		}
		return s, release, nil
	}
}

func isClosed(c chan struct{}) bool {
	select {
	case <-c:
		return true
	default:
		return false
	}
}

// buildSnapshot copies the real index to a temp file and runs `add -A`
// against it: the work snapshotIndex did per call.
func buildSnapshot(ctx context.Context, wt string) ([]string, string, error) {
	return snapshotIndexCtx(ctx, wt)
}

// shared runs fn once per key among concurrent callers; a caller whose
// leader was cancelled while its own ctx is alive runs again.
var (
	sharedMu sync.Mutex
	shared   = map[string]*sharedCall{}
)

type sharedCall struct {
	done chan struct{}
	out  any
	err  error
}

func doShared[T any](ctx context.Context, key string, fn func() (T, error)) (T, error) {
	var zero T
	for {
		sharedMu.Lock()
		if c := shared[key]; c != nil {
			sharedMu.Unlock()
			select {
			case <-c.done:
			case <-ctx.Done():
				return zero, ctx.Err()
			}
			if c.err != nil && (errors.Is(c.err, context.Canceled) || errors.Is(c.err, context.DeadlineExceeded)) && ctx.Err() == nil {
				continue
			}
			if c.err != nil {
				return zero, c.err
			}
			return c.out.(T), nil
		}
		c := &sharedCall{done: make(chan struct{})}
		shared[key] = c
		sharedMu.Unlock()
		v, err := fn()
		c.out, c.err = v, err
		sharedMu.Lock()
		delete(shared, key)
		sharedMu.Unlock()
		close(c.done)
		return v, err
	}
}

// withGitTimeout adds the local request bound and forces the daemon
// (stripped) mode: these read pipelines run `git add -A` over a worktree an
// agent may have armed, so a Human mark on the request context must never
// switch them to the repository's filters. Cancellation is kept.
func withGitTimeout(ctx context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.WithValue(ctx, initiatorKey{}, false), gitRequestTimeout)
}

// ---- cached read pipelines ----

func taskDiffCtx(ctx context.Context, wt, base string) (string, error) {
	s, release, err := acquireSnapshot(ctx, wt)
	if err != nil {
		return "", fmt.Errorf("snapshot worktree index: %w", err)
	}
	defer release()
	key := fmt.Sprintf("diff\x00%d\x00%s", s.id, base)
	return doShared(ctx, key, func() (string, error) {
		d, err := runGitOutputEnvCtx(ctx, wt, s.env, "-c", "core.quotepath=false", "diff", "--no-ext-diff", "--no-textconv", "--no-color", "--cached", base)
		if err != nil {
			return "", fmt.Errorf("diff against base %s: %w", base, err)
		}
		return d, nil
	})
}

func taskFileDiffCtx(ctx context.Context, wt, base, path string) (string, error) {
	s, release, err := acquireSnapshot(ctx, wt)
	if err != nil {
		return "", fmt.Errorf("snapshot worktree index: %w", err)
	}
	defer release()
	key := fmt.Sprintf("filediff\x00%d\x00%s\x00%s", s.id, base, path)
	return doShared(ctx, key, func() (string, error) {
		d, err := runGitOutputEnvCtx(ctx, wt, s.env, "-c", "core.quotepath=false", "diff", "--no-ext-diff", "--no-textconv", "--no-color", "--cached", base, "--", path)
		if err != nil {
			return "", fmt.Errorf("diff %q against base %s: %w", path, base, err)
		}
		return d, nil
	})
}

func taskChangedFilesCtx(ctx context.Context, wt, base string) ([]TaskFile, error) {
	s, release, err := acquireSnapshot(ctx, wt)
	if err != nil {
		return nil, fmt.Errorf("snapshot worktree index: %w", err)
	}
	defer release()
	key := fmt.Sprintf("files\x00%d\x00%s", s.id, base)
	files, err := doShared(ctx, key, func() ([]TaskFile, error) {
		out, err := runGitOutputEnvCtx(ctx, wt, s.env, "diff", "--no-ext-diff", "--no-textconv", "--name-status", "-z", "--cached", base)
		if err != nil {
			return nil, fmt.Errorf("diff names against base %s: %w", base, err)
		}
		staged, err := stagedPathsCtx(ctx, wt)
		if err != nil {
			return nil, err
		}
		return parseNameStatus(out, staged)
	})
	if err != nil {
		return nil, err
	}
	return append(make([]TaskFile, 0, len(files)), files...), nil // callers may not share the backing array
}

func taskDiffStatCtx(ctx context.Context, wt, base string) (int, int, int, error) {
	s, release, err := acquireSnapshot(ctx, wt)
	if err != nil {
		return 0, 0, 0, fmt.Errorf("snapshot worktree index: %w", err)
	}
	defer release()
	out, err := runGitOutputEnvCtx(ctx, wt, s.env, "diff", "--no-ext-diff", "--no-textconv", "--shortstat", "--cached", base)
	if err != nil {
		return 0, 0, 0, fmt.Errorf("diff shortstat against base %s: %w", base, err)
	}
	return parseShortstat(out)
}

// ---- search index TTL cache ----

const searchIndexTTL = 2 * time.Second

type searchEntry struct {
	paths []string
	stamp string
	at    time.Time
}

var (
	searchMu    sync.Mutex
	searchCache = map[string]searchEntry{}
)

func taskSearchIndexCtx(ctx context.Context, wt string) ([]string, error) {
	wt = filepath.Clean(wt)
	stamp := snapStamp(wt)
	if stamp != "" {
		searchMu.Lock()
		e, ok := searchCache[wt]
		searchMu.Unlock()
		if ok && e.stamp == stamp && snapNow().Sub(e.at) < searchIndexTTL {
			return append(make([]string, 0, len(e.paths)), e.paths...), nil
		}
	}
	at := snapNow()
	paths, err := doShared(ctx, "search\x00"+wt, func() ([]string, error) { return taskSearchIndexRun(ctx, wt) })
	if err != nil {
		return nil, err
	}
	if stamp != "" {
		searchMu.Lock()
		if len(searchCache) > 64 {
			searchCache = map[string]searchEntry{}
		}
		searchCache[wt] = searchEntry{paths: paths, stamp: stamp, at: at}
		searchMu.Unlock()
	}
	return append(make([]string, 0, len(paths)), paths...), nil
}
