package fasttools

import (
	"errors"
	"os"
	"path/filepath"

	"github.com/spacingmind/smind/internal/fsutil"
)

// MaxListEntries caps the entries returned by one List call.
const MaxListEntries = 500

// DirEntry is one entry returned by List.
type DirEntry struct {
	Name  string `json:"name"`
	Path  string `json:"path"`
	IsDir bool   `json:"isDir"`
	Size  int64  `json:"size,omitempty"`
}

// ListResult is the bounded listing of one directory inside the worktree.
type ListResult struct {
	Path      string     `json:"path"`
	Entries   []DirEntry `json:"entries"`
	Skipped   int        `json:"skipped,omitempty"`
	Truncated bool       `json:"truncated,omitempty"`
}

// List returns a bounded listing of dir (default ".") under the worktree root.
// Every path (including symlinks) is checked against the worktree boundary and
// the policy check; entries outside the root or refused by the policy are
// omitted (refused files are counted in Skipped), and .git is skipped.
func (t *Tools) List(dir string) (ListResult, error) {
	real, err := t.resolve(dir)
	if err != nil {
		return ListResult{}, err
	}
	fi, err := os.Stat(real)
	if err != nil {
		return ListResult{}, err
	}
	if !fi.IsDir() {
		return ListResult{}, errors.New("path is not a directory")
	}
	raw, err := os.ReadDir(real)
	if err != nil {
		return ListResult{}, err
	}
	res := ListResult{
		Path:    t.rel(real),
		Entries: make([]DirEntry, 0, min(len(raw), MaxListEntries)),
	}
	for _, d := range raw {
		name := d.Name()
		if name == ".git" {
			continue
		}
		full := filepath.Join(real, name)
		target := full
		isDir := d.IsDir()
		var size int64
		if fsutil.IsLink(d.Type()) {
			resolved, rerr := filepath.EvalSymlinks(full)
			if rerr != nil || !t.within(resolved) {
				res.Skipped++
				continue
			}
			st, serr := os.Stat(resolved)
			if serr != nil {
				res.Skipped++
				continue
			}
			target = resolved
			isDir = st.IsDir()
			if !isDir {
				size = st.Size()
			}
		} else if !isDir {
			if info, ierr := d.Info(); ierr == nil {
				size = info.Size()
			}
		}
		if err := t.allow(target); err != nil {
			res.Skipped++
			continue
		}
		if len(res.Entries) >= MaxListEntries {
			res.Truncated = true
			break
		}
		res.Entries = append(res.Entries, DirEntry{
			Name:  name,
			Path:  t.rel(full),
			IsDir: isDir,
			Size:  size,
		})
	}
	return res, nil
}
