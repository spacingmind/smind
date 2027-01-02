package main

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/spacingmind/smind/internal/wsapi"
)

// TestMCPCalledMethodsAreRunScopedAllowed keeps wsapi.RunScopedMethods in
// step with the MCP tools: every wsapi method named in a non-test mcp*.go
// source must be allowed for an identified connection, so a future tool
// cannot be silently blocked.
func TestMCPCalledMethodsAreRunScopedAllowed(t *testing.T) {
	files, err := filepath.Glob("mcp*.go")
	if err != nil || len(files) == 0 {
		t.Fatalf("glob: %v (%d files)", err, len(files))
	}
	re := regexp.MustCompile(`"((?:agentPermission|agentWorkspace|task|run|chat|workspace|provider|model|profile|account|usage|queue|session|handoff|inbox|memory|knowledge|goal)\.[A-Za-z]+)"`)
	seen := 0
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		src, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range re.FindAllStringSubmatch(string(src), -1) {
			seen++
			if !slices.Contains(wsapi.RunScopedMethods, m[1]) {
				t.Errorf("%s calls %q, which is not in wsapi.RunScopedMethods", f, m[1])
			}
		}
	}
	if seen == 0 {
		t.Fatal("scanned no method literals; the regexp is stale")
	}
}
