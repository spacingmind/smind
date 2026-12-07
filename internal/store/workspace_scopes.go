package store

import (
	"fmt"
	"time"
)

// ListWorkspaceScopes returns the workspace's stored permission-scope answers
// (#1335), scope -> value. An empty map means onboarding never ran.
func (s *Store) ListWorkspaceScopes(workspaceID int64) (map[string]string, error) {
	rows, err := s.db.Query(`SELECT scope, value FROM workspace_permission_scopes WHERE workspace_id = ?`, workspaceID)
	if err != nil {
		return nil, fmt.Errorf("list workspace scopes %d: %w", workspaceID, err)
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var k, v string
		if err := rows.Scan(&k, &v); err != nil {
			return nil, err
		}
		out[k] = v
	}
	return out, rows.Err()
}

// SaveWorkspaceScopes upserts the given answers in one transaction. The caller
// validates scope names and values.
func (s *Store) SaveWorkspaceScopes(workspaceID int64, scopes map[string]string, actor string) error {
	tx, err := s.db.Begin()
	if err != nil {
		return fmt.Errorf("save workspace scopes %d: %w", workspaceID, err)
	}
	defer func() { _ = tx.Rollback() }()
	now := time.Now().UTC()
	for k, v := range scopes {
		if _, err := tx.Exec(`INSERT INTO workspace_permission_scopes (workspace_id, scope, value, updated_at, updated_by)
			VALUES (?, ?, ?, ?, ?)
			ON CONFLICT(workspace_id, scope) DO UPDATE SET value = excluded.value, updated_at = excluded.updated_at, updated_by = excluded.updated_by`,
			workspaceID, k, v, now, actor); err != nil {
			return fmt.Errorf("save workspace scopes %d: %w", workspaceID, err)
		}
	}
	return tx.Commit()
}
