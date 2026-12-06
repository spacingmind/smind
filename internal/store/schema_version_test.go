package store

import (
	"database/sql"
	"errors"
	"path/filepath"
	"testing"
)

// The desktop app's managed daemon is this binary: an older one pointed at a
// database a newer smind has migrated must refuse to start, and touch nothing.
func TestManagedDaemon_NewerSchema_RefusesToStart(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "smind.db")
	raw, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := raw.Exec("PRAGMA user_version = 999"); err != nil {
		t.Fatal(err)
	}
	raw.Close()

	st, err := Open(path)
	if err == nil {
		st.Close()
		t.Fatal("Open succeeded on a database with a newer schema")
	}
	if !errors.Is(err, ErrSchemaTooNew) {
		t.Fatalf("Open error = %v, want ErrSchemaTooNew", err)
	}

	raw, err = sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	var n int
	if err := raw.QueryRow("SELECT count(*) FROM sqlite_master WHERE type='table'").Scan(&n); err != nil || n != 0 {
		t.Fatalf("tables after the refused Open = %d (%v), want 0: the refusal must touch nothing", n, err)
	}
}

func TestOpen_StampsSchemaVersion(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "smind.db")
	st, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	var v int
	if err := st.db.QueryRow("PRAGMA user_version").Scan(&v); err != nil || v != SchemaVersion {
		t.Fatalf("user_version = %d (%v), want %d", v, err, SchemaVersion)
	}
	st.Close()
	st, err = Open(path)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	st.Close()
}
