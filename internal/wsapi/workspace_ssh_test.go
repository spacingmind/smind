package wsapi

import (
	"context"
	"encoding/json"
	"path/filepath"
	"testing"

	"github.com/spacingmind/smind/internal/sshtarget/sshfake"
	"github.com/spacingmind/smind/internal/store"
	"github.com/spacingmind/smind/internal/workspace"
)

func sshCall(t *testing.T, hs map[string]handlerFunc, method string, rc *requestContext, params map[string]any) (map[string]any, error) {
	t.Helper()
	raw, _ := json.Marshal(params)
	out, err := hs[method](context.Background(), rc, raw)
	if err != nil {
		return nil, err
	}
	b, _ := json.Marshal(out)
	var v map[string]any
	_ = json.Unmarshal(b, &v)
	return v, nil
}

func TestWorkspaceSSHTarget_RPC(t *testing.T) {
	db, err := store.Open(filepath.Join(t.TempDir(), "smind.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	ws, err := db.CreateWorkspace(store.Workspace{Path: t.TempDir(), Title: "w"})
	if err != nil {
		t.Fatal(err)
	}
	hs := workspaceSSHHandlers(db)
	id := ws.ID
	agent := &requestContext{runScoped: true, local: true, channel: ChannelLoopback, strictLocal: true}
	relay := &requestContext{local: false, channel: ChannelLoopback}

	// set and clear are human-only and direct-local-only; get is open to non-agents.
	for _, m := range []string{"workspace.sshTarget.set", "workspace.sshTarget.clear"} {
		for label, rc := range map[string]*requestContext{"agent": agent, "relay": relay, "nil": nil} {
			if _, err := sshCall(t, hs, m, rc, map[string]any{"workspaceId": id, "target": "a@h:/r"}); err == nil {
				t.Errorf("%s accepted a %s caller", m, label)
			}
		}
	}
	if _, err := sshCall(t, hs, "workspace.sshTarget.get", agent, map[string]any{"workspaceId": id}); err == nil {
		t.Error("get accepted an agent")
	}

	v, err := sshCall(t, hs, "workspace.sshTarget.set", atMachine(), map[string]any{"workspaceId": id, "target": "ssh://alice@gpu.example.com:2222/srv/repo"})
	if err != nil || v["enabled"] != true || v["display"] != "alice@gpu.example.com:/srv/repo" {
		t.Fatalf("set = %v, %v", v, err)
	}
	if v, err = sshCall(t, hs, "workspace.sshTarget.get", relay, map[string]any{"workspaceId": id}); err != nil || v["enabled"] != true {
		t.Fatalf("get over the relay = %v, %v", v, err)
	}
	// Nothing but a host, user, port and paths is ever stored.
	if _, ok := v["target"].(map[string]any)["password"]; ok {
		t.Fatal("target view has a credential field")
	}
	for name, p := range map[string]map[string]any{
		"option injection": {"host": "-oProxyCommand=x", "repoPath": "/r"},
		"relative path":    {"host": "h", "repoPath": "r"},
		"both forms":       {"target": "a@h:/r", "host": "h"},
		"password in url":  {"target": "ssh://u:pw@h/r"},
	} {
		p["workspaceId"] = id
		if _, err := sshCall(t, hs, "workspace.sshTarget.set", atMachine(), p); err == nil {
			t.Errorf("%s accepted", name)
		}
	}
	if v, err = sshCall(t, hs, "workspace.sshTarget.clear", atMachine(), map[string]any{"workspaceId": id}); err != nil || v["enabled"] != false {
		t.Fatalf("clear = %v, %v", v, err)
	}
}

func TestTaskCreate_SSHTarget(t *testing.T) {
	db, err := store.Open(filepath.Join(t.TempDir(), "smind.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	ws, err := db.CreateWorkspace(store.Workspace{Path: t.TempDir(), Title: "w"})
	if err != nil {
		t.Fatal(err)
	}
	wm := workspace.New(db)
	fake := &sshfake.Runner{}
	wm.SetSSHRunner(fake)

	h := handleTaskCreate(wm, db, nil, nil)
	agent := &requestContext{runScoped: true, local: true, channel: ChannelLoopback, strictLocal: true}
	relay := &requestContext{local: false, channel: ChannelLoopback}

	for label, rc := range map[string]*requestContext{"agent": agent, "relay": relay, "nil": nil} {
		raw, _ := json.Marshal(map[string]any{
			"workspaceId": ws.ID,
			"title":       "remote task",
			"sshTarget":   "alice@gpu.example.com:/srv/repo",
		})
		if _, err := h(context.Background(), rc, raw); err == nil {
			t.Errorf("task.create with sshTarget accepted %s caller", label)
		}
	}

	raw, _ := json.Marshal(map[string]any{
		"workspaceId": ws.ID,
		"title":       "remote task",
		"sshTarget":   "alice@gpu.example.com:/srv/repo",
		"sshClaude":   "/opt/claude",
	})
	out, err := h(context.Background(), atMachine(), raw)
	if err != nil {
		t.Fatalf("task.create sshTarget failed for human local caller: %v", err)
	}
	b, _ := json.Marshal(out)
	var created struct {
		ID int64 `json:"id"`
	}
	_ = json.Unmarshal(b, &created)
	tgt, ok, err := wm.TaskSSHTarget(created.ID)
	if err != nil || !ok || tgt.Host != "gpu.example.com" || tgt.Claude != "/opt/claude" {
		t.Fatalf("TaskSSHTarget(%d) = %+v, %v, %v", created.ID, tgt, ok, err)
	}
}
