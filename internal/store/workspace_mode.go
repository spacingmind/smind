package store

import (
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// Workspace modes (#1334).
const (
	ModeSupervised = "supervised"
	ModeSteward    = "steward"

	MergeRuleHuman = "human"
	MergeRuleRule  = "rule"
)

// WorkspaceMode is one workspace's autonomy mode. No row reads as supervised.
type WorkspaceMode struct {
	WorkspaceID int64     `json:"workspaceId"`
	Mode        string    `json:"mode"`
	Preset      string    `json:"preset"`
	MergeRule   string    `json:"mergeRule"`
	UpdatedAt   time.Time `json:"updatedAt"`
	UpdatedBy   string    `json:"updatedBy"`
}

// GetWorkspaceMode returns the workspace's mode; a workspace with no row is
// supervised, never sql.ErrNoRows.
func (s *Store) GetWorkspaceMode(workspaceID int64) (WorkspaceMode, error) {
	var m WorkspaceMode
	err := s.db.QueryRow(`SELECT workspace_id, mode, preset, merge_rule, updated_at, updated_by FROM workspace_modes WHERE workspace_id = ?`, workspaceID).
		Scan(&m.WorkspaceID, &m.Mode, &m.Preset, &m.MergeRule, &m.UpdatedAt, &m.UpdatedBy)
	if errors.Is(err, sql.ErrNoRows) {
		return WorkspaceMode{WorkspaceID: workspaceID, Mode: ModeSupervised, MergeRule: MergeRuleHuman}, nil
	}
	if err != nil {
		return WorkspaceMode{}, fmt.Errorf("get workspace mode %d: %w", workspaceID, err)
	}
	return m, nil
}

// SaveWorkspaceMode upserts the workspace's row. The mode must be supervised
// or steward and the merge rule human or rule (empty = human).
func (s *Store) SaveWorkspaceMode(m WorkspaceMode) error {
	if m.Mode != ModeSupervised && m.Mode != ModeSteward {
		return fmt.Errorf("save workspace mode %d: unknown mode %q", m.WorkspaceID, m.Mode)
	}
	if m.MergeRule == "" {
		m.MergeRule = MergeRuleHuman
	}
	if m.MergeRule != MergeRuleHuman && m.MergeRule != MergeRuleRule {
		return fmt.Errorf("save workspace mode %d: unknown merge rule %q", m.WorkspaceID, m.MergeRule)
	}
	if m.UpdatedAt.IsZero() {
		m.UpdatedAt = time.Now().UTC()
	}
	if _, err := s.db.Exec(`INSERT INTO workspace_modes (workspace_id, mode, preset, merge_rule, updated_at, updated_by)
		VALUES (?, ?, ?, ?, ?, ?)
		ON CONFLICT(workspace_id) DO UPDATE SET mode = excluded.mode, preset = excluded.preset,
			merge_rule = excluded.merge_rule, updated_at = excluded.updated_at, updated_by = excluded.updated_by`,
		m.WorkspaceID, m.Mode, m.Preset, m.MergeRule, m.UpdatedAt.UTC(), m.UpdatedBy); err != nil {
		return fmt.Errorf("save workspace mode %d: %w", m.WorkspaceID, err)
	}
	return nil
}
