package main

import (
	"context"
	"os"
	"os/exec"
	"sync"

	"github.com/spacingmind/smind/internal/scratch"
	"github.com/spacingmind/smind/internal/toolcache"
)

// cacheAPI is what serve needs from the wsapi API for #1452.
type cacheAPI interface {
	AttachCache(roots func() []toolcache.Root)
}

// cacheRootsResolver returns the roots `smind cache usage|trim` measures: the
// Go build cache (the only trimmable one), the module cache, the npm and bun
// caches and the per-task scratch root. A variable set in the daemon's own
// environment wins, as it does for the agents that inherit it; otherwise the
// values come from `go env` and the default home locations, resolved once on
// the first call so the daemon's start does not wait on `go env`.
func cacheRootsResolver(home, scratchRoot string, lookPath func(string) (string, error),
	run func(ctx context.Context, name string, args ...string) ([]byte, error), getenv func(string) string) func() []toolcache.Root {
	var once sync.Once
	var roots []toolcache.Root
	return func() []toolcache.Root {
		once.Do(func() {
			resolved := scratch.ResolveSharedCaches(context.Background(), home, lookPath, run, getenv)
			value := func(name string) string {
				if v := getenv(name); v != "" {
					return v
				}
				return resolved[name]
			}
			roots = []toolcache.Root{
				{Name: toolcache.GoBuild, Path: value(toolcache.GoBuild), Trimmable: true},
				{Name: toolcache.GoMod, Path: value(toolcache.GoMod)},
				{Name: toolcache.Npm, Path: value(toolcache.Npm)},
				{Name: toolcache.Bun, Path: value(toolcache.Bun)},
				{Name: toolcache.Scratch, Path: scratchRoot},
			}
			// GOCACHE=off turns the build cache off: nothing to measure or trim.
			if roots[0].Path == "off" {
				roots[0].Path = ""
			}
		})
		return roots
	}
}

// wireCache attaches the human-only cache RPCs over the daemon's own
// environment; call it before any listener serves, like scratchW.start.
func wireCache(api cacheAPI, scratchRoot string) {
	home, _ := os.UserHomeDir()
	api.AttachCache(cacheRootsResolver(home, scratchRoot, exec.LookPath,
		func(ctx context.Context, name string, args ...string) ([]byte, error) {
			return exec.CommandContext(ctx, name, args...).Output()
		}, os.Getenv))
}
