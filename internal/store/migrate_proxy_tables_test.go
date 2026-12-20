package store

import (
	"path/filepath"
	"testing"
)

// proxyTableObjects lists the tables and indexes named in sqlite_master that match
// the model proxy's removed tables.
func proxyTableObjects(t *testing.T, s *Store) []string {
	t.Helper()
	rows, err := s.db.Query(`SELECT name FROM sqlite_master WHERE name IN
		('request_log', 'routing_decisions', 'idx_request_log_started_at', 'idx_request_log_account_id', 'idx_routing_decisions_session_key')`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			t.Fatal(err)
		}
		out = append(out, n)
	}
	return out
}

// TestStoreMigration_DropsModelProxyTables_FreshAndUpgraded (#1442 AC4): a
// fresh store never has the model proxy's request log or the router's
// decisions, and a store upgraded from before their removal drops them (rows
// and indexes) on the next Open; both open cleanly, again and again.
func TestStoreMigration_DropsModelProxyTables_FreshAndUpgraded(t *testing.T) {
	t.Parallel()

	fresh, err := Open(filepath.Join(t.TempDir(), "fresh.db"))
	if err != nil {
		t.Fatalf("fresh Open() error = %v", err)
	}
	if got := proxyTableObjects(t, fresh); len(got) != 0 {
		t.Fatalf("a fresh store has %v, want none", got)
	}
	_ = fresh.Close()

	path := filepath.Join(t.TempDir(), "old.db")
	old, err := Open(path)
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	// The old schema's tables, with a row in each, as an upgraded store has them.
	for _, q := range []string{
		`CREATE TABLE request_log (id INTEGER PRIMARY KEY AUTOINCREMENT, started_at TIMESTAMP NOT NULL, provider TEXT NOT NULL,
			account_id INTEGER, session_key TEXT NOT NULL, status INTEGER NOT NULL, outcome TEXT NOT NULL, duration_ms INTEGER NOT NULL)`,
		`CREATE INDEX idx_request_log_started_at ON request_log(started_at)`,
		`CREATE INDEX idx_request_log_account_id ON request_log(account_id)`,
		`CREATE TABLE routing_decisions (id INTEGER PRIMARY KEY AUTOINCREMENT, session_key TEXT NOT NULL, account_id INTEGER NOT NULL,
			policy TEXT NOT NULL, decided_at TIMESTAMP NOT NULL, expires_at TIMESTAMP NOT NULL)`,
		`CREATE INDEX idx_routing_decisions_session_key ON routing_decisions(session_key)`,
		`INSERT INTO request_log (started_at, provider, session_key, status, outcome, duration_ms) VALUES ('2026-01-01', 'anthropic', 's', 200, 'ok', 1)`,
		`INSERT INTO routing_decisions (session_key, account_id, policy, decided_at, expires_at) VALUES ('s', 1, 'hard', '2026-01-01', '2026-01-02')`,
	} {
		if _, err := old.db.Exec(q); err != nil {
			t.Fatalf("seed %q: %v", q, err)
		}
	}
	if got := proxyTableObjects(t, old); len(got) != 5 {
		t.Fatalf("seeded old store has %v, want the 5 objects", got)
	}
	_ = old.Close()

	for i := 0; i < 2; i++ {
		s, err := Open(path)
		if err != nil {
			t.Fatalf("upgraded Open() #%d error = %v", i+1, err)
		}
		if got := proxyTableObjects(t, s); len(got) != 0 {
			t.Fatalf("upgraded store #%d still has %v", i+1, got)
		}
		if _, err := s.ListAccounts(); err != nil {
			t.Fatalf("upgraded store #%d does not work: %v", i+1, err)
		}
		_ = s.Close()
	}
}
