package store

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/spacingmind/smind/internal/guardrail"
)

// Content guardrails (#1155): the per-workspace and per-profile settings, the
// hits they record and the Human's exceptions. See internal/guardrail.

// Guardrail setting scopes.
const (
	GuardrailScopeWorkspace = "workspace"
	GuardrailScopeProfile   = "profile"
)

// Guardrail hit directions and actions.
const (
	GuardrailDirectionPrompt     = "prompt"
	GuardrailDirectionToolResult = "tool_result"
	GuardrailActionRedacted      = "redacted"
	GuardrailActionBlocked       = "blocked"
)

// GuardrailSetting is one scope's stored guardrail config.
type GuardrailSetting struct {
	Scope     string           `json:"scope"`
	ScopeID   int64            `json:"scopeId"`
	Config    guardrail.Config `json:"config"`
	Set       bool             `json:"set"`
	UpdatedBy string           `json:"updatedBy,omitempty"`
	UpdatedAt *time.Time       `json:"updatedAt,omitempty"`
}

// GuardrailHit is one finding that redacted or blocked content.
type GuardrailHit struct {
	ID          int64     `json:"id"`
	WorkspaceID int64     `json:"workspaceId"`
	TaskID      int64     `json:"taskId,omitempty"`
	RunID       string    `json:"runId,omitempty"`
	Direction   string    `json:"direction"`
	Source      string    `json:"source,omitempty"`
	Detector    string    `json:"detector"`
	Kind        string    `json:"kind"`
	Location    string    `json:"location"`
	MatchHash   string    `json:"matchHash"`
	Action      string    `json:"action"`
	CreatedAt   time.Time `json:"createdAt"`
}

// GuardrailException is the Human's allowance of one matched string.
type GuardrailException struct {
	ID          int64      `json:"id"`
	WorkspaceID int64      `json:"workspaceId"`
	MatchHash   string     `json:"matchHash"`
	Detector    string     `json:"detector"`
	Kind        string     `json:"kind"`
	HitID       int64      `json:"hitId"`
	Reason      string     `json:"reason,omitempty"`
	CreatedBy   string     `json:"createdBy"`
	CreatedAt   time.Time  `json:"createdAt"`
	RevokedBy   string     `json:"revokedBy,omitempty"`
	RevokedAt   *time.Time `json:"revokedAt,omitempty"`
}

func validGuardrailScope(scope string) error {
	if scope != GuardrailScopeWorkspace && scope != GuardrailScopeProfile {
		return fmt.Errorf("guardrail: unknown scope %q", scope)
	}
	return nil
}

// GetGuardrailSetting returns a scope's setting; an unset scope is off.
func (s *Store) GetGuardrailSetting(scope string, scopeID int64) (GuardrailSetting, error) {
	if err := validGuardrailScope(scope); err != nil {
		return GuardrailSetting{}, err
	}
	out := GuardrailSetting{Scope: scope, ScopeID: scopeID, Config: guardrail.Config{Prompts: guardrail.ModeOff, ToolResults: guardrail.ModeOff}}
	var prompts, tools, dets string
	var at time.Time
	err := s.db.QueryRow(`SELECT prompts, tool_results, detectors, updated_by, updated_at FROM guardrail_settings WHERE scope = ? AND scope_id = ?`, scope, scopeID).
		Scan(&prompts, &tools, &dets, &out.UpdatedBy, &at)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return out, nil
	case err != nil:
		return GuardrailSetting{}, fmt.Errorf("get guardrail %s %d: %w", scope, scopeID, err)
	}
	cfg := guardrail.Config{Prompts: guardrail.Mode(prompts), ToolResults: guardrail.Mode(tools)}
	if dets != "" {
		cfg.Detectors = strings.Split(dets, ",")
	}
	if cfg, err = cfg.Normalize(); err != nil {
		return GuardrailSetting{}, fmt.Errorf("get guardrail %s %d: %w", scope, scopeID, err)
	}
	at = at.UTC()
	out.Config, out.Set, out.UpdatedAt = cfg, true, &at
	return out, nil
}

// SetGuardrailSetting stores a scope's setting for an existing workspace or
// profile. The config is normalized first (a mode on with no detectors gets
// the recommended set).
func (s *Store) SetGuardrailSetting(scope string, scopeID int64, cfg guardrail.Config, actor string) (GuardrailSetting, error) {
	if err := validGuardrailScope(scope); err != nil {
		return GuardrailSetting{}, err
	}
	var err error
	if scope == GuardrailScopeWorkspace {
		_, err = s.GetWorkspace(scopeID)
	} else {
		_, err = s.GetAgentProfile(scopeID)
	}
	if err != nil {
		return GuardrailSetting{}, err
	}
	if cfg, err = cfg.Normalize(); err != nil {
		return GuardrailSetting{}, err
	}
	if _, err := s.db.Exec(`INSERT INTO guardrail_settings (scope, scope_id, prompts, tool_results, detectors, updated_by, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(scope, scope_id) DO UPDATE SET prompts = excluded.prompts, tool_results = excluded.tool_results, detectors = excluded.detectors, updated_by = excluded.updated_by, updated_at = excluded.updated_at`,
		scope, scopeID, string(cfg.Prompts), string(cfg.ToolResults), strings.Join(cfg.Detectors, ","), actor, time.Now().UTC()); err != nil {
		return GuardrailSetting{}, fmt.Errorf("set guardrail %s %d: %w", scope, scopeID, err)
	}
	return s.GetGuardrailSetting(scope, scopeID)
}

// ClearGuardrailSetting removes a scope's row: a profile then follows its
// workspace again, and a workspace is off.
func (s *Store) ClearGuardrailSetting(scope string, scopeID int64) error {
	if err := validGuardrailScope(scope); err != nil {
		return err
	}
	if _, err := s.db.Exec(`DELETE FROM guardrail_settings WHERE scope = ? AND scope_id = ?`, scope, scopeID); err != nil {
		return fmt.Errorf("clear guardrail %s %d: %w", scope, scopeID, err)
	}
	return nil
}

// EffectiveGuardrail is the config a run on this workspace and profile
// uses: the profile's row when it has one, else the workspace's, else off.
func (s *Store) EffectiveGuardrail(workspaceID, profileID int64) (guardrail.Config, error) {
	if profileID != 0 {
		set, err := s.GetGuardrailSetting(GuardrailScopeProfile, profileID)
		if err != nil {
			return guardrail.Config{}, err
		}
		if set.Set {
			return set.Config, nil
		}
	}
	set, err := s.GetGuardrailSetting(GuardrailScopeWorkspace, workspaceID)
	if err != nil {
		return guardrail.Config{}, err
	}
	return set.Config, nil
}

// RecordGuardrailHits stores one row per finding and returns their ids.
func (s *Store) RecordGuardrailHits(base GuardrailHit, fs []guardrail.Finding) ([]int64, error) {
	if base.CreatedAt.IsZero() {
		base.CreatedAt = time.Now()
	}
	ids := make([]int64, 0, len(fs))
	for _, f := range fs {
		res, err := s.db.Exec(`INSERT INTO guardrail_hits (workspace_id, task_id, run_id, direction, source, detector, kind, location, match_hash, action, created_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			base.WorkspaceID, base.TaskID, base.RunID, base.Direction, base.Source, f.Detector, f.Kind, f.Location, f.Hash, base.Action, base.CreatedAt.UTC())
		if err != nil {
			return ids, fmt.Errorf("record guardrail hit: %w", err)
		}
		id, _ := res.LastInsertId()
		ids = append(ids, id)
	}
	return ids, nil
}

const guardrailHitCols = `id, workspace_id, task_id, run_id, direction, source, detector, kind, location, match_hash, action, created_at`

func scanGuardrailHit(sc interface{ Scan(...any) error }) (GuardrailHit, error) {
	var h GuardrailHit
	err := sc.Scan(&h.ID, &h.WorkspaceID, &h.TaskID, &h.RunID, &h.Direction, &h.Source, &h.Detector, &h.Kind, &h.Location, &h.MatchHash, &h.Action, &h.CreatedAt)
	h.CreatedAt = h.CreatedAt.UTC()
	return h, err
}

// GetGuardrailHit returns one hit; sql.ErrNoRows when there is none.
func (s *Store) GetGuardrailHit(id int64) (GuardrailHit, error) {
	h, err := scanGuardrailHit(s.db.QueryRow(`SELECT `+guardrailHitCols+` FROM guardrail_hits WHERE id = ?`, id))
	if err != nil {
		return GuardrailHit{}, fmt.Errorf("get guardrail hit %d: %w", id, err)
	}
	return h, nil
}

// ListGuardrailHits returns a workspace's newest hits first.
func (s *Store) ListGuardrailHits(workspaceID int64, limit int) ([]GuardrailHit, error) {
	if limit <= 0 {
		limit = 50
	}
	rows, err := s.db.Query(`SELECT `+guardrailHitCols+` FROM guardrail_hits WHERE workspace_id = ? ORDER BY id DESC LIMIT ?`, workspaceID, limit)
	if err != nil {
		return nil, fmt.Errorf("list guardrail hits: %w", err)
	}
	defer rows.Close()
	out := []GuardrailHit{}
	for rows.Next() {
		h, err := scanGuardrailHit(rows)
		if err != nil {
			return nil, fmt.Errorf("list guardrail hits: %w", err)
		}
		out = append(out, h)
	}
	return out, rows.Err()
}

// AllowGuardrailHit records the Human's exception for the string a hit
// matched, in the hit's workspace. Allowing a string already allowed (and
// not revoked) returns the existing exception.
func (s *Store) AllowGuardrailHit(hitID int64, reason, actor string) (GuardrailException, error) {
	h, err := s.GetGuardrailHit(hitID)
	if err != nil {
		return GuardrailException{}, err
	}
	var id int64
	err = s.db.QueryRow(`SELECT id FROM guardrail_exceptions WHERE workspace_id = ? AND match_hash = ? AND revoked_at IS NULL`, h.WorkspaceID, h.MatchHash).Scan(&id)
	switch {
	case err == nil:
		return s.getGuardrailException(id)
	case !errors.Is(err, sql.ErrNoRows):
		return GuardrailException{}, fmt.Errorf("allow guardrail hit %d: %w", hitID, err)
	}
	res, err := s.db.Exec(`INSERT INTO guardrail_exceptions (workspace_id, match_hash, detector, kind, hit_id, reason, created_by, created_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		h.WorkspaceID, h.MatchHash, h.Detector, h.Kind, h.ID, reason, actor, time.Now().UTC())
	if err != nil {
		return GuardrailException{}, fmt.Errorf("allow guardrail hit %d: %w", hitID, err)
	}
	id, _ = res.LastInsertId()
	return s.getGuardrailException(id)
}

// RevokeGuardrailException ends an exception; the row stays as the record.
func (s *Store) RevokeGuardrailException(id int64, actor string) (GuardrailException, error) {
	e, err := s.getGuardrailException(id)
	if err != nil {
		return GuardrailException{}, err
	}
	if e.RevokedAt != nil {
		return e, nil
	}
	if _, err := s.db.Exec(`UPDATE guardrail_exceptions SET revoked_by = ?, revoked_at = ? WHERE id = ?`, actor, time.Now().UTC(), id); err != nil {
		return GuardrailException{}, fmt.Errorf("revoke guardrail exception %d: %w", id, err)
	}
	return s.getGuardrailException(id)
}

const guardrailExceptionCols = `id, workspace_id, match_hash, detector, kind, hit_id, reason, created_by, created_at, revoked_by, revoked_at`

func scanGuardrailException(sc interface{ Scan(...any) error }) (GuardrailException, error) {
	var e GuardrailException
	var revoked sql.NullTime
	if err := sc.Scan(&e.ID, &e.WorkspaceID, &e.MatchHash, &e.Detector, &e.Kind, &e.HitID, &e.Reason, &e.CreatedBy, &e.CreatedAt, &e.RevokedBy, &revoked); err != nil {
		return GuardrailException{}, err
	}
	e.CreatedAt = e.CreatedAt.UTC()
	if revoked.Valid {
		t := revoked.Time.UTC()
		e.RevokedAt = &t
	}
	return e, nil
}

func (s *Store) getGuardrailException(id int64) (GuardrailException, error) {
	e, err := scanGuardrailException(s.db.QueryRow(`SELECT `+guardrailExceptionCols+` FROM guardrail_exceptions WHERE id = ?`, id))
	if err != nil {
		return GuardrailException{}, fmt.Errorf("get guardrail exception %d: %w", id, err)
	}
	return e, nil
}

// ListGuardrailExceptions returns a workspace's exceptions, revoked ones
// included, newest first.
func (s *Store) ListGuardrailExceptions(workspaceID int64) ([]GuardrailException, error) {
	rows, err := s.db.Query(`SELECT `+guardrailExceptionCols+` FROM guardrail_exceptions WHERE workspace_id = ? ORDER BY id DESC`, workspaceID)
	if err != nil {
		return nil, fmt.Errorf("list guardrail exceptions: %w", err)
	}
	defer rows.Close()
	out := []GuardrailException{}
	for rows.Next() {
		e, err := scanGuardrailException(rows)
		if err != nil {
			return nil, fmt.Errorf("list guardrail exceptions: %w", err)
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// GuardrailExcepted returns a lookup over the workspace's live exceptions.
func (s *Store) GuardrailExcepted(workspaceID int64) (guardrail.Excepted, error) {
	rows, err := s.db.Query(`SELECT match_hash FROM guardrail_exceptions WHERE workspace_id = ? AND revoked_at IS NULL`, workspaceID)
	if err != nil {
		return nil, fmt.Errorf("guardrail exceptions: %w", err)
	}
	defer rows.Close()
	set := map[string]bool{}
	for rows.Next() {
		var h string
		if err := rows.Scan(&h); err != nil {
			return nil, fmt.Errorf("guardrail exceptions: %w", err)
		}
		set[h] = true
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return func(h string) bool { return set[h] }, nil
}
