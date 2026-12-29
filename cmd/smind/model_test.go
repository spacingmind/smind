package main

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/spacingmind/smind/internal/runs"
)

func TestModelSuggestCLI(t *testing.T) {
	var got runs.ModelSuggestParams
	old := providerDial
	t.Cleanup(func() { providerDial = old })
	providerDial = func(context.Context) (wsCaller, func(), error) {
		return func(_ context.Context, method string, p, out any) error {
			if method != "model.suggest" {
				t.Fatalf("called %s", method)
			}
			got = p.(runs.ModelSuggestParams)
			return json.Unmarshal([]byte(`{"suggestions":[{"provider":"p","model":"haiku","profile":"fast","reason":"Good fit."}],"skipped":[]}`), out)
		}, func() {}, nil
	}
	var stdout, stderr bytes.Buffer
	if code := runModel(context.Background(), []string{"suggest"}, &stdout, &stderr); code != 0 || got.Kind != "default" || got.AllowFree || !strings.Contains(stdout.String(), "fast") {
		t.Fatalf("%d %+v %s %s", code, got, &stdout, &stderr)
	}
	stdout.Reset()
	if code := runModel(context.Background(), []string{"suggest", "--kind", "quick", "--json", "--free"}, &stdout, &stderr); code != 0 || got.Kind != "quick" || !got.AllowFree || !json.Valid(stdout.Bytes()) {
		t.Fatalf("%d %+v %s %s", code, got, &stdout, &stderr)
	}
}

func TestMCPModelSuggest(t *testing.T) {
	env := newMCPSession(t)
	var out runs.ModelSuggestions
	if callMCPTool(t, env.cs, "model_suggest", map[string]any{"kind": "deep", "limit": 1}, &out) || len(out.Suggestions) != 1 || !modelIsDeep(out.Suggestions[0].Model) || out.Skipped == nil {
		t.Fatalf("model_suggest returned %+v", out)
	}
}

func modelIsDeep(id string) bool {
	return strings.Contains(id, "opus") || strings.Contains(id, "fable") || strings.Contains(id, "astra")
}
