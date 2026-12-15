package wsapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/spacingmind/smind/internal/knowledge"
	"github.com/spacingmind/smind/internal/store"
)

func TestKnowledgeRPC_ScopeFencingAndHumanOnlyRebuild(t *testing.T) {
	dir := t.TempDir()
	db, err := store.Open(filepath.Join(dir, "smind.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })

	ws1Dir := filepath.Join(dir, "ws1")
	ws2Dir := filepath.Join(dir, "ws2")
	if err := os.MkdirAll(filepath.Join(ws1Dir, "docs"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(ws2Dir, "docs"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(ws1Dir, "docs", "guide.md"), []byte("# Guide\n\nAlpha workspace retrieval guide.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(ws2Dir, "docs", "secret_ws.md"), []byte("# Beta\n\nBeta workspace private notes.\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	ws1, err := db.CreateWorkspace(store.Workspace{Path: ws1Dir, Title: "WS1"})
	if err != nil {
		t.Fatal(err)
	}
	ws2, err := db.CreateWorkspace(store.Workspace{Path: ws2Dir, Title: "WS2"})
	if err != nil {
		t.Fatal(err)
	}
	task1, err := db.CreateTask(store.Task{WorkspaceID: ws1.ID, Title: "Task 1"})
	if err != nil {
		t.Fatal(err)
	}

	svc := knowledge.NewService(db, knowledge.Options{})
	hs := knowledgeHandlers(db, svc)
	human := &requestContext{local: true}
	agent := &requestContext{runScoped: true, ident: runIdentity{taskID: task1.ID, runID: "r1"}}

	// Agent cannot rebuild or call status.
	for _, m := range []string{"knowledge.rebuild", "knowledge.status"} {
		_, err := hs[m](context.Background(), agent, json.RawMessage(fmt.Sprintf(`{"workspaceId":%d}`, ws1.ID)))
		var rpcErr *rpcCodeError
		if !errors.As(err, &rpcErr) || rpcErr.code != codeForbidden {
			t.Fatalf("%s as agent: err=%v, want forbidden", m, err)
		}
	}

	// Human rebuilds both workspaces.
	if _, err := hs["knowledge.rebuild"](context.Background(), human, json.RawMessage(fmt.Sprintf(`{"workspaceId":%d}`, ws1.ID))); err != nil {
		t.Fatalf("rebuild ws1: %v", err)
	}
	if _, err := hs["knowledge.rebuild"](context.Background(), human, json.RawMessage(fmt.Sprintf(`{"workspaceId":%d}`, ws2.ID))); err != nil {
		t.Fatalf("rebuild ws2: %v", err)
	}

	// Human checks status.
	stOut, err := hs["knowledge.status"](context.Background(), human, json.RawMessage(fmt.Sprintf(`{"workspaceId":%d}`, ws1.ID)))
	if err != nil {
		t.Fatalf("status ws1: %v", err)
	}
	stMap := stOut.(map[string]any)
	if f := stMap["freshness"].(knowledge.Freshness); f.Status != knowledge.FreshnessFresh || f.DocCount != 1 {
		t.Fatalf("unexpected status freshness: %+v", f)
	}

	// Agent searches its own workspace (workspaceId omitted -> derived from run's task).
	out, err := hs["knowledge.search"](context.Background(), agent, json.RawMessage(`{"query":"Alpha retrieval"}`))
	if err != nil {
		t.Fatalf("agent search: %v", err)
	}
	resp := out.(knowledge.SearchResponse)
	if resp.UntrustedNotice != knowledge.UntrustedNotice {
		t.Fatalf("missing untrustedNotice")
	}
	if len(resp.Untrusted.Results) != 1 || resp.Untrusted.Results[0].Path != "docs/guide.md" {
		t.Fatalf("unexpected agent search results: %+v", resp.Untrusted.Results)
	}

	// Agent cannot search another workspace.
	_, err = hs["knowledge.search"](context.Background(), agent, json.RawMessage(fmt.Sprintf(`{"workspaceId":%d,"query":"Beta"}`, ws2.ID)))
	var rpcErr *rpcCodeError
	if !errors.As(err, &rpcErr) || rpcErr.code != codeForbidden {
		t.Fatalf("cross-workspace agent search: err=%v, want forbidden", err)
	}
}
