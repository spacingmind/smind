package wsapi

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/spacingmind/smind/internal/config"
	"github.com/spacingmind/smind/internal/store"
	"github.com/spacingmind/smind/internal/workspace"
)

func TestAgentToolGates(t *testing.T) {
	t.Setenv("SMIND_HOME", t.TempDir())
	e := newIdentEnv(t, "hang")
	agent := e.identified(t)
	for _, method := range []string{"agentPermission.respond", "agentWorkspace.create", "agentWorkspace.rename", "agentWorkspace.remove"} {
		t.Run(method, func(t *testing.T) {
			wantForbidden(t, callWS(t, agent, method, nil), "disabled")
			wantForbidden(t, callWS(t, e.admin, method, nil), "identified run")
		})
	}
}

func TestAgentPermissionScope(t *testing.T) {
	t.Setenv("SMIND_HOME", t.TempDir())
	if err := config.Set("tools.permissionAnswers", "true"); err != nil {
		t.Fatal(err)
	}
	e := newIdentEnv(t, "hang")
	parent := e.identified(t)
	start := func(task store.Task) string {
		t.Helper()
		if err := os.WriteFile(filepath.Join(*task.WorktreePath, "scenario"), []byte("permission"), 0600); err != nil {
			t.Fatal(err)
		}
		return startRun(t, e.admin, map[string]any{"taskId": task.ID, "provider": "glm", "prompt": "test"}).RunID
	}
	request := func(runID string) string {
		t.Helper()
		for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
			for _, p := range e.api.Runs.PendingPermissions() {
				if p.RunID == runID {
					return p.RequestID
				}
			}
		}
		t.Fatal("missing pending request")
		return ""
	}
	child := childOfSeat(t, e)
	childID := start(child)
	req := request(childID)
	agent := dialWS(t, e.srv, "tok")
	wantOK(t, callWS(t, agent, "session.identify", map[string]any{"runId": childID}), "identify child")
	const method = "agentPermission.respond"
	params := func(id, req, decision string) map[string]any {
		return map[string]any{"runId": id, "requestId": req, "decision": decision}
	}
	chat, err := e.wm.CreateChat(child.ID, "another chat")
	if err != nil {
		t.Fatal(err)
	}
	sameTask := startRun(t, e.admin, map[string]any{"taskId": child.ID, "chatId": chat.ID, "provider": "glm", "prompt": "test"}).RunID
	for name, id := range map[string]string{
		"self":      childID,
		"same task": sameTask,
		"ancestor":  e.runID,
		"sibling":   start(childOfSeat(t, e)),
		"unrelated": start(newTestTask(t, e.wm, "permission")),
	} {
		t.Run(name, func(t *testing.T) {
			wantForbidden(t, callWS(t, agent, method, params(id, req, "allow")), "descendant")
		})
	}
	for name, extra := range map[string]map[string]any{
		"always": {"decision": "always"}, "option": {"optionId": "allow_always"}, "project": {"scope": "project"},
		"grant": {"allowProjectCode": true}, "forged identity": {"callerRunId": childID}, "allow reason": {"reason": "no"},
	} {
		t.Run(name, func(t *testing.T) {
			p := params(childID, req, "allow")
			for k, v := range extra {
				p[k] = v
			}
			if res := callWS(t, parent, method, p); res.Error == nil {
				t.Fatal("unexpected answer")
			}
		})
	}
	for _, m := range []string{"run.respondPermission", "run.answerPermission", "run.answerQuestion"} {
		wantForbidden(t, callWS(t, parent, m, params(childID, req, "allow")), "not available")
	}
	t.Run("workspace ask while pending", func(t *testing.T) {
		task := childOfSeat(t, e)
		if err := os.WriteFile(filepath.Join(*task.WorktreePath, "scenario"), []byte("permission-write"), 0600); err != nil {
			t.Fatal(err)
		}
		id := startRun(t, e.admin, map[string]any{"taskId": task.ID, "provider": "glm", "prompt": "write"}).RunID
		p := params(id, request(id), "allow")
		if err := e.db.SaveWorkspaceScopes(task.WorkspaceID, map[string]string{"write": "ask"}, "local"); err != nil {
			t.Fatal(err)
		}
		if r := callWS(t, parent, method, p); r.Error == nil || !strings.Contains(r.Error.Message, "requires a person") {
			t.Fatalf("expected workspace ask refusal, got %+v", r.Error)
		}
		if err := e.db.SaveWorkspaceScopes(task.WorkspaceID, map[string]string{"write": "allow"}, "local"); err != nil {
			t.Fatal(err)
		}
		wantOK(t, callWS(t, parent, method, p), "answer after scope change")
	})
	grandchild, err := e.wm.CreateTask(child.WorkspaceID, nil, "grandchild", workspace.WithParentTask(child.ID))
	if err != nil {
		t.Fatal(err)
	}
	grandID := start(grandchild)
	wantOK(t, callWS(t, parent, method, params(grandID, request(grandID), "deny")), "deny grandchild")
	wantOK(t, callWS(t, parent, method, params(childID, req, "allow")), "allow child")
	waitRunEnd(t, e.api.Runs, childID)
	events, _, err := e.api.Runs.History(childID)
	if err != nil {
		t.Fatal(err)
	}
	for _, ev := range events {
		if ev.PermissionRequestID == req && ev.PermissionActor == "run:"+e.runID && ev.PermissionOptionID == "allow-1" {
			return
		}
	}
	t.Fatal("missing answer from caller in run history")
}
