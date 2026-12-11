package testutil

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/spacingmind/smind/internal/fsutil"
)

// maxRefEntries bounds the recursive walk of a refs/ tree. Beyond it the
// manifest fails closed instead of silently skipping refs.
const maxRefEntries = 2000

// The tracked git metadata set, defined once (see docs/testing.md):
//
//   - standalone .git directory: standaloneGitFiles, hooks/ entries (no
//     recursion into subdirectories) and everything under refs/.
//   - linked worktree: the .git file, linkedGitFiles of its admin dir, plus
//     refs/ and packed-refs of the common dir when that dir lies under the
//     protected root.
//
// Never tracked: index, objects/, logs/, COMMIT_EDITMSG, FETCH_HEAD, ORIG_HEAD
// and *.lock files, which git rewrites on ordinary reads.
var (
	standaloneGitFiles = []string{"HEAD", "config", "packed-refs", "shallow", "description", "info/exclude"}
	linkedGitFiles     = []string{"HEAD", "gitdir", "commondir", "config"}
)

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
		return captureStandaloneGit(m, gitPath, gitRel)
	}
	sig, data, err := fileSigWithHash(gitPath, info)
	if err != nil {
		return err
	}
	m.entries[gitRel] = sig
	if fsutil.IsLink(info.Mode()) {
		if resolved, rerr := filepath.EvalSymlinks(gitPath); rerr == nil {
			if rinfo, serr := os.Stat(resolved); serr == nil && rinfo.IsDir() {
				return captureStandaloneGit(m, resolved, gitRel)
			}
		}
		return nil
	}
	if gitdir := parseGitDir(wtPath, data); gitdir != "" {
		return captureLinkedAdmin(m, gitdir, gitRel, protectedRoot)
	}
	return nil
}

func captureStandaloneGit(m *rootManifest, gitDir, gitRel string) error {
	for _, name := range standaloneGitFiles {
		if err := trackFile(m, filepath.Join(gitDir, name), gitRel+"/"+name); err != nil {
			return err
		}
	}
	if err := trackDirEntries(m, filepath.Join(gitDir, "hooks"), gitRel+"/hooks"); err != nil {
		return err
	}
	return trackRefsTree(m, filepath.Join(gitDir, "refs"), gitRel+"/refs")
}

func captureLinkedAdmin(m *rootManifest, adminDir, gitRel, protectedRoot string) error {
	for _, name := range linkedGitFiles {
		if err := trackFile(m, filepath.Join(adminDir, name), gitRel+"/"+name); err != nil {
			return err
		}
	}
	common := resolveCommonDir(adminDir)
	if common == "" || !underRoot(protectedRoot, common) {
		return nil
	}
	if err := trackFile(m, filepath.Join(common, "packed-refs"), gitRel+"/common/packed-refs"); err != nil {
		return err
	}
	return trackRefsTree(m, filepath.Join(common, "refs"), gitRel+"/common/refs")
}

// resolveCommonDir reads the admin dir's commondir file and returns the
// resolved common git dir, or "" when it is absent or unresolvable.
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

func underRoot(root, path string) bool {
	rel, err := filepath.Rel(root, path)
	if err != nil {
		return false
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// trackFile records one metadata file (or directory) when it exists.
func trackFile(m *rootManifest, path, key string) error {
	info, err := os.Lstat(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	if info.IsDir() {
		m.entries[key] = dirSig(info)
		return nil
	}
	sig, _, err := fileSigWithHash(path, info)
	if err != nil {
		return err
	}
	m.entries[key] = sig
	return nil
}

// trackDirEntries records the direct entries of dir (names and signatures),
// without recursing into subdirectories.
func trackDirEntries(m *rootManifest, dir, key string) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) || isNotDir(err) {
			return nil
		}
		return err
	}
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".lock") {
			continue
		}
		if err := trackFile(m, filepath.Join(dir, e.Name()), key+"/"+e.Name()); err != nil {
			return err
		}
	}
	return nil
}

// trackRefsTree walks a refs/ tree, bounded by maxRefEntries; beyond the cap it
// returns an error so the manifest fails closed.
func trackRefsTree(m *rootManifest, refsDir, key string) error {
	info, err := os.Lstat(refsDir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	if !info.IsDir() {
		return trackFile(m, refsDir, key)
	}
	count := 0
	return filepath.WalkDir(refsDir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			if os.IsNotExist(err) {
				return nil
			}
			return err
		}
		if strings.HasSuffix(d.Name(), ".lock") {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		count++
		if count > maxRefEntries {
			return fmt.Errorf("refs tree %s exceeds %d entries", refsDir, maxRefEntries)
		}
		rel, rerr := filepath.Rel(refsDir, path)
		if rerr != nil {
			return rerr
		}
		k := key
		if rel != "." {
			k = key + "/" + filepath.ToSlash(rel)
		}
		if d.IsDir() {
			fi, ierr := d.Info()
			if ierr != nil {
				if os.IsNotExist(ierr) {
					return nil
				}
				return ierr
			}
			m.entries[k] = dirSig(fi)
			return nil
		}
		return trackFile(m, path, k)
	})
}

func isNotDir(err error) bool {
	return strings.Contains(err.Error(), "not a directory")
}
