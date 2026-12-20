package wsapi

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/spacingmind/smind/internal/store"
)

// TestWorkspaceCreate_LabelsClient (#1142): workspace.create records which
// client added the workspace: a direct connection by the clientId its browser
// sends, a relay device by its verified id (a clientId it sends is ignored),
// and nothing for an agent run or a caller that names no valid client.
func TestWorkspaceCreate_LabelsClient(t *testing.T) {
	t.Setenv("SMIND_HOME", t.TempDir())
	wm, db := newTestWorkspaceManager(t)
	create := func(rc *requestContext, clientID string) store.Workspace {
		t.Helper()
		raw, err := json.Marshal(map[string]any{"path": t.TempDir(), "clientId": clientID})
		if err != nil {
			t.Fatal(err)
		}
		res, err := handleWorkspaceCreate(wm)(context.Background(), rc, raw)
		if err != nil {
			t.Fatal(err)
		}
		w := res.(store.Workspace)
		stored, err := db.GetWorkspace(w.ID)
		if err != nil {
			t.Fatal(err)
		}
		if stored.CreatedByClient != w.CreatedByClient {
			t.Fatalf("stored label %q, returned %q", stored.CreatedByClient, w.CreatedByClient)
		}
		return w
	}
	for _, tc := range []struct {
		name     string
		rc       *requestContext
		clientID string
		want     string
	}{
		{"browser", &requestContext{local: true}, "abc-123", "local:abc-123"},
		{"device ignores clientId", &requestContext{deviceID: "dev42"}, "abc-123", "device:dev42"},
		{"agent run", &requestContext{runScoped: true}, "abc-123", ""},
		{"no clientId", &requestContext{local: true}, "", ""},
		{"bad clientId", &requestContext{local: true}, "has space", ""},
	} {
		if got := create(tc.rc, tc.clientID).CreatedByClient; got != tc.want {
			t.Errorf("%s: createdByClient = %q, want %q", tc.name, got, tc.want)
		}
	}
}

// TestClientWhoami (#1142): a client learns the principal its rows carry, and
// an agent is refused.
func TestClientWhoami(t *testing.T) {
	h, _ := newClientViewTestHost(t)
	hs := clientViewHandlers(h)
	res, err := clientViewCall(t, hs["client.whoami"], &requestContext{local: true}, map[string]any{"clientId": "abc"})
	if err != nil || res["principal"] != "local:abc" {
		t.Fatalf("browser whoami = %v, %v", res, err)
	}
	res, err = clientViewCall(t, hs["client.whoami"], &requestContext{deviceID: "d1"}, map[string]any{"clientId": "abc"})
	if err != nil || res["principal"] != "device:d1" {
		t.Fatalf("device whoami = %v, %v", res, err)
	}
	if _, err := clientViewCall(t, hs["client.whoami"], &requestContext{runScoped: true}, map[string]any{"clientId": "abc"}); err == nil {
		t.Fatal("agent whoami was answered")
	}
}
