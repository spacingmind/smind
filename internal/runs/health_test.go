package runs

import (
	"testing"

	"github.com/spacingmind/smind/internal/connectivity"
)

func TestRunHealth_ShowsConnectivity(t *testing.T) {
	e := newQueuedTestEnv(t, "")
	tr := connectivity.New()
	tr.MarkDown("api.openai.com", "codex-native", "dial tcp: i/o timeout")
	tr.MarkDegraded("api.z.ai", "glm", "lookup api.z.ai: i/o timeout")
	e.reg.SetConnectivity(tr)

	h := e.reg.RunHealth()
	if len(h.Connectivity) != 2 {
		t.Fatalf("connectivity=%+v, want 2 entries", h.Connectivity)
	}
	byHost := map[string]connectivity.HostState{}
	for _, c := range h.Connectivity {
		byHost[c.Host] = c
	}
	if c := byHost["api.openai.com"]; c.Provider != "codex-native" || c.State != connectivity.StateDown {
		t.Fatalf("api.openai.com = %+v, want codex-native down", c)
	}
	if c := byHost["api.z.ai"]; c.Provider != "glm" || c.State != connectivity.StateDegraded {
		t.Fatalf("api.z.ai = %+v, want glm degraded", c)
	}
}
