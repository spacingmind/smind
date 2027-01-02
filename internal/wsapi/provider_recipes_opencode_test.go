package wsapi

import (
	"os"
	"strings"
	"testing"

	"github.com/spacingmind/smind/internal/providers"
)

const chatRecipe = "chat-completions-via-opencode"

// The catalog row asks for exactly what the form needs: a key, a base URL and
// the vendor's model ids; and it never carries a value for the key.
func TestRecipesRPC_ChatCompletionsViaOpenCodeAsksForKeyURLAndModels(t *testing.T) {
	h := newSecretsHarness(t)
	row, ok := recipeList(t, h)[chatRecipe]
	if !ok {
		t.Fatalf("%s is not in the catalog", chatRecipe)
	}
	if !row.NeedsKey || !row.NeedsBaseURL || !row.ModelsRequired {
		t.Fatalf("row = needsKey %v needsBaseUrl %v modelsRequired %v; want all true", row.NeedsKey, row.NeedsBaseURL, row.ModelsRequired)
	}
	if row.Harness != "acp" || row.EndpointKind != "chat-completions" {
		t.Errorf("harness %q endpoint %q", row.Harness, row.EndpointKind)
	}
	var key *recipeEnvView
	for i := range row.Env {
		if row.Env[i].Name == providers.OpenCodeKeyEnv {
			key = &row.Env[i]
		}
	}
	if key == nil || key.Kind != "secret" || key.Value != "" {
		t.Fatalf("key env = %+v; want a secret entry with no value", key)
	}
	if !row.Unverified || len(row.UnverifiedAspects) == 0 {
		t.Errorf("the row must say no real vendor was called: %+v", row)
	}
}

// Every refused input writes nothing, and no error echoes the key or the URL.
func TestAddFromRecipe_ChatCompletionsViaOpenCode_RefusalsWriteNothing(t *testing.T) {
	cases := []struct {
		name   string
		params map[string]any
		want   string
	}{
		{"no base url", map[string]any{"models": []string{"m"}, "secrets": map[string]string{"api-key": keySentinel}}, "baseUrl"},
		{"no models", map[string]any{"baseUrl": "https://api.vendor.test/v1", "secrets": map[string]string{"api-key": keySentinel}}, "models"},
		{"no key", map[string]any{"baseUrl": "https://api.vendor.test/v1", "models": []string{"m"}}, "a key is required"},
		{"plain http to another host", map[string]any{"baseUrl": "http://api.vendor.test/v1", "models": []string{"m"}, "secrets": map[string]string{"api-key": keySentinel}}, "https"},
		{"token in the url", map[string]any{"baseUrl": "https://u:hunter2@api.vendor.test/v1?token=hunter2", "models": []string{"m"}, "secrets": map[string]string{"api-key": keySentinel}}, "no userinfo"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h := newSecretsHarness(t)
			params := map[string]any{"recipe": chatRecipe, "id": "vendor-x"}
			for k, v := range tc.params {
				params[k] = v
			}
			_, err := h.call(t, "provider.addFromRecipe", &requestContext{}, params)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v; want it to mention %q", err, tc.want)
			}
			for _, leak := range []string{keySentinel, "hunter2"} {
				if strings.Contains(err.Error(), leak) {
					t.Errorf("the error echoes %q: %v", leak, err)
				}
			}
			if _, ok := h.runner.Providers().Get("vendor-x"); ok {
				t.Error("an instance was registered")
			}
			if h.stored(t, "vendor-x", "api-key") {
				t.Error("a key was stored")
			}
			if _, err := os.Stat(h.path); !os.IsNotExist(err) {
				t.Errorf("config.yaml was written: %v", err)
			}
		})
	}
}
