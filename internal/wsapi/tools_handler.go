package wsapi

import (
	"context"
	"encoding/json"

	"github.com/spacingmind/smind/internal/config"
	"github.com/spacingmind/smind/internal/toolsets"
)

// toolSetView is one row of the tools.list response.
type toolSetView struct {
	ID      string   `json:"id"`
	Title   string   `json:"title"`
	Summary string   `json:"summary"`
	Key     string   `json:"key"`
	Enabled bool     `json:"enabled"`
	Restart bool     `json:"restart"`
	Tools   []string `json:"tools"`
	// Loosens sets lift a protection: a client shows Confirm before it turns
	// one on.
	Loosens bool   `json:"loosens"`
	Confirm string `json:"confirm"`
}

// handleToolsList is tools.list: the optional tool sets and whether each is on.
// Read-only and open to agents, so an agent can tell its person what to turn
// on; the switch itself is config.set, which agents may not call.
func handleToolsList() handlerFunc {
	return func(context.Context, *requestContext, json.RawMessage) (any, error) {
		out := []toolSetView{}
		for _, s := range toolsets.All() {
			ck, _ := config.LookupConfigKey(s.Key)
			out = append(out, toolSetView{ID: s.ID, Title: s.Title, Summary: s.Summary, Key: s.Key,
				Enabled: toolsets.On(s.ID), Restart: ck.Restart, Tools: append([]string{}, s.Tools...),
				Loosens: s.Loosens, Confirm: ck.Confirm})
		}
		return map[string]any{"sets": out}, nil
	}
}
