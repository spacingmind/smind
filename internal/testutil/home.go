package testutil

import (
	"crypto/sha256"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/spacingmind/smind/internal/fsutil"
)

// HomeGuard isolates the process home for a test suite and fails teardown if a
// protected worktree root changed. TestMain cannot use t.TempDir, so the guard
// uses os.MkdirTemp and explicit cleanup.
type HomeGuard struct {
	tempHome      string
	tempSmindHome string
	protected     []protectedRoot
	problems      []string
	orig          map[string]string
	hadOrig       map[string]bool
	closed        bool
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
	Hash    [32]byte
	HasHash bool
}

const maxGitMetaBytes = 64 * 1024

type rootManifest struct {
	exists  bool
	entries map[string]fileSig
	err     string
}

// GuardHome captures real worktree roots before isolating SMIND_HOME, HOME and
// USERPROFILE to temporary directories. It protects both the actual HOME/.smind
// roots and explicit SMIND_HOME roots when they differ. It preserves Go caches
// when HOME changes. Close compares protected manifests and returns a non-zero
// exit code on drift or snapshot errors.
func GuardHome() *HomeGuard {
	realHome, _ := os.UserHomeDir()
	realSmind := os.Getenv("SMIND_HOME")
	roots, problems := realProtectedRoots(realHome, realSmind)
	return newHomeGuard(roots, problems)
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
	return newHomeGuard(clean, nil)
}

func realProtectedRoots(realHome, explicitSmind string) ([]string, []string) {
	seen := map[string]bool{}
	var roots []string
	var problems []string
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
	addSmind := func(smindHome string) {
		if strings.TrimSpace(smindHome) == "" {
			return
		}
		smindHome = filepath.Clean(smindHome)
		add(filepath.Join(smindHome, "worktrees"))
		cfgPath := filepath.Join(smindHome, "config.yaml")
		r, err := configuredRootFromFile(cfgPath, realHome)
		if err != nil {
			problems = append(problems, fmt.Sprintf("read worktrees.root from %s: %v", cfgPath, err))
			return
		}
		if r != "" {
			add(r)
		}
	}

	actualSmind := ""
	if strings.TrimSpace(realHome) != "" {
		actualSmind = filepath.Join(realHome, ".smind")
		addSmind(actualSmind)
	}
	if strings.TrimSpace(explicitSmind) != "" {
		explicit := filepath.Clean(explicitSmind)
		if actualSmind == "" || explicit != filepath.Clean(actualSmind) {
			addSmind(explicit)
		}
	}
	return roots, problems
}

func configuredRootFromFile(path, realHome string) (string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return "", nil
		}
		return "", err
	}
	var p struct {
		Worktrees struct {
			Root string `yaml:"root"`
		} `yaml:"worktrees"`
	}
	if err := yaml.Unmarshal(data, &p); err != nil {
		return "", err
	}
	r := strings.TrimSpace(p.Worktrees.Root)
	if r == "" {
		return "", nil
	}
	if r == "~" || strings.HasPrefix(r, "~/") {
		if realHome == "" {
			return "", fmt.Errorf("cannot expand ~ in worktrees.root: no home directory")
		}
		r = filepath.Join(realHome, strings.TrimPrefix(r, "~"))
	}
	if !filepath.IsAbs(r) {
		return "", fmt.Errorf("worktrees.root is not absolute")
	}
	return filepath.Clean(r), nil
}

func newHomeGuard(roots []string, problems []string) *HomeGuard {
	g := &HomeGuard{orig: map[string]string{}, hadOrig: map[string]bool{}, problems: append([]string(nil), problems...)}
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
			g.setenv(key, v)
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
// manifests, and returns exitCode or 1 when drift or snapshot errors are detected.
func (g *HomeGuard) Close(exitCode int) int {
	if g.closed {
		return exitCode
	}
	g.closed = true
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
	problems = append(problems, g.problems...)
	for _, p := range g.protected {
		if p.manifest.err != "" {
			problems = append(problems, fmt.Sprintf("protected worktree root snapshot error: %s: %s", p.path, p.manifest.err))
			continue
		}
		after := captureManifest(p.path)
		if after.err != "" {
			problems = append(problems, fmt.Sprintf("protected worktree root snapshot error: %s: %s", p.path, after.err))
			continue
		}
		if diff := manifestDiff(p.manifest, after); diff != "" {
			// SMIND_UPDATE_DOCS=1 intentionally rewrites public docs; allow that drift.
			if os.Getenv("SMIND_UPDATE_DOCS") != "1" {
				problems = append(problems, fmt.Sprintf("protected worktree root changed: %s\n%s", p.path, diff))
			}
		}
	}
	if len(problems) == 0 {
		return nil
	}
	return fmt.Errorf("testutil home guard: %s", strings.Join(problems, "\n"))
}

func captureManifest(root string) rootManifest {
	root = filepath.Clean(root)
	info, err := os.Lstat(root)
	if err != nil {
		if os.IsNotExist(err) {
			return rootManifest{exists: false, entries: map[string]fileSig{}}
		}
		return rootManifest{err: err.Error()}
	}
	// Resolve a symlinked root so writes to the target are detected.
	walkRoot := root
	if fsutil.IsLink(info.Mode()) {
		resolved, err := filepath.EvalSymlinks(root)
		if err != nil {
			return rootManifest{err: fmt.Sprintf("resolve symlink root: %v", err)}
		}
		walkRoot = resolved
		info, err = os.Stat(walkRoot)
		if err != nil {
			if os.IsNotExist(err) {
				return rootManifest{exists: false, entries: map[string]fileSig{}}
			}
			return rootManifest{err: err.Error()}
		}
	}
	m := rootManifest{exists: true, entries: map[string]fileSig{}}
	if !info.IsDir() {
		m.entries["."] = sigFromInfo(info)
		return m
	}

	resolvedWalkRoot := walkRoot
	if r, err := filepath.EvalSymlinks(walkRoot); err == nil {
		resolvedWalkRoot = r
	}
	ownTmp := currentWorktreeTmpDir()

	// Inspect top-level entries and worktree slots without walking working-tree
	// files (node_modules, build output, concurrent edits in other worktrees,
	// or the current worktree's gitignored tmp/). Under smind's layout,
	// worktrees live at <root>/<workspace-id>/<slug>, and synthetic roots may
	// also place a worktree directly at <root>/<slug>.
	entries1, err := os.ReadDir(walkRoot)
	if err != nil {
		return rootManifest{err: err.Error()}
	}
	for _, e1 := range entries1 {
		name1 := e1.Name()
		path1 := filepath.Join(walkRoot, name1)
		if ownTmp != "" && filepath.Join(resolvedWalkRoot, name1) == ownTmp {
			continue
		}
		info1, err := os.Lstat(path1)
		if err != nil {
			if os.IsNotExist(err) {
				continue
			}
			return rootManifest{err: err.Error()}
		}
		if !info1.IsDir() {
			m.entries[name1] = sigFromInfo(info1)
			continue
		}
		m.entries[name1] = dirSig(info1)
		hasGit, err := hasGitEntry(path1)
		if err != nil {
			return rootManifest{err: err.Error()}
		}
		if hasGit {
			if err := captureGitMetadata(&m, path1, name1, resolvedWalkRoot); err != nil {
				return rootManifest{err: err.Error()}
			}
			continue
		}
		entries2, err := os.ReadDir(path1)
		if err != nil {
			return rootManifest{err: err.Error()}
		}
		for _, e2 := range entries2 {
			name2 := e2.Name()
			path2 := filepath.Join(path1, name2)
			rel2 := name1 + "/" + name2
			if ownTmp != "" && filepath.Join(resolvedWalkRoot, name1, name2) == ownTmp {
				continue
			}
			info2, err := os.Lstat(path2)
			if err != nil {
				if os.IsNotExist(err) {
					continue
				}
				return rootManifest{err: err.Error()}
			}
			if !info2.IsDir() {
				m.entries[rel2] = sigFromInfo(info2)
				continue
			}
			m.entries[rel2] = dirSig(info2)
			if err := captureGitMetadata(&m, path2, rel2, resolvedWalkRoot); err != nil {
				return rootManifest{err: err.Error()}
			}
		}
	}
	return m
}

func currentWorktreeTmpDir() string {
	wd, err := os.Getwd()
	if err != nil || strings.TrimSpace(wd) == "" {
		return ""
	}
	if resolved, err := filepath.EvalSymlinks(wd); err == nil {
		wd = resolved
	}
	wd = filepath.Clean(wd)
	dir := wd
	for {
		if _, err := os.Lstat(filepath.Join(dir, ".git")); err == nil {
			return filepath.Join(dir, "tmp")
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return filepath.Join(wd, "tmp")
		}
		dir = parent
	}
}

func hasGitEntry(dir string) (bool, error) {
	_, err := os.Lstat(filepath.Join(dir, ".git"))
	if err == nil {
		return true, nil
	}
	if os.IsNotExist(err) {
		return false, nil
	}
	return false, err
}

// maxGitTreeEntries bounds one recursive walk of a git directory. Beyond it the
// manifest fails closed instead of silently skipping metadata.
const maxGitTreeEntries = 5000

// captureGitMetadata records the git metadata of one worktree slot. Everything
// under a git directory is tracked except the noise set in gitNoise; the
// working tree itself is never walked.
func captureGitMetadata(m *rootManifest, wtPath, wtRel, protectedRoot string) error {
	gitPath := filepath.Join(wtPath, ".git")
	info, err := os.Lstat(gitPath)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	gitRel := wtRel + "/.git"
	if info.IsDir() {
		m.entries[gitRel] = dirSig(info)
		return walkGitDir(m, gitPath, gitRel)
	}
	sig, data, err := fileSigWithHash(gitPath, info)
	if err != nil {
		return err
	}
	m.entries[gitRel] = sig
	if fsutil.IsLink(info.Mode()) {
		if resolved, rerr := filepath.EvalSymlinks(gitPath); rerr == nil {
			if rinfo, serr := os.Stat(resolved); serr == nil && rinfo.IsDir() {
				return walkGitDir(m, resolved, gitRel)
			}
		}
		return nil
	}
	admin := parseGitDir(wtPath, data)
	if admin == "" {
		return nil
	}
	if err := walkGitDir(m, admin, gitRel); err != nil {
		return err
	}
	common := resolveCommonDir(admin)
	if common == "" || !underRoot(protectedRoot, common) {
		return nil
	}
	return walkGitDir(m, common, gitRel+"/common")
}

// resolveCommonDir reads an admin dir's commondir file; "" when absent.
func resolveCommonDir(adminDir string) string {
	data, err := os.ReadFile(filepath.Join(adminDir, "commondir"))
	if err != nil {
		return ""
	}
	target := strings.TrimSpace(string(data))
	if target == "" {
		return ""
	}
	if !filepath.IsAbs(target) {
		target = filepath.Join(adminDir, target)
	}
	resolved, err := filepath.EvalSymlinks(filepath.Clean(target))
	if err != nil {
		return ""
	}
	return resolved
}

func underRoot(root, p string) bool {
	rel, err := filepath.Rel(root, p)
	if err != nil {
		return false
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// gitNoise reports whether a path (slash-separated, relative to a git dir) is
// state git rewrites on ordinary use: object stores, reflogs, the index,
// lock files and transient state files. Names under refs/ are user data and
// only *.lock is ignored there.
func gitNoise(rel string, isDir bool) bool {
	base := path.Base(rel)
	if strings.HasSuffix(base, ".lock") {
		return true
	}
	if strings.HasPrefix(rel, "refs/") {
		return false
	}
	if isDir {
		if rel == "objects" || rel == "logs" {
			return true
		}
		return (base == "objects" || base == "logs") &&
			(strings.HasPrefix(rel, "modules/") || strings.HasPrefix(rel, "worktrees/"))
	}
	switch {
	case base == "index", base == "FETCH_HEAD", base == "ORIG_HEAD", base == "COMMIT_EDITMSG",
		base == "gc.log", base == "gc.pid", strings.HasPrefix(base, "MERGE_"),
		strings.HasPrefix(base, "fsmonitor--daemon"), rel == "info/refs":
		return true
	}
	return false
}

// walkGitDir records every entry of a git directory except gitNoise, bounded
// by maxGitTreeEntries (beyond it the manifest errors, never skips silently).
func walkGitDir(m *rootManifest, gitDir, keyPrefix string) error {
	count := 0
	return filepath.WalkDir(gitDir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			if os.IsNotExist(err) {
				return nil
			}
			return err
		}
		rel, rerr := filepath.Rel(gitDir, p)
		if rerr != nil {
			return rerr
		}
		if rel == "." {
			return nil
		}
		rel = filepath.ToSlash(rel)
		if gitNoise(rel, d.IsDir()) {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		count++
		if count > maxGitTreeEntries {
			return fmt.Errorf("git dir %s exceeds %d entries", gitDir, maxGitTreeEntries)
		}
		fi, ierr := d.Info()
		if ierr != nil {
			if os.IsNotExist(ierr) {
				return nil
			}
			return ierr
		}
		key := keyPrefix + "/" + rel
		if fi.IsDir() {
			m.entries[key] = dirSig(fi)
			return nil
		}
		sig, _, serr := fileSigWithHash(p, fi)
		if serr != nil {
			if os.IsNotExist(serr) {
				return nil
			}
			return serr
		}
		m.entries[key] = sig
		return nil
	})
}

func parseGitDir(wtPath string, data []byte) string {
	line := strings.TrimSpace(string(data))
	if idx := strings.IndexByte(line, '\n'); idx >= 0 {
		line = strings.TrimSpace(line[:idx])
	}
	if !strings.HasPrefix(line, "gitdir:") {
		return ""
	}
	target := strings.TrimSpace(strings.TrimPrefix(line, "gitdir:"))
	if target == "" {
		return ""
	}
	if !filepath.IsAbs(target) {
		target = filepath.Join(wtPath, target)
	}
	return filepath.Clean(target)
}

func dirSig(info fs.FileInfo) fileSig {
	return fileSig{
		Mode:  info.Mode(),
		IsDir: true,
	}
}

func fileSigWithHash(path string, info fs.FileInfo) (fileSig, []byte, error) {
	sig := sigFromInfo(info)
	sig.ModUnix = 0 // git metadata: mode+size(+content hash), never mtime
	if fsutil.IsLink(info.Mode()) {
		target, err := os.Readlink(path)
		if err != nil {
			return fileSig{}, nil, err
		}
		sig.Hash = sha256.Sum256([]byte(target))
		sig.HasHash = true
		return sig, nil, nil
	}
	if !info.Mode().IsRegular() || info.Size() > maxGitMetaBytes {
		return sig, nil, nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return fileSig{}, nil, err
	}
	sig.Hash = sha256.Sum256(data)
	sig.HasHash = true
	return sig, data, nil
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
