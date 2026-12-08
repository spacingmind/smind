package runs

import (
	"testing"

	"github.com/spacingmind/smind/internal/connectivity"
)

func TestRunHealth_ShowsConnectivity(t *testing.T) {
	e := newQueuedTestEnv(t, "")
	tr := connectivity.New()
	tr.MarkDown("api.openai.com", "codex-native", "dial tcp: i/o timeout")
	e.reg.SetConnectivity(tr)

	h := e.reg.RunHealth()
	if len(h.Connectivity) != 1 {
		t.Fatalf("connectivity=%+v, want 1 entry", h.Connectivity)
	}
	c := h.Connectivity[0]
	if c.Host != "api.openai.com" || c.Provider != "codex-native" || c.State != connectivity.StateDown {
		t.Fatalf("connectivity=%+v", h.Connectivity)
	}
}
