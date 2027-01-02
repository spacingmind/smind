package runs

import (
	"context"
	"strings"
	"testing"

	"github.com/spacingmind/smind/internal/store"
)

func TestFirstPrompt_ProfileTruncatedAtCap(t *testing.T) {
	t.Parallel()
	e := newCompactEnv(t, 0)
	setAgentContext(t, e, func(c *store.WorkspaceAgentContext) { c.Snapshot = false })
	long := strings.Repeat("Bakeries order on Fridays.\n", 150)
	if _, _, err := e.st.SetCompanyProfile(store.CompanyProfile{Customers: long}); err != nil {
		t.Fatal(err)
	}
	seed := e.reg.workspaceContextSeed(context.Background(), handoffRun(e, newHandoffChat(t, e)))
	if len(seed) > store.CompanyProfilePromptCap {
		t.Fatalf("seed is %d bytes, over the %d byte cap", len(seed), store.CompanyProfilePromptCap)
	}
	if !strings.HasPrefix(seed, "[Company profile from the Human]\nCustomers:\n") || !strings.HasSuffix(seed, "[Profile cut to fit the size cap]\n[End of company profile]\n") {
		t.Fatalf("seed is not a cut profile block: %q", seed)
	}
}
