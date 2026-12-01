package taskrunner

import (
	"context"
	"errors"

	"github.com/spacingmind/smind/internal/codex"
)

// ErrNoLiveTurn is returned when a steer cannot find a turn to inject into.
// The caller enqueues the text instead of dropping it.
var ErrNoLiveTurn = errors.New("taskrunner: no live turn to steer")

type claudeQuerier interface {
	Query(ctx context.Context, text string) error
}

type codexSteerer interface {
	Steer(ctx context.Context, text string) (string, error)
}

// Steer injects text into chatID's running turn. Claude uses Client.Query
// (type-asserted; claudeBackend is not widened). Codex uses turn/steer.
// A provider with no live session returns ErrNoLiveTurn.
func (r *Runner) Steer(ctx context.Context, chatID int64, provider Provider, text string) (SteerAck, error) {
	switch {
	case r.isClaude(provider):
		return r.steerClaude(ctx, chatID, text)
	case r.isCodex(provider):
		return r.steerCodex(ctx, chatID, text)
	default:
		return SteerAck{}, ErrNoLiveTurn
	}
}

func (r *Runner) steerClaude(ctx context.Context, chatID int64, text string) (SteerAck, error) {
	r.sessionMu.Lock()
	s := r.claudeClients[chatID]
	r.sessionMu.Unlock()
	if s == nil {
		return SteerAck{}, ErrNoLiveTurn
	}
	q, ok := s.client.(claudeQuerier)
	if !ok {
		return SteerAck{}, ErrNoLiveTurn
	}
	s.sendMu.Lock()
	err := q.Query(ctx, text)
	s.sendMu.Unlock()
	if err != nil {
		return SteerAck{}, err
	}
	return SteerAck{}, nil
}

func (r *Runner) steerCodex(ctx context.Context, chatID int64, text string) (SteerAck, error) {
	r.sessionMu.Lock()
	client := r.codexSteers[chatID]
	r.sessionMu.Unlock()
	if client == nil {
		return SteerAck{}, ErrNoLiveTurn
	}
	s, ok := client.(codexSteerer)
	if !ok {
		return SteerAck{}, ErrNoLiveTurn
	}
	turnID, err := s.Steer(ctx, text)
	if err != nil {
		if errors.Is(err, codex.ErrNoActiveTurn) {
			return SteerAck{}, ErrNoLiveTurn
		}
		return SteerAck{}, err
	}
	return SteerAck{EchoedNow: true, TurnID: turnID}, nil
}

func (r *Runner) trackCodexSteer(chatID int64, client codexBackend) {
	r.sessionMu.Lock()
	r.codexSteers[chatID] = client
	r.sessionMu.Unlock()
}

func (r *Runner) untrackCodexSteer(chatID int64) {
	r.sessionMu.Lock()
	delete(r.codexSteers, chatID)
	r.sessionMu.Unlock()
}
