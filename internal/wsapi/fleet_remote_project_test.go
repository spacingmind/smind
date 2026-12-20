package wsapi

import (
	"testing"

	"github.com/spacingmind/smind/internal/fleet/wire"
)

// TestRemoteWriteProject (#1142): a person's client adds a project on a peer
// by root and folder name; nothing is mirrored here, and an agent run is
// refused before anything reaches the peer.
func TestRemoteWriteProject(t *testing.T) {
	e := newWriteEnv(t)
	e.caller.results[wire.MethodWorkspaceCreate] = `{"workspaceId":12,"path":"/srv/code/widget","title":"widget","vcs":"git"}`
	params := map[string]any{"host": "peer", "op": "project", "root": "/srv/code", "name": "widget", "git": true}

	if _, err := e.call(t, writeRunRC(), "remote.write", params); err == nil {
		t.Fatal("an agent run added a project on a peer")
	}
	if n := e.caller.calls(); n != 0 {
		t.Fatalf("peer called %d times for a refused agent", n)
	}

	raw, err := e.call(t, &requestContext{local: true}, "remote.write", params)
	if err != nil {
		t.Fatal(err)
	}
	res := decodeWrite(t, raw)
	if res.Op != "project" || res.WorkspaceID != 12 || res.Path != "/srv/code/widget" || res.IdempotencyKey == "" {
		t.Fatalf("result = %s", raw)
	}
	sent := e.caller.lastParams(t)
	if sent["root"] != "/srv/code" || sent["name"] != "widget" || sent["git"] != true || sent["idempotencyKey"] != res.IdempotencyKey {
		t.Fatalf("sent = %v", sent)
	}
	if ms := e.mirrors(t); len(ms) != 0 {
		t.Fatalf("mirrors = %+v", ms)
	}
}
