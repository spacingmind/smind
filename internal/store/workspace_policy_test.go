package store

import (
	"database/sql"
	"path/filepath"
	"testing"
	"time"
)

func TestWorkspacePolicy_DefaultPrivate_ExistingWorkspaces(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "old.db")
	db, err := sql.Open("sqlite", sqliteDSN(path))
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		`CREATE TABLE workspaces (id INTEGER PRIMARY KEY AUTOINCREMENT, path TEXT NOT NULL, title TEXT NOT NULL, routing_policy TEXT NOT NULL, created_at TIMESTAMP NOT NULL, updated_at TIMESTAMP NOT NULL, vcs TEXT NOT NULL DEFAULT 'git')`,
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	now := time.Now().UTC().Truncate(time.Second)
	if _, err := db.Exec(`INSERT INTO workspaces (id, path, title, routing_policy, created_at, updated_at, vcs) VALUES (1, '/old', 'old workspace', 'hard', ?, ?, 'git')`, now, now); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	ws, err := s.GetWorkspace(1)
	if err != nil {
		t.Fatal(err)
	}
	p := ws.Policy.Normalize()
	if p.DataClass != WorkspaceDataClassPrivate {
		t.Fatalf("data class = %q, want private", p.DataClass)
	}
	if len(p.AllowProfiles) != 0 || len(p.DenyProfiles) != 0 || len(p.AllowProviders) != 0 || len(p.DenyProviders) != 0 || len(p.AllowModels) != 0 || len(p.DenyModels) != 0 {
		t.Fatalf("lists not empty: %+v", p)
	}
	if p.DefaultProfileID != nil || p.DefaultModel != "" {
		t.Fatalf("defaults set: %+v", p)
	}
}
