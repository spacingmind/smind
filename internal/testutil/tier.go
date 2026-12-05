package testutil

import "testing"

// IntegrationMarker is logged by Integration; tooling that reads
// `go test -json` output (scripts/tierslow) uses it to tell integration tests
// from unit tests.
const IntegrationMarker = "tier: integration"

// Integration marks t as an integration test (#1240): one that starts a
// process (a fake ACP agent, git), a real wsapi or relay server, SQLite on
// disk, or a browser. It skips under `go test -short`, so `-short` is the fast
// unit tier. There are no build tags: integration tests still compile and, by
// default, run.
//
// A unit test must not spawn a process or open a listener;
// TestTierDrift_UnitTestsDoNotSpawnOrListen fails and names this helper.
func Integration(t testing.TB) {
	t.Helper()
	if testing.Short() {
		t.Skip("integration test: skipped under -short")
	}
	t.Log(IntegrationMarker)
}
