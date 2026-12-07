package taskrunner

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/spacingmind/smind/internal/acp"
)

func retryUpdate(t *testing.T, typ string, ms int64) acp.SessionUpdate {
	t.Helper()
	raw, _ := json.Marshal(map[string]any{"sessionUpdate": typ, "_meta": map[string]any{"opencode/retry": map[string]any{
		"attempt": 1, "error": map[string]any{"type": "provider.rate-limit", "retryAfterMs": ms}}}})
	return acp.SessionUpdate{Type: typ, Raw: raw}
}

// A session_info_update whose retry meta is a long provider rate limit stops
// the run; a short one (the agent's own retry will cover it) and any other
// update type does not.
func TestACPRetryStop_Threshold(t *testing.T) {
	t.Parallel()
	if m, ok := acpRetryStop(retryUpdate(t, "session_info_update", 22_670_000)); !ok || m.RetryAfter != 22_670_000*time.Millisecond {
		t.Fatalf("long retry = %+v %v, want a stop of 22670s", m, ok)
	}
	if _, ok := acpRetryStop(retryUpdate(t, "session_info_update", 60_000)); ok {
		t.Fatal("a 1 minute retry stopped the run")
	}
	if _, ok := acpRetryStop(retryUpdate(t, "usage_update", 22_670_000)); ok {
		t.Fatal("a non-session_info_update stopped the run")
	}
}
