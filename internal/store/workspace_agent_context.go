package store

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"
)

// Workspace agent context limits (#1170).
const (
	// AgentContextDefaultByteCap is the snapshot's default byte cap.
	AgentContextDefaultByteCap = 1536
	// AgentContextMinByteCap and AgentContextMaxByteCap bound the cap a
	// workspace may set.
	AgentContextMinByteCap = 256
	AgentContextMaxByteCap = 8192
	// AgentNotesMaxBytes caps the Human's agent notes.
	AgentNotesMaxBytes = 4096
)

// WorkspaceAgentContext is what a workspace adds to the first prompt of a new
// chat, for every provider (#1170): a small workspace snapshot (git state, a
// two-level tree, the build/test/lint commands found in the repo) and the
// Human's own agent notes. Only the Human edits it (workspace.agentContext.set
// is human-only); agents never see the settings, only the text they produce.
type WorkspaceAgentContext struct {
	// Snapshot switches the snapshot on. On by default (Human decision
	// 2026-12-15); the Human turns it off per workspace.
	Snapshot bool `json:"snapshot"`
	// Git, Tree and Commands pick what the snapshot holds.
	Git      bool `json:"git"`
	Tree     bool `json:"tree"`
	Commands bool `json:"commands"`
	// ByteCap is the snapshot's hard size cap in bytes.
	ByteCap int `json:"byteCap"`
	// Notes is the Human's free text (repo conventions, commands to use,
	// folders not to touch). Delivered whenever it is non-empty, with or
	// without the snapshot.
	Notes string `json:"notes"`
}

// DefaultWorkspaceAgentContext is a workspace's agent context before the
// Human changes it: snapshot on, every section picked, default cap, no notes.
func DefaultWorkspaceAgentContext() WorkspaceAgentContext {
	return WorkspaceAgentContext{Snapshot: true, Git: true, Tree: true, Commands: true, ByteCap: AgentContextDefaultByteCap}
}

// Normalize fills a zero cap with the default and trims the notes.
func (c WorkspaceAgentContext) Normalize() WorkspaceAgentContext {
	if c.ByteCap == 0 {
		c.ByteCap = AgentContextDefaultByteCap
	}
	c.Notes = strings.TrimSpace(strings.ReplaceAll(c.Notes, "\r\n", "\n"))
	return c
}

// ValidateWorkspaceAgentContext checks a normalized agent context.
func ValidateWorkspaceAgentContext(c WorkspaceAgentContext) error {
	if c.ByteCap < AgentContextMinByteCap || c.ByteCap > AgentContextMaxByteCap {
		return fmt.Errorf("byteCap must be between %d and %d bytes", AgentContextMinByteCap, AgentContextMaxByteCap)
	}
	if len(c.Notes) > AgentNotesMaxBytes {
		return fmt.Errorf("agent notes are %d bytes; the limit is %d", len(c.Notes), AgentNotesMaxBytes)
	}
	if !utf8.ValidString(c.Notes) {
		return fmt.Errorf("agent notes must be valid UTF-8")
	}
	return nil
}

// GetWorkspaceAgentContext returns the workspace's agent context; a workspace
// that never saved one gets DefaultWorkspaceAgentContext.
func (s *Store) GetWorkspaceAgentContext(id int64) (WorkspaceAgentContext, error) {
	var raw sql.NullString
	if err := s.db.QueryRow(`SELECT agent_context FROM workspaces WHERE id = ?`, id).Scan(&raw); err != nil {
		return WorkspaceAgentContext{}, fmt.Errorf("get workspace %d agent context: %w", id, err)
	}
	c := DefaultWorkspaceAgentContext()
	if raw.Valid && strings.TrimSpace(raw.String) != "" {
		if err := json.Unmarshal([]byte(raw.String), &c); err != nil {
			return WorkspaceAgentContext{}, fmt.Errorf("get workspace %d agent context: decode: %w", id, err)
		}
	}
	return c.Normalize(), nil
}

// SetWorkspaceAgentContext replaces the workspace's agent context (#1170).
func (s *Store) SetWorkspaceAgentContext(id int64, c WorkspaceAgentContext) (WorkspaceAgentContext, error) {
	c = c.Normalize()
	if err := ValidateWorkspaceAgentContext(c); err != nil {
		return WorkspaceAgentContext{}, err
	}
	b, err := json.Marshal(c)
	if err != nil {
		return WorkspaceAgentContext{}, fmt.Errorf("encode agent context: %w", err)
	}
	res, err := s.db.Exec(`UPDATE workspaces SET agent_context = ?, updated_at = ? WHERE id = ?`, string(b), time.Now().UTC(), id)
	if err != nil {
		return WorkspaceAgentContext{}, fmt.Errorf("set workspace %d agent context: %w", id, err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return WorkspaceAgentContext{}, fmt.Errorf("set workspace %d agent context: %w", id, sql.ErrNoRows)
	}
	return c, nil
}
