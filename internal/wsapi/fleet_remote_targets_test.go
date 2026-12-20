package wsapi

import (
	"encoding/json"
	"testing"

	"github.com/spacingmind/smind/internal/fleet/client"
	"github.com/spacingmind/smind/internal/fleet/wire"
	"github.com/spacingmind/smind/internal/store"
	"github.com/spacingmind/smind/internal/wsclient"
)

func (e *writeEnv) targets(t *testing.T) []remoteTarget {
	t.Helper()
	raw, err := e.call(t, remoteLocalRC, "remote.targets", struct{}{})
	if err != nil {
		t.Fatal(err)
	}
	var res remoteTargetsResult
	if err := json.Unmarshal(raw, &res); err != nil {
		t.Fatal(err)
	}
	return res.Hosts
}

// localTask makes a local task for a remote create to be filed under.
func (e *writeEnv) localTask(t *testing.T) store.Task {
	t.Helper()
	ws, err := e.store().CreateWorkspace(store.Workspace{Path: t.TempDir(), Title: "w"})
	if err != nil {
		t.Fatal(err)
	}
	task, err := e.store().CreateTask(store.Task{WorkspaceID: ws.ID, Title: "parent"})
	if err != nil {
		t.Fatal(err)
	}
	return task
}

// The host picker of a person's new task (issue #1142): a connected host is
// offered only when its own grant allows create, a refused one names why, and
// a create from the client is filed under the local task it was started from.
func TestTaskCreate_ConnectedHostTarget_RespectsGrant(t *testing.T) {
	e := newWriteEnv(t)
	parent := e.localTask(t)
	p := createParams("k-refused")
	p.ParentTaskID = parent.ID

	// The host's grant is read-only: offered disabled, with the reason.
	e.caller.results[wire.MethodInfo] = `{"hostId":"x","limits":{"ops":["read"]}}`
	ts := e.targets(t)
	if len(ts) != 1 || ts[0].Alias != "peer" || ts[0].HostID != e.peerID || ts[0].Create ||
		ts[0].Code != wire.CodeNotGranted || ts[0].Reason == "" {
		t.Fatalf("read-only grant targets = %+v", ts)
	}
	// A create sent anyway is refused by the host and records nothing here.
	e.caller.err = &wsclient.RPCError{Code: wire.CodeNotGranted, Message: "create is not granted"}
	_, err := e.call(t, remoteLocalRC, "remote.write", p)
	wantRemoteCode(t, err, wire.CodeNotGranted)
	if ms, ws := e.mirrors(t), e.openWatches(t); len(ms) != 0 || len(ws) != 0 {
		t.Fatalf("refused create left mirrors = %+v watches = %+v", ms, ws)
	}

	// The grant allows create: offered, and the task is filed under the parent.
	e.caller.err = nil
	e.caller.results[wire.MethodInfo] = `{"hostId":"x","limits":{"ops":["read","create","send","stop"]}}`
	e.caller.results[wire.MethodTaskCreate] = `{"taskId":12,"runId":"run-c","branch":"smind/peer-work"}`
	ts = e.targets(t)
	if len(ts) != 1 || !ts[0].Create || ts[0].Code != "" || ts[0].Reason != "" {
		t.Fatalf("create grant targets = %+v", ts)
	}
	p.IdempotencyKey = "k-ok"
	raw, err := e.call(t, remoteLocalRC, "remote.write", p)
	if err != nil {
		t.Fatal(err)
	}
	if res := decodeWrite(t, raw); res.GlobalID != "peer:12" || res.WatchID != 0 {
		t.Fatalf("result = %s: want peer:12 and no chat watch for a person's create", raw)
	}
	if ms := e.mirrors(t); len(ms) != 1 || ms[0].RemoteTaskID != "12" || ms[0].LocalTaskID != parent.ID {
		t.Fatalf("mirrors = %+v, want peer:12 under local task %d", ms, parent.ID)
	}

	// The project op (#1142) carries the host's roots; without it there are none.
	if ts[0].ProjectRoots != nil {
		t.Fatalf("roots without the project op: %v", ts[0].ProjectRoots)
	}
	e.caller.results[wire.MethodInfo] = `{"hostId":"x","limits":{"ops":["read","create","project"],"projectRoots":["/srv/code"]}}`
	if ts = e.targets(t); len(ts) != 1 || len(ts[0].ProjectRoots) != 1 || ts[0].ProjectRoots[0] != "/srv/code" {
		t.Fatalf("project grant targets = %+v", ts)
	}

	// A host that is not connected is refused without being asked.
	e.disconnected = true
	calls := e.caller.calls()
	ts = e.targets(t)
	if len(ts) != 1 || ts[0].Create || ts[0].Code != client.CodeHostUnavailable || ts[0].Reason != "Not connected" {
		t.Fatalf("disconnected targets = %+v", ts)
	}
	if e.caller.calls() != calls {
		t.Fatal("a disconnected host was asked for its limits")
	}
}

func TestRemoteWriteParentTaskIDGuards(t *testing.T) {
	e := newWriteEnv(t)
	e.caller.results[wire.MethodTaskCreate] = `{"taskId":4,"runId":"run-a"}`
	parent := e.localTask(t)

	p := createParams("k1")
	p.ParentTaskID = parent.ID + 100
	_, err := e.call(t, remoteLocalRC, "remote.write", p)
	wantRemoteCode(t, err, codeNotFound)

	// A run never picks its parent: its create is filed under its own task.
	p.ParentTaskID = parent.ID
	_, err = e.call(t, writeRunRC(), "remote.write", p)
	wantRemoteCode(t, err, codeInvalid)

	// Only create takes a parent.
	send := RemoteWriteParams{Host: "peer", Op: "send", TaskID: 4, Prompt: "more", ParentTaskID: parent.ID}
	_, err = e.call(t, remoteLocalRC, "remote.write", send)
	wantRemoteCode(t, err, codeInvalid)

	if n := e.caller.calls(); n != 0 {
		t.Fatalf("caller called %d times for refused parents", n)
	}
}

func TestRemoteTargetsListsOnlyApprovedHosts(t *testing.T) {
	e := newWriteEnv(t)
	e.caller.results[wire.MethodInfo] = `{"hostId":"x","limits":{"ops":["read","create"]}}`
	pending := newCallerKey(t)
	if _, err := e.reg.AcceptPairRequest(pending.Public(), "pending", ""); err != nil {
		t.Fatal(err)
	}
	ts := e.targets(t)
	if len(ts) != 1 || ts[0].Alias != "peer" {
		t.Fatalf("targets = %+v, want only the approved peer", ts)
	}

	// Over the relay remote.* is refused, targets included.
	_, err := e.api.hs["remote.targets"](callCtx(), &requestContext{}, json.RawMessage(`{}`))
	wantRemoteCode(t, err, codeForbidden)
}
