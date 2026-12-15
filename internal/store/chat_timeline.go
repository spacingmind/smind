package store

import (
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/spacingmind/smind/internal/events"
)

// Values of TimelineBoundary.Reason (#1295).
const (
	BoundaryReasonSwitch   = "switch"
	BoundaryReasonFallback = "fallback"
)

// TimelineBoundary is a provider-switch boundary recorded on a chat's
// daemon-owned timeline (#1295). Rewinding to a boundary stamps RewoundAt and
// retires every turn from AfterRunID onward without deleting history.
type TimelineBoundary struct {
	ID                int64      `json:"id"`
	ChatID            int64      `json:"chatId"`
	FromProvider      string     `json:"fromProvider"`
	ToProvider        string     `json:"toProvider"`
	FromModel         string     `json:"fromModel,omitempty"`
	ToModel           string     `json:"toModel,omitempty"`
	BeforeRunID       string     `json:"beforeRunId,omitempty"`
	AfterRunID        string     `json:"afterRunId,omitempty"`
	Reason            string     `json:"reason"`
	CarryMode         string     `json:"carryMode,omitempty"`
	CreatedAt         time.Time  `json:"createdAt"`
	RewoundAt         *time.Time `json:"rewoundAt,omitempty"`
	RewindSeedPending bool       `json:"-"`
}

// RewindResult reports what RewindChatToBoundary changed (#1295).
type RewindResult struct {
	Boundary         TimelineBoundary
	RetiredRunIDs    []string
	RestoredProvider string
	ResumedHandle    bool
	NeedsSeed        bool
	Chat             Chat
}

var (
	// ErrBoundaryNotFound is returned when a boundary id does not exist on the chat.
	ErrBoundaryNotFound = errors.New("timeline boundary not found")
	// ErrBoundaryAlreadyRewound is returned when rewinding a boundary that was already rewound.
	ErrBoundaryAlreadyRewound = errors.New("timeline boundary already rewound")
)

const timelineBoundaryCols = `id, chat_id, from_provider, to_provider, from_model, to_model, before_run_id, after_run_id, reason, carry_mode, created_at, rewound_at, rewind_seed_pending`

func scanTimelineBoundary(row rowScanner) (TimelineBoundary, error) {
	var b TimelineBoundary
	var rewoundAt sql.NullTime
	var seedPending int
	if err := row.Scan(
		&b.ID, &b.ChatID, &b.FromProvider, &b.ToProvider, &b.FromModel, &b.ToModel,
		&b.BeforeRunID, &b.AfterRunID, &b.Reason, &b.CarryMode, &b.CreatedAt, &rewoundAt, &seedPending,
	); err != nil {
		return TimelineBoundary{}, err
	}
	b.RewoundAt = nullToTimePtr(rewoundAt)
	b.RewindSeedPending = seedPending != 0
	return b, nil
}

// SetChatProviderSession stores sessionJSON for (chatID, provider) in
// chat_provider_sessions and mirrors it into chats.agent_session when provider
// is the chat's currently bound provider (#1295).
func (s *Store) SetChatProviderSession(chatID int64, provider, sessionJSON string) error {
	if provider == "" {
		return fmt.Errorf("set chat %d provider session: provider is required", chatID)
	}
	now := time.Now().UTC()
	tx, err := s.db.Begin()
	if err != nil {
		return fmt.Errorf("set chat %d provider session: %w", chatID, err)
	}
	defer tx.Rollback()
	if _, err := tx.Exec(
		`INSERT INTO chat_provider_sessions (chat_id, provider, session_json, updated_at) VALUES (?, ?, ?, ?)
		 ON CONFLICT(chat_id, provider) DO UPDATE SET session_json = excluded.session_json, updated_at = excluded.updated_at`,
		chatID, provider, sessionJSON, now,
	); err != nil {
		return fmt.Errorf("set chat %d provider session %q: %w", chatID, provider, err)
	}
	if _, err := tx.Exec(`UPDATE chats SET agent_session = ? WHERE id = ? AND provider = ?`, sessionJSON, chatID, provider); err != nil {
		return fmt.Errorf("sync chat %d agent session: %w", chatID, err)
	}
	return tx.Commit()
}

// GetChatProviderSession returns the saved session handle JSON for
// (chatID, provider). Falls back to chats.agent_session when the chat is
// currently bound to provider and no per-provider row exists yet.
func (s *Store) GetChatProviderSession(chatID int64, provider string) (string, bool, error) {
	var raw string
	err := s.db.QueryRow(`SELECT session_json FROM chat_provider_sessions WHERE chat_id = ? AND provider = ?`, chatID, provider).Scan(&raw)
	if err == nil && raw != "" {
		return raw, true, nil
	}
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return "", false, fmt.Errorf("get chat %d provider session %q: %w", chatID, provider, err)
	}
	var active sql.NullString
	err = s.db.QueryRow(`SELECT agent_session FROM chats WHERE id = ? AND provider = ?`, chatID, provider).Scan(&active)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("get chat %d active session: %w", chatID, err)
	}
	if !active.Valid || active.String == "" {
		return "", false, nil
	}
	return active.String, true, nil
}

// ListChatProviderSessions returns all saved per-provider session handles of
// chatID, keyed by provider id.
func (s *Store) ListChatProviderSessions(chatID int64) (map[string]string, error) {
	rows, err := s.db.Query(`SELECT provider, session_json FROM chat_provider_sessions WHERE chat_id = ?`, chatID)
	if err != nil {
		return nil, fmt.Errorf("list chat %d provider sessions: %w", chatID, err)
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var prov, js string
		if err := rows.Scan(&prov, &js); err != nil {
			return nil, err
		}
		out[prov] = js
	}
	return out, rows.Err()
}

// DeleteChatProviderSession removes the saved session handle for (chatID, provider).
func (s *Store) DeleteChatProviderSession(chatID int64, provider string) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`DELETE FROM chat_provider_sessions WHERE chat_id = ? AND provider = ?`, chatID, provider); err != nil {
		return fmt.Errorf("delete chat %d provider session %q: %w", chatID, provider, err)
	}
	if _, err := tx.Exec(`UPDATE chats SET agent_session = NULL WHERE id = ? AND provider = ?`, chatID, provider); err != nil {
		return fmt.Errorf("clear chat %d active session: %w", chatID, err)
	}
	return tx.Commit()
}

// CreateTimelineBoundary records a provider-switch boundary on chatID's timeline.
func (s *Store) CreateTimelineBoundary(b TimelineBoundary) (TimelineBoundary, error) {
	if b.Reason == "" {
		b.Reason = BoundaryReasonSwitch
	}
	if b.CreatedAt.IsZero() {
		b.CreatedAt = time.Now().UTC()
	} else {
		b.CreatedAt = b.CreatedAt.UTC()
	}
	err := s.writeJournaled(func(tx *sql.Tx) ([]events.Event, error) {
		res, err := tx.Exec(
			`INSERT INTO chat_timeline_boundaries
			 (chat_id, from_provider, to_provider, from_model, to_model, before_run_id, after_run_id, reason, carry_mode, created_at)
			 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			b.ChatID, b.FromProvider, b.ToProvider, b.FromModel, b.ToModel,
			b.BeforeRunID, b.AfterRunID, b.Reason, b.CarryMode, b.CreatedAt,
		)
		if err != nil {
			return nil, fmt.Errorf("insert timeline boundary: %w", err)
		}
		if b.ID, err = res.LastInsertId(); err != nil {
			return nil, fmt.Errorf("timeline boundary id: %w", err)
		}
		return chatEventTx(tx, events.KindChatUpdated, b.ChatID, map[string]any{"boundary": b.ID}), nil
	})
	if err != nil {
		return TimelineBoundary{}, err
	}
	return b, nil
}

// UpdateTimelineBoundaryCarry updates the carry mode recorded on boundary id.
func (s *Store) UpdateTimelineBoundaryCarry(id int64, carryMode string) error {
	if _, err := s.db.Exec(`UPDATE chat_timeline_boundaries SET carry_mode = ? WHERE id = ?`, carryMode, id); err != nil {
		return fmt.Errorf("update timeline boundary %d carry: %w", id, err)
	}
	return nil
}

// GetTimelineBoundary returns boundary id.
func (s *Store) GetTimelineBoundary(id int64) (TimelineBoundary, error) {
	b, err := scanTimelineBoundary(s.db.QueryRow(`SELECT `+timelineBoundaryCols+` FROM chat_timeline_boundaries WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return TimelineBoundary{}, ErrBoundaryNotFound
	}
	if err != nil {
		return TimelineBoundary{}, fmt.Errorf("get timeline boundary %d: %w", id, err)
	}
	return b, nil
}

// ListTimelineBoundaries returns chatID's recorded provider-switch boundaries,
// oldest first. When includeRewound is false, rewound boundaries are omitted.
func (s *Store) ListTimelineBoundaries(chatID int64, includeRewound bool) ([]TimelineBoundary, error) {
	q := `SELECT ` + timelineBoundaryCols + ` FROM chat_timeline_boundaries WHERE chat_id = ?`
	if !includeRewound {
		q += ` AND rewound_at IS NULL`
	}
	q += ` ORDER BY id ASC`
	rows, err := s.db.Query(q, chatID)
	if err != nil {
		return nil, fmt.Errorf("list timeline boundaries for chat %d: %w", chatID, err)
	}
	defer rows.Close()
	out := make([]TimelineBoundary, 0)
	for rows.Next() {
		b, err := scanTimelineBoundary(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, b)
	}
	return out, rows.Err()
}

// RewindChatToBoundary rewinds chatID back to just before boundaryID (#1295):
//   - Turns from the boundary's AfterRunID onward are retired (runs.retired_at
//     is stamped; rows remain stored, never deleted).
//   - boundaryID and any later boundaries on chatID have rewound_at stamped.
//   - Per-provider session handles for any provider that ran in the retired
//     suffix (plus the boundary's ToProvider) are deleted so stale sessions are
//     never resumed.
//   - The chat's active provider is restored to boundary.FromProvider, with its
//     saved handle restored when still valid; otherwise chats.agent_session is
//     cleared and rewind_seed_pending is marked if active prior turns remain.
func (s *Store) RewindChatToBoundary(chatID, boundaryID int64) (RewindResult, error) {
	var result RewindResult
	now := time.Now().UTC()
	err := s.writeJournaled(func(tx *sql.Tx) ([]events.Event, error) {
		b, err := scanTimelineBoundary(tx.QueryRow(`SELECT `+timelineBoundaryCols+` FROM chat_timeline_boundaries WHERE id = ? AND chat_id = ?`, boundaryID, chatID))
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrBoundaryNotFound
		}
		if err != nil {
			return nil, err
		}
		if b.RewoundAt != nil {
			return nil, ErrBoundaryAlreadyRewound
		}

		rows, err := tx.Query(`SELECT `+runColumns+` FROM runs WHERE purpose = 'user' AND chat_id = ? AND retired_at IS NULL ORDER BY started_at ASC, rowid ASC`, chatID)
		if err != nil {
			return nil, fmt.Errorf("rewind chat %d: list runs: %w", chatID, err)
		}
		var activeRuns []Run
		for rows.Next() {
			r, serr := scanRun(rows)
			if serr != nil {
				rows.Close()
				return nil, serr
			}
			activeRuns = append(activeRuns, r)
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return nil, err
		}
		rows.Close()

		cutIdx := len(activeRuns)
		if b.AfterRunID != "" {
			for i, r := range activeRuns {
				if r.ID == b.AfterRunID {
					cutIdx = i
					break
				}
			}
		}
		if cutIdx == len(activeRuns) && b.BeforeRunID != "" {
			for i, r := range activeRuns {
				if r.ID == b.BeforeRunID {
					cutIdx = i + 1
					break
				}
			}
		}
		if cutIdx == len(activeRuns) && b.AfterRunID == "" && b.BeforeRunID == "" {
			for i, r := range activeRuns {
				if !r.StartedAt.Before(b.CreatedAt) {
					cutIdx = i
					break
				}
			}
		}

		remaining := activeRuns[:cutIdx]
		retired := activeRuns[cutIdx:]
		retiredIDs := make([]string, 0, len(retired))
		retiredProviders := map[string]bool{b.ToProvider: true}
		for _, r := range retired {
			retiredIDs = append(retiredIDs, r.ID)
			retiredProviders[r.Provider] = true
			if _, err := tx.Exec(`UPDATE runs SET retired_at = ? WHERE id = ? AND retired_at IS NULL`, now, r.ID); err != nil {
				return nil, fmt.Errorf("retire run %s: %w", r.ID, err)
			}
		}

		for prov := range retiredProviders {
			if prov == "" {
				continue
			}
			if _, err := tx.Exec(`DELETE FROM chat_provider_sessions WHERE chat_id = ? AND provider = ?`, chatID, prov); err != nil {
				return nil, fmt.Errorf("clear retired session for %q: %w", prov, err)
			}
		}

		var restoredSession sql.NullString
		hasRestoredHandle := false
		if !retiredProviders[b.FromProvider] {
			err := tx.QueryRow(`SELECT session_json FROM chat_provider_sessions WHERE chat_id = ? AND provider = ?`, chatID, b.FromProvider).Scan(&restoredSession)
			if err == nil && restoredSession.Valid && restoredSession.String != "" {
				hasRestoredHandle = true
			} else if err != nil && !errors.Is(err, sql.ErrNoRows) {
				return nil, fmt.Errorf("load restored session for %q: %w", b.FromProvider, err)
			}
		}

		if _, err := tx.Exec(`UPDATE chats SET provider = ?, agent_session = ? WHERE id = ?`, b.FromProvider, restoredSession, chatID); err != nil {
			return nil, fmt.Errorf("restore chat %d provider: %w", chatID, err)
		}

		hasRemainingFinished := false
		for _, r := range remaining {
			if r.FinishedAt != nil {
				hasRemainingFinished = true
				break
			}
		}
		needsSeed := !hasRestoredHandle && hasRemainingFinished
		seedFlag := 0
		if needsSeed {
			seedFlag = 1
		}

		if _, err := tx.Exec(`UPDATE chat_timeline_boundaries SET rewound_at = ?, rewind_seed_pending = 0 WHERE chat_id = ? AND id >= ? AND rewound_at IS NULL`, now, chatID, boundaryID); err != nil {
			return nil, fmt.Errorf("mark boundaries rewound: %w", err)
		}
		if seedFlag == 1 {
			if _, err := tx.Exec(`UPDATE chat_timeline_boundaries SET rewind_seed_pending = 1 WHERE id = ?`, boundaryID); err != nil {
				return nil, fmt.Errorf("mark rewind seed pending: %w", err)
			}
		}

		b.RewoundAt = &now
		b.RewindSeedPending = needsSeed
		result = RewindResult{
			Boundary:         b,
			RetiredRunIDs:    retiredIDs,
			RestoredProvider: b.FromProvider,
			ResumedHandle:    hasRestoredHandle,
			NeedsSeed:        needsSeed,
		}
		return chatEventTx(tx, events.KindChatUpdated, chatID, map[string]any{
			"provider":        b.FromProvider,
			"rewoundBoundary": b.ID,
		}), nil
	})
	if err != nil {
		return RewindResult{}, err
	}
	chat, err := s.GetChat(chatID)
	if err != nil {
		return RewindResult{}, err
	}
	result.Chat = chat
	return result, nil
}

// ClaimRewindSeedPending clears and returns true if chatID has a pending
// post-rewind seed (from a rewind that had to invalidate the restored
// provider's session handle).
func (s *Store) ClaimRewindSeedPending(chatID int64) (bool, error) {
	res, err := s.db.Exec(`UPDATE chat_timeline_boundaries SET rewind_seed_pending = 0 WHERE chat_id = ? AND rewind_seed_pending = 1`, chatID)
	if err != nil {
		return false, fmt.Errorf("claim rewind seed pending %d: %w", chatID, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, err
	}
	return n > 0, nil
}

// UnclaimRewindSeedPending restores the pending rewind seed flag on chatID's
// latest rewound boundary if the seeded run fails before finishing.
func (s *Store) UnclaimRewindSeedPending(chatID int64) error {
	_, err := s.db.Exec(`UPDATE chat_timeline_boundaries SET rewind_seed_pending = 1 WHERE id = (SELECT id FROM chat_timeline_boundaries WHERE chat_id = ? AND rewound_at IS NOT NULL ORDER BY id DESC LIMIT 1)`, chatID)
	return err
}
