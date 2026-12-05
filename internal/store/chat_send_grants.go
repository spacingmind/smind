package store

import (
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// ChatSendGrant is a human-issued, revocable right for one supervisor
// task/profile to submit follow-ups to one named existing chat in the same
// workspace (Discussion #1202 / Issue #1203). It authorizes only run.start
// (queue/start) on that chat.
type ChatSendGrant struct {
	ID                  int64      `json:"id"`
	WorkspaceID         int64      `json:"workspaceId"`
	SupervisorTaskID    int64      `json:"supervisorTaskId"`
	SupervisorProfileID int64      `json:"supervisorProfileId"`
	TargetTaskID        int64      `json:"targetTaskId"`
	TargetChatID        int64      `json:"targetChatId"`
	CreatedAt           time.Time  `json:"createdAt"`
	RevokedAt           *time.Time `json:"revokedAt,omitempty"`
}

// Active reports whether the grant has not been revoked.
func (g ChatSendGrant) Active() bool { return g.RevokedAt == nil }

func scanChatSendGrant(row rowScanner) (ChatSendGrant, error) {
	var g ChatSendGrant
	var revokedAt sql.NullTime
	if err := row.Scan(&g.ID, &g.WorkspaceID, &g.SupervisorTaskID, &g.SupervisorProfileID, &g.TargetTaskID, &g.TargetChatID, &g.CreatedAt, &revokedAt); err != nil {
		return ChatSendGrant{}, err
	}
	if revokedAt.Valid {
		t := revokedAt.Time
		g.RevokedAt = &t
	}
	return g, nil
}

const chatSendGrantCols = `id, workspace_id, supervisor_task_id, supervisor_profile_id, target_task_id, target_chat_id, created_at, revoked_at`

var (
	// ErrChatSendGrantNotFound is returned when a grant id does not exist.
	ErrChatSendGrantNotFound = errors.New("chat send grant not found")
	// ErrChatSendGrantConflict is returned when the grant's referenced rows
	// are missing or do not belong to the same workspace/task relationship.
	ErrChatSendGrantConflict = errors.New("chat send grant conflicts with task/chat/workspace")
)

// CreateChatSendGrant creates a human-issued send grant. It validates that the
// supervisor task and target task are in the same workspace, the chat belongs
// to the target task, and the profile exists. An existing active grant for the
// same tuple is returned unchanged.
func (s *Store) CreateChatSendGrant(supervisorTaskID, supervisorProfileID, targetTaskID, targetChatID int64) (ChatSendGrant, error) {
	sup, err := s.GetTask(supervisorTaskID)
	if err != nil {
		return ChatSendGrant{}, fmt.Errorf("create chat send grant: supervisor task: %w", err)
	}
	tgt, err := s.GetTask(targetTaskID)
	if err != nil {
		return ChatSendGrant{}, fmt.Errorf("create chat send grant: target task: %w", err)
	}
	if sup.WorkspaceID != tgt.WorkspaceID {
		return ChatSendGrant{}, fmt.Errorf("create chat send grant: %w: supervisor and target tasks must be in the same workspace", ErrChatSendGrantConflict)
	}
	chat, err := s.GetChat(targetChatID)
	if err != nil {
		return ChatSendGrant{}, fmt.Errorf("create chat send grant: target chat: %w", err)
	}
	if chat.TaskID != targetTaskID {
		return ChatSendGrant{}, fmt.Errorf("create chat send grant: %w: chat %d does not belong to task %d", ErrChatSendGrantConflict, targetChatID, targetTaskID)
	}
	if _, err := s.GetAgentProfile(supervisorProfileID); err != nil {
		return ChatSendGrant{}, fmt.Errorf("create chat send grant: supervisor profile: %w", err)
	}
	if existing, ok, err := s.activeChatSendGrant(supervisorTaskID, supervisorProfileID, targetTaskID, targetChatID); err != nil {
		return ChatSendGrant{}, err
	} else if ok {
		return existing, nil
	}
	now := time.Now().UTC()
	res, err := s.db.Exec(`INSERT INTO chat_send_grants (workspace_id, supervisor_task_id, supervisor_profile_id, target_task_id, target_chat_id, created_at, revoked_at)
		VALUES (?, ?, ?, ?, ?, ?, NULL)`, sup.WorkspaceID, supervisorTaskID, supervisorProfileID, targetTaskID, targetChatID, now)
	if err != nil {
		return ChatSendGrant{}, fmt.Errorf("create chat send grant: %w", err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		return ChatSendGrant{}, fmt.Errorf("create chat send grant id: %w", err)
	}
	return ChatSendGrant{ID: id, WorkspaceID: sup.WorkspaceID, SupervisorTaskID: supervisorTaskID, SupervisorProfileID: supervisorProfileID, TargetTaskID: targetTaskID, TargetChatID: targetChatID, CreatedAt: now}, nil
}

// GetChatSendGrant returns a grant by id.
func (s *Store) GetChatSendGrant(id int64) (ChatSendGrant, error) {
	row := s.db.QueryRow(`SELECT `+chatSendGrantCols+` FROM chat_send_grants WHERE id = ?`, id)
	g, err := scanChatSendGrant(row)
	if errors.Is(err, sql.ErrNoRows) {
		return ChatSendGrant{}, fmt.Errorf("get chat send grant %d: %w", id, ErrChatSendGrantNotFound)
	}
	if err != nil {
		return ChatSendGrant{}, fmt.Errorf("get chat send grant %d: %w", id, err)
	}
	return g, nil
}

// RevokeChatSendGrant marks a grant revoked. Revoking an already-revoked grant
// is a no-op.
func (s *Store) RevokeChatSendGrant(id int64) (ChatSendGrant, error) {
	now := time.Now().UTC()
	if _, err := s.db.Exec(`UPDATE chat_send_grants SET revoked_at = ? WHERE id = ? AND revoked_at IS NULL`, now, id); err != nil {
		return ChatSendGrant{}, fmt.Errorf("revoke chat send grant %d: %w", id, err)
	}
	return s.GetChatSendGrant(id)
}

// ActiveChatSendGrant returns the active grant for the exact tuple, if any.
func (s *Store) ActiveChatSendGrant(supervisorTaskID, supervisorProfileID, targetTaskID, targetChatID int64) (ChatSendGrant, bool, error) {
	return s.activeChatSendGrant(supervisorTaskID, supervisorProfileID, targetTaskID, targetChatID)
}

func (s *Store) activeChatSendGrant(supervisorTaskID, supervisorProfileID, targetTaskID, targetChatID int64) (ChatSendGrant, bool, error) {
	row := s.db.QueryRow(`SELECT `+chatSendGrantCols+` FROM chat_send_grants
		WHERE supervisor_task_id = ? AND supervisor_profile_id = ? AND target_task_id = ? AND target_chat_id = ? AND revoked_at IS NULL
		ORDER BY id DESC LIMIT 1`, supervisorTaskID, supervisorProfileID, targetTaskID, targetChatID)
	g, err := scanChatSendGrant(row)
	if errors.Is(err, sql.ErrNoRows) {
		return ChatSendGrant{}, false, nil
	}
	if err != nil {
		return ChatSendGrant{}, false, fmt.Errorf("lookup chat send grant: %w", err)
	}
	return g, true, nil
}

// ListChatSendGrants returns grants for a target chat (all, including revoked,
// newest first).
func (s *Store) ListChatSendGrants(targetChatID int64) ([]ChatSendGrant, error) {
	rows, err := s.db.Query(`SELECT `+chatSendGrantCols+` FROM chat_send_grants WHERE target_chat_id = ? ORDER BY id DESC`, targetChatID)
	if err != nil {
		return nil, fmt.Errorf("list chat send grants: %w", err)
	}
	defer rows.Close()
	out := []ChatSendGrant{}
	for rows.Next() {
		g, err := scanChatSendGrant(rows)
		if err != nil {
			return nil, fmt.Errorf("scan chat send grant: %w", err)
		}
		out = append(out, g)
	}
	return out, rows.Err()
}
