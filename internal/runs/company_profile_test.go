package runs

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/spacingmind/smind/internal/store"
)

// #1573: a new chat's first run carries the Human's company profile ahead of
// the workspace context; later runs and system runs do not, and an empty
// profile adds nothing.
func TestFirstPrompt_IncludesCompanyProfile(t *testing.T) {
	t.Parallel()
	e := newCompactEnv(t, 0)
	setAgentContext(t, e, func(c *store.WorkspaceAgentContext) { c.Snapshot, c.Notes = false, "Run task test." })

	first := handoffRun(e, newHandoffChat(t, e))
	if seed := e.reg.workspaceContextSeed(context.Background(), first); strings.Contains(seed, "[Company profile") {
		t.Fatalf("no profile saved, but the seed has one: %q", seed)
	}
	if _, _, err := e.st.SetCompanyProfile(store.CompanyProfile{Product: "Invoicing for bakeries", NeverDo: "Promise refunds."}); err != nil {
		t.Fatal(err)
	}
	seed := e.reg.workspaceContextSeed(context.Background(), first)
	want := "[Company profile from the Human]\nProduct:\nInvoicing for bakeries\nNever do:\nPromise refunds.\n[End of company profile]\n"
	if !strings.HasPrefix(seed, want) {
		t.Fatalf("seed = %q, want it to open with the profile %q", seed, want)
	}
	if !strings.Contains(seed, "[Workspace notes from the Human]\nRun task test.\n") {
		t.Fatalf("the workspace notes no longer follow the profile: %q", seed)
	}

	if _, err := e.st.CreateRun(store.Run{ID: "earlier", TaskID: e.task.ID, ChatID: first.chatID, Provider: "glm", Prompt: "hi", Status: "done", StartedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	later := &run{id: "later", taskID: e.task.ID, chatID: first.chatID}
	if s := e.reg.workspaceContextSeed(context.Background(), later); s != "" {
		t.Fatalf("later run of a chat seeded %q", s)
	}
	sys := &run{id: "sys", taskID: e.task.ID, chatID: first.chatID, purpose: "reflect"}
	if s := e.reg.workspaceContextSeed(context.Background(), sys); s != "" {
		t.Fatalf("system run seeded %q", s)
	}
}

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
