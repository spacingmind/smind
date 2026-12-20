package registry

import (
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/spacingmind/smind/internal/fleet/identity"
)

// TestGrant_ProjectRoots (#1142): the project op needs at least one root to
// be approved; roots must be absolute, clean and unique; no default grant
// names the op.
func TestGrant_ProjectRoots(t *testing.T) {
	root := filepath.Join(t.TempDir(), "code")
	g := DefaultForwardGrant()
	g.WorkspacesWrite = []int64{1}
	if g.Allows(OpProject) || DefaultReverseGrant().Allows(OpProject) {
		t.Fatal("a default grant names the project op")
	}
	g.Ops = append(g.Ops, OpProject)
	if err := g.ValidateForApproval(); err == nil || !strings.Contains(err.Error(), "grant.projectRoots") {
		t.Fatalf("project without roots: %v", err)
	}
	g.ProjectRoots = []string{root}
	if err := g.ValidateForApproval(); err != nil {
		t.Fatal(err)
	}
	for _, bad := range [][]string{{"relative/dir"}, {root + "/../x"}, {root, root}} {
		g.ProjectRoots = bad
		if err := g.Validate(); err == nil || !strings.Contains(err.Error(), "grant.projectRoots") {
			t.Fatalf("roots %v: %v", bad, err)
		}
	}
	g.ProjectRoots = []string{root}
	if !g.AllowsProjectRoot(root) || g.AllowsProjectRoot(root+"/sub") || g.AllowsProjectRoot(filepath.Dir(root)) {
		t.Fatal("AllowsProjectRoot must match a root exactly")
	}
	parsed, err := ParseGrant(g.JSON())
	if err != nil || !slices.Equal(parsed.ProjectRoots, []string{root}) {
		t.Fatalf("round trip: %+v, %v", parsed, err)
	}
	if strings.Contains(DefaultForwardGrant().JSON(), "projectRoots") {
		t.Fatal("a grant without roots must not carry the field (older peers refuse unknown keys)")
	}
}

// TestRegistry_GrantProject (#1142): a project the host made is added to its
// write and read workspaces, and only while the grant still allows projects.
func TestRegistry_GrantProject(t *testing.T) {
	r := openRegistry(t, 16)
	pub := testKey(5)
	hostID := identity.HostID(pub)
	if _, err := r.AcceptPairRequest(pub, "pal", "Pal"); err != nil {
		t.Fatal(err)
	}
	g := DefaultForwardGrant()
	g.WorkspacesWrite = []int64{7}
	g.WorkspacesRead = WorkspaceScope{IDs: []int64{7}}
	g.Ops = append(g.Ops, OpProject)
	g.ProjectRoots = []string{filepath.Join(t.TempDir(), "code")}
	if err := r.Approve(hostID, g); err != nil {
		t.Fatal(err)
	}
	if _, err := r.Authorize(hostID, OpProject, 0); err != nil {
		t.Fatalf("authorize project: %v", err)
	}
	if err := r.GrantProject(hostID, 9); err != nil {
		t.Fatal(err)
	}
	if _, err := r.Authorize(hostID, OpCreate, 9); err != nil {
		t.Fatalf("create in the new project: %v", err)
	}
	if _, err := r.Authorize(hostID, OpRead, 9); err != nil {
		t.Fatalf("read the new project: %v", err)
	}

	narrowed := g
	narrowed.Ops = []string{OpRead, OpCreate, OpSend, OpStop}
	narrowed.ProjectRoots = nil
	if err := r.SetGrant(hostID, narrowed); err != nil {
		t.Fatal(err)
	}
	if err := r.GrantProject(hostID, 10); !errors.Is(err, ErrNotGranted) {
		t.Fatalf("grant project after the op was removed: %v", err)
	}
	if _, err := r.Authorize(hostID, OpProject, 0); !errors.Is(err, ErrNotGranted) {
		t.Fatalf("authorize project after removal: %v", err)
	}
}
