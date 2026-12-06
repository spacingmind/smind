package wsapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/spacingmind/smind/internal/runs"
	"github.com/spacingmind/smind/internal/store"
)

// chatCompactionInfo is a compaction as clients see it (#1151): when it
// happened, how many turns it summarised and kept, the size of the view, and
// what the summary omitted. It never carries the seed (chat.compactions with
// includeSeed does, for the one compaction asked about).
type chatCompactionInfo struct {
	ID              int64           `json:"id"`
	CreatedAt       time.Time       `json:"createdAt"`
	Actor           string          `json:"actor"`
	Summary         string          `json:"summary"`
	Seed            string          `json:"seed,omitempty"`
	KeptFromRunID   string          `json:"keptFromRunId"`
	TurnsSummarised int             `json:"turnsSummarised"`
	TurnsKept       int             `json:"turnsKept"`
	SizeBytes       int             `json:"sizeBytes"`
	TokenEstimate   int             `json:"tokenEstimate"`
	Omitted         json.RawMessage `json:"omitted"`
	// Delivered is true once a run started from this view.
	Delivered  bool       `json:"delivered"`
	RestoredAt *time.Time `json:"restoredAt,omitempty"`
	Active     bool       `json:"active"`
}

func compactionInfoOf(c store.ChatCompaction) *chatCompactionInfo {
	om := json.RawMessage(c.OmittedJSON)
	if !json.Valid(om) {
		om = json.RawMessage("{}")
	}
	return &chatCompactionInfo{ID: c.ID, CreatedAt: c.CreatedAt, Actor: c.Actor, Summary: c.Summary, Seed: c.Seed, KeptFromRunID: c.KeptFromRunID,
		TurnsSummarised: c.TurnsSummarised, TurnsKept: c.TurnsKept, SizeBytes: c.SizeBytes, TokenEstimate: c.TokenEstimate, Omitted: om,
		Delivered: c.SeedUsedAt != nil, RestoredAt: c.RestoredAt, Active: c.Active()}
}

func compactErr(m string, err error) error {
	switch {
	case errors.Is(err, runs.ErrNothingToCompact):
		return &rpcCodeError{code: codeInvalid, msg: m + ": " + err.Error(), err: err}
	case errors.Is(err, runs.ErrChatBusy), errors.Is(err, store.ErrCompactionSeedUsed):
		return &rpcCodeError{code: codeConflict, msg: m + ": " + err.Error(), err: err}
	case errors.Is(err, store.ErrCompactionNotActive):
		return &rpcCodeError{code: codeNotFound, msg: m + ": " + err.Error(), err: err}
	}
	return fmt.Errorf("%s: %w", m, err)
}

func compactChatID(m string, raw json.RawMessage, extra any) (int64, error) {
	p := struct {
		ChatID int64 `json:"chatId"`
	}{}
	if err := json.Unmarshal(raw, &p); err != nil || p.ChatID <= 0 {
		return 0, &rpcCodeError{code: codeInvalid, msg: m + ": chatId is required"}
	}
	if extra != nil {
		if err := json.Unmarshal(raw, extra); err != nil {
			return 0, &rpcCodeError{code: codeInvalid, msg: m + ": invalid params"}
		}
	}
	return p.ChatID, nil
}

// handleChatCompact implements chat.compact {chatId, keepTurns?}: summarise the
// chat's older turns into a stored view and keep the newest keepTurns verbatim
// (default chat.compactKeepTurns). The next run starts a fresh provider session
// from that view. History is never deleted. Human only; refused while a run of
// the chat is running.
func handleChatCompact(reg *runs.Registry) handlerFunc {
	const m = "chat.compact"
	return func(ctx context.Context, rc *requestContext, raw json.RawMessage) (any, error) {
		if err := refuseAgent(m, rc); err != nil {
			return nil, err
		}
		var p struct {
			KeepTurns int `json:"keepTurns"`
		}
		chatID, err := compactChatID(m, raw, &p)
		if err != nil {
			return nil, err
		}
		if p.KeepTurns < 0 {
			return nil, &rpcCodeError{code: codeInvalid, msg: m + ": keepTurns must be >= 1"}
		}
		c, err := reg.CompactChat(ctx, chatID, "human", reg.CompactOptions(p.KeepTurns))
		if err != nil {
			return nil, compactErr(m, err)
		}
		return map[string]any{"compaction": compactionInfoOf(c)}, nil
	}
}

// handleChatCompactions implements chat.compactions {chatId, includeSeed?}:
// the chat's compactions, newest first, each with its timeline facts. With
// includeSeed the active one carries the exact text the agent is given.
func handleChatCompactions(db *store.Store) handlerFunc {
	const m = "chat.compactions"
	return func(_ context.Context, rc *requestContext, raw json.RawMessage) (any, error) {
		if err := refuseAgent(m, rc); err != nil {
			return nil, err
		}
		var p struct {
			IncludeSeed bool `json:"includeSeed"`
		}
		chatID, err := compactChatID(m, raw, &p)
		if err != nil {
			return nil, err
		}
		list, err := db.ListChatCompactions(chatID)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", m, err)
		}
		items := make([]*chatCompactionInfo, 0, len(list))
		for _, c := range list {
			if p.IncludeSeed && c.Active() {
				if full, ferr := db.ActiveChatCompaction(chatID); ferr == nil {
					c = full
				}
			}
			items = append(items, compactionInfoOf(c))
		}
		return map[string]any{"items": items}, nil
	}
}

// handleChatCompactRestore implements chat.compactRestore {chatId}: undo the
// chat's active compaction (the provider session it replaced is put back).
// Refused with a conflict once a run started from the compacted view. Human only.
func handleChatCompactRestore(reg *runs.Registry, db *store.Store) handlerFunc {
	const m = "chat.compactRestore"
	return func(_ context.Context, rc *requestContext, raw json.RawMessage) (any, error) {
		if err := refuseAgent(m, rc); err != nil {
			return nil, err
		}
		chatID, err := compactChatID(m, raw, nil)
		if err != nil {
			return nil, err
		}
		if reg.ChatHasRunningRun(chatID) {
			return nil, compactErr(m, runs.ErrChatBusy)
		}
		c, err := db.RestoreChatCompaction(chatID)
		if err != nil {
			return nil, compactErr(m, err)
		}
		return map[string]any{"compaction": compactionInfoOf(c)}, nil
	}
}
