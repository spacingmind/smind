// Package toolcache measures the toolchain caches the daemon shares across
// worktrees (GOCACHE, GOMODCACHE and friends) and trims the Go build cache
// down to a size budget (#1452). It never runs on its own: the daemon calls
// it only for the Human's `smind cache usage|trim`.
//
// Ages come from file modification times and are an estimate: Go refreshes an
// entry's mtime when a build reuses it, so "untouched for N days" means "not
// reused for N days". That is also why trimming goes by a size budget and not
// by age: a busy cache has almost nothing untouched for 30 days.
package toolcache

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// Recorded defaults (#1452, the Human chose them on 2026-12-17).
const (
	GB = int64(1) << 30
	// DefaultBudget is what `smind cache trim` trims the Go build cache down to.
	DefaultBudget = 60 * GB
	// WarnBytes is the cache size above which `smind cache usage` warns.
	WarnBytes = 150 * GB
)

// Root names for Measure and the wire.
const (
	GoBuild = "GOCACHE"
	GoMod   = "GOMODCACHE"
	Npm     = "npm_config_cache"
	Bun     = "BUN_INSTALL_CACHE_DIR"
	Scratch = "scratch"
)

// Root is one cache directory. Only the Go build cache is ever Trimmable.
type Root struct {
	Name      string
	Path      string
	Trimmable bool
}

// Count is a size in bytes and files.
type Count struct {
	Bytes int64 `json:"bytes"`
	Files int   `json:"files"`
}

func (c *Count) add(size int64) {
	c.Bytes += size
	c.Files++
}

// Usage is one root's measurement.
type Usage struct {
	Name      string `json:"name"`
	Path      string `json:"path,omitempty"`
	Missing   bool   `json:"missing,omitempty"`
	Trimmable bool   `json:"trimmable,omitempty"`
	Total     Count  `json:"total"`
	// Untouched7/30/90 count the files whose mtime is at least that many days old.
	Untouched7  Count `json:"untouched7"`
	Untouched30 Count `json:"untouched30"`
	Untouched90 Count `json:"untouched90"`
	// Skipped counts entries that could not be read; they never fail the walk.
	Skipped int `json:"skipped,omitempty"`
}

// Measure walks root and counts its regular files. A missing root is reported
// as Missing, not as an error; unreadable entries are counted in Skipped.
func Measure(root Root, now time.Time) Usage {
	u := Usage{Name: root.Name, Path: root.Path, Trimmable: root.Trimmable}
	if root.Path == "" {
		u.Missing = true
		return u
	}
	if info, err := os.Stat(root.Path); err != nil || !info.IsDir() {
		u.Missing = true
		return u
	}
	day := 24 * time.Hour
	_ = filepath.WalkDir(root.Path, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			u.Skipped++
			if d != nil && d.IsDir() && path != root.Path {
				return fs.SkipDir
			}
			return nil
		}
		if !d.Type().IsRegular() {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			u.Skipped++
			return nil
		}
		size := info.Size()
		u.Total.add(size)
		age := now.Sub(info.ModTime())
		if age >= 7*day {
			u.Untouched7.add(size)
		}
		if age >= 30*day {
			u.Untouched30.add(size)
		}
		if age >= 90*day {
			u.Untouched90.add(size)
		}
		return nil
	})
	return u
}

// TrimResult is what a trim did, or would do on a dry run.
type TrimResult struct {
	Budget  int64 `json:"budget"`
	Before  Count `json:"before"`
	After   Count `json:"after"`
	Evict   Count `json:"evict"`
	Applied bool  `json:"applied"`
	// Failed counts entries that could not be removed (they stay counted in After).
	Failed int `json:"failed,omitempty"`
}

// ErrNotGoBuildCache refuses a directory that is not a Go build cache.
var ErrNotGoBuildCache = errors.New("not a Go build cache (no README from the go command)")

// goBuildReadme is the first words of the README the go command writes at
// the top of its build cache.
const goBuildReadme = "This directory holds cached build artifacts from the Go build system."

type entry struct {
	path  string
	size  int64
	mtime time.Time
}

// TrimGoBuild trims the Go build cache at dir to at most budget bytes by
// evicting the entries that were reused longest ago. With apply false it only
// plans (the default for the Human's command). It refuses a dir that is not a
// Go build cache, and any dir that is, holds or sits under one of protect
// (the module cache is never touched). Only the cache's two-hex-digit entry
// directories are considered: the README, trim.txt and testexpire.txt at the
// top stay.
func TrimGoBuild(dir string, budget int64, apply bool, protect []string) (TrimResult, error) {
	res := TrimResult{Budget: budget}
	if budget < 0 {
		return res, fmt.Errorf("budget must not be negative")
	}
	clean, err := cacheDir(dir)
	if err != nil {
		return res, err
	}
	for _, p := range protect {
		if p == "" {
			continue
		}
		pc, err := filepath.Abs(p)
		if err != nil {
			continue
		}
		if within(clean, pc) || within(pc, clean) {
			return res, fmt.Errorf("refusing to trim %s: it overlaps a protected cache", clean)
		}
	}
	readme, err := os.ReadFile(filepath.Join(clean, "README"))
	if err != nil || !strings.HasPrefix(strings.TrimSpace(string(readme)), goBuildReadme) {
		return res, ErrNotGoBuildCache
	}
	var entries []entry
	subs, err := os.ReadDir(clean)
	if err != nil {
		return res, err
	}
	for _, s := range subs {
		if !s.IsDir() || !isHex2(s.Name()) {
			continue
		}
		files, err := os.ReadDir(filepath.Join(clean, s.Name()))
		if err != nil {
			continue
		}
		for _, f := range files {
			if !f.Type().IsRegular() {
				continue
			}
			info, err := f.Info()
			if err != nil {
				continue
			}
			entries = append(entries, entry{path: filepath.Join(clean, s.Name(), f.Name()), size: info.Size(), mtime: info.ModTime()})
		}
	}
	for _, e := range entries {
		res.Before.add(e.size)
	}
	// Oldest reuse first; the path breaks ties so a plan is deterministic.
	sort.Slice(entries, func(i, j int) bool {
		if !entries[i].mtime.Equal(entries[j].mtime) {
			return entries[i].mtime.Before(entries[j].mtime)
		}
		return entries[i].path < entries[j].path
	})
	remaining := res.Before.Bytes
	var evict []entry
	for _, e := range entries {
		if remaining <= budget {
			break
		}
		evict = append(evict, e)
		remaining -= e.size
	}
	for _, e := range evict {
		res.Evict.add(e.size)
	}
	res.After = Count{Bytes: res.Before.Bytes - res.Evict.Bytes, Files: res.Before.Files - res.Evict.Files}
	if !apply {
		return res, nil
	}
	res.Applied = true
	for _, e := range evict {
		if err := os.Remove(e.path); err != nil && !errors.Is(err, fs.ErrNotExist) {
			res.Failed++
			res.After.add(e.size)
		}
	}
	return res, nil
}

// cacheDir cleans dir and refuses the obviously wrong ones (empty, relative
// after cleaning, a filesystem root, the user's home).
func cacheDir(dir string) (string, error) {
	if strings.TrimSpace(dir) == "" {
		return "", errors.New("no Go build cache is configured")
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		return "", err
	}
	if abs == filepath.VolumeName(abs)+string(filepath.Separator) {
		return "", fmt.Errorf("refusing to trim a filesystem root")
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		if h, err := filepath.Abs(home); err == nil && h == abs {
			return "", fmt.Errorf("refusing to trim the home directory")
		}
	}
	return abs, nil
}

// within reports whether path is root or lies under it.
func within(path, root string) bool {
	rel, err := filepath.Rel(root, path)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel)
}

func isHex2(s string) bool {
	if len(s) != 2 {
		return false
	}
	for _, c := range s {
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
			return false
		}
	}
	return true
}
