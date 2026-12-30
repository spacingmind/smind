package wsapi

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/spacingmind/smind/internal/runs"
	"github.com/spacingmind/smind/internal/runs/failure"
)

func TestModelSuggestGates(t *testing.T) {
	api, _, cool := newGateAPI(t)
	call := func() runs.ModelSuggestions {
		t.Helper()
		out, err := api.hs["model.suggest"](context.Background(), &requestContext{}, json.RawMessage(`{"kind":"quick","limit":1}`))
		if err != nil {
			t.Fatal(err)
		}
		return out.(runs.ModelSuggestions)
	}
	const provider = "claude-native"
	api.gate.onFailure(provider, "haiku", failure.KindModelNotInPlan)
	got := call()
	if len(got.Suggestions) != 1 || !strings.Contains(got.Suggestions[0].Model, "haiku") || got.Suggestions[0].Model == "haiku" {
		t.Fatalf("suggestions %+v", got.Suggestions)
	}
	check := func(got runs.ModelSuggestions, reason string, until *time.Time) {
		t.Helper()
		for _, s := range got.Skipped {
			if s.Provider == provider && s.Model == "haiku" && strings.Contains(s.Reason, reason) && (until == nil || s.ResetsAt != nil && s.ResetsAt.Equal(*until)) {
				return
			}
		}
		t.Fatalf("missing %s in %+v", reason, got.Skipped)
	}
	check(got, "not in the plan", nil)
	until := time.Now().UTC().Truncate(time.Second).Add(time.Hour)
	cool(provider, until)
	api.gate.recent.Clear(provider)
	check(call(), "cooling down", &until)
	api.gate.onFailure(provider, "", failure.KindAuthExpired)
	check(call(), "signed in", nil)
}

func TestModelSuggestInvalidParams(t *testing.T) {
	h := newPDMHarness(t)
	for _, p := range []map[string]any{{}, {"kind": "bad"}, {"kind": "deep", "limit": -1}, {"kind": "default", "workspaceId": -5}} {
		if _, err := h.call(t, "model.suggest", &requestContext{}, p); err == nil {
			t.Errorf("accepted %v", p)
		}
	}
}
