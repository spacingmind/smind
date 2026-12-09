---
v: 1
milestone: "Remove subscription OAuth, model proxy and account routing (#1442)"
base: origin/develop
acs:
  - id: AC1
    text: "No code path builds a Claude.ai or ChatGPT OAuth authorize, device or token request, or sends a subscription OAuth token to any provider endpoint; source grep test enforces zero hits outside itself."
    covers: { tests: [TestNoSubscriptionOAuth_SourceGrep], frames: [] }
  - id: AC2
    text: "Daemon no longer serves /v1/messages or /v1/chat/completions, internal/routing is removed, and github.com/refraction-networking/utls is gone from go.mod."
    covers: { tests: [TestServer_NoModelProxyRoutes], commands: [no-utls-in-gomod], frames: [] }
  - id: AC3
    text: "account_usage and the Usage overview still show agy and Codex windows from their CLI sources, and run-failure cooldowns still steer profile_list availability."
    covers: { tests: [TestAccountUsage_CLISourcesOnly, TestProfileList_CooldownStillGates, web-usage-overview], frames: [] }
  - id: AC4
    text: "A store migration drops the removed tables, and both a fresh store and an upgraded store open cleanly."
    covers: { tests: [TestStoreMigration_DropsAccountTables_FreshAndUpgraded], frames: [] }
  - id: AC5
    text: "Go build, tests, lint, and web typecheck pass with no dangling imports, RPC names or UI routes."
    covers: { commands: [go-build, web-typecheck], frames: [] }
  - id: AC6
    text: "No living doc or public doc describes smind account login, the model proxy or account routing; ADRs 0015/0028/0033 and listed completed plans are deleted and docs/README.md matches."
    covers: { tests: [TestNoSubscriptionOAuth_DocsAndADRsRemoved], frames: [] }
tests:
  - { name: TestNoSubscriptionOAuth_SourceGrep, run: "go test ./internal/hygiene -run TestNoSubscriptionOAuth_SourceGrep -count=1", timeoutSec: 300 }
  - { name: TestNoSubscriptionOAuth_DocsAndADRsRemoved, run: "go test ./internal/hygiene -run TestNoSubscriptionOAuth_DocsAndADRsRemoved -count=1", timeoutSec: 300 }
  - { name: TestServer_NoModelProxyRoutes, run: "go test ./internal/server -run TestServer_NoModelProxyRoutes -count=1", timeoutSec: 300 }
  - { name: TestAccountUsage_CLISourcesOnly, run: "go test ./internal/wsapi -run TestAccountUsage_CLISourcesOnly -count=1", timeoutSec: 300 }
  - { name: TestProfileList_CooldownStillGates, run: "go test ./internal/wsapi -run TestProfileList_CooldownStillGates -count=1", timeoutSec: 300 }
  - { name: TestStoreMigration_DropsAccountTables_FreshAndUpgraded, run: "go test ./internal/store -run TestStoreMigration_DropsAccountTables_FreshAndUpgraded -count=1", timeoutSec: 300 }
  - { name: web-usage-overview, run: "bun --cwd web/packages/ui run test -- src/components/settings/usage-section.test.tsx", timeoutSec: 300 }
mutations:
  - { id: M1, file: internal/hygiene/no_subscription_oauth_test.go, find: "if strings.Contains(text, pat)", replace: "if false && strings.Contains(text, pat)", expectFail: [TestNoSubscriptionOAuth_SourceGrep] }
commands:
  - { id: go-build, run: "go build ./...", timeoutSec: 300 }
  - { id: web-typecheck, run: "cd web/packages/ui && bun run typecheck", timeoutSec: 300 }
  - { id: no-utls-in-gomod, run: "go test ./internal/hygiene -run TestNoSubscriptionOAuth_NoUTLSInGoMod -count=1", timeoutSec: 300 }
writeScope:
  paths:
    - cmd/smind
    - internal/accounts
    - internal/auth
    - internal/config
    - internal/crash
    - internal/fleet
    - internal/gate
    - internal/hygiene
    - internal/profiles
    - internal/providers
    - internal/quota
    - internal/relay
    - internal/routing
    - internal/server
    - internal/store
    - internal/taskrunner
    - internal/transport
    - internal/wsapi
    - internal/wsclient
    - web
    - docs
    - public-docs
    - README.md
    - go.mod
    - go.sum
---

# Validation contract — #1442 remove subscription OAuth, model proxy and account routing

Size: L (7) — scope 2, PRs 1, risk 2, decisions 1, verify 1.

Stage order (one commit per stage):
1. `accounts`: remove subscription OAuth login, client IDs, and OAuth usage probes; keep minimal API-key store.
2. `proxy/routing`: remove `/v1/messages` & `/v1/chat/completions` model proxy, `internal/routing`, `internal/transport`, and `utls` from `go.mod`.
3. `UI`: remove account sign-in and account-routing UI surfaces; keep CLI-sourced Usage overview.
4. `docs/ADRs/plans`: update living/public docs, delete ADRs 0015/0028/0033 and listed completed plans, clean skill text.
5. `quota` (gated on PR #1438): drop OAuth quota poller/budget and store migration dropping removed tables while keeping CLI quota sources and #1430 headroom.
