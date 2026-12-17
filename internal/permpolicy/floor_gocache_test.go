package permpolicy

import "testing"

// TestFloor_ToolchainCacheCleanDenied (#1452): emptying a cache every
// worktree shares is the Human's (`smind cache trim`), so the floor denies
// `go clean -cache|-modcache|-fuzzcache` in an agent's shell, also inside a
// wrapper or a chain. Expiring test results stays allowed; `smind cache trim`
// is on the human-only table and `smind cache usage` is not.
func TestFloor_ToolchainCacheCleanDenied(t *testing.T) {
	t.Parallel()
	checkFloorCases(t, []floorCase{
		{"go clean -cache", "no-destructive-outside"},
		{"go clean --cache", "no-destructive-outside"},
		{"go clean -modcache", "no-destructive-outside"},
		{"go clean -fuzzcache", "no-destructive-outside"},
		{"go clean -i -cache ./...", "no-destructive-outside"},
		{"go -C sub clean -cache", "no-destructive-outside"},
		{"go clean -cache=true", "no-destructive-outside"},
		{"go test ./... && go clean -cache", "no-destructive-outside"},
		{"sh -c 'go clean -modcache'", "no-destructive-outside"},
		{"/usr/local/go/bin/go clean -cache", "no-destructive-outside"},
		{"go clean -testcache", ""},
		{"go clean -cache=false", ""},
		{"go clean ./...", ""},
		{"go build -o bin/x ./cmd/x", ""},
		{"go env GOCACHE", ""},
		{"smind cache trim --yes", "no-self-approve"},
		{"smind cache usage", ""},
	})
}
