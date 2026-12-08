package taskrunner

import "testing"

// TestPruneIdleACPSessions_KeepsLiveBoundsIdle pins #1376.
func TestPruneIdleACPSessions_KeepsLiveBoundsIdle(t *testing.T) {
	t.Parallel()
	m := map[int64]*acpSessionState{}
	for i := int64(1); i <= 10; i++ {
		m[i] = &acpSessionState{sessionID: "s"}
	}
	m[100] = &acpSessionState{sessionID: "live", client: &fakeACPBackendForPrune{}}
	pruneIdleACPSessions(m, 3)
	idle := 0
	for _, s := range m {
		if s.client == nil {
			idle++
		}
	}
	if idle != 3 {
		t.Fatalf("idle entries = %d, want 3", idle)
	}
	if _, ok := m[100]; !ok {
		t.Fatal("live session was pruned")
	}
}

type fakeACPBackendForPrune struct{ acpBackend }
