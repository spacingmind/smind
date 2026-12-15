package wsapi

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/spacingmind/smind/internal/permpolicy"
	"github.com/spacingmind/smind/internal/store"
)

func agentContextHarness(t *testing.T) (*store.Store, map[string]handlerFunc, store.Workspace) {
	t.Helper()
	db, err := store.Open(filepath.Join(t.TempDir(), "smind.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "README.md"), []byte("x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	ws, err := db.CreateWorkspaceWithVcs(dir, "w", "", store.VcsNone)
	if err != nil {
		t.Fatal(err)
	}
	return db, agentContextHandlers(db), ws
}

func callAgentContext(t *testing.T, hs map[string]handlerFunc, method string, rc *requestContext, params map[string]any) (agentContextView, error) {
	t.Helper()
	raw, _ := json.Marshal(params)
	out, err := hs[method](context.Background(), rc, raw)
	if err != nil {
		return agentContextView{}, err
	}
	b, _ := json.Marshal(out)
	var v agentContextView
	if err := json.Unmarshal(b, &v); err != nil {
		t.Fatal(err)
	}
	return v, nil
}

func TestWorkspaceAgentNotes_HumanOnly_Capped(t *testing.T) {
	t.Parallel()
	db, hs, ws := agentContextHarness(t)
	human := &requestContext{local: true}
	agent := &requestContext{local: true, runScoped: true}

	if !slices.Contains(permpolicy.HumanOnlyRPCs, "workspace.agentContext.set") {
		t.Error("workspace.agentContext.set is not on permpolicy.HumanOnlyRPCs")
	}
	for _, m := range []string{"workspace.agentContext.get", "workspace.agentContext.set"} {
		if slices.Contains(RunScopedMethods, m) {
			t.Errorf("%s is run-scoped", m)
		}
		ctx := store.DefaultWorkspaceAgentContext()
		if _, err := callAgentContext(t, hs, m, agent, map[string]any{"workspaceId": ws.ID, "context": ctx}); err == nil {
			t.Errorf("%s: an agent connection was served", m)
		}
	}

	c := store.DefaultWorkspaceAgentContext()
	c.Snapshot = false
	c.Notes = "Never edit generated files."
	v, err := callAgentContext(t, hs, "workspace.agentContext.set", human, map[string]any{"workspaceId": ws.ID, "context": c})
	if err != nil {
		t.Fatal(err)
	}
	if v.Context.Notes != c.Notes || !strings.Contains(v.Preview, "Never edit generated files.") || strings.Contains(v.Preview, "[Workspace snapshot") {
		t.Fatalf("set view = %+v", v)
	}
	if !strings.Contains(v.Snapshot, "README.md") {
		t.Errorf("snapshot preview (built while off) = %q, want the tree", v.Snapshot)
	}

	c.Notes = strings.Repeat("n", store.AgentNotesMaxBytes+1)
	if _, err := callAgentContext(t, hs, "workspace.agentContext.set", human, map[string]any{"workspaceId": ws.ID, "context": c}); err == nil {
		t.Fatal("over-cap notes saved")
	}
	if got, _ := db.GetWorkspaceAgentContext(ws.ID); got.Notes != "Never edit generated files." {
		t.Fatalf("refused save changed the notes: %q", got.Notes)
	}

	// A draft is previewed, not stored.
	draft := store.DefaultWorkspaceAgentContext()
	draft.Snapshot = true
	v, err = callAgentContext(t, hs, "workspace.agentContext.get", human, map[string]any{"workspaceId": ws.ID, "draft": draft})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(v.Preview, "[Workspace snapshot") {
		t.Fatalf("draft preview = %q", v.Preview)
	}
	if got, _ := db.GetWorkspaceAgentContext(ws.ID); got.Snapshot {
		t.Fatal("a preview stored its draft")
	}
	if _, err := callAgentContext(t, hs, "workspace.agentContext.get", human, map[string]any{"workspaceId": ws.ID + 99}); err == nil {
		t.Fatal("unknown workspace served")
	}
}
