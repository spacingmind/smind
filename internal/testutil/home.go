package testutil

import (
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/spacingmind/smind/internal/config"
)

// HomeGuard isolates the process home for a test suite and fails teardown if a
// protected worktree root changed. TestMain cannot use t.TempDir, so the guard
// uses os.MkdirTemp and explicit cleanup.
type HomeGuard struct {
	tempHome      string
	tempSmindHome string
	protected     []protectedRoot
	orig          map[string]string
	hadOrig       map[string]bool
}

type protectedRoot struct {
	path     string
	manifest rootManifest
}

type fileSig struct {
	Mode    fs.FileMode
	Size    int64
	ModUnix int64
	IsDir   bool
}

type rootManifest struct {
	exists  bool
	entries map[string]fileSig
}

// GuardHome captures the real default worktrees root and configured
// worktrees.root before isolating SMIND_HOME, HOME and USERPROFILE to temporary
// directories. It preserves go build caches when HOME changes. Close compares
// the protected manifests and returns a non-zero exit code on drift.
func GuardHome() *HomeGuard {
	realHome, _ := os.UserHomeDir()
	realSmind := os.Getenv("SMIND_HOME")
	if realSmind == "" && realHome != "" {
		realSmind = filepath.Join(realHome, ".smind")
	}
	roots := realProtectedRoots(realHome, realSmind)
	return newHomeGuard(roots)
}

// GuardProtectedRoots isolates the process home and protects the given roots.
// Tests use synthetic roots; production callers use GuardHome.
func GuardProtectedRoots(roots ...string) *HomeGuard {
	clean := make([]string, 0, len(roots))
	seen := map[string]bool{}
	for _, r := range roots {
		if strings.TrimSpace(r) == "" {
			continue
		}
		r = filepath.Clean(r)
		if seen[r] {
			continue
		}
		seen[r] = true
		clean = append(clean, r)
	}
	return newHomeGuard(clean)
}

func realProtectedRoots(realHome, realSmind string) []string {
	seen := map[string]bool{}
	var roots []string
	add := func(p string) {
		if strings.TrimSpace(p) == "" {
			return
		}
		p = filepath.Clean(p)
		if p == "." || p == string(filepath.Separator) {
			return
		}
		if seen[p] {
			return
		}
		seen[p] = true
		roots = append(roots, p)
	}
	if realSmind != "" {
		add(filepath.Join(realSmind, "worktrees"))
		cfgPath := filepath.Join(realSmind, "config.yaml")
		if cfg, err := config.LoadFile(cfgPath); err == nil {
			if r, err := cfg.Worktrees.ResolveRoot(); err == nil {
				add(r)
			}
		} else if r := configuredRootFromFile(cfgPath, realHome); r != "" {
			// Fail closed on unreadable/invalid config: protect the configured
			// root if it can be read without full validation. Never print config
			// contents.
			add(r)
		}
	}
	_ = realHome
	return roots
}

func configuredRootFromFile(path, realHome string) string {
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	var p struct {
		Worktrees struct {
			Root string `yaml:"root"`
		} `yaml:"worktrees"`
	}
	if err := yaml.Unmarshal(data, &p); err != nil {
		return ""
	}
	r := strings.TrimSpace(p.Worktrees.Root)
	if r == "" {
		return ""
	}
	if r == "~" || strings.HasPrefix(r, "~/") {
		if realHome == "" {
			return ""
		}
		r = filepath.Join(realHome, strings.TrimPrefix(r, "~"))
	}
	if !filepath.IsAbs(r) {
		return ""
	}
	return filepath.Clean(r)
}

func newHomeGuard(roots []string) *HomeGuard {
	g := &HomeGuard{orig: map[string]string{}, hadOrig: map[string]bool{}}
	for _, r := range roots {
		g.protected = append(g.protected, protectedRoot{path: r, manifest: captureManifest(r)})
	}
	g.captureGoCaches()
	g.tempHome = mustMkdirTemp("smind-test-home-")
	g.tempSmindHome = filepath.Join(g.tempHome, ".smind")
	if err := os.MkdirAll(g.tempSmindHome, 0o700); err != nil {
		panic(fmt.Errorf("testutil.GuardHome: create temp smind home: %w", err))
	}
	for _, kv := range [][2]string{
		{"HOME", g.tempHome},
		{"USERPROFILE", g.tempHome},
		{"XDG_CONFIG_HOME", filepath.Join(g.tempHome, ".config")},
		{"XDG_DATA_HOME", filepath.Join(g.tempHome, ".local", "share")},
		{"SMIND_HOME", g.tempSmindHome},
	} {
		g.setenv(kv[0], kv[1])
	}
	return g
}

func mustMkdirTemp(pattern string) string {
	dir, err := os.MkdirTemp("", pattern)
	if err != nil {
		panic(fmt.Errorf("testutil.GuardHome: MkdirTemp: %w", err))
	}
	return dir
}

func (g *HomeGuard) captureGoCaches() {
	for _, key := range []string{"GOCACHE", "GOMODCACHE", "GOPATH"} {
		if os.Getenv(key) != "" {
			continue
		}
		out, err := exec.Command("go", "env", key).Output()
		if err != nil {
			continue
		}
		if v := strings.TrimSpace(string(out)); v != "" {
			_ = os.Setenv(key, v)
		}
	}
}

func (g *HomeGuard) setenv(key, value string) {
	if _, ok := g.hadOrig[key]; !ok {
		v, had := os.LookupEnv(key)
		g.orig[key] = v
		g.hadOrig[key] = had
	}
	_ = os.Setenv(key, value)
}

func (g *HomeGuard) restoreEnv() {
	keys := make([]string, 0, len(g.hadOrig))
	for k := range g.hadOrig {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		if g.hadOrig[k] {
			_ = os.Setenv(k, g.orig[k])
		} else {
			_ = os.Unsetenv(k)
		}
	}
}

// TempHome returns the isolated HOME directory.
func (g *HomeGuard) TempHome() string { return g.tempHome }

// TempSmindHome returns the isolated SMIND_HOME directory.
func (g *HomeGuard) TempSmindHome() string { return g.tempSmindHome }

// Close restores the environment, removes the temporary home, compares protected
// manifests, and returns exitCode or 1 when drift is detected.
func (g *HomeGuard) Close(exitCode int) int {
	g.restoreEnv()
	if g.tempHome != "" {
		_ = os.RemoveAll(g.tempHome)
	}
	if err := g.Check(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		if exitCode == 0 {
			exitCode = 1
		}
	}
	return exitCode
}

// Check compares protected worktree roots against the manifests captured before
// isolation. It never prints config contents or file contents.
func (g *HomeGuard) Check() error {
	var problems []string
	for _, p := range g.protected {
		after := captureManifest(p.path)
		if diff := manifestDiff(p.manifest, after); diff != "" {
			problems = append(problems, fmt.Sprintf("protected worktree root changed: %s\n%s", p.path, diff))
		}
	}
	if len(problems) == 0 {
		return nil
	}
	return fmt.Errorf("testutil home guard: %s", strings.Join(problems, "\n"))
}

func captureManifest(root string) rootManifest {
	info, err := os.Lstat(root)
	if err != nil {
		return rootManifest{exists: false, entries: map[string]fileSig{}}
	}
	m := rootManifest{exists: true, entries: map[string]fileSig{}}
	if !info.IsDir() {
		m.entries["."] = sigFromInfo(info)
		return m
	}
	_ = filepath.WalkDir(root, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			rel := safeRel(root, path)
			m.entries[rel] = fileSig{}
			return nil
		}
		rel := safeRel(root, path)
		if rel == "." {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			m.entries[rel] = fileSig{}
			return nil
		}
		m.entries[rel] = sigFromInfo(info)
		return nil
	})
	return m
}

func safeRel(root, path string) string {
	rel, err := filepath.Rel(root, path)
	if err != nil {
		return filepath.ToSlash(path)
	}
	return filepath.ToSlash(rel)
}

func sigFromInfo(info fs.FileInfo) fileSig {
	mod := info.ModTime().UnixNano()
	return fileSig{
		Mode:    info.Mode(),
		Size:    info.Size(),
		ModUnix: mod,
		IsDir:   info.IsDir(),
	}
}

func manifestDiff(before, after rootManifest) string {
	if !before.exists && !after.exists {
		return ""
	}
	if before.exists != after.exists {
		if after.exists {
			return "  + <root> (created)"
		}
		return "  - <root> (deleted)"
	}
	var lines []string
	keys := map[string]bool{}
	for k := range before.entries {
		keys[k] = true
	}
	for k := range after.entries {
		keys[k] = true
	}
	all := make([]string, 0, len(keys))
	for k := range keys {
		all = append(all, k)
	}
	sort.Strings(all)
	for _, k := range all {
		b, bok := before.entries[k]
		a, aok := after.entries[k]
		switch {
		case !bok:
			lines = append(lines, "  + "+k)
		case !aok:
			lines = append(lines, "  - "+k)
		case b != a:
			lines = append(lines, "  ~ "+k)
		}
	}
	if len(lines) > 20 {
		lines = append(lines[:20], fmt.Sprintf("  ... and %d more", len(lines)-20))
	}
	return strings.Join(lines, "\n")
}
