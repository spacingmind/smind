package gitsafe

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// The config-scan cache (#1373). The scan is one git fork per daemon git
// call; its result only changes when a config file changes. The cache keeps
// the RAW scan output (so the parse and the override derivation are exactly
// the uncached code path) per directory, and serves it only while a
// fingerprint of every file that can influence the scan is unchanged.
//
// Fail-closed rules, each one falls back to the real scan:
//   - a relative or empty dir, a dir whose git dir cannot be resolved
//     without running git, or a dir with a .gitmodules (the submodule walk
//     is not fingerprinted) is never cached;
//   - a result is not stored when any fingerprinted file was modified
//     within scanRacyWindow of the scan (a rewrite inside the stat
//     granularity could be invisible, the way git treats a racy index);
//   - an entry older than scanCacheTTL is discarded whatever the stat says;
//   - the process environment the scan runs under is part of the key.
//
// No cached value crosses directories: the key holds the directory, so one
// task's scan is never served to another worktree.

const (
	scanCacheTTL   = 5 * time.Second
	scanRacyWindow = 2 * time.Second
	maxScanEntries = 256
)

// scanBackend is the real scan, a variable so the tests can count calls.
var scanBackend = defaultScan

// scanNow is the cache's clock, a variable for the tests.
var scanNow = time.Now

func init() { scanConfig = cachedScan }

type fileStamp struct {
	exists bool
	size   int64
	mtime  int64
	mode   os.FileMode
}

type scanEntry struct {
	key     string
	paths   []string
	stamps  []fileStamp
	out     []byte
	expires time.Time
}

type scanFlight struct {
	done chan struct{}
	out  []byte
	err  error
}

var scanCache = struct {
	mu      sync.Mutex
	entries map[string]*scanEntry
	flights map[string]*scanFlight
}{entries: map[string]*scanEntry{}, flights: map[string]*scanFlight{}}

// resetScanCache drops every entry (tests).
func resetScanCache() {
	scanCache.mu.Lock()
	scanCache.entries = map[string]*scanEntry{}
	scanCache.mu.Unlock()
}

func stampOf(path string) fileStamp {
	fi, err := os.Stat(path)
	if err != nil {
		return fileStamp{}
	}
	if !fi.Mode().IsRegular() { // /dev/null and friends: no content to watch
		return fileStamp{exists: true, mode: fi.Mode()}
	}
	return fileStamp{exists: true, size: fi.Size(), mtime: fi.ModTime().UnixNano(), mode: fi.Mode()}
}

func stampsOf(paths []string) []fileStamp {
	out := make([]fileStamp, len(paths))
	for i, p := range paths {
		out[i] = stampOf(p)
	}
	return out
}

func sameStamps(a, b []fileStamp) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// cachedScan is the scanConfig seam: a stat-validated cache with one
// in-flight scan per key in front of scanBackend.
func cachedScan(ctx context.Context, dir string) ([]byte, error) {
	paths, ok := scanBasePaths(dir)
	if !ok {
		return scanBackend(ctx, dir)
	}
	key := dir + "\x00" + strings.Join(scanEnv(), "\x00")
	for {
		scanCache.mu.Lock()
		if e := scanCache.entries[key]; e != nil {
			if scanNow().Before(e.expires) && sameStamps(e.stamps, stampsOf(e.paths)) {
				out := e.out
				scanCache.mu.Unlock()
				return out, nil
			}
			delete(scanCache.entries, key)
		}
		if f := scanCache.flights[key]; f != nil {
			scanCache.mu.Unlock()
			select {
			case <-f.done:
			case <-ctx.Done():
				return nil, ctx.Err()
			}
			// A leader that failed on its own cancelled context must not
			// fail a caller whose context is alive: scan again.
			if f.err != nil && (errors.Is(f.err, context.Canceled) || errors.Is(f.err, context.DeadlineExceeded)) && ctx.Err() == nil {
				continue
			}
			return f.out, f.err
		}
		f := &scanFlight{done: make(chan struct{})}
		scanCache.flights[key] = f
		scanCache.mu.Unlock()

		start := scanNow()
		f.out, f.err = scanBackend(ctx, dir)
		if f.err == nil {
			storeScan(key, dir, paths, f.out, start)
		}
		scanCache.mu.Lock()
		delete(scanCache.flights, key)
		scanCache.mu.Unlock()
		close(f.done)
		return f.out, f.err
	}
}

// storeScan caches out unless a fingerprinted file is too fresh to trust.
func storeScan(key, dir string, base []string, out []byte, start time.Time) {
	paths := append([]string(nil), base...)
	if recs, err := parseConfigRecords(out); err == nil {
		seen := map[string]bool{}
		for _, p := range base {
			seen[p] = true
		}
		for _, r := range recs {
			p, ok := strings.CutPrefix(r.origin, "file:")
			if !ok {
				continue
			}
			if !filepath.IsAbs(p) {
				p = filepath.Join(dir, p)
			}
			if !seen[p] {
				seen[p] = true
				paths = append(paths, p)
			}
		}
	} else {
		return
	}
	stamps := stampsOf(paths)
	for _, s := range stamps {
		if s.exists && s.mtime != 0 && start.Sub(time.Unix(0, s.mtime)) < scanRacyWindow {
			return
		}
	}
	scanCache.mu.Lock()
	defer scanCache.mu.Unlock()
	if len(scanCache.entries) >= maxScanEntries {
		scanCache.entries = map[string]*scanEntry{}
	}
	scanCache.entries[key] = &scanEntry{key: key, paths: paths, stamps: stamps, out: out, expires: start.Add(scanCacheTTL)}
}

// scanBasePaths returns the files the scan result can depend on, resolved
// without running git, or false when the directory must not be cached.
func scanBasePaths(dir string) ([]string, bool) {
	if dir == "" || !filepath.IsAbs(dir) {
		return nil, false
	}
	if _, err := os.Stat(filepath.Join(dir, ".gitmodules")); err == nil {
		return nil, false
	}
	gitDir, common, ok := resolveGitDirs(dir)
	if !ok {
		return nil, false
	}
	paths := []string{
		filepath.Join(gitDir, "config"), filepath.Join(gitDir, "config.worktree"), filepath.Join(gitDir, "HEAD"),
		filepath.Join(common, "config"), filepath.Join(common, "config.worktree"), filepath.Join(common, "HEAD"),
		filepath.Join(dir, ".gitmodules"),
		"/etc/gitconfig",
	}
	for _, e := range scanEnv() {
		for _, name := range []string{"GIT_CONFIG_GLOBAL=", "GIT_CONFIG_SYSTEM=", "XDG_CONFIG_HOME=", "HOME="} {
			v, ok := strings.CutPrefix(e, name)
			if !ok || v == "" {
				continue
			}
			switch name {
			case "XDG_CONFIG_HOME=":
				paths = append(paths, filepath.Join(v, "git", "config"))
			case "HOME=":
				paths = append(paths, filepath.Join(v, ".gitconfig"), filepath.Join(v, ".config", "git", "config"))
			default:
				paths = append(paths, v)
			}
		}
	}
	if home, err := os.UserHomeDir(); err == nil {
		paths = append(paths, filepath.Join(home, ".gitconfig"), filepath.Join(home, ".config", "git", "config"))
	}
	return paths, true
}

// resolveGitDirs finds the git dir and the common dir of the worktree at
// dir by reading <dir>/.git, never running git. ok is false for anything
// that is not the plain shapes (a .git directory or a "gitdir:" file).
func resolveGitDirs(dir string) (gitDir, common string, ok bool) {
	dotGit := filepath.Join(dir, ".git")
	fi, err := os.Stat(dotGit)
	if err != nil {
		return "", "", false
	}
	gitDir = dotGit
	if !fi.IsDir() {
		b, err := os.ReadFile(dotGit)
		if err != nil || len(b) > 4096 {
			return "", "", false
		}
		rest, found := strings.CutPrefix(strings.TrimSpace(string(b)), "gitdir:")
		if !found {
			return "", "", false
		}
		gitDir = strings.TrimSpace(rest)
		if !filepath.IsAbs(gitDir) {
			gitDir = filepath.Join(dir, gitDir)
		}
	}
	common = gitDir
	if b, err := os.ReadFile(filepath.Join(gitDir, "commondir")); err == nil {
		c := strings.TrimSpace(string(b))
		if c == "" || len(b) > 4096 {
			return "", "", false
		}
		if !filepath.IsAbs(c) {
			c = filepath.Join(gitDir, c)
		}
		common = filepath.Clean(c)
	}
	return filepath.Clean(gitDir), common, true
}

// GitDir returns the git dir of the worktree at dir (an absolute path)
// without running git; ok is false when it cannot be resolved that way.
func GitDir(dir string) (string, bool) {
	if dir == "" || !filepath.IsAbs(dir) {
		return "", false
	}
	g, _, ok := resolveGitDirs(dir)
	return g, ok
}
