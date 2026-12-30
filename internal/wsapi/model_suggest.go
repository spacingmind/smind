package wsapi

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/spacingmind/smind/internal/runs"
)

func handleModelSuggest(pf *preflightDeps) handlerFunc {
	return func(_ context.Context, _ *requestContext, raw json.RawMessage) (any, error) {
		var p runs.ModelSuggestParams
		if err := json.Unmarshal(raw, &p); err != nil {
			return nil, fmt.Errorf("model.suggest: invalid params: %w", err)
		}
		return pf.reg.SuggestModels(p, pf.runner.CachedProviderCatalog(), pf.gate.inputs())
	}
}
