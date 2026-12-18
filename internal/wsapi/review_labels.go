package wsapi

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/spacingmind/smind/internal/store"
)

// handleReviewLabelsExport is review.labels.export (#1284): the Human's
// review labels -- accepted/rejected handoffs and agree/disagree with
// steward verdicts -- oldest first, as the labelled dataset for the eval
// harness (#1153). Human-only: an agent that could read the labels could
// learn to please them.
func handleReviewLabelsExport(db *store.Store) handlerFunc {
	return func(_ context.Context, rc *requestContext, raw json.RawMessage) (any, error) {
		const m = "review.labels.export"
		if err := refuseAgent(m, rc); err != nil {
			return nil, err
		}
		var p struct {
			Kind string `json:"kind"`
		}
		if err := pluginParams(m, raw, &p); err != nil {
			return nil, err
		}
		switch p.Kind {
		case "", store.ReviewLabelKindHandoff, store.ReviewLabelKindSteward:
		default:
			return nil, &rpcCodeError{code: codeInvalid, msg: fmt.Sprintf("%s: kind must be handoff or steward, got %q", m, p.Kind)}
		}
		labels, err := db.ListReviewLabels(p.Kind)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", m, err)
		}
		return reviewLabelsResult{Labels: labels}, nil
	}
}

// reviewLabelsResult is review.labels.export's result.
type reviewLabelsResult struct {
	Labels []store.ReviewLabel `json:"labels"`
}
