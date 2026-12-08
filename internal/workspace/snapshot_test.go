package workspace

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/spacingmind/smind/internal/gitsafe/gitsafetest"
)

// No t.Parallel: the tests own package-level caches and PATH.

func resetSnapshots(t *testing.T) {
	t.Helper()
	snapMu.Lock()
	snaps = map[string]*snapshot{}
	snapMu.Unlock()
	searchMu.Lock()
	searchCache = map[string]searchEntry{}
	searchMu.Unlock()
	t.Cleanup(func() {
		snapMu.Lock()
		for _, s := range snaps {
			s.drop()
		}
		snapMu.Unlock()
	})
}

// gitCounter puts a git shim first on PATH that logs one line per process
// then runs the real git; it returns a func giving the count so far.
func gitCounter(t *testing.T) func() int {
	t.Helper()
	real, err := exec.LookPath("git")
	if err != nil {
		t.Skip("no git")
	}
	bin := t.TempDir()
	log := filepath.Join(bin, "count.log")
	script := "#!/bin/sh\necho \"x $*\" >> '" + log + "'\nexec '" + real + "' \"$@\"\n"
	if err := os.WriteFile(filepath.Join(bin, "git"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	return func() int {
		b, _ := os.ReadFile(log)
		return strings.Count(string(b), "x ")
	}
}

func Test_TaskFileDiff_ConcurrentSamePath_OnePipeline(t *testing.T) {
	r := gitsafetest.NewStrippedRepo(t)
	base := r.Git(t, "rev-parse", "HEAD")
	writeRepoFile(t, r.Dir, "a.txt", "changed\n")
	resetSnapshots(t)

	var builds atomic.Int32
	orig := snapBuild
	snapBuild = func(ctx context.Context, wt string) ([]string, string, error) {
		builds.Add(1)
		time.Sleep(100 * time.Millisecond) // let the others arrive
		return orig(ctx, wt)
	}
	t.Cleanup(func() { snapBuild = orig })

	var wg sync.WaitGroup
	outs := make([]string, 8)
	for i := range outs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			d, err := taskFileDiffCtx(context.Background(), r.Dir, base, "a.txt")
			if err != nil {
				t.Error(err)
			}
			outs[i] = d
		}()
	}
	wg.Wait()
	if got := builds.Load(); got != 1 {
		t.Fatalf("8 concurrent file diffs built %d snapshots, want 1", got)
	}
	if !strings.Contains(outs[0], "+changed") {
		t.Fatalf("diff = %q", outs[0])
	}
	for _, o := range outs {
		if o != outs[0] {
			t.Fatal("callers saw different diffs")
		}
	}
}

// A sequential repeat reuses the cached config scan: it rebuilds the
// snapshot (add + diff) but never rescans config. A cold file diff is 2.
func Test_TaskFileDiff_GitProcessCount(t *testing.T) {
	r := gitsafetest.NewStrippedRepo(t)
	base := r.Git(t, "rev-parse", "HEAD")
	writeRepoFile(t, r.Dir, "a.txt", "changed\n")
	resetSnapshots(t)
	// The config-scan cache refuses files written in the last 2 s (racy
	// rule), so age the fixture's config like a repo that has existed a while.
	old := time.Now().Add(-time.Minute)
	for _, p := range []string{
		filepath.Join(r.Dir, ".git", "config"), filepath.Join(r.Dir, ".git", "HEAD"),
		os.Getenv("GIT_CONFIG_GLOBAL"), os.Getenv("GIT_CONFIG_SYSTEM"),
	} {
		if fi, err := os.Stat(p); err == nil && fi.Mode().IsRegular() {
			if err := os.Chtimes(p, old, old); err != nil {
				t.Fatal(err)
			}
		}
	}
	count := gitCounter(t)

	if _, err := taskFileDiffCtx(context.Background(), r.Dir, base, "a.txt"); err != nil {
		t.Fatal(err)
	}
	cold := count()
	if _, err := taskFileDiffCtx(context.Background(), r.Dir, base, "a.txt"); err != nil {
		t.Fatal(err)
	}
	if _, err := taskFileDiffCtx(context.Background(), r.Dir, base, "b.txt"); err != nil {
		t.Fatal(err)
	}
	warm := count() - cold
	t.Logf("git processes: cold file diff = %d, two warm file diffs = %d", cold, warm)
	if cold > 3 { // one-time config scan + add -A + diff
		t.Fatalf("first file diff ran %d git processes, want <= 3", cold)
	}
	// A rebuilt snapshot (the index changed) with the scan cached: add + diff.
	r.Git(t, "add", "a.txt")
	before := count()
	if _, err := taskFileDiffCtx(context.Background(), r.Dir, base, "a.txt"); err != nil {
		t.Fatal(err)
	}
	if rebuilt := count() - before; rebuilt > 2 {
		t.Fatalf("a file diff over a rebuilt snapshot ran %d git processes, want <= 2 (was ~5 before)", rebuilt)
	}
	if warm > 4 {
		t.Fatalf("two warm file diffs ran %d git processes, want <= 4 (add + diff each)", warm)
	}
}

// Two worktrees never share a snapshot, and each sees only its own change.
func Test_Snapshot_NoCrossTaskLeakage(t *testing.T) {
	a := gitsafetest.NewStrippedRepo(t)
	b := gitsafetest.NewStrippedRepo(t)
	baseA := a.Git(t, "rev-parse", "HEAD")
	baseB := b.Git(t, "rev-parse", "HEAD")
	writeRepoFile(t, a.Dir, "a.txt", "only-in-A\n")
	writeRepoFile(t, b.Dir, "a.txt", "only-in-B\n")
	resetSnapshots(t)

	var wg sync.WaitGroup
	var da, db string
	wg.Add(2)
	go func() { defer wg.Done(); da, _ = taskFileDiffCtx(context.Background(), a.Dir, baseA, "a.txt") }()
	go func() { defer wg.Done(); db, _ = taskFileDiffCtx(context.Background(), b.Dir, baseB, "a.txt") }()
	wg.Wait()
	if !strings.Contains(da, "only-in-A") || strings.Contains(da, "only-in-B") {
		t.Fatalf("A saw %q", da)
	}
	if !strings.Contains(db, "only-in-B") || strings.Contains(db, "only-in-A") {
		t.Fatalf("B saw %q", db)
	}
	snapMu.Lock()
	n := len(snaps)
	snapMu.Unlock()
	if n != 0 {
		t.Fatalf("snapshots left after release = %d, want 0 (no temp index leak)", n)
	}
}

// A change to the index (staging) invalidates the shared snapshot.
func Test_Snapshot_IndexChangeInvalidates(t *testing.T) {
	r := gitsafetest.NewStrippedRepo(t)
	base := r.Git(t, "rev-parse", "HEAD")
	writeRepoFile(t, r.Dir, "a.txt", "one\n")
	resetSnapshots(t)
	var builds atomic.Int32
	orig := snapBuild
	snapBuild = func(ctx context.Context, wt string) ([]string, string, error) {
		builds.Add(1)
		return orig(ctx, wt)
	}
	t.Cleanup(func() { snapBuild = orig })
	// Hold a snapshot so the reads below share it (sharing is in flight only).
	_, hold, err := acquireSnapshot(context.Background(), r.Dir)
	if err != nil {
		t.Fatal(err)
	}
	defer hold()
	_, _ = taskFileDiffCtx(context.Background(), r.Dir, base, "a.txt")
	_, _ = taskFileDiffCtx(context.Background(), r.Dir, base, "a.txt")
	if builds.Load() != 1 {
		t.Fatalf("builds = %d, want 1 before the index changes", builds.Load())
	}
	r.Git(t, "add", "a.txt")
	_, _ = taskFileDiffCtx(context.Background(), r.Dir, base, "a.txt")
	if builds.Load() != 2 {
		t.Fatalf("builds = %d, want 2 after staging", builds.Load())
	}
}

// A cancelled request kills the running git (a hanging fake git).
func Test_TaskFileDiff_CancelKillsGit(t *testing.T) {
	r := gitsafetest.NewStrippedRepo(t)
	base := r.Git(t, "rev-parse", "HEAD")
	resetSnapshots(t)
	bin := t.TempDir()
	started := filepath.Join(bin, "started")
	hang := "#!/bin/sh\necho 1 > '" + started + "'\nexec sleep 60\n"
	if err := os.WriteFile(filepath.Join(bin, "git"), []byte(hang), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { _, err := taskFileDiffCtx(ctx, r.Dir, base, "a.txt"); done <- err }()
	deadline := time.Now().Add(10 * time.Second)
	for {
		if _, err := os.Stat(started); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("fake git never started")
		}
		time.Sleep(10 * time.Millisecond)
	}
	t0 := time.Now()
	cancel()
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("cancelled request returned no error")
		}
	case <-time.After(10 * time.Second):
		t.Fatal("cancel did not stop the hanging git")
	}
	if time.Since(t0) > 5*time.Second {
		t.Fatalf("took %v to stop", time.Since(t0))
	}
}

// A Human mark on the request context must not unstrip the read pipeline.
func Test_ReadPipelines_ForceStrippedMode(t *testing.T) {
	ctx, cancel := withGitTimeout(WithHumanInitiated(context.Background()))
	defer cancel()
	if IsHumanInitiated(ctx) {
		t.Fatal("read pipeline ctx kept the Human mark")
	}
}

func Test_SearchIndex_TTLCache(t *testing.T) {
	r := gitsafetest.NewStrippedRepo(t)
	resetSnapshots(t)
	if _, err := taskSearchIndexCtx(context.Background(), r.Dir); err != nil {
		t.Fatal(err)
	}
	count := gitCounter(t)
	for i := 0; i < 3; i++ {
		if _, err := taskSearchIndexCtx(context.Background(), r.Dir); err != nil {
			t.Fatal(err)
		}
	}
	if n := count(); n != 0 {
		t.Fatalf("3 repeats within the TTL ran %d git processes, want 0", n)
	}
}
