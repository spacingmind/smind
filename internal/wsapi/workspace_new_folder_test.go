package wsapi

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/spacingmind/smind/internal/plugins/host"
	"github.com/spacingmind/smind/internal/store"
	"github.com/spacingmind/smind/internal/workspace"
)

func TestWorkspaceCreate_NewFolder_RejectsBothPathAndNewFolder(t *testing.T) {
	t.Setenv("SMIND_HOME", t.TempDir())
	wm, _ := newTestWorkspaceManager(t)
	parent := t.TempDir()
	raw, err := json.Marshal(map[string]any{"path": parent, "newFolder": workspace.NewFolder{Parent: parent, Name: "project"}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := handleWorkspaceCreate(wm)(context.Background(), &requestContext{}, raw); err == nil || err.Error() != "specify either path or newFolder, not both" {
		t.Fatalf("got %v", err)
	}
	if _, err := os.Lstat(filepath.Join(parent, "project")); !os.IsNotExist(err) {
		t.Fatalf("folder created: %v", err)
	}
	// A whitespace-only path does not conflict with the newFolder option.
	raw, _ = json.Marshal(map[string]any{"path": " \t", "newFolder": workspace.NewFolder{Parent: parent, Name: "project"}})
	if _, err := handleWorkspaceCreate(wm)(context.Background(), &requestContext{}, raw); err != nil {
		t.Fatal(err)
	}
	// The existing path-only route still registers an existing plain folder.
	raw, _ = json.Marshal(map[string]any{"path": t.TempDir(), "title": "Existing"})
	result, err := handleWorkspaceCreate(wm)(context.Background(), &requestContext{}, raw)
	if err != nil {
		t.Fatal(err)
	}
	if w := result.(store.Workspace); w.Title != "Existing" || w.Vcs != store.VcsNone {
		t.Fatalf("existing behavior changed: %+v", w)
	}
}

func TestWorkspaceCreate_NewFolder_AuthScope(t *testing.T) {
	t.Setenv("SMIND_HOME", t.TempDir())
	api, _ := newCloseTestAPI(t)
	if api.hs["fs.mkdir"] != nil || api.hs["workspace.initRepo"] != nil {
		t.Fatal("standalone folder RPC registered")
	}
	for _, kind := range []string{"run", "pairing", "pending", "approved", "human"} {
		t.Run(kind, func(t *testing.T) {
			server, client := newPipeTransportPair()
			defer server.Close()
			c := &conn{tr: server, handlers: api.hs, inflight: make(map[string]*inflightRequest), local: true}
			if kind == "run" {
				c.runScoped = true
			} else if kind != "human" {
				c.host = &hostPrincipal{kind: kind}
			}
			parent := t.TempDir()
			target := filepath.Join(parent, "project")
			raw, _ := json.Marshal(map[string]any{"newFolder": workspace.NewFolder{Parent: parent, Name: "project"}})
			done := make(chan struct{})
			go func() {
				defer close(done)
				c.dispatch(context.Background(), envelope{ID: "new", Method: "workspace.create", Params: raw})
			}()
			timer := time.AfterFunc(5*time.Second, func() { _ = server.Close() })
			defer timer.Stop()
			data, err := client.Receive()
			if err != nil {
				t.Fatal(err)
			}
			<-done
			var reply envelope
			if err := json.Unmarshal(data, &reply); err != nil {
				t.Fatal(err)
			}
			if kind == "human" {
				if reply.Error != nil {
					t.Fatalf("human refused: %+v", reply.Error)
				}
				if info, err := os.Stat(target); err != nil || !info.IsDir() {
					t.Fatalf("human folder missing: %v", err)
				}
			} else {
				if reply.Error == nil || reply.Error.Code != codeForbidden {
					t.Fatalf("%s accepted: %s", kind, data)
				}
				if _, err := os.Lstat(target); !os.IsNotExist(err) {
					t.Fatalf("unauthorized folder created: %v", err)
				}
			}
		})
	}
	// Exercise the plugin session's own dispatcher, independent of connection gates.
	parent := t.TempDir()
	raw, _ := json.Marshal(map[string]any{"newFolder": workspace.NewFolder{Parent: parent, Name: "plugin-project"}})
	sess := &pluginSession{caps: map[string]bool{CapTasksRead: true, CapTasksWrite: true, CapEventsObserve: true, CapMcpRead: true, CapProfilesRead: true}}
	_, rpcErr := sess.Request(context.Background(), "workspace.create", raw)
	if rpcErr == nil || rpcErr.Code != host.ErrCodeForbidden || !strings.Contains(rpcErr.Message, "never available") {
		t.Fatalf("plugin accepted: %+v", rpcErr)
	}
	if _, err := os.Lstat(filepath.Join(parent, "plugin-project")); !os.IsNotExist(err) {
		t.Fatalf("plugin created folder: %v", err)
	}
}
