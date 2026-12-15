package store

import (
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/spacingmind/smind/internal/events"
)

// ChatCompaction is one compaction of a chat (#1151): a summary of its older
// turns plus the recent turns verbatim, delivered once to the fresh provider
// session the next run starts. It is a view over the chat's history; runs and
// run_events are never touched.
type ChatCompaction struct {
	ID        int64
	ChatID    int64
	CreatedAt time.Time
	Actor     string // "human" | "auto"
	// Summary is the summary of the older turns alone; Seed is the whole text
	// the next run prepends (summary and kept turns, with its framing).
	Summary         string
	Seed            string
	KeptFromRunID   string
	TurnsSummarised int
	TurnsKept       int
	SizeBytes       int
	TokenEstimate   int
	// OmittedJSON counts what the summary left out: {"toolCalls":n,
	// "toolFailures":n,"permissionDecisions":n}.
	OmittedJSON string
	// PrevAgentSession is the provider session handle this compaction replaced.
	PrevAgentSession *string
	SeedUsedAt       *time.Time
	RestoredAt       *time.Time
	SupersededAt     *time.Time
}

// Active reports whether the compaction is the chat's current view.
func (c ChatCompaction) Active() bool { return c.RestoredAt == nil && c.SupersededAt == nil }

var (
	// ErrCompactionNotActive is returned by a restore when the chat has no
	// active compaction.
	ErrCompactionNotActive = errors.New("chat has no active compaction")
	// ErrCompactionSeedUsed is returned by a restore once a run has started
	// from the compacted view: the provider's replaced session lacks the turns
	// since, so putting it back would drop them from the agent's context.
	ErrCompactionSeedUsed = errors.New("a run already started from the compacted view")
)

const chatCompactionCols = `id, chat_id, created_at, actor, summary, seed, kept_from_run_id, turns_summarised, turns_kept, size_bytes, token_estimate, omitted_json, prev_agent_session, seed_used_at, restored_at, superseded_at`

func scanChatCompaction(row rowScanner) (ChatCompaction, error) {
	var c ChatCompaction
	var prev sql.NullString
	var used, restored, superseded sql.NullTime
	if err := row.Scan(&c.ID, &c.ChatID, &c.CreatedAt, &c.Actor, &c.Summary, &c.Seed, &c.KeptFromRunID, &c.TurnsSummarised, &c.TurnsKept, &c.SizeBytes, &c.TokenEstimate, &c.OmittedJSON, &prev, &used, &restored, &superseded); err != nil {
		return ChatCompaction{}, err
	}
	c.PrevAgentSession = nullToStringPtr(prev)
	c.SeedUsedAt = nullToTimePtr(used)
	c.RestoredAt = nullToTimePtr(restored)
	c.SupersededAt = nullToTimePtr(superseded)
	return c, nil
}

// CreateChatCompaction stores c as chatID's active compaction and clears the
// chat's provider session handle, so the next run starts a fresh session that
// is given c.Seed. The replaced handle is kept on the row (a restore puts it
// back). A compaction already active is superseded: when its seed was never
// used, the handle it had replaced is the one carried on. Nothing about the
// chat's runs changes. The chat's journal row is a chat.updated.
func (s *Store) CreateChatCompaction(c ChatCompaction) (ChatCompaction, error) {
	if c.Actor == "" {
		c.Actor = "human"
	}
	if c.OmittedJSON == "" {
		c.OmittedJSON = "{}"
	}
	now := time.Now().UTC()
	c.CreatedAt = now
	err := s.writeJournaled(func(tx *sql.Tx) ([]events.Event, error) {
		var session sql.NullString
		if err := tx.QueryRow(`SELECT agent_session FROM chats WHERE id = ?`, c.ChatID).Scan(&session); err != nil {
			return nil, fmt.Errorf("compact chat %d: %w", c.ChatID, err)
		}
		prev := nullToStringPtr(session)
		old, err := scanChatCompaction(tx.QueryRow(`SELECT `+chatCompactionCols+` FROM chat_compactions WHERE chat_id = ? AND restored_at IS NULL AND superseded_at IS NULL ORDER BY id DESC LIMIT 1`, c.ChatID))
		switch {
		case err == nil:
			if old.SeedUsedAt == nil {
				prev = old.PrevAgentSession
			}
			if _, err := tx.Exec(`UPDATE chat_compactions SET superseded_at = ? WHERE id = ?`, now, old.ID); err != nil {
				return nil, fmt.Errorf("supersede compaction %d: %w", old.ID, err)
			}
		case errors.Is(err, sql.ErrNoRows):
		default:
			return nil, fmt.Errorf("read active compaction: %w", err)
		}
		c.PrevAgentSession = prev
		res, err := tx.Exec(`INSERT INTO chat_compactions (chat_id, created_at, actor, summary, seed, kept_from_run_id, turns_summarised, turns_kept, size_bytes, token_estimate, omitted_json, prev_agent_session) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			c.ChatID, now, c.Actor, c.Summary, c.Seed, c.KeptFromRunID, c.TurnsSummarised, c.TurnsKept, c.SizeBytes, c.TokenEstimate, c.OmittedJSON, prev)
		if err != nil {
			return nil, fmt.Errorf("insert compaction: %w", err)
		}
		if c.ID, err = res.LastInsertId(); err != nil {
			return nil, fmt.Errorf("compaction id: %w", err)
		}
		if _, err := tx.Exec(`UPDATE chats SET agent_session = NULL WHERE id = ?`, c.ChatID); err != nil {
			return nil, fmt.Errorf("clear chat session: %w", err)
		}
		if _, err := tx.Exec(`DELETE FROM chat_provider_sessions WHERE chat_id = ? AND provider = (SELECT provider FROM chats WHERE id = ?)`, c.ChatID, c.ChatID); err != nil {
			return nil, fmt.Errorf("clear chat provider session: %w", err)
		}
		return chatEventTx(tx, events.KindChatUpdated, c.ChatID, map[string]any{"compaction": c.ID}), nil
	})
	if err != nil {
		return ChatCompaction{}, err
	}
	return c, nil
}

// ActiveChatCompaction returns chatID's active compaction, or sql.ErrNoRows.
func (s *Store) ActiveChatCompaction(chatID int64) (ChatCompaction, error) {
	return scanChatCompaction(s.db.QueryRow(`SELECT `+chatCompactionCols+` FROM chat_compactions WHERE chat_id = ? AND restored_at IS NULL AND superseded_at IS NULL ORDER BY id DESC LIMIT 1`, chatID))
}

// ListChatCompactions returns chatID's compactions, newest first, without the
// seeds (they can be large and a listing never needs them).
func (s *Store) ListChatCompactions(chatID int64) ([]ChatCompaction, error) {
	rows, err := s.db.Query(`SELECT id, chat_id, created_at, actor, summary, '', kept_from_run_id, turns_summarised, turns_kept, size_bytes, token_estimate, omitted_json, prev_agent_session, seed_used_at, restored_at, superseded_at FROM chat_compactions WHERE chat_id = ? ORDER BY id DESC`, chatID)
	if err != nil {
		return nil, fmt.Errorf("list compactions of chat %d: %w", chatID, err)
	}
	defer rows.Close()
	out := []ChatCompaction{}
	for rows.Next() {
		c, err := scanChatCompaction(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// RestoreChatCompaction undoes chatID's active compaction: the provider
// session it replaced is put back and the view is dropped. Refused with
// ErrCompactionSeedUsed once a run started from the compacted view, and with
// ErrCompactionNotActive when none is active. History is never involved.
func (s *Store) RestoreChatCompaction(chatID int64) (ChatCompaction, error) {
	var out ChatCompaction
	err := s.writeJournaled(func(tx *sql.Tx) ([]events.Event, error) {
		c, err := scanChatCompaction(tx.QueryRow(`SELECT `+chatCompactionCols+` FROM chat_compactions WHERE chat_id = ? AND restored_at IS NULL AND superseded_at IS NULL ORDER BY id DESC LIMIT 1`, chatID))
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrCompactionNotActive
		}
		if err != nil {
			return nil, err
		}
		if c.SeedUsedAt != nil {
			return nil, ErrCompactionSeedUsed
		}
		now := time.Now().UTC()
		if _, err := tx.Exec(`UPDATE chat_compactions SET restored_at = ? WHERE id = ?`, now, c.ID); err != nil {
			return nil, fmt.Errorf("restore compaction: %w", err)
		}
		if _, err := tx.Exec(`UPDATE chats SET agent_session = ? WHERE id = ?`, c.PrevAgentSession, chatID); err != nil {
			return nil, fmt.Errorf("restore chat session: %w", err)
		}
		if c.PrevAgentSession != nil && *c.PrevAgentSession != "" {
			var prov sql.NullString
			if err := tx.QueryRow(`SELECT provider FROM chats WHERE id = ?`, chatID).Scan(&prov); err == nil && prov.Valid && prov.String != "" {
				if _, err := tx.Exec(
					`INSERT INTO chat_provider_sessions (chat_id, provider, session_json, updated_at) VALUES (?, ?, ?, ?)
					 ON CONFLICT(chat_id, provider) DO UPDATE SET session_json = excluded.session_json, updated_at = excluded.updated_at`,
					chatID, prov.String, *c.PrevAgentSession, now,
				); err != nil {
					return nil, fmt.Errorf("restore chat provider session: %w", err)
				}
			}
		}
		c.RestoredAt = &now
		out = c
		return chatEventTx(tx, events.KindChatUpdated, chatID, map[string]any{"compactionRestored": c.ID}), nil
	})
	return out, err
}

// ClaimChatCompactionSeed returns the seed of chatID's active compaction the
// first time it is asked for and marks it used; every later call (and a chat
// with no active compaction) gets "", false. One conditional UPDATE, so two
// runs racing for the chat cannot both receive the seed.
func (s *Store) ClaimChatCompactionSeed(chatID int64, now time.Time) (string, bool, error) {
	var seed string
	err := s.db.QueryRow(`UPDATE chat_compactions SET seed_used_at = ? WHERE id = (SELECT id FROM chat_compactions WHERE chat_id = ? AND restored_at IS NULL AND superseded_at IS NULL ORDER BY id DESC LIMIT 1) AND seed_used_at IS NULL AND seed <> '' RETURNING seed`, now.UTC(), chatID).Scan(&seed)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("claim compaction seed %d: %w", chatID, err)
	}
	return seed, true, nil
}

// UnclaimChatCompactionSeed gives a claimed seed back, for a first run that
// failed, so the retry carries the summary again.
func (s *Store) UnclaimChatCompactionSeed(chatID int64) error {
	if _, err := s.db.Exec(`UPDATE chat_compactions SET seed_used_at = NULL WHERE id = (SELECT id FROM chat_compactions WHERE chat_id = ? AND restored_at IS NULL AND superseded_at IS NULL ORDER BY id DESC LIMIT 1)`, chatID); err != nil {
		return fmt.Errorf("unclaim compaction seed %d: %w", chatID, err)
	}
	return nil
}

// ListActiveChatCompactionsByTask returns the active compaction of each of a
// task's chats by chat id, without the seeds.
func (s *Store) ListActiveChatCompactionsByTask(taskID int64) (map[int64]ChatCompaction, error) {
	rows, err := s.db.Query(`SELECT k.id, k.chat_id, k.created_at, k.actor, k.summary, '', k.kept_from_run_id, k.turns_summarised, k.turns_kept, k.size_bytes, k.token_estimate, k.omitted_json, k.prev_agent_session, k.seed_used_at, k.restored_at, k.superseded_at
		FROM chat_compactions k JOIN chats c ON c.id = k.chat_id WHERE c.task_id = ? AND k.restored_at IS NULL AND k.superseded_at IS NULL`, taskID)
	if err != nil {
		return nil, fmt.Errorf("list compactions for task %d: %w", taskID, err)
	}
	defer rows.Close()
	out := map[int64]ChatCompaction{}
	for rows.Next() {
		c, err := scanChatCompaction(rows)
		if err != nil {
			return nil, err
		}
		out[c.ChatID] = c
	}
	return out, rows.Err()
}
