package store

import (
	"database/sql"
	"fmt"
	"time"
)

// Workspace VCS modes (ADR-0063).
const (
	VcsGit  = "git"
	VcsNone = "none"
)

func validateWorkspaceVcs(vcs string) error {
	if vcs != VcsGit && vcs != VcsNone {
		return fmt.Errorf("invalid workspace vcs %q: must be git or none", vcs)
	}
	return nil
}

// CreateWorkspace inserts a Git workspace, stamping created_at/updated_at.
func (s *Store) CreateWorkspace(w Workspace) (Workspace, error) {
	return s.CreateWorkspaceWithVcs(w.Path, w.Title, w.RoutingPolicy, VcsGit)
}

// CreateWorkspaceWithVcs inserts a workspace with the given VCS mode (git or none).
func (s *Store) CreateWorkspaceWithVcs(path, title, routingPolicy, vcs string) (Workspace, error) {
	if err := validateWorkspaceVcs(vcs); err != nil {
		return Workspace{}, err
	}
	w := Workspace{Path: path, Title: title, RoutingPolicy: routingPolicy, Vcs: vcs}
	now := time.Now().UTC()
	w.CreatedAt, w.UpdatedAt = now, now

	res, err := s.db.Exec(
		`INSERT INTO workspaces (path, title, routing_policy, created_at, updated_at, vcs)
		 VALUES (?, ?, ?, ?, ?, ?)`,
		w.Path, w.Title, w.RoutingPolicy, w.CreatedAt, w.UpdatedAt, w.Vcs,
	)
	if err != nil {
		return Workspace{}, fmt.Errorf("insert workspace: %w", err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		return Workspace{}, fmt.Errorf("workspace id: %w", err)
	}
	w.ID = id
	return w, nil
}

// GetWorkspace returns the workspace with the given id.
func (s *Store) GetWorkspace(id int64) (Workspace, error) {
	var w Workspace
	err := s.db.QueryRow(
		`SELECT id, path, title, routing_policy, created_at, updated_at, COALESCE(setup_script, ''), COALESCE(teardown_script, ''), learning_mode, COALESCE(default_base, ''), vcs
		 FROM workspaces WHERE id = ?`, id,
	).Scan(&w.ID, &w.Path, &w.Title, &w.RoutingPolicy, &w.CreatedAt, &w.UpdatedAt, &w.SetupScript, &w.TeardownScript, &w.LearningMode, &w.DefaultBase, &w.Vcs)
	if err != nil {
		return Workspace{}, fmt.Errorf("get workspace %d: %w", id, err)
	}
	w.HasSetupScript, w.HasTeardownScript = w.SetupScript != "", w.TeardownScript != ""
	return w, nil
}

// ListWorkspaces returns all workspaces, ordered by id.
func (s *Store) ListWorkspaces() ([]Workspace, error) {
	rows, err := s.db.Query(
		`SELECT id, path, title, routing_policy, created_at, updated_at, COALESCE(setup_script, ''), COALESCE(teardown_script, ''), learning_mode, COALESCE(default_base, ''), vcs
		 FROM workspaces ORDER BY id`,
	)
	if err != nil {
		return nil, fmt.Errorf("list workspaces: %w", err)
	}
	defer rows.Close()

	workspaces := make([]Workspace, 0)
	for rows.Next() {
		var w Workspace
		if err := rows.Scan(&w.ID, &w.Path, &w.Title, &w.RoutingPolicy, &w.CreatedAt, &w.UpdatedAt, &w.SetupScript, &w.TeardownScript, &w.LearningMode, &w.DefaultBase, &w.Vcs); err != nil {
			return nil, fmt.Errorf("scan workspace: %w", err)
		}
		w.HasSetupScript, w.HasTeardownScript = w.SetupScript != "", w.TeardownScript != ""
		workspaces = append(workspaces, w)
	}
	return workspaces, rows.Err()
}

// DeleteWorkspace permanently removes workspace id and everything under it
// from smind's own tracking: workspace_accounts rows, every space in the
// workspace (via DeleteSpace, cascading to their tasks), every
// workspace-level task with no space (via DeleteTask), and finally the
// workspaces row -- in that FK-safe child-before-parent order. A second,
// unrelated workspace's rows are completely untouched. Deleting a
// nonexistent workspace is a clear not-found error (via GetWorkspace),
// never a silent no-op.
func (s *Store) DeleteWorkspace(id int64) error {
	if _, err := s.GetWorkspace(id); err != nil {
		return fmt.Errorf("delete workspace %d: %w", id, err)
	}
	if _, err := s.db.Exec(`DELETE FROM workspace_accounts WHERE workspace_id = ?`, id); err != nil {
		return fmt.Errorf("delete workspace %d: delete workspace accounts: %w", id, err)
	}
	if _, err := s.db.Exec(`DELETE FROM workspace_mcp_servers WHERE workspace_id = ?`, id); err != nil {
		return fmt.Errorf("delete workspace %d: delete workspace mcp server restrictions: %w", id, err)
	}
	spaces, err := s.ListSpacesByWorkspace(id)
	if err != nil {
		return fmt.Errorf("delete workspace %d: %w", id, err)
	}
	for _, sp := range spaces {
		if err := s.DeleteSpace(sp.ID); err != nil {
			return fmt.Errorf("delete workspace %d: %w", id, err)
		}
	}
	all, err := s.ListAllTasksByWorkspace(id)
	if err != nil {
		return fmt.Errorf("delete workspace %d: %w", id, err)
	}
	for _, t := range all {
		if t.SpaceID != nil {
			continue // already deleted with its space
		}
		if err := s.DeleteTask(t.ID); err != nil {
			return fmt.Errorf("delete workspace %d: %w", id, err)
		}
	}
	// Learning rows (skills, versions, ledger, proposals, jobs) reference
	// workspaces(id): drop them before the workspace row itself (ADR-0026).
	if err := s.ForgetWorkspaceLearning(id); err != nil {
		return fmt.Errorf("delete workspace %d: %w", id, err)
	}
	if _, err := s.db.Exec(`DELETE FROM workspaces WHERE id = ?`, id); err != nil {
		return fmt.Errorf("delete workspace %d: %w", id, err)
	}
	return nil
}

// AddWorkspaceAccount adds accountID to workspaceID's candidate account pool.
func (s *Store) AddWorkspaceAccount(workspaceID, accountID int64) error {
	_, err := s.db.Exec(
		`INSERT INTO workspace_accounts (workspace_id, account_id) VALUES (?, ?)`,
		workspaceID, accountID,
	)
	if err != nil {
		return fmt.Errorf("add workspace %d account %d: %w", workspaceID, accountID, err)
	}
	return nil
}

// ListWorkspaceAccountIDs returns the candidate account ids for workspaceID,
// ordered by account_id. Suitable to pass directly as routing.Router.Route's
// candidateAccountIDs.
func (s *Store) ListWorkspaceAccountIDs(workspaceID int64) ([]int64, error) {
	rows, err := s.db.Query(
		`SELECT account_id FROM workspace_accounts WHERE workspace_id = ? ORDER BY account_id`,
		workspaceID,
	)
	if err != nil {
		return nil, fmt.Errorf("list workspace %d account ids: %w", workspaceID, err)
	}
	defer rows.Close()

	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("scan workspace account id: %w", err)
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

// SetWorkspaceVcs updates the workspace's VCS mode (git or none).
func (s *Store) SetWorkspaceVcs(id int64, vcs string) error {
	if err := validateWorkspaceVcs(vcs); err != nil {
		return err
	}
	res, err := s.db.Exec(
		`UPDATE workspaces SET vcs = ?, updated_at = ? WHERE id = ?`,
		vcs, time.Now().UTC(), id,
	)
	if err != nil {
		return fmt.Errorf("set workspace %d vcs: %w", id, err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return fmt.Errorf("set workspace %d vcs: %w", id, sql.ErrNoRows)
	}
	return nil
}

// SetWorkspaceDefaultBase stores the default-base-branch override for
// workspace id (ADR-0039); "" clears it (auto-detect).
func (s *Store) SetWorkspaceDefaultBase(id int64, branch string) error {
	res, err := s.db.Exec(
		`UPDATE workspaces SET default_base = ?, updated_at = ? WHERE id = ?`,
		nullString(branch), time.Now().UTC(), id,
	)
	if err != nil {
		return fmt.Errorf("set workspace %d default base: %w", id, err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return fmt.Errorf("set workspace %d default base: %w", id, sql.ErrNoRows)
	}
	return nil
}
