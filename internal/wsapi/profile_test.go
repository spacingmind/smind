package wsapi

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/spacingmind/smind/internal/store"
)

func TestProfile_ListOrdering(t *testing.T) {
	t.Parallel()
	wm, db := newTestWorkspaceManager(t)
	runner := newTestRunner(wm)
	srv := newTestWSServer(t, wm, runner, db, "tok")
	t.Cleanup(srv.Close)
	ws := dialWS(t, srv, "tok")
	t.Cleanup(func() { _ = ws.Close() })

	sendRequest(t, ws, "a", "profile.create", map[string]any{"name": "first", "provider": "claude-native"})
	firstResp := readEnvelopeFor(t, ws, "a", 5*time.Second)
	sendRequest(t, ws, "b", "profile.create", map[string]any{"name": "second", "provider": "glm"})
	secondResp := readEnvelopeFor(t, ws, "b", 5*time.Second)

	var first, second store.AgentProfile
	mustDecode(t, firstResp.Result, &first)
	mustDecode(t, secondResp.Result, &second)

	sendRequest(t, ws, "list", "profile.list", nil)
	resp := readEnvelopeFor(t, ws, "list", 5*time.Second)
	if resp.Error != nil {
		t.Fatalf("profile.list error = %v", resp.Error.Message)
	}
	var list []store.AgentProfile
	mustDecode(t, resp.Result, &list)
	if len(list) != 2 || list[0].ID != first.ID || list[1].ID != second.ID {
		t.Fatalf("profile.list = %+v, want [%+v %+v]", list, first, second)
	}
}

func TestProfile_UpdateVisibleFromSecondConnection(t *testing.T) {
	t.Parallel()
	wm, db := newTestWorkspaceManager(t)
	runner := newTestRunner(wm)
	srv := newTestWSServer(t, wm, runner, db, "tok")
	t.Cleanup(srv.Close)
	wsA := dialWS(t, srv, "tok")
	t.Cleanup(func() { _ = wsA.Close() })
	wsB := dialWS(t, srv, "tok")
	t.Cleanup(func() { _ = wsB.Close() })

	sendRequest(t, wsA, "create", "profile.create", map[string]any{"name": "old", "provider": "claude-native"})
	var created store.AgentProfile
	mustDecode(t, readEnvelopeFor(t, wsA, "create", 5*time.Second).Result, &created)

	sendRequest(t, wsA, "update", "profile.update", map[string]any{
		"id": created.ID, "name": "new", "provider": "glm", "permissionMode": "accept_edits", "autoAccept": true,
	})
	if resp := readEnvelopeFor(t, wsA, "update", 5*time.Second); resp.Error != nil {
		t.Fatalf("profile.update error = %v", resp.Error.Message)
	}

	sendRequest(t, wsB, "get", "profile.get", map[string]any{"id": created.ID})
	resp := readEnvelopeFor(t, wsB, "get", 5*time.Second)
	if resp.Error != nil {
		t.Fatalf("profile.get error = %v", resp.Error.Message)
	}
	var got store.AgentProfile
	mustDecode(t, resp.Result, &got)
	if got.Name != "new" || got.Provider != "glm" || got.PermissionMode != "accept_edits" || !got.AutoAccept {
		t.Fatalf("profile.get from second connection = %+v, want updated fields", got)
	}
}

func TestProfile_DeleteThenGetErrors(t *testing.T) {
	t.Parallel()
	wm, db := newTestWorkspaceManager(t)
	runner := newTestRunner(wm)
	srv := newTestWSServer(t, wm, runner, db, "tok")
	t.Cleanup(srv.Close)
	ws := dialWS(t, srv, "tok")
	t.Cleanup(func() { _ = ws.Close() })

	sendRequest(t, ws, "create", "profile.create", map[string]any{"name": "throwaway", "provider": "claude-native"})
	var created store.AgentProfile
	mustDecode(t, readEnvelopeFor(t, ws, "create", 5*time.Second).Result, &created)

	sendRequest(t, ws, "delete", "profile.delete", map[string]any{"id": created.ID})
	if resp := readEnvelopeFor(t, ws, "delete", 5*time.Second); resp.Error != nil {
		t.Fatalf("profile.delete error = %v", resp.Error.Message)
	}

	sendRequest(t, ws, "get", "profile.get", map[string]any{"id": created.ID})
	resp := readEnvelopeFor(t, ws, "get", 5*time.Second)
	if resp.Error == nil {
		t.Fatalf("profile.get after delete error = nil, want a not-found error")
	}
}

func mustDecode(t *testing.T, raw json.RawMessage, v any) {
	t.Helper()
	if err := json.Unmarshal(raw, v); err != nil {
		t.Fatalf("decode result: %v", err)
	}
}

// profile.update with expectedUpdatedAt is conditional (ADR-0058): it succeeds only while the
// profile still has that updatedAt, else code conflict and nothing is written; without it the
// update is what it always was.
func TestProfile_UpdateExpectedUpdatedAt(t *testing.T) {
	t.Parallel()
	wm, db := newTestWorkspaceManager(t)
	srv := newTestWSServer(t, wm, newTestRunner(wm), db, "tok")
	t.Cleanup(srv.Close)
	ws := dialWS(t, srv, "tok")
	t.Cleanup(func() { _ = ws.Close() })
	call := func(id, method string, params map[string]any) envelope {
		sendRequest(t, ws, id, method, params)
		return readEnvelopeFor(t, ws, id, 5*time.Second)
	}
	var created store.AgentProfile
	mustDecode(t, call("c", "profile.create", map[string]any{"name": "seat", "provider": "claude-native", "instructions": "v1"}).Result, &created)

	params := func(instr string, expected time.Time) map[string]any {
		return map[string]any{"id": created.ID, "name": "seat", "provider": "claude-native", "instructions": instr, "expectedUpdatedAt": expected.Format(time.RFC3339Nano)}
	}
	resp := call("ok", "profile.update", params("v2", created.UpdatedAt))
	if resp.Error != nil {
		t.Fatalf("guarded profile.update error = %v", resp.Error.Message)
	}
	resp = call("stale", "profile.update", params("v3", created.UpdatedAt))
	if resp.Error == nil || resp.Error.Code != codeConflict {
		t.Fatalf("stale guarded profile.update = %+v, want code %s", resp.Error, codeConflict)
	}
	var got store.AgentProfile
	mustDecode(t, call("g", "profile.get", map[string]any{"id": created.ID}).Result, &got)
	if got.Instructions != "v2" {
		t.Fatalf("stored instructions = %q: a refused update must write nothing", got.Instructions)
	}
	if resp := call("plain", "profile.update", map[string]any{"id": created.ID, "name": "seat", "provider": "claude-native", "instructions": "v4"}); resp.Error != nil {
		t.Fatalf("unguarded profile.update error = %v", resp.Error.Message)
	}
}
