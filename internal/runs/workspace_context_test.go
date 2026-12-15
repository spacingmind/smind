package runs

import (
	"context"
	"strings"
	"testing"

	"github.com/spacingmind/smind/internal/store"
	"github.com/spacingmind/smind/internal/taskrunner"
)

func setAgentContext(t *testing.T, e *compactEnv, edit func(*store.WorkspaceAgentContext)) {
	t.Helper()
	c, err := e.st.GetWorkspaceAgentContext(e.task.WorkspaceID)
	if err != nil {
		t.Fatal(err)
	}
	edit(&c)
	if _, err := e.st.SetWorkspaceAgentContext(e.task.WorkspaceID, c); err != nil {
		t.Fatal(err)
	}
}

// #1170: the workspace context rides on the first user run of a new chat
// only, for every provider (drive puts it ahead of the prompt RunPrompt
// gets, whatever the provider).
func TestFirstRunOnly_SnapshotInjected(t *testing.T) {
	t.Parallel()
	e := newCompactEnv(t, 1)
	first := handoffRun(e, newHandoffChat(t, e))

	// The snapshot is on by default (Human decision 2026-12-15).
	seed := e.reg.workspaceContextSeed(context.Background(), first)
	if !strings.HasPrefix(seed, "[Workspace snapshot taken when this chat started]\n") {
		t.Fatalf("first run of a new chat in a default workspace: seed = %q, want the snapshot", seed)
	}
	setAgentContext(t, e, func(c *store.WorkspaceAgentContext) { c.Snapshot = false })
	if seed := e.reg.workspaceContextSeed(context.Background(), first); seed != "" {
		t.Fatalf("snapshot switched off, no notes: seeded %q", seed)
	}
	setAgentContext(t, e, func(c *store.WorkspaceAgentContext) { c.Snapshot = true })

	// The task's existing chat already ran: no snapshot on its next run.
	later := &run{id: "later", taskID: e.task.ID, chatID: e.chat.ID}
	if seed := e.reg.workspaceContextSeed(context.Background(), later); seed != "" {
		t.Fatalf("later run of a chat seeded %q", seed)
	}
	// System runs never carry it.
	sys := &run{id: "sys", taskID: e.task.ID, chatID: first.chatID, purpose: "reflect"}
	if seed := e.reg.workspaceContextSeed(context.Background(), sys); seed != "" {
		t.Fatalf("system run seeded %q", seed)
	}
}

func TestFirstRun_NotesDeliveredAllProviders(t *testing.T) {
	t.Parallel()
	e := newCompactEnv(t, 0)
	setAgentContext(t, e, func(c *store.WorkspaceAgentContext) { c.Snapshot, c.Notes = false, "Run task test before you finish." })
	for _, provider := range []string{"claude-native", "codex-native", "glm", "kimi", "grok"} {
		r := &run{id: "first-" + provider, taskID: e.task.ID, chatID: newHandoffChat(t, e).ID}
		r.provider = taskrunner.Provider(provider)
		seed := e.reg.workspaceContextSeed(context.Background(), r)
		if !strings.Contains(seed, "[Workspace notes from the Human]\nRun task test before you finish.\n[End of workspace notes]\n") {
			t.Errorf("%s: notes missing from the first-run seed: %q", provider, seed)
		}
		if strings.Contains(seed, "[Workspace snapshot") {
			t.Errorf("%s: snapshot is off but the seed has one: %q", provider, seed)
		}
	}
}
