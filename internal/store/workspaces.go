package store

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/spacingmind/smind/internal/events"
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

// SetWorkspaceCreatedByClient records which client added workspace id
// (#1142): a principal such as "local:<clientId>" or "device:<id>". The
// sidebar's "hide other clients' workspaces" filter compares it with the
// reader's own principal. The run: namespace is reserved for agent creation.
func (s *Store) SetWorkspaceCreatedByClient(id int64, principal string) error {
	if strings.HasPrefix(principal, "run:") {
		return fmt.Errorf("invalid client principal")
	}
	if _, err := s.db.Exec(`UPDATE workspaces SET created_by_client = ? WHERE id = ? AND created_by_client = ''`, principal, id); err != nil {
		return fmt.Errorf("set workspace %d client: %w", id, err)
	}
	return nil
}

// CreateWorkspace inserts a Git workspace, stamping created_at/updated_at.
func (s *Store) CreateWorkspace(w Workspace) (Workspace, error) {
	return s.CreateWorkspaceWithVcs(w.Path, w.Title, w.RoutingPolicy, VcsGit)
}

// CreateWorkspaceWithVcs inserts a workspace with the given VCS mode (git or none).
func (s *Store) CreateWorkspaceWithVcs(path, title, routingPolicy, vcs string) (Workspace, error) {
	return s.createWorkspace(path, title, routingPolicy, vcs, "")
}

func (s *Store) createWorkspace(path, title, routingPolicy, vcs, creator string) (Workspace, error) {
	if err := validateWorkspaceVcs(vcs); err != nil {
		return Workspace{}, err
	}
	w := Workspace{CreatedByClient: creator, Path: path, Title: title, RoutingPolicy: routingPolicy, Vcs: vcs, Policy: DefaultWorkspacePolicy()}
	now := time.Now().UTC()
	w.CreatedAt, w.UpdatedAt = now, now

	err := s.writeJournaled(func(tx *sql.Tx) ([]events.Event, error) {
		res, err := tx.Exec(
			`INSERT INTO workspaces (path, title, routing_policy, created_at, updated_at, vcs, data_class, allow_profiles, deny_profiles, allow_providers, deny_providers, allow_models, deny_models, default_profile_id, default_model, created_by_client)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			w.Path, w.Title, w.RoutingPolicy, w.CreatedAt, w.UpdatedAt, w.Vcs,
			w.Policy.DataClass, "", "", "", "", "", "", nullInt64Ptr(w.Policy.DefaultProfileID), w.Policy.DefaultModel, creator,
		)
		if err != nil {
			return nil, fmt.Errorf("insert workspace: %w", err)
		}
		id, err := res.LastInsertId()
		if err != nil {
			return nil, fmt.Errorf("workspace id: %w", err)
		}
		w.ID = id
		return []events.Event{withIDs(jev(events.KindWorkspaceCreated, nil), id, 0, "", 0)}, nil
	})
	if err != nil {
		return Workspace{}, err
	}
	return w, nil
}

const workspaceColumns = `id, path, title, routing_policy, created_at, updated_at, COALESCE(setup_script, ''), COALESCE(teardown_script, ''), COALESCE(default_base, ''), vcs,
	COALESCE(data_class, 'private'), COALESCE(allow_profiles, ''), COALESCE(deny_profiles, ''), COALESCE(allow_providers, ''), COALESCE(deny_providers, ''), COALESCE(allow_models, ''), COALESCE(deny_models, ''), default_profile_id, COALESCE(default_model, ''), COALESCE(created_by_client, ''), COALESCE(dev_scripts, '')`

func scanWorkspace(row rowScanner) (Workspace, error) {
	var w Workspace
	var allowProfiles, denyProfiles, allowProviders, denyProviders, allowModels, denyModels, devScripts string
	var defaultProfileID sql.NullInt64
	if err := row.Scan(&w.ID, &w.Path, &w.Title, &w.RoutingPolicy, &w.CreatedAt, &w.UpdatedAt, &w.SetupScript, &w.TeardownScript, &w.DefaultBase, &w.Vcs,
		&w.Policy.DataClass, &allowProfiles, &denyProfiles, &allowProviders, &denyProviders, &allowModels, &denyModels, &defaultProfileID, &w.Policy.DefaultModel, &w.CreatedByClient, &devScripts); err != nil {
		return Workspace{}, err
	}
	w.HasSetupScript, w.HasTeardownScript = w.SetupScript != "", w.TeardownScript != ""
	w.DevScripts = decodeDevScripts(devScripts)
	w.Policy.AllowProfiles = decodeInt64List(allowProfiles)
	w.Policy.DenyProfiles = decodeInt64List(denyProfiles)
	w.Policy.AllowProviders = decodeStringList(allowProviders)
	w.Policy.DenyProviders = decodeStringList(denyProviders)
	w.Policy.AllowModels = decodeStringList(allowModels)
	w.Policy.DenyModels = decodeStringList(denyModels)
	if defaultProfileID.Valid {
		v := defaultProfileID.Int64
		w.Policy.DefaultProfileID = &v
	}
	w.Policy = w.Policy.Normalize()
	return w, nil
}

func decodeInt64List(s string) []int64 {
	if s == "" {
		return []int64{}
	}
	var out []int64
	if err := json.Unmarshal([]byte(s), &out); err != nil {
		return []int64{}
	}
	if out == nil {
		return []int64{}
	}
	return out
}

func decodeStringList(s string) []string {
	if s == "" {
		return []string{}
	}
	var out []string
	if err := json.Unmarshal([]byte(s), &out); err != nil {
		return []string{}
	}
	if out == nil {
		return []string{}
	}
	return out
}

func encodeInt64List(v []int64) (string, error) {
	if len(v) == 0 {
		return "", nil
	}
	b, err := json.Marshal(v)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

func encodeStringList(v []string) (string, error) {
	if len(v) == 0 {
		return "", nil
	}
	b, err := json.Marshal(v)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

// GetWorkspace returns the workspace with the given id.
func (s *Store) GetWorkspace(id int64) (Workspace, error) {
	w, err := scanWorkspace(s.db.QueryRow(
		`SELECT `+workspaceColumns+` FROM workspaces WHERE id = ?`, id,
	))
	if err != nil {
		return Workspace{}, fmt.Errorf("get workspace %d: %w", id, err)
	}
	return w, nil
}

// ListWorkspaces returns all workspaces, ordered by id.
func (s *Store) ListWorkspaces() ([]Workspace, error) {
	rows, err := s.db.Query(`SELECT ` + workspaceColumns + ` FROM workspaces ORDER BY id`)
	if err != nil {
		return nil, fmt.Errorf("list workspaces: %w", err)
	}
	defer rows.Close()

	workspaces := make([]Workspace, 0)
	for rows.Next() {
		w, err := scanWorkspace(rows)
		if err != nil {
			return nil, fmt.Errorf("scan workspace: %w", err)
		}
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
	if _, err := s.db.Exec(`DELETE FROM knowledge_chunks_fts WHERE workspace_id = ?`, id); err != nil {
		return fmt.Errorf("delete workspace %d: delete knowledge fts: %w", id, err)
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
	if err := s.writeJournaled(func(tx *sql.Tx) ([]events.Event, error) {
		if _, err := tx.Exec(`DELETE FROM workspace_auto_enqueue WHERE workspace_id = ?`, id); err != nil {
			return nil, err
		}
		if _, err := tx.Exec(`DELETE FROM guardrail_settings WHERE scope = 'workspace' AND scope_id = ?`, id); err != nil {
			return nil, err
		}
		// Older databases have non-cascading foreign keys to workspaces.
		for _, child := range []struct{ table, filter string }{
			{"learning_probe_arms", "probe_id IN (SELECT id FROM learning_probes WHERE workspace_id = ?)"},
			{"learned_skill_offers", "skill_id IN (SELECT id FROM learned_skills WHERE workspace_id = ?)"},
			{"learned_skill_loads", "skill_id IN (SELECT id FROM learned_skills WHERE workspace_id = ?)"},
			{"learned_skill_versions", "skill_id IN (SELECT id FROM learned_skills WHERE workspace_id = ?)"},
			{"learning_probes", "workspace_id = ?"},
			{"learned_skills", "workspace_id = ?"},
			{"learned_skill_ledger", "workspace_id = ?"},
			{"learned_skill_proposals", "workspace_id = ?"},
			{"learning_snapshots", "workspace_id = ?"},
			{"learning_jobs", "workspace_id = ?"},
		} {
			var exists bool
			if err := tx.QueryRow(`SELECT EXISTS(SELECT 1 FROM sqlite_master WHERE type='table' AND name=?)`, child.table).Scan(&exists); err != nil {
				return nil, err
			}
			if exists {
				if _, err := tx.Exec("DELETE FROM "+child.table+" WHERE "+child.filter, id); err != nil {
					return nil, err
				}
			}
		}
		if _, err := tx.Exec(`DELETE FROM workspaces WHERE id = ?`, id); err != nil {
			return nil, err
		}
		return []events.Event{withIDs(jev(events.KindWorkspaceDeleted, nil), id, 0, "", 0)}, nil
	}); err != nil {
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

// ValidateWorkspacePolicy checks that a policy is well-formed.
func ValidateWorkspacePolicy(p WorkspacePolicy) error {
	switch p.DataClass {
	case WorkspaceDataClassOpenSource, WorkspaceDataClassPrivate, WorkspaceDataClassSecret:
	default:
		return fmt.Errorf("invalid dataClass %q: must be open-source, private, or secret", p.DataClass)
	}
	if p.DefaultProfileID != nil && *p.DefaultProfileID < 0 {
		return fmt.Errorf("defaultProfileId must not be negative")
	}
	return nil
}

// GetWorkspacePolicy returns the workspace's run-start policy.
func (s *Store) GetWorkspacePolicy(id int64) (WorkspacePolicy, error) {
	ws, err := s.GetWorkspace(id)
	if err != nil {
		return WorkspacePolicy{}, err
	}
	return ws.Policy.Normalize(), nil
}

// SetWorkspacePolicy replaces the workspace's run-start policy (issue #1137).
func (s *Store) SetWorkspacePolicy(id int64, p WorkspacePolicy) (WorkspacePolicy, error) {
	p = p.Normalize()
	if err := ValidateWorkspacePolicy(p); err != nil {
		return WorkspacePolicy{}, err
	}
	allowProfiles, err := encodeInt64List(p.AllowProfiles)
	if err != nil {
		return WorkspacePolicy{}, fmt.Errorf("encode allowProfiles: %w", err)
	}
	denyProfiles, err := encodeInt64List(p.DenyProfiles)
	if err != nil {
		return WorkspacePolicy{}, fmt.Errorf("encode denyProfiles: %w", err)
	}
	allowProviders, err := encodeStringList(p.AllowProviders)
	if err != nil {
		return WorkspacePolicy{}, fmt.Errorf("encode allowProviders: %w", err)
	}
	denyProviders, err := encodeStringList(p.DenyProviders)
	if err != nil {
		return WorkspacePolicy{}, fmt.Errorf("encode denyProviders: %w", err)
	}
	allowModels, err := encodeStringList(p.AllowModels)
	if err != nil {
		return WorkspacePolicy{}, fmt.Errorf("encode allowModels: %w", err)
	}
	denyModels, err := encodeStringList(p.DenyModels)
	if err != nil {
		return WorkspacePolicy{}, fmt.Errorf("encode denyModels: %w", err)
	}
	res, err := s.db.Exec(
		`UPDATE workspaces SET data_class = ?, allow_profiles = ?, deny_profiles = ?, allow_providers = ?, deny_providers = ?, allow_models = ?, deny_models = ?, default_profile_id = ?, default_model = ?, updated_at = ? WHERE id = ?`,
		p.DataClass, allowProfiles, denyProfiles, allowProviders, denyProviders, allowModels, denyModels, nullInt64Ptr(p.DefaultProfileID), strings.TrimSpace(p.DefaultModel), time.Now().UTC(), id,
	)
	if err != nil {
		return WorkspacePolicy{}, fmt.Errorf("set workspace %d policy: %w", id, err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return WorkspacePolicy{}, fmt.Errorf("set workspace %d policy: %w", id, sql.ErrNoRows)
	}
	p.DefaultModel = strings.TrimSpace(p.DefaultModel)
	return p.Normalize(), nil
}
