package main

import (
	"context"
	"errors"
	"testing"

	"github.com/spacingmind/smind/internal/toolcache"
)

// TestCacheRoots_EnvWinsAndGoEnvFills: a cache variable in the daemon's
// environment wins, `go env` fills the rest once, and only GOCACHE is
// trimmable.
func TestCacheRoots_EnvWinsAndGoEnvFills(t *testing.T) {
	runs := 0
	env := map[string]string{"GOMODCACHE": "/env/mod"}
	roots := cacheRootsResolver("", "/home/u/.smind/scratch",
		func(string) (string, error) { return "/usr/bin/go", nil },
		func(_ context.Context, name string, args ...string) ([]byte, error) {
			runs++
			return []byte("/goenv/mod\n/goenv/build\n"), nil
		},
		func(k string) string { return env[k] })
	for i := 0; i < 2; i++ {
		got := roots()
		want := map[string]string{toolcache.GoBuild: "/goenv/build", toolcache.GoMod: "/env/mod", toolcache.Npm: "", toolcache.Bun: "", toolcache.Scratch: "/home/u/.smind/scratch"}
		if len(got) != len(want) {
			t.Fatalf("roots = %+v", got)
		}
		for _, r := range got {
			if r.Path != want[r.Name] {
				t.Errorf("%s = %q, want %q", r.Name, r.Path, want[r.Name])
			}
			if r.Trimmable != (r.Name == toolcache.GoBuild) {
				t.Errorf("%s trimmable = %v", r.Name, r.Trimmable)
			}
		}
	}
	if runs != 1 {
		t.Fatalf("go env ran %d times, want once", runs)
	}
}

// TestCacheRoots_NoGoAndCacheOff: without a go binary the Go roots are empty
// (reported as missing), and GOCACHE=off leaves nothing to trim.
func TestCacheRoots_NoGoAndCacheOff(t *testing.T) {
	noGo := func(string) (string, error) { return "", errors.New("not found") }
	never := func(context.Context, string, ...string) ([]byte, error) {
		t.Fatal("go env ran without a go binary")
		return nil, nil
	}
	roots := cacheRootsResolver("", "", noGo, never, func(k string) string {
		if k == "GOCACHE" {
			return "off"
		}
		return ""
	})()
	for _, r := range roots {
		if r.Path != "" {
			t.Errorf("%s = %q, want empty", r.Name, r.Path)
		}
	}
}
