package wsapi

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	"github.com/spacingmind/smind/internal/runs"
)

// handleTurnUndo implements turn.undo {runId, dryRun?, confirmShared?}.
// Human only: it is not on RunScopedMethods and it is not an MCP tool.
// A refusal is a normal result (outcome "refused"), not an RPC error, so
// the client can list every path. The chat row is never written.
func handleTurnUndo(reg *runs.Registry) handlerFunc {
	const m = "turn.undo"
	return func(ctx context.Context, rc *requestContext, raw json.RawMessage) (any, error) {
		if err := refuseAgent(m, rc); err != nil {
			return nil, err
		}
		if reg == nil {
			return nil, &rpcCodeError{code: codeInvalid, msg: m + ": no run registry"}
		}
		var p struct {
			RunID         string `json:"runId"`
			DryRun        bool   `json:"dryRun"`
			ConfirmShared bool   `json:"confirmShared"`
		}
		if err := json.Unmarshal(raw, &p); err != nil {
			return nil, &rpcCodeError{code: codeInvalid, msg: m + ": invalid params"}
		}
		if p.RunID == "" {
			return nil, &rpcCodeError{code: codeInvalid, msg: m + ": runId is required"}
		}
		res, err := reg.UndoTurn(ctx, p.RunID, runs.UndoOptions{DryRun: p.DryRun, ConfirmShared: p.ConfirmShared, Actor: "human"})
		if errors.Is(err, sql.ErrNoRows) {
			return nil, &rpcCodeError{code: codeInvalid, msg: m + ": no such run"}
		}
		if err != nil {
			return nil, err
		}
		return res, nil
	}
}
