package main

import (
	"context"
	"errors"
	"testing"
)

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
