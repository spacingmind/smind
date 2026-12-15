package knowledge

import (
	"bytes"
	"context"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"

	"github.com/spacingmind/smind/internal/fsutil"
	"github.com/spacingmind/smind/internal/gitsafe"
	"github.com/spacingmind/smind/internal/store"
)

const (
	defaultMaxFileBytes = 512 * 1024 // 512 KiB per file
	defaultMaxFiles     = 5000
)

// scannedFile is one validated, in-workspace text file eligible for indexing.
type scannedFile struct {
	RelPath string
	Source  string // store.KnowledgeSourceDoc or store.KnowledgeSourcePlan
	Title   string
	Content string
}

// defaultIgnoredDirs are skipped when walking a non-git workspace.
var defaultIgnoredDirs = map[string]bool{
	".git":         true,
	".hg":          true,
	".svn":         true,
	"node_modules": true,
	"vendor":       true,
	"dist":         true,
	"build":        true,
	".next":        true,
	".cache":       true,
	"target":       true,
	"__pycache__":  true,
	".venv":        true,
	"venv":         true,
	".smind":       true,
}

// secretExactNames are filenames that must never be indexed.
var secretExactNames = map[string]bool{
	".env":               true,
	".netrc":             true,
	".npmrc":             true,
	".pypirc":            true,
	".htpasswd":          true,
	"id_rsa":             true,
	"id_dsa":             true,
	"id_ecdsa":           true,
	"id_ed25519":         true,
	"relay-keypair.json": true,
	"smind.db":           true,
	"smind.db-wal":       true,
	"smind.db-shm":       true,
	"token":              true,
	"credentials":        true,
	"credentials.json":   true,
	"secrets.yaml":       true,
	"secrets.yml":        true,
	"secrets.json":       true,
}

var secretExtensions = map[string]bool{
	".pem":      true,
	".key":      true,
	".p12":      true,
	".pfx":      true,
	".jks":      true,
	".keystore": true,
	".kdbx":     true,
	".age":      true,
	".gpg":      true,
}

// isSecretPath reports whether relPath looks like a secret or credential file.
func isSecretPath(relPath string) bool {
	slash := filepath.ToSlash(relPath)
	base := strings.ToLower(filepath.Base(slash))
	if secretExactNames[base] {
		return true
	}
	if strings.HasPrefix(base, ".env.") || strings.HasPrefix(base, "id_rsa.") || strings.HasPrefix(base, "id_ed25519.") {
		return true
	}
	if secretExtensions[strings.ToLower(filepath.Ext(base))] {
		return true
	}
	for _, seg := range strings.Split(strings.ToLower(slash), "/") {
		if seg == ".ssh" || seg == ".gnupg" || seg == ".aws" || seg == ".smind" {
			return true
		}
		if strings.Contains(seg, "secret") || strings.Contains(seg, "credential") || strings.Contains(seg, "private_key") {
			return true
		}
	}
	return false
}

// classifyWorkspaceFile returns (sourceKind, ok) if relPath is an indexable
// doc or plan artifact. Returns ("", false) for non-doc/plan files.
func classifyWorkspaceFile(relPath string) (string, bool) {
	if isSecretPath(relPath) {
		return "", false
	}
	slash := filepath.ToSlash(relPath)
	lower := strings.ToLower(slash)
	base := strings.ToLower(filepath.Base(slash))
	ext := strings.ToLower(filepath.Ext(base))

	// Only index human-readable text/doc formats.
	isTextDoc := ext == ".md" || ext == ".markdown" || ext == ".txt" || ext == ".rst" || ext == ".adoc"
	if !isTextDoc && !strings.HasPrefix(base, "readme") {
		return "", false
	}

	// Plan artifacts: under plans/, docs/plans/, .plans/, or *plan*.md.
	if strings.HasPrefix(lower, "plans/") ||
		strings.HasPrefix(lower, "docs/plans/") ||
		strings.HasPrefix(lower, ".plans/") ||
		strings.Contains(lower, "/plans/") ||
		strings.HasSuffix(base, ".plan.md") ||
		base == "plan.md" {
		return store.KnowledgeSourcePlan, true
	}

	// Doc artifacts: docs/, public-docs/, doc/, or top-level markdown/readme docs.
	if strings.HasPrefix(lower, "docs/") ||
		strings.HasPrefix(lower, "public-docs/") ||
		strings.HasPrefix(lower, "doc/") ||
		!strings.Contains(slash, "/") {
		return store.KnowledgeSourceDoc, true
	}

	// Well-known nested docs (README*, AGENTS.md, CLAUDE.md).
	if strings.HasPrefix(base, "readme") || base == "agents.md" || base == "claude.md" {
		return store.KnowledgeSourceDoc, true
	}

	return "", false
}

// scanWorkspaceFiles lists and reads eligible doc/plan files inside root.
// It respects git ignore rules when root is a git repository, never follows
// symlinks or reads outside root, skips secrets and binary files, and caps
// file size and count.
func scanWorkspaceFiles(ctx context.Context, root string, maxFileBytes int) ([]scannedFile, error) {
	if root == "" {
		return nil, nil
	}
	if maxFileBytes <= 0 {
		maxFileBytes = defaultMaxFileBytes
	}

	absRoot, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	realRoot, err := filepath.EvalSymlinks(absRoot)
	if err != nil {
		return nil, err
	}
	info, err := os.Stat(realRoot)
	if err != nil || !info.IsDir() {
		return nil, err
	}

	relPaths, err := listWorkspaceCandidatePaths(ctx, realRoot)
	if err != nil {
		return nil, err
	}
	sort.Strings(relPaths)

	var out []scannedFile
	for _, rel := range relPaths {
		if len(out) >= defaultMaxFiles {
			break
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		rel = filepath.ToSlash(filepath.Clean(rel))
		if rel == "." || rel == "" || strings.HasPrefix(rel, "../") || rel == ".." || filepath.IsAbs(rel) {
			continue
		}
		src, ok := classifyWorkspaceFile(rel)
		if !ok {
			continue
		}

		full := filepath.Join(realRoot, filepath.FromSlash(rel))
		// Refuse symlinks and verify resolved path remains strictly inside realRoot.
		linfo, err := os.Lstat(full)
		if err != nil || linfo.IsDir() || fsutil.IsLink(linfo.Mode()) {
			continue
		}
		if linfo.Size() == 0 || linfo.Size() > int64(maxFileBytes) {
			continue
		}
		resolved, err := filepath.EvalSymlinks(full)
		if err != nil {
			continue
		}
		checkRel, err := filepath.Rel(realRoot, resolved)
		if err != nil || strings.HasPrefix(checkRel, "..") || filepath.IsAbs(checkRel) {
			continue
		}

		data, err := os.ReadFile(resolved)
		if err != nil || len(data) == 0 || len(data) > maxFileBytes {
			continue
		}
		if isBinaryContent(data) {
			continue
		}
		content := string(data)
		out = append(out, scannedFile{
			RelPath: rel,
			Source:  src,
			Title:   extractTitle(content, rel),
			Content: content,
		})
	}
	return out, nil
}

func listWorkspaceCandidatePaths(ctx context.Context, root string) ([]string, error) {
	// If this is a git repository, git ls-files honours .gitignore,
	// .git/info/exclude, and global excludes automatically.
	if _, err := os.Stat(filepath.Join(root, ".git")); err == nil {
		if paths, err := gitListFiles(ctx, root); err == nil {
			return paths, nil
		}
	}
	return walkDirPaths(root)
}

func gitListFiles(ctx context.Context, root string) ([]string, error) {
	args, err := gitsafe.StrippedArgs(ctx, root, "ls-files", "-co", "--exclude-standard", "-z")
	if err != nil {
		return nil, err
	}
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir = root
	cmd.Env = gitsafe.StrippedEnv(os.Environ())
	out, err := cmd.Output()
	if err != nil {
		return nil, err
	}
	trimmed := bytes.TrimSuffix(out, []byte{0})
	if len(trimmed) == 0 {
		return nil, nil
	}
	parts := bytes.Split(trimmed, []byte{0})
	paths := make([]string, 0, len(parts))
	for _, p := range parts {
		if len(p) > 0 {
			paths = append(paths, string(p))
		}
	}
	return paths, nil
}

func walkDirPaths(root string) ([]string, error) {
	var paths []string
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return nil // skip unreadable entries rather than aborting whole workspace
		}
		if len(paths) >= defaultMaxFiles*4 {
			return fs.SkipAll
		}
		rel, err := filepath.Rel(root, path)
		if err != nil || rel == "." {
			return nil
		}
		if fsutil.IsLink(entry.Type()) {
			if entry.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if entry.IsDir() {
			if defaultIgnoredDirs[entry.Name()] || strings.Count(filepath.ToSlash(rel), "/")+1 > 20 {
				return fs.SkipDir
			}
			return nil
		}
		paths = append(paths, filepath.ToSlash(rel))
		return nil
	})
	return paths, err
}

func isBinaryContent(data []byte) bool {
	sample := data
	if len(sample) > 8192 {
		sample = sample[:8192]
	}
	return bytes.IndexByte(sample, 0) >= 0
}
