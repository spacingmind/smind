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

// chatBoundaryInfo is a provider-switch boundary on a chat's daemon-owned
// timeline (#1295), returned by chat.boundaries and chat.rewind.
type chatBoundaryInfo struct {
	ID           int64      `json:"id"`
	ChatID       int64      `json:"chatId"`
	FromProvider string     `json:"fromProvider"`
	ToProvider   string     `json:"toProvider"`
	FromModel    string     `json:"fromModel,omitempty"`
	ToModel      string     `json:"toModel,omitempty"`
	BeforeRunID  string     `json:"beforeRunId,omitempty"`
	AfterRunID   string     `json:"afterRunId,omitempty"`
	Reason       string     `json:"reason"`
	CarryMode    string     `json:"carryMode,omitempty"`
	CreatedAt    time.Time  `json:"createdAt"`
	RewoundAt    *time.Time `json:"rewoundAt,omitempty"`
}

func boundaryInfoOf(b store.TimelineBoundary) chatBoundaryInfo {
	return chatBoundaryInfo{
		ID:           b.ID,
		ChatID:       b.ChatID,
		FromProvider: b.FromProvider,
		ToProvider:   b.ToProvider,
		FromModel:    b.FromModel,
		ToModel:      b.ToModel,
		BeforeRunID:  b.BeforeRunID,
		AfterRunID:   b.AfterRunID,
		Reason:       b.Reason,
		CarryMode:    b.CarryMode,
		CreatedAt:    b.CreatedAt,
		RewoundAt:    b.RewoundAt,
	}
}

func rewindErr(m string, err error) error {
	switch {
	case errors.Is(err, runs.ErrChatBusy), errors.Is(err, store.ErrBoundaryAlreadyRewound):
		return &rpcCodeError{code: codeConflict, msg: m + ": " + err.Error(), err: err}
	case errors.Is(err, store.ErrBoundaryNotFound):
		return &rpcCodeError{code: codeNotFound, msg: m + ": " + err.Error(), err: err}
	}
	return fmt.Errorf("%s: %w", m, err)
}

// handleChatBoundaries implements chat.boundaries {chatId, includeRewound?}:
// returns the recorded provider-switch boundaries of chatId, oldest first
// (#1295). Human only, like chat.compactions.
func handleChatBoundaries(db *store.Store) handlerFunc {
	const m = "chat.boundaries"
	return func(_ context.Context, rc *requestContext, raw json.RawMessage) (any, error) {
		if err := refuseAgent(m, rc); err != nil {
			return nil, err
		}
		var p struct {
			ChatID         int64 `json:"chatId"`
			IncludeRewound bool  `json:"includeRewound"`
		}
		if err := json.Unmarshal(raw, &p); err != nil || p.ChatID <= 0 {
			return nil, &rpcCodeError{code: codeInvalid, msg: m + ": chatId is required"}
		}
		list, err := db.ListTimelineBoundaries(p.ChatID, p.IncludeRewound)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", m, err)
		}
		items := make([]chatBoundaryInfo, 0, len(list))
		for _, b := range list {
			items = append(items, boundaryInfoOf(b))
		}
		return map[string]any{"items": items}, nil
	}
}

// handleChatRewind implements chat.rewind {chatId, boundaryId}: rewinds chatId
// back to just before boundaryId, retiring turns from that boundary onward
// without deleting history and restoring the prior provider (#1295). Human
// only; refused while the chat has a running run.
func handleChatRewind(reg *runs.Registry, db *store.Store) handlerFunc {
	const m = "chat.rewind"
	return func(_ context.Context, rc *requestContext, raw json.RawMessage) (any, error) {
		if err := refuseAgent(m, rc); err != nil {
			return nil, err
		}
		var p struct {
			ChatID     int64 `json:"chatId"`
			BoundaryID int64 `json:"boundaryId"`
		}
		if err := json.Unmarshal(raw, &p); err != nil || p.ChatID <= 0 || p.BoundaryID <= 0 {
			return nil, &rpcCodeError{code: codeInvalid, msg: m + ": chatId and boundaryId are required"}
		}
		res, err := reg.RewindChatToBoundary(p.ChatID, p.BoundaryID)
		if err != nil {
			return nil, rewindErr(m, err)
		}
		return map[string]any{
			"boundary":         boundaryInfoOf(res.Boundary),
			"retiredRunIds":    res.RetiredRunIDs,
			"restoredProvider": res.RestoredProvider,
			"resumedHandle":    res.ResumedHandle,
			"chat":             chatViewOf(db, res.Chat),
		}, nil
	}
}
