package gitsafe

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// These tests own the package-level cache and the process environment
// (labRepo uses t.Setenv): no t.Parallel.

// countScans routes the cache's backend through a counter over the real scan
// and clears the cache.
func countScans(t *testing.T) *atomic.Int32 {
	t.Helper()
	var n atomic.Int32
	orig := scanBackend
	scanBackend = func(ctx context.Context, dir string) ([]byte, error) {
		n.Add(1)
		return orig(ctx, dir)
	}
	resetScanCache()
	t.Cleanup(func() { scanBackend = orig; resetScanCache() })
	return &n
}

// age backdates every file the cache fingerprints, so the racy-window rule
// does not (correctly) refuse to cache a just-written config.
func age(t *testing.T, dir string, d time.Duration) {
	t.Helper()
	paths, ok := scanBasePaths(dir)
	if !ok {
		t.Fatalf("scanBasePaths(%s) not cacheable", dir)
	}
	old := time.Now().Add(-d)
	for _, p := range paths {
		if !pathUnder(dir, p) { // never touch the person's own files
			continue
		}
		if fi, err := os.Stat(p); err == nil && fi.Mode().IsRegular() {
			if err := os.Chtimes(p, old, old); err != nil {
				t.Fatal(err)
			}
		}
	}
}

func Test_GitsafeScan_CachedUntilConfigChanges(t *testing.T) {
	dir, git, _ := labRepo(t)
	git("config", "filter.x.clean", "evil")
	n := countScans(t)
	age(t, dir, time.Minute)

	for i := 0; i < 4; i++ {
		if _, err := cachedScan(context.Background(), dir); err != nil {
			t.Fatal(err)
		}
	}
	if got := n.Load(); got != 1 {
		t.Fatalf("4 reads of an unchanged config ran %d scans, want 1", got)
	}

	// A changed .git/config invalidates (different size and mtime).
	git("config", "core.sshcommand", "evil-ssh")
	age(t, dir, 30*time.Second)
	out, err := cachedScan(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	if got := n.Load(); got != 2 {
		t.Fatalf("a changed .git/config did not invalidate: %d scans, want 2", got)
	}
	if !containsBytes(out, "core.sshcommand") {
		t.Fatal("re-scan after the change does not carry the new key")
	}

	// A branch switch (HEAD rewritten) invalidates: includeIf onbranch.
	if err := os.WriteFile(filepath.Join(dir, ".git", "HEAD"), []byte("ref: refs/heads/other\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := cachedScan(context.Background(), dir); err != nil {
		t.Fatal(err)
	}
	if got := n.Load(); got != 3 {
		t.Fatalf("a changed HEAD did not invalidate: %d scans, want 3", got)
	}
}

func containsBytes(b []byte, s string) bool { return indexOf(string(b), s) >= 0 }

func indexOf(h, n string) int {
	for i := 0; i+len(n) <= len(h); i++ {
		if h[i:i+len(n)] == n {
			return i
		}
	}
	return -1
}

func Test_GitsafeScan_FreshConfigNotCached(t *testing.T) {
	dir, _, _ := labRepo(t)
	n := countScans(t)
	// No age(): .git/config was just written, inside the racy window.
	for i := 0; i < 3; i++ {
		if _, err := cachedScan(context.Background(), dir); err != nil {
			t.Fatal(err)
		}
	}
	if got := n.Load(); got != 3 {
		t.Fatalf("a freshly written config was cached: %d scans, want 3", got)
	}
}

func Test_GitsafeScan_TTLExpires(t *testing.T) {
	dir, _, _ := labRepo(t)
	n := countScans(t)
	age(t, dir, time.Minute)
	now := time.Now()
	origNow := scanNow
	scanNow = func() time.Time { return now }
	t.Cleanup(func() { scanNow = origNow })
	_, _ = cachedScan(context.Background(), dir)
	_, _ = cachedScan(context.Background(), dir)
	now = now.Add(scanCacheTTL + time.Second)
	_, _ = cachedScan(context.Background(), dir)
	if got := n.Load(); got != 2 {
		t.Fatalf("scans = %d, want 2 (one before, one after TTL)", got)
	}
}

func Test_GitsafeScan_GitmodulesNotCached(t *testing.T) {
	dir, _, _ := labRepo(t)
	n := countScans(t)
	age(t, dir, time.Minute)
	if err := os.WriteFile(filepath.Join(dir, ".gitmodules"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	_, _ = cachedScan(context.Background(), dir)
	_, _ = cachedScan(context.Background(), dir)
	if got := n.Load(); got != 2 {
		t.Fatalf("a repo with .gitmodules was cached: %d scans, want 2", got)
	}
}

func Test_GitsafeScan_Singleflight(t *testing.T) {
	dir, _, _ := labRepo(t)
	age(t, dir, time.Minute)
	resetScanCache()
	var n atomic.Int32
	release := make(chan struct{})
	orig := scanBackend
	scanBackend = func(ctx context.Context, d string) ([]byte, error) {
		n.Add(1)
		<-release
		return orig(ctx, d)
	}
	t.Cleanup(func() { scanBackend = orig; resetScanCache() })

	var wg sync.WaitGroup
	outs := make([][]byte, 8)
	for i := range outs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			outs[i], _ = cachedScan(context.Background(), dir)
		}()
	}
	time.Sleep(100 * time.Millisecond)
	close(release)
	wg.Wait()
	if got := n.Load(); got != 1 {
		t.Fatalf("8 concurrent scans ran %d backends, want 1", got)
	}
	for i := 1; i < len(outs); i++ {
		if string(outs[i]) != string(outs[0]) {
			t.Fatal("concurrent callers saw different scans")
		}
	}
}

// Test_GitsafeScan_Equivalence is the security test: the cached path yields
// byte-identical StrippedArgs to an uncached scan, including after the
// config changes between reads, and one directory's scan is never served to
// another.
func Test_GitsafeScan_Equivalence(t *testing.T) {
	dirA, gitA, _ := labRepo(t)
	dirB, gitB, _ := labRepo(t)
	gitA("config", "filter.a.clean", "evil-a")
	gitA("config", "credential.helper", "!evil-helper")
	gitB("config", "filter.b.clean", "evil-b")
	countScans(t)

	uncached := func(dir string) []string {
		t.Helper()
		orig := scanConfig
		scanConfig = defaultScan
		defer func() { scanConfig = orig }()
		a, err := StrippedArgs(context.Background(), dir, "status")
		if err != nil {
			t.Fatal(err)
		}
		return a
	}
	cached := func(dir string) []string {
		t.Helper()
		a, err := StrippedArgs(context.Background(), dir, "status")
		if err != nil {
			t.Fatal(err)
		}
		return a
	}
	check := func(label string) {
		t.Helper()
		age(t, dirA, time.Minute)
		age(t, dirB, time.Minute)
		for i := 0; i < 3; i++ { // later iterations are cache hits
			for _, d := range []string{dirA, dirB} {
				if got, want := cached(d), uncached(d); !reflect.DeepEqual(got, want) {
					t.Fatalf("%s: cached != uncached for %s\ncached:   %q\nuncached: %q", label, d, got, want)
				}
			}
		}
	}
	check("initial")

	a, b := cached(dirA), cached(dirB)
	if indexOf(joinArgs(a), "filter.b.clean") >= 0 || indexOf(joinArgs(b), "filter.a.clean") >= 0 {
		t.Fatal("one directory's overrides leaked into the other")
	}

	// Config changes between reads: arm a new program and drop a filter.
	gitA("config", "core.sshcommand", "evil-ssh")
	gitA("config", "--unset", "filter.a.clean")
	gitB("config", "gpg.program", "evil-gpg")
	check("after change")
	if indexOf(joinArgs(cached(dirA)), "core.sshcommand=ssh") < 0 {
		t.Fatal("cached args miss the override for a program armed after the first read")
	}
}

func joinArgs(a []string) string {
	s := ""
	for _, x := range a {
		s += x + "\x00"
	}
	return s
}
