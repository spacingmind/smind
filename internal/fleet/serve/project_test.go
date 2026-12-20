package serve

import (
	"errors"
	"sync"
	"testing"

	"github.com/spacingmind/smind/internal/fleet/registry"
	"github.com/spacingmind/smind/internal/fleet/wire"
	"github.com/spacingmind/smind/internal/store"
)

// projectAuthorizer answers the project op like registry.Authorize and
// records GrantProject, so the test sees the grant widened only on success.
type projectAuthorizer struct {
	mu      sync.Mutex
	g       registry.Grant
	granted []int64
}

func (a *projectAuthorizer) Authorize(_ string, op string, wsID int64) (registry.Grant, error) {
	if op == registry.OpProject && a.g.Allows(op) {
		return a.g, nil
	}
	return grantAuthorizer{g: a.g}.Authorize("", op, wsID)
}

func (a *projectAuthorizer) GrantProject(_ string, wsID int64) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.granted = append(a.granted, wsID)
	return nil
}

// projectBackend adds CreateProject to fakeBackend against the real store.
type projectBackend struct {
	*fakeBackend
	calls  []string
	refuse error
}

func (b *projectBackend) CreateProject(root, name string, git bool, title string) (store.Workspace, error) {
	b.calls = append(b.calls, root+"/"+name)
	if b.refuse != nil {
		return store.Workspace{}, b.refuse
	}
	return b.st.CreateWorkspace(store.Workspace{Path: root + "/" + name, Title: name, RoutingPolicy: ""})
}

func projectServer(clk *fakeClock, st *store.Store, g registry.Grant, be *projectBackend) (*Server, *projectAuthorizer) {
	auth := &projectAuthorizer{g: g}
	s := New(Options{
		HostID: "A", Authorizer: auth, Audit: &memAudit{}, Reader: &fakeReader{},
		Now: clk.now, Backend: be, Ledger: st, Tasks: storeTasks{st},
	})
	return s, auth
}

func projectGrant(roots ...string) registry.Grant {
	return registry.Grant{
		Ops:            []string{registry.OpRead, registry.OpProject},
		WorkspacesRead: registry.WorkspaceScope{IDs: []int64{}},
		ProjectRoots:   roots,
	}
}

func projectParams(key, root, name string) map[string]any {
	return map[string]any{"idempotencyKey": key, "root": root, "name": name, "git": true}
}

// TestFleetProject_CreatesUnderAGrantedRootAndGrantsIt (#1142): a new folder
// under a granted root becomes a workspace the caller may then use; a replay
// with the same key returns it without a second folder.
func TestFleetProject_CreatesUnderAGrantedRootAndGrantsIt(t *testing.T) {
	st := openStore(t)
	clk := newClock()
	be := &projectBackend{fakeBackend: &fakeBackend{st: st}}
	s, auth := projectServer(clk, st, projectGrant("/srv/code"), be)

	res := callResult[wire.WorkspaceCreateResult](t, s, clk, "B", wire.MethodWorkspaceCreate, projectParams("k1", "/srv/code", "widget"))
	if res.WorkspaceID == 0 || res.Path != "/srv/code/widget" || res.Replayed {
		t.Fatalf("result = %+v", res)
	}
	if len(auth.granted) != 1 || auth.granted[0] != res.WorkspaceID {
		t.Fatalf("granted = %v, want [%d]", auth.granted, res.WorkspaceID)
	}
	again := callResult[wire.WorkspaceCreateResult](t, s, clk, "B", wire.MethodWorkspaceCreate, projectParams("k1", "/srv/code", "widget"))
	if !again.Replayed || again.WorkspaceID != res.WorkspaceID || len(be.calls) != 1 {
		t.Fatalf("replay = %+v, backend calls %v", again, be.calls)
	}
}

// TestFleetProject_Refusals (#1142): no project op, a root the grant does not
// name exactly, or a name that is not one folder are refused before anything
// is made, and a backend refusal grants nothing.
func TestFleetProject_Refusals(t *testing.T) {
	st := openStore(t)
	clk := newClock()
	be := &projectBackend{fakeBackend: &fakeBackend{st: st}}

	noOp := projectGrant("/srv/code")
	noOp.Ops = []string{registry.OpRead}
	s, _ := projectServer(clk, st, noOp, be)
	_, err := callWrite(t, s, clk, "B", wire.MethodWorkspaceCreate, projectParams("k1", "/srv/code", "widget"))
	wantRefusal(t, err, wire.CodeNotGranted, "not granted")

	s, auth := projectServer(clk, st, projectGrant("/srv/code"), be)
	for _, root := range []string{"/srv", "/srv/code/sub", "/srv/code/"} {
		_, err = callWrite(t, s, clk, "B", wire.MethodWorkspaceCreate, projectParams("k-"+root, root, "widget"))
		wantRefusal(t, err, wire.CodeNotGranted, "not granted")
	}
	for _, name := range []string{"../escape", "a/b", ".hidden", ""} {
		_, err = callWrite(t, s, clk, "B", wire.MethodWorkspaceCreate, projectParams("k-n"+name, "/srv/code", name))
		wantRefusal(t, err, wire.CodeInvalid, "")
	}
	if len(be.calls) != 0 {
		t.Fatalf("backend called: %v", be.calls)
	}

	be.refuse = NewRefusal(wire.CodeInvalid, "a folder with that name already exists there")
	_, err = callWrite(t, s, clk, "B", wire.MethodWorkspaceCreate, projectParams("k9", "/srv/code", "widget"))
	var rf *Refusal
	if !errors.As(err, &rf) || rf.Code != wire.CodeInvalid {
		t.Fatalf("backend refusal: %v", err)
	}
	if len(auth.granted) != 0 {
		t.Fatalf("granted after a refusal: %v", auth.granted)
	}
}
