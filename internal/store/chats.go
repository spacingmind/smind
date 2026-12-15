package store

import (
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/spacingmind/smind/internal/events"
)

// CreateChat inserts a new chat under taskID, stamping created_at. provider
// and agent_session start NULL -- provider binds on the chat's first run
// (see BindChatProvider), agent_session is P2's to populate.
func (s *Store) CreateChat(taskID int64, title string) (Chat, error) {
	return s.CreateChatWithSeed(taskID, title, false)
}

// CreateChatWithSeed persists the opt-out atomically with the new chat.
func (s *Store) CreateChatWithSeed(taskID int64, title string, noSeed bool) (Chat, error) {
	now := time.Now().UTC()
	var id int64
	err := s.writeJournaled(func(tx *sql.Tx) ([]events.Event, error) {
		res, err := tx.Exec(
			`INSERT INTO chats (task_id, title, provider, agent_session, created_at) VALUES (?, ?, NULL, NULL, ?)`,
			taskID, title, now,
		)
		if err != nil {
			return nil, fmt.Errorf("insert chat: %w", err)
		}
		if id, err = res.LastInsertId(); err != nil {
			return nil, fmt.Errorf("chat id: %w", err)
		}
		if _, err := tx.Exec(`INSERT INTO chat_handoff_seeds (chat_id, no_seed) VALUES (?, ?)`, id, noSeed); err != nil {
			return nil, err
		}
		return chatEventTx(tx, events.KindChatCreated, id, nil), nil
	})
	if err != nil {
		return Chat{}, err
	}
	return Chat{ID: id, TaskID: taskID, Title: title, CreatedAt: now}, nil
}

// GetChat returns the chat with the given id.
func (s *Store) GetChat(id int64) (Chat, error) {
	row := s.db.QueryRow(
		`SELECT id, task_id, title, provider, agent_session, created_at, archived_at, learn_watermark, learn_pending FROM chats WHERE id = ?`, id,
	)
	c, err := scanChat(row)
	if err != nil {
		return Chat{}, fmt.Errorf("get chat %d: %w", id, err)
	}
	return c, nil
}

// ListChatsByTask returns taskID's chats ordered by id (oldest -- and so the
// task's default chat, see workspace.Manager.DefaultChat -- first).
// includeArchived controls whether archived chats are included.
func (s *Store) ListChatsByTask(taskID int64, includeArchived bool) ([]Chat, error) {
	query := `SELECT id, task_id, title, provider, agent_session, created_at, archived_at, learn_watermark, learn_pending FROM chats WHERE task_id = ?`
	if !includeArchived {
		query += ` AND archived_at IS NULL`
	}
	query += ` ORDER BY id`

	rows, err := s.db.Query(query, taskID)
	if err != nil {
		return nil, fmt.Errorf("list chats for task %d: %w", taskID, err)
	}
	defer rows.Close()

	chats := make([]Chat, 0)
	for rows.Next() {
		c, err := scanChat(rows)
		if err != nil {
			return nil, fmt.Errorf("scan chat: %w", err)
		}
		chats = append(chats, c)
	}
	return chats, rows.Err()
}

// RenameChat sets a chat's title and returns the updated row. Renaming a
// nonexistent id is a clear not-found error (via GetChat), never a silent
// no-op.
func (s *Store) RenameChat(id int64, title string) (Chat, error) {
	if _, err := s.GetChat(id); err != nil {
		return Chat{}, fmt.Errorf("rename chat %d: %w", id, err)
	}
	if err := s.writeJournaled(func(tx *sql.Tx) ([]events.Event, error) {
		if _, err := tx.Exec(`UPDATE chats SET title = ? WHERE id = ?`, title, id); err != nil {
			return nil, err
		}
		return chatEventTx(tx, events.KindChatUpdated, id, nil), nil
	}); err != nil {
		return Chat{}, fmt.Errorf("rename chat %d: %w", id, err)
	}
	return s.GetChat(id)
}

// ArchiveChat stamps archived_at and returns the updated row. Calling it
// again on an already-archived chat is a no-op (matching ArchiveTask): the
// WHERE clause matches no rows, so archived_at is left as the first
// archival time.
func (s *Store) ArchiveChat(id int64) (Chat, error) {
	now := time.Now().UTC()
	if err := s.writeJournaled(func(tx *sql.Tx) ([]events.Event, error) {
		res, err := tx.Exec(`UPDATE chats SET archived_at = ? WHERE id = ? AND archived_at IS NULL`, now, id)
		if err != nil {
			return nil, err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return nil, nil // already archived: no transition
		}
		return chatEventTx(tx, events.KindChatArchived, id, nil), nil
	}); err != nil {
		return Chat{}, fmt.Errorf("archive chat %d: %w", id, err)
	}
	return s.GetChat(id)
}

// BindChatProvider sets a chat's provider the first time it runs, and is a
// no-op if the chat is already bound -- callers (internal/runs.Registry.Start)
// are responsible for checking a bound chat's existing provider matches the
// requested one *before* calling this; this method itself never overwrites
// an already-set provider, so it's safe to call unconditionally on every
// first-run path without racing a concurrent bind onto a different value.
func (s *Store) BindChatProvider(id int64, provider string) (Chat, error) {
	if err := s.writeJournaled(func(tx *sql.Tx) ([]events.Event, error) {
		res, err := tx.Exec(`UPDATE chats SET provider = ? WHERE id = ? AND provider IS NULL`, provider, id)
		if err != nil {
			return nil, err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return nil, nil // already bound: no transition
		}
		return chatEventTx(tx, events.KindChatUpdated, id, map[string]any{"provider": provider}), nil
	}); err != nil {
		return Chat{}, fmt.Errorf("bind chat %d provider: %w", id, err)
	}
	return s.GetChat(id)
}

// SwitchChatProvider rebinds a chat to provider for its next turn (#1295).
// The outgoing provider's session handle is preserved in chat_provider_sessions
// so switching back can resume it; if the target provider already has a saved
// handle for this chat, chats.agent_session is set to it, otherwise NULL. The
// update is conditional on the chat currently being bound to from, so a stale
// or racing switch cannot clobber a different state. It returns the chat as it
// was before the switch so a caller can roll it back if the send fails after
// the provider was applied.
func (s *Store) SwitchChatProvider(id int64, from, to string) (Chat, error) {
	before, err := s.GetChat(id)
	if err != nil {
		return Chat{}, fmt.Errorf("switch chat %d provider: %w", id, err)
	}
	if before.Provider == nil || *before.Provider != from {
		return Chat{}, fmt.Errorf("switch chat %d provider: chat is bound to %v, not %q", id, before.Provider, from)
	}
	if from == to {
		return before, nil
	}
	now := time.Now().UTC()
	err = s.writeJournaled(func(tx *sql.Tx) ([]events.Event, error) {
		if before.AgentSession != nil && *before.AgentSession != "" {
			if _, err := tx.Exec(
				`INSERT INTO chat_provider_sessions (chat_id, provider, session_json, updated_at) VALUES (?, ?, ?, ?)
				 ON CONFLICT(chat_id, provider) DO UPDATE SET session_json = excluded.session_json, updated_at = excluded.updated_at`,
				id, from, *before.AgentSession, now,
			); err != nil {
				return nil, fmt.Errorf("save chat %d session for %q: %w", id, from, err)
			}
		}
		var nextSession sql.NullString
		err := tx.QueryRow(`SELECT session_json FROM chat_provider_sessions WHERE chat_id = ? AND provider = ?`, id, to).Scan(&nextSession)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return nil, fmt.Errorf("load chat %d session for %q: %w", id, to, err)
		}
		res, err := tx.Exec(`UPDATE chats SET provider = ?, agent_session = ? WHERE id = ? AND provider = ?`, to, nextSession, id, from)
		if err != nil {
			return nil, fmt.Errorf("switch chat %d provider: %w", id, err)
		}
		n, err := res.RowsAffected()
		if err != nil {
			return nil, fmt.Errorf("switch chat %d provider rows: %w", id, err)
		}
		if n == 0 {
			return nil, fmt.Errorf("switch chat %d provider: chat changed concurrently", id)
		}
		return chatEventTx(tx, events.KindChatUpdated, id, map[string]any{"provider": to}), nil
	})
	if err != nil {
		return Chat{}, err
	}
	return before, nil
}

// RestoreChatProvider undoes a SwitchChatProvider after a failed send. It only
// restores when the chat is still bound to switchedTo, so it never clobbers a
// later, successful switch.
func (s *Store) RestoreChatProvider(id int64, switchedTo string, prev Chat) error {
	var prevProvider any
	if prev.Provider != nil {
		prevProvider = *prev.Provider
	}
	var prevSession any
	if prev.AgentSession != nil {
		prevSession = *prev.AgentSession
	}
	_, err := s.db.Exec(`UPDATE chats SET provider = ?, agent_session = ? WHERE id = ? AND provider = ?`, prevProvider, prevSession, id, switchedTo)
	if err != nil {
		return fmt.Errorf("restore chat %d provider: %w", id, err)
	}
	return nil
}

// SetChatAgentSession stores sessionJSON (an opaque, provider-native session
// handle -- see Chat.AgentSession's doc comment) on chatID, overwriting any
// previous value and mirroring it into chat_provider_sessions for the chat's
// current provider (#1295).
func (s *Store) SetChatAgentSession(chatID int64, sessionJSON string) (Chat, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return Chat{}, fmt.Errorf("set chat %d agent session: %w", chatID, err)
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`UPDATE chats SET agent_session = ? WHERE id = ?`, sessionJSON, chatID); err != nil {
		return Chat{}, fmt.Errorf("set chat %d agent session: %w", chatID, err)
	}
	var provider sql.NullString
	if err := tx.QueryRow(`SELECT provider FROM chats WHERE id = ?`, chatID).Scan(&provider); err == nil && provider.Valid && provider.String != "" {
		if _, err := tx.Exec(
			`INSERT INTO chat_provider_sessions (chat_id, provider, session_json, updated_at) VALUES (?, ?, ?, ?)
			 ON CONFLICT(chat_id, provider) DO UPDATE SET session_json = excluded.session_json, updated_at = excluded.updated_at`,
			chatID, provider.String, sessionJSON, time.Now().UTC(),
		); err != nil {
			return Chat{}, fmt.Errorf("set chat %d provider session: %w", chatID, err)
		}
	}
	if err := tx.Commit(); err != nil {
		return Chat{}, fmt.Errorf("set chat %d agent session commit: %w", chatID, err)
	}
	return s.GetChat(chatID)
}

func scanChat(row rowScanner) (Chat, error) {
	var c Chat
	var provider, agentSession sql.NullString
	var archivedAt sql.NullTime

	if err := row.Scan(&c.ID, &c.TaskID, &c.Title, &provider, &agentSession, &c.CreatedAt, &archivedAt, &c.LearnWatermark, &c.LearnPending); err != nil {
		return Chat{}, err
	}
	c.Provider = nullToStringPtr(provider)
	c.AgentSession = nullToStringPtr(agentSession)
	c.ArchivedAt = nullToTimePtr(archivedAt)
	return c, nil
}
