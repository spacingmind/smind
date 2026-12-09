package hygiene

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestNoSubscriptionOAuth_SourceGrep enforces AC1 of #1442: no Go source file
// carries Claude.ai / ChatGPT subscription OAuth client IDs or authorize,
// device, token, or OAuth usage probe endpoints.
func TestNoSubscriptionOAuth_SourceGrep(t *testing.T) {
	t.Parallel()

	root := repoRoot(t)
	forbidden := []string{
		"9d1c250a-e61b-44d9-88ed-5944d1962f5e",
		"app_EMoamEEZ73f0CkXaXp7hrann",
		"claude.ai/oauth/authorize",
		"console.anthropic.com/v1/oauth/token",
		"api.anthropic.com/api/oauth/usage",
		"chatgpt.com/backend-api/wham/usage",
		"auth.openai.com/oauth/authorize",
		"auth.openai.com/api/accounts/deviceauth",
	}

	skipDirs := map[string]bool{
		".git":         true,
		"node_modules": true,
		"refs":         true,
		"dist":         true,
		".scratch":     true,
		"target":       true,
	}

	selfRel := filepath.ToSlash(filepath.Join("internal", "hygiene", "no_subscription_oauth_test.go"))
	var hits []string

	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if skipDirs[d.Name()] {
				return filepath.SkipDir
			}
			return nil
		}
		ext := filepath.Ext(path)
		if ext != ".go" && ext != ".ts" && ext != ".tsx" {
			return nil
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if rel == selfRel {
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		text := string(data)
		for _, pat := range forbidden {
			if strings.Contains(text, pat) {
				hits = append(hits, rel+": contains "+pat)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk repo: %v", err)
	}
	if len(hits) > 0 {
		t.Fatalf("forbidden subscription OAuth client IDs or endpoints found:\n%s", strings.Join(hits, "\n"))
	}
}

// TestNoSubscriptionOAuth_NoUTLSInGoMod enforces AC2 of #1442: the uTLS
// dependency is gone from go.mod.
func TestNoSubscriptionOAuth_NoUTLSInGoMod(t *testing.T) {
	t.Parallel()

	data, err := os.ReadFile(filepath.Join(repoRoot(t), "go.mod"))
	if err != nil {
		t.Fatalf("read go.mod: %v", err)
	}
	if strings.Contains(string(data), "refraction-networking/utls") {
		t.Fatal("go.mod still references github.com/refraction-networking/utls")
	}
}

// TestNoSubscriptionOAuth_DocsAndADRsRemoved enforces AC6 of #1442: ADRs
// 0015/0028/0033 and the listed completed plans are deleted, and no living or
// public doc describes smind account login, the model proxy, or account routing.
func TestNoSubscriptionOAuth_DocsAndADRsRemoved(t *testing.T) {
	t.Parallel()

	root := repoRoot(t)
	mustNotExist := []string{
		"docs/decisions/0015-account-management-rpcs.md",
		"docs/decisions/0028-account-usage-windows.md",
		"docs/decisions/0033-provider-login-remote-daemons-and-account-identity.md",
		"docs/plans/completed/account-base-url.md",
		"docs/plans/completed/account-base-url-ui.md",
		"docs/plans/completed/account-cli.md",
		"docs/plans/completed/account-usage-windows.md",
		"docs/plans/completed/ambient-quota.md",
		"docs/plans/completed/ambient-quota.contract.md",
		"docs/plans/completed/oauth-account-login.md",
	}
	for _, rel := range mustNotExist {
		if _, err := os.Stat(filepath.Join(root, rel)); err == nil {
			t.Errorf("removed doc/ADR/plan still exists: %s", rel)
		}
	}

	livingDocs := []string{
		"README.md",
		"docs/README.md",
		"docs/providers.md",
		"docs/architecture.md",
		"docs/glossary.md",
		"docs/homelab.md",
		"docs/remote-access.md",
		"docs/ui.md",
		"docs/ROADMAP.md",
		"public-docs/cli-reference.md",
		"public-docs/configuration.md",
		"public-docs/providers.md",
		"public-docs/running-the-daemon.md",
		"public-docs/troubleshooting.md",
		"public-docs/usage-and-limits.md",
	}
	bannedPhrases := []string{
		"smind account login",
		"/v1/messages",
		"/v1/chat/completions",
		"internal/routing",
	}
	for _, rel := range livingDocs {
		data, err := os.ReadFile(filepath.Join(root, rel))
		if err != nil {
			t.Errorf("read %s: %v", rel, err)
			continue
		}
		text := string(data)
		for _, phrase := range bannedPhrases {
			if strings.Contains(text, phrase) {
				t.Errorf("%s still references %q", rel, phrase)
			}
		}
	}
}
