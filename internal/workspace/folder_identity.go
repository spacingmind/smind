package workspace

import (
	"github.com/spacingmind/smind/internal/realpath"
	"os"
	"path/filepath"
)

// resolveForIdentity resolves symlinks; a path that does not exist is
// resolved through its nearest existing ancestor and the rest rejoined.
func resolveForIdentity(path string) string {
	path = filepath.Clean(path)
	if r, err := realpath.Resolve(path); err == nil {
		return r
	}
	dir, leaf := filepath.Split(path)
	dir = filepath.Clean(dir)
	if dir == path || leaf == "" {
		return path
	}
	return filepath.Join(resolveForIdentity(dir), leaf)
}

// sameFolderOrWithin reports whether child is parent or lies inside it. The
// comparison is by file identity (os.SameFile), so symlink spellings and
// case-insensitive volumes cannot disguise a folder; it falls back to the
// resolved spelling when a stat fails.
func sameFolderOrWithin(parent, child string) bool {
	parent, child = resolveForIdentity(parent), resolveForIdentity(child)
	pInfo, pErr := os.Stat(parent)
	for step := child; ; {
		if step == parent {
			return true
		}
		if pErr == nil {
			if sInfo, err := os.Stat(step); err == nil && os.SameFile(pInfo, sInfo) {
				return true
			}
		}
		next := filepath.Dir(step)
		if next == step {
			return false
		}
		step = next
	}
}
