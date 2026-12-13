package wsapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/spacingmind/smind/internal/relay/devices"
	"github.com/spacingmind/smind/internal/store"
)

func newClientViewTestHost(t *testing.T) (*clientViewHost, *store.Store) {
	t.Helper()
	_, db := newTestWorkspaceManager(t)
	h := newClientViewHost(db)
	tick := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	h.now = func() time.Time { tick = tick.Add(time.Second); return tick }
	return h, db
}

func clientViewCall(t *testing.T, h handlerFunc, rc *requestContext, params any) (map[string]any, error) {
	t.Helper()
	raw, err := json.Marshal(params)
	if err != nil {
		t.Fatal(err)
	}
	res, err := h(context.Background(), rc, raw)
	if err != nil {
		return nil, err
	}
	out, err := json.Marshal(res)
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(out, &m); err != nil {
		t.Fatal(err)
	}
	return m, nil
}

func mustClientView(t *testing.T, h handlerFunc, rc *requestContext, params any) map[string]any {
	t.Helper()
	m, err := clientViewCall(t, h, rc, params)
	if err != nil {
		t.Fatalf("call: %v", err)
	}
	return m
}

func codeOf(err error) string {
	var ce *rpcCodeError
	if errors.As(err, &ce) {
		return ce.code
	}
	return ""
}

// layoutJSON is a task layout as the web client sends it (lib/split-tree.ts TaskLayout).
func layoutJSON(taskID int64, tabs ...string) map[string]any {
	entries := []map[string]any{}
	for _, k := range tabs {
		entries = append(entries, map[string]any{"key": fmt.Sprintf("%d:%s", taskID, k), "kind": "terminal", "taskId": taskID, "title": k})
	}
	return map[string]any{
		"root": map[string]any{"kind": "group", "group": map[string]any{
			"id": "group-1", "direction": "horizontal", "sizes": []float64{0.3, 0.7},
			"children": []any{
				map[string]any{"kind": "pane", "pane": map[string]any{"id": "primary", "tabs": entries, "activeKey": entries[0]["key"]}},
				map[string]any{"kind": "pane", "pane": map[string]any{"id": "pane-1", "tabs": []any{}, "activeKey": nil}},
			},
		}},
		"focusedPaneId": "pane-1",
	}
}

func liveTask(t *testing.T, db *store.Store) (store.Workspace, store.Task) {
	t.Helper()
	ws, err := db.CreateWorkspace(store.Workspace{Path: t.TempDir(), Title: "W"})
	if err != nil {
		t.Fatal(err)
	}
	tk, err := db.CreateTask(store.Task{WorkspaceID: ws.ID, Title: "t", Status: "created"})
	if err != nil {
		t.Fatal(err)
	}
	return ws, tk
}

// TestClientViewState_RoundTrip: what a client sets is what it gets back on
// reconnect, tabs, panes, focused pane and split sizes included; each client
// and each window keeps its own copy.
func TestClientViewState_RoundTrip(t *testing.T) {
	t.Parallel()
	h, db := newClientViewTestHost(t)
	ws, tk := liveTask(t, db)
	local := &requestContext{local: true}
	view := map[string]any{
		"v": 1, "workspaceId": ws.ID, "taskId": tk.ID,
		"tasks": map[string]any{fmt.Sprint(tk.ID): layoutJSON(tk.ID, "terminal", "terminal-2")},
	}
	empty := mustClientView(t, h.get, local, map[string]any{"clientId": "abc", "window": "main"})
	if empty["view"] != nil {
		t.Fatalf("no row yet: got %v", empty)
	}
	mustClientView(t, h.set, local, map[string]any{"clientId": "abc", "window": "main", "view": view})
	got := mustClientView(t, h.get, local, map[string]any{"clientId": "abc", "window": "main"})
	want, _ := json.Marshal(view)
	have, _ := json.Marshal(got["view"])
	if string(have) != string(want) {
		t.Fatalf("round trip:\n got %s\nwant %s", have, want)
	}
	if got["updatedAt"] == nil {
		t.Fatal("updatedAt missing")
	}
	// Another client, and another window of the same client, see nothing of it.
	for _, p := range []map[string]any{{"clientId": "other", "window": "main"}, {"clientId": "abc", "window": "task-1"}} {
		if v := mustClientView(t, h.get, local, p)["view"]; v != nil {
			t.Fatalf("%v read another client's view: %v", p, v)
		}
	}
	// A second set replaces the first (no merge, so no duplicate tabs).
	view2 := map[string]any{"v": 1, "workspaceId": ws.ID, "taskId": tk.ID, "tasks": map[string]any{fmt.Sprint(tk.ID): layoutJSON(tk.ID, "terminal")}}
	mustClientView(t, h.set, local, map[string]any{"clientId": "abc", "window": "main", "view": view2})
	got = mustClientView(t, h.get, local, map[string]any{"clientId": "abc", "window": "main"})
	want, _ = json.Marshal(view2)
	have, _ = json.Marshal(got["view"])
	if string(have) != string(want) {
		t.Fatalf("replace:\n got %s\nwant %s", have, want)
	}
}

// A relay session is keyed by its verified device id: the clientId it sends is ignored,
// so one device can never read or overwrite another's (or a local client's) view.
func TestClientView_DeviceKeyedByConnection(t *testing.T) {
	t.Parallel()
	h, _ := newClientViewTestHost(t)
	view := map[string]any{"v": 1, "workspaceId": nil, "taskId": nil, "tasks": map[string]any{}}
	phone := &requestContext{deviceID: "aaaa2222"}
	laptop := &requestContext{deviceID: "bbbb3333"}
	mustClientView(t, h.set, phone, map[string]any{"clientId": "abc", "view": view})
	if v := mustClientView(t, h.get, laptop, map[string]any{"clientId": "abc"})["view"]; v != nil {
		t.Fatalf("another device read the phone's view: %v", v)
	}
	if v := mustClientView(t, h.get, &requestContext{local: true}, map[string]any{"clientId": "abc"})["view"]; v != nil {
		t.Fatalf("a local client read the phone's view: %v", v)
	}
	if v := mustClientView(t, h.get, phone, map[string]any{"clientId": "zzz"})["view"]; v == nil {
		t.Fatal("the phone lost its own view when it sent another clientId")
	}
}

func TestClientView_RefusedToAgentsAndBadIDs(t *testing.T) {
	t.Parallel()
	h, _ := newClientViewTestHost(t)
	agent := &requestContext{local: true, runScoped: true}
	if _, err := clientViewCall(t, h.get, agent, map[string]any{"clientId": "abc"}); codeOf(err) != codeForbidden {
		t.Fatalf("agent get: %v", err)
	}
	if _, err := clientViewCall(t, h.get, nil, map[string]any{"clientId": "abc"}); codeOf(err) != codeForbidden {
		t.Fatalf("nil rc get: %v", err)
	}
	for _, p := range []map[string]any{{"clientId": ""}, {"clientId": "a/b"}, {"clientId": strings.Repeat("x", 65)}, {"clientId": "ok", "window": "a b"}} {
		if _, err := clientViewCall(t, h.get, &requestContext{local: true}, p); codeOf(err) != codeInvalid {
			t.Fatalf("%v: want invalid_params, got %v", p, err)
		}
	}
}

// Per-client state is bounded: one view by bytes and task count, the table by rows.
func TestClientView_Bounded(t *testing.T) {
	t.Parallel()
	h, db := newClientViewTestHost(t)
	local := &requestContext{local: true}
	big := map[string]any{"v": 1, "tasks": map[string]any{"1": map[string]any{"pad": strings.Repeat("x", maxClientViewBytes)}}}
	if _, err := clientViewCall(t, h.set, local, map[string]any{"clientId": "abc", "view": big}); codeOf(err) != codeInvalid {
		t.Fatalf("oversized view: %v", err)
	}
	many := map[string]any{}
	for i := 1; i <= maxClientViewTasks+1; i++ {
		many[fmt.Sprint(i)] = map[string]any{}
	}
	if _, err := clientViewCall(t, h.set, local, map[string]any{"clientId": "abc", "view": map[string]any{"v": 1, "tasks": many}}); codeOf(err) != codeInvalid {
		t.Fatalf("too many tasks: %v", err)
	}
	for _, bad := range []any{"x", []any{}, map[string]any{"v": 2}, map[string]any{"v": 1, "tasks": map[string]any{"-1": map[string]any{}}}, map[string]any{"v": 1, "tasks": map[string]any{"01": map[string]any{}}}, map[string]any{"v": 1, "tasks": map[string]any{"1": "x"}}} {
		if _, err := clientViewCall(t, h.set, local, map[string]any{"clientId": "abc", "view": bad}); codeOf(err) != codeInvalid {
			t.Fatalf("%v: want invalid_params, got %v", bad, err)
		}
	}
	small := map[string]any{"v": 1, "tasks": map[string]any{}}
	for i := 0; i < maxClientViewRows+5; i++ {
		mustClientView(t, h.set, local, map[string]any{"clientId": fmt.Sprintf("c%d", i), "view": small})
	}
	ids, err := db.ListClientViewIDs()
	if err != nil {
		t.Fatal(err)
	}
	if len(ids) != maxClientViewRows {
		t.Fatalf("rows = %d, want %d", len(ids), maxClientViewRows)
	}
	if v := mustClientView(t, h.get, local, map[string]any{"clientId": "c0"})["view"]; v != nil {
		t.Fatal("the oldest client's row should have been evicted")
	}
	if v := mustClientView(t, h.get, local, map[string]any{"clientId": fmt.Sprintf("c%d", maxClientViewRows+4)})["view"]; v == nil {
		t.Fatal("the newest client's row is gone")
	}
}

// A workspace deleted on the daemon (and an archived task) never comes back in a restored view.
func TestClientView_PrunesDeletedWorkspaceAndArchivedTask(t *testing.T) {
	t.Parallel()
	h, db := newClientViewTestHost(t)
	ws, tk := liveTask(t, db)
	keepWS, keep := liveTask(t, db)
	archived, err := db.CreateTask(store.Task{WorkspaceID: keepWS.ID, Title: "old", Status: "created"})
	if err != nil {
		t.Fatal(err)
	}
	local := &requestContext{local: true}
	view := map[string]any{"v": 1, "workspaceId": ws.ID, "taskId": tk.ID, "tasks": map[string]any{
		fmt.Sprint(tk.ID): layoutJSON(tk.ID, "a"), fmt.Sprint(keep.ID): layoutJSON(keep.ID, "b"), fmt.Sprint(archived.ID): layoutJSON(archived.ID, "c"),
	}}
	mustClientView(t, h.set, local, map[string]any{"clientId": "abc", "view": view})
	if _, err := db.ArchiveTask(archived.ID); err != nil {
		t.Fatal(err)
	}
	if err := db.DeleteWorkspace(ws.ID); err != nil {
		t.Fatal(err)
	}
	got := mustClientView(t, h.get, local, map[string]any{"clientId": "abc"})["view"].(map[string]any)
	if got["workspaceId"] != nil || got["taskId"] != nil {
		t.Fatalf("deleted workspace/task still restored: %v", got)
	}
	tasks := got["tasks"].(map[string]any)
	if len(tasks) != 1 || tasks[fmt.Sprint(keep.ID)] == nil {
		t.Fatalf("tasks = %v, want only %d", tasks, keep.ID)
	}
}

type approvingDeviceAdmin struct {
	*fakeDeviceAdmin
}

func (a approvingDeviceAdmin) DeviceApproved(id string) bool {
	d := a.find(id)
	return d != nil && d.State == devices.StateApproved
}

// Revoking a device clears its views (every window), through the RPC and, for a device
// revoked some other way, on startup and on its next read.
func TestClientView_RevokeClearsDeviceState(t *testing.T) {
	t.Parallel()
	admin := approvingDeviceAdmin{newFakeAdmin()}
	wm, db := newTestWorkspaceManager(t)
	// A row of a device that is not approved (pending) is pruned when the registry is wired.
	if err := db.PutClientViewState(store.ClientViewState{ClientID: "device:aaaa1111/main", State: `{"v":1,"tasks":{}}`}, 0); err != nil {
		t.Fatal(err)
	}
	api, err := New(wm, newTestAccountsRegistry(t), newTestRunner(wm), db, "tok")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(api.Close)
	api.SetRelayDevices(admin)
	if _, ok, _ := db.GetClientViewState("device:aaaa1111/main"); ok {
		t.Fatal("a non-approved device's row survived startup")
	}
	view := map[string]any{"v": 1, "tasks": map[string]any{}}
	tablet := &requestContext{deviceID: "aaaa2222"}
	laptop := &requestContext{deviceID: "bbbb3333"}
	for _, w := range []string{"main", "task-1"} {
		mustClientView(t, api.hs["client.view.set"], tablet, map[string]any{"window": w, "view": view})
	}
	mustClientView(t, api.hs["client.view.set"], laptop, map[string]any{"view": view})
	if _, err := clientViewCall(t, api.hs["relay.device.revoke"], &requestContext{local: true}, map[string]any{"id": "aaaa2222"}); err != nil {
		t.Fatal(err)
	}
	ids, err := db.ListClientViewIDs()
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(ids, ",") != "device:bbbb3333/main" {
		t.Fatalf("rows after revoke = %v, want only the laptop's", ids)
	}
	// Revoked behind the RPC's back: the next read returns nothing and deletes the row.
	admin.find("bbbb3333").State = devices.StateRevoked
	if v := mustClientView(t, api.hs["client.view.get"], laptop, map[string]any{})["view"]; v != nil {
		t.Fatalf("revoked device read its view: %v", v)
	}
	if ids, _ := db.ListClientViewIDs(); len(ids) != 0 {
		t.Fatalf("rows = %v, want none", ids)
	}
}
