# Antigravity Built-In Provider (`agy acp`)

Size: L (7) — scope 2 (providers, ACP client, taskrunner, web UI, docs), PRs 1, risk 1, decisions 1, verify 2 (fake ACP agent unit/conformance tests; live `agy` smoke test is a Human step).

## Goal

Add **Antigravity** (`id: "antigravity"`, label `"Antigravity"`) as a built-in ACP provider in sMind, driven by the `agy` CLI (`agy acp` over stdio). Port the ACP compatibility behaviors required by `agy` (1.5.x) cleanly into sMind's Go architecture without copying reference code verbatim and without naming any unrelated product in committed text.

## Scope & Design

### 1. Provider Registry (`internal/providers/providers.go`)

- Add constant `IDAntigravity = "antigravity"`.
- Register a built-in `Spec` in `builtins()`:
  - `ID: IDAntigravity`, `Label: "Antigravity"`, `Runner: RunnerACP`, `Kind: "cli"`
  - `SupportsAutoAccept: true`, `LiveModeSwitch: true`, `Images: "unknown"` (fail closed for screenshots until verified against a live `agy` session)
  - `Command: []string{"agy", "acp"}`, `HealthCommand: []string{"agy"}`
  - `ToolEvents: true`, `Delivery: DeliveryPreface`
  - `Health`:
    - `Install: "Install Antigravity CLI (https://antigravity.google/docs/getting-started?tab=cli)"`
    - `Login: "run \`agy acp --login\` (SSH sessions may use a separate token file from the OS keyring)"`
    - `Unverified: true`
    - `MinVersion: "1.5.1"` (earlier versions restrict model access for ACP clients)
    - `VersionArg: "--version"` (prints semver e.g. `1.5.20`)
- Add `ACPOptions` on `providers.Spec` (cloned in `cloneSpec`, inherited by instances):
  - `PerModelThinkingOptions bool`: `true` — discovery selects each model in turn to read its `thought_level` config options (models with none, such as Orchestrator models, record empty `Efforts`).
  - `WaitForInitialCommands bool`: `true` — wait for the agent's initial `available_commands_update` notification (bounded by `InitialCommandsTimeout`, default `1s`) before sending the first prompt.
  - `LoadReplayQuietPeriod time.Duration`: `200 * time.Millisecond` — after `session/load` responds, wait until 200 ms pass without another `session/update` notification before treating the replay as complete.
  - `DeferTurnOnRunningTools *ACPDeferTurnOptions`: enabled for Antigravity (ACP v1 deferred-turn compatibility):
    - `SettleDelay time.Duration` (default `500ms`): delay after `usage_update` closes a follow-up reply before settling.
    - `QuietLimit time.Duration` (default `120s`): fallback quiet limit after qualifying tools finish if no `usage_update` arrives.
    - `IgnoreDaemonTools bool`: `true` — tool calls whose `rawInput` JSON object has `"IsDaemon": true` do NOT hold the turn open.
    - `IgnoreRecurringSchedule bool`: `true` — `schedule` tool calls whose `rawInput` JSON object has a non-empty string `"CronExpression"` do NOT hold the turn open.
  - `AutoAcceptMode *ACPAutoAcceptMode`:
    - `Mode`: `Mode{ID: "full-access", Label: "Full access", Description: "Approve tool requests without asking.", AutoApproves: true}`
    - `NativeMode: "default"`
    - `Default: false` (opt-in only; sMind's default permission mode keeps sMind's permission cards and policy floor in the loop per ADR-0047/0055 — a deliberate deviation from the reference)

### 2. Browser Reach Table (`internal/providers/browser_reach.go`) & Recipes

- Add `IDAntigravity: reachACP` to `browserReach`:
  - `Reach: ReachConditional`, `Mechanism: "session/new mcpServers"`, `Why: whyACP`, `Images: ""` (inherits `"unknown"` from Spec).
  - **Justification**: `agy acp` is a built-in ACP provider that receives `mcpServers` via `session/new` (unlike Codex which takes no per-run MCP servers, and unlike plugin providers which never receive sMind's own MCP servers). Like Kimi, OpenCode, Copilot, Cline, Goose, and Cursor, whether the agent advertises MCP support and invokes browser tools is determined at runtime, so `ReachConditional` is the accurate classification, with `Images: "unknown"` so screenshots safely fall back to text notes until verified live.
- Update `TestReachTableNeverWidensTheOldRule` in `internal/providers/browser_reach_test.go` to include `IDAntigravity: true`.
- Update `public-docs/browser.md` table to add the `Antigravity` row (`| Antigravity | offered if the agent advertises MCP support | unknown |`).
- **Recipes (`internal/providers/recipes.yaml`)**: No recipe is added. `recipes.yaml` is strictly for compatible third-party API endpoint instances (`extends` a base harness with a `baseUrl` and secret key). Native ACP CLI built-ins (`opencode`, `copilot`, `cline`, `goose`, `cursor`, `antigravity`) are registered directly in `providers.go`.

### 3. ACP Client (`internal/acp/client.go`)

- Add `SessionUpdateAvailableCommandsUpdate = "available_commands_update"`.
- Track initial `available_commands_update` receipt per session on `acp.Client` (signaled via a per-session channel closed on first `available_commands_update` for that session) and expose `WaitForInitialCommands(ctx context.Context, sessionID string, timeout time.Duration) error` (returns nil immediately if already received, waits until received, timeout elapses — returning nil on timeout so a quiet agent never hangs — or `ctx` is cancelled).
- Support `WithLoadReplayQuietPeriod(d time.Duration)` (or `LoadSessionQuiet` / quiet-period parameter on `LoadSession` and `LoadSessionReplay`):
  - When `d > 0`, after `session/load` RPC returns, wait until `d` elapses since the last `session/update` for `sessionID` (or `ctx` is cancelled).
  - In `LoadSessionReplay`, keep the subscriber registered during the quiet period so late replayed updates arriving right after `session/load` returns are still delivered to `updates` before closing `updates`.
  - In `LoadSession` (non-replay resume), wait the same quiet period while discarding late replay notifications so they do not leak into the subsequent `Prompt` turn.
- Support ACP v1 deferred-turn compatibility in `Client.Prompt` via `WithDeferTurnOnRunningTools(cfg DeferTurnConfig)` (a `PromptOption`):
  - Track open tool calls (`tool_call` / `tool_call_update`) during the turn by `toolCallId`: status `"pending"` or `"in_progress"` (or empty on initial `tool_call`) is open; `"completed"` or `"failed"` closes it. Preserve `Title`, `Kind`, `RawInput` across partial `tool_call_update` frames (ACP only sends changed fields).
  - A tool call qualifies as holding the turn open iff `cfg.KeepsTurnOpen(ToolCallSnapshot)` returns true (default: true; Antigravity's predicate returns false when `rawInput` is a JSON object with `IsDaemon == true`, or when the tool is `schedule` — matched via `ToolCallSnapshot.Name` / `Title` / `Kind` — with a non-empty trimmed string `CronExpression`).
  - When `session/prompt` returns `end_turn` and `ctx` is not cancelled, if any qualifying tool call is still open (or a qualifying tool closed after `session/prompt` began settling), keep `updates` open and wait until:
    1. All qualifying tool calls reach a terminal status (`completed` / `failed`), AND
    2. Either a post-tool follow-up `agent_message_chunk` is closed by a `usage_update` followed by `SettleDelay` (default `500ms`) with no new qualifying open tools, OR `QuietLimit` (default `120s`) passes with no qualifying open tools.
  - Cancelling `ctx` exits the deferred wait immediately without hanging.

### 4. Taskrunner (`internal/taskrunner/`)

- **Per-model thinking options (`acp_modes.go`, `models.go`, `level.go`, `live_mode.go`, `runner.go`)**:
  - Add `acpThoughtLevelConfigCategory = "thought_level"` and helper `deriveACPThinkingOptions(options []acp.ConfigOption) (configID string, efforts []EffortInfo, defaultEffort string, ok bool)`.
  - In `probeACPModes`, when `spec.ACPOptions.PerModelThinkingOptions` is true and models were discovered:
    - For each discovered model, call `client.SetSessionConfigOption(ctx, sessionID, modelCatalog.configID, m.ID)` (skipping if already current) and inspect the merged config options for `thought_level` select options.
    - Populate `m.Efforts` and `m.DefaultEffort` from the returned options (models that advertise no `thought_level` option or empty choices — e.g. Orchestrator — keep `Efforts: nil`, `DefaultEffort: ""`).
    - Restore the opening default model at the end of discovery.
  - In `level.go`:
    - Extend `levelChoices` for `providers.RunnerACP`: look up the target model (or default model when `model == ""`) in `catalog.Models`; if found and `len(m.Efforts) > 0`, return those effort IDs with `known = true`. If found with `len(m.Efforts) == 0` (e.g. Orchestrator) and `catalog.ModelsDiscovered`, return `nil, true` so explicit thinking levels are rejected (and inherited levels are dropped with a note).
    - Update `ResolveLevel` so ACP providers with per-model efforts (or discovered models without efforts) behave consistently with Codex: explicit unsupported level returns an error naming supported levels (or stating the model takes no reasoning level), inherited unsupported level drops with a note.
  - In `runner.go` (`runACP`):
    - Pass `thinkingLevel` into `runACP`.
    - After `applyACPModel`, apply `thinkingLevel` via `applyACPThinkingLevel(ctx, client, sessionID, updated, thinkingLevel)` using `session/set_config_option` on the `thought_level` option when `thinkingLevel != ""`.
- **Wait for initial commands (`runner.go`)**:
  - In `runACP`, when `spec.ACPOptions.WaitForInitialCommands` is true, call `client.WaitForInitialCommands(ctx, sessionID, timeout)` before sending `client.Prompt`.
- **Load-replay quiet period (`runner.go`, `acp_replay.go`)**:
  - Pass `acp.WithLoadReplayQuietPeriod(spec.ACPOptions.LoadReplayQuietPeriod)` when creating `acp.Client` in `runACP` and `ReplayACPSession`.
- **Deferred-turn compat (`runner.go`)**:
  - In `runACP`, when `spec.ACPOptions.DeferTurnOnRunningTools != nil`, pass `acp.WithDeferTurnOnRunningTools(...)` to `client.Prompt`.
- **Auto-accept / `full-access` mode (`acp_modes.go`, `modes.go`, `live_mode.go`, `runner.go`)**:
  - When `spec.ACPOptions.AutoAcceptMode != nil`:
    - `staticModes` / `deriveACPModes` (or `recordACPModes`) appends the synthetic `full-access` mode (`AutoApproves: true`) to the discovered/static mode catalog if not already present, and sets `defaultMode = "full-access"` only when `AutoAcceptMode.Default` is true (which is `false` for Antigravity, so the default remains the normal card-raising mode).
    - When `perm.Mode == "full-access"` (or `perm.AutoAccept == true`; an empty `perm.Mode` does NOT mean `full-access` when `Default` is `false`):
      - `runACP` enables `acp.AutoApprovePolicy{}` so `agy` tool requests are approved without prompting; otherwise sMind's `decider` / permission cards remain in the loop (note: sMind's own browser cards sit outside ACP `request_permission` and are unaffected).
      - `applyACPMode` maps `"full-access"` to `NativeMode` (`"default"`) before calling `session/set_mode` / `session/set_config_option`, and `currentACPMode` / `SetPermissionMode` handle the mapping cleanly.

### 5. Web UI & Icon (`web/packages/ui/`)

- In `web/packages/ui/src/lib/provider-catalog.ts`:
  - Add `antigravity: "acp"` to `BUILTIN_RUNNERS`.
  - Add `"antigravity"` to `ProviderIdentity["key"]`.
  - Add `{ key: "antigravity", runtimeId: "antigravity", label: "Antigravity", shortName: "Antigravity", mark: "agent" }` to `IDENTITIES` (renders `Icons.agent` from `web/packages/ui/src/lib/icons.ts`, consistent with the other built-in ACP providers; `icons.test.ts` drift test remains green).
- In `web/packages/ui/src/components/provider-icon.test.tsx` and `web/packages/ui/src/lib/provider-catalog.test.ts`:
  - Cover `"antigravity"` wearing the agent glyph (never the generic icon) and resolving identity/runner/label offline.

### 6. Public Docs (`public-docs/`)

- Update `public-docs/providers.md`:
  - Add Antigravity (`antigravity`, `agy acp`) to summary, intro table, `smind account test antigravity`, Native ACP providers table (install URL, `agy acp --login` + SSH keyring/token-file note, `MinVersion: 1.5.1`, not verified against a real login), and reserved built-in ids.
- Update `public-docs/browser.md`:
  - Add `Antigravity` row to "Which agents can use it".
- Verify `go test ./internal/hygiene/` passes (zero foreign product names, zero broken paths, zero local paths).

## Acceptance Criteria

- **AC1 (Registry & Health)**: `providers.New().Get("antigravity")` returns the built-in Spec with `Command: ["agy", "acp"]`, `HealthCommand: ["agy"]`, `Health.VersionArg: "--version"`, `Health.MinVersion: "1.5.1"`, `Health.Unverified: true`. `testProviderSpec` rejects `< 1.5.1` and accepts `>= 1.5.1` (e.g. `1.5.20`).
- **AC2 (Browser Reach & Docs)**: `browserReach` has `IDAntigravity: reachACP`; `TestBrowserReachDriftEveryProviderHasARow`, `TestBrowserReachNoStaleRows`, `TestReachTableNeverWidensTheOldRule`, and `TestBrowserDocsNameEveryNoProvider` all pass. `public-docs/providers.md` documents Antigravity and `go test ./internal/hygiene/` passes.
- **AC3 (Per-Model Thinking Options)**: Discovery selects each model in turn and captures per-model `Efforts` + `DefaultEffort`; an Orchestrator model with no thinking options gets empty `Efforts`. `ResolveLevel` accepts valid efforts for a model, rejects explicit invalid efforts (and any effort on Orchestrator), and drops inherited invalid efforts with a note. `runACP` applies a requested thinking level via `session/set_config_option`.
- **AC4 (Initial `available_commands_update`)**: With `WaitForInitialCommands`, `runACP` waits until the agent's late `available_commands_update` arrives before sending `session/prompt` (and does not hang past timeout if none arrives).
- **AC5 (Load-Replay Quiet Period)**: With `LoadReplayQuietPeriod: 200ms`, `LoadSessionReplay` delivers late `session/update` notifications that arrive after `session/load` returns (within the 200 ms window) before closing `updates`; `LoadSession` absorbs them before returning so they don't leak into the next turn.
- **AC6 (ACP v1 Deferred-Turn Compat)**: With `DeferTurnOnRunningTools`, when `session/prompt` returns `end_turn` while a non-daemon tool call is still `in_progress`, `Prompt` stays open until the tool finishes and the follow-up reply settles (`usage_update` + settle delay). A tool call with `IsDaemon: true` does NOT hold the turn open. A `schedule` tool call with a non-empty `CronExpression` does NOT hold the turn open.
- **AC7 (Auto-Accept `full-access` Mode & Default Card-Raising Mode)**: Antigravity's mode catalog includes `full-access` (`AutoApproves: true`, opt-in, NOT default). A fresh run with empty `perm.Mode` raises a permission card (invokes `decider`) and is NOT auto-approved. Explicitly selecting `full-access` sends native mode `"default"` to the agent and approves ACP permission requests without prompting.
- **AC8 (Web Icon & Catalog)**: `provider-catalog.ts` knows `antigravity`; `ProviderIcon` renders `Icons.agent` (never `Icons.providerGeneric`); `icons.test.ts`, `provider-icon.test.tsx`, and `provider-catalog.test.ts` pass.
- **AC9 (Full Verification)**: `sh scripts/verify.sh` prints `PASS` and `go test ./internal/hygiene/` passes.

## Named Tests

- `internal/providers/providers_test.go`: `TestAntigravityBuiltinSpec` (AC1)
- `internal/providers/browser_reach_test.go`: `TestBrowserReachDriftEveryProviderHasARow`, `TestReachTableNeverWidensTheOldRule`, `TestBrowserDocsNameEveryNoProvider` (AC2)
- `internal/wsapi/provider_health_test.go`: `TestProviderHealth_AntigravityMinVersion` (AC1)
- `internal/acp/client_test.go`:
  - `TestClientWaitForInitialCommands_LateNotification` (AC4)
  - `TestClientWaitForInitialCommands_TimeoutDoesNotHang` (AC4)
  - `TestClientLoadSessionReplay_QuietPeriodCapturesLateUpdates` (AC5)
  - `TestClientPrompt_DeferTurnOnRunningTool` (AC6)
  - `TestClientPrompt_DeferTurnIgnoresDaemonTool` (AC6)
  - `TestClientPrompt_DeferTurnIgnoresRecurringSchedule` (AC6)
- `internal/taskrunner/acp_antigravity_test.go`:
  - `TestAntigravity_PerModelThinkingOptions_OrchestratorHasNone` (AC3)
  - `TestAntigravity_ResolveLevel_PerModelAndOrchestrator` (AC3)
  - `TestAntigravity_WaitForInitialCommandsBeforeFirstPrompt` (AC4)
  - `TestAntigravity_LoadReplayQuietPeriod` (AC5)
  - `TestAntigravity_DeferTurn_RunningToolDaemonAndRecurringSchedule` (AC6)
  - `TestAntigravity_FullAccessMapsToNativeDefault` (AC7)
  - `TestAntigravity_DefaultModeRaisesPermissionCard` (AC7)
- `web/packages/ui/src/components/provider-icon.test.tsx`: `antigravity` wears `Icons.agent`, never generic (AC8)
- `web/packages/ui/src/lib/provider-catalog.test.ts`: `antigravity` identity, label, and `"acp"` runner (AC8)
- `web/packages/ui/src/lib/icons.test.ts`: icon registry drift test (AC8)
- `internal/hygiene/`: `go test ./internal/hygiene/` (AC2, AC9)

## Decisions

1. **No recipe in `recipes.yaml`**: Recipes are templates for compatible API endpoints (`extends` + `baseUrl` + API key). Antigravity is a native ACP CLI built-in like OpenCode/Cursor/Cline/Goose/Copilot.
2. **Browser reach = `ReachConditional` (`reachACP`), `Images: "unknown"`**: Consistent with all other unverified built-in ACP providers; fail closed on screenshots until live-verified.
3. **Icon via `Icons.agent` in `web/packages/ui/src/lib/icons.ts`**: Consistent with GLM, Kimi, OpenCode, Copilot, Cline, Goose, and Cursor via `provider-catalog.ts` (`mark: "agent"`).
4. **No dogfooding**: Real `agy` smoke test is documented as a Human step in the PR body.
5. **`AutoAcceptMode.Default: false` (deliberate deviation from reference)**: In sMind, the provider's default permission mode must keep sMind's permission cards and policy floor in the loop (ADR-0047/0055). Making `full-access` the default would silently auto-approve every `agy` tool call and bypass the policy floor. `full-access` remains available as an explicit opt-in mode (`AutoApproves: true`, mapped to native `"default"`).

## Progress

- [x] Spec written (`docs/plans/active/antigravity-provider.md`, `9a291d667`)
- [x] Peer 1: `internal/providers`, `internal/acp` (client + fakeagent), `internal/wsapi` health & enumerations — ACCEPTED (`65d0ef655`, `c0854a97d`, `e744a4844`) + Lead fix (`ba1d29f7a`) setting `AutoAcceptMode.Default: false`
- [x] Peer 2: `internal/taskrunner` quirks & tests, `web/packages/ui` icon & catalog, `public-docs` — ACCEPTED (`cdd045910`, `94ad5f684`)
- [x] Full verification (`sh scripts/verify.sh` → `VERIFY: PASS`, `go test ./internal/hygiene/` → `ok`)
- [x] Plan moved to `docs/plans/completed/antigravity-provider.md`

## Validation

- **AC1 (Registry & Health)**: PASS — `TestAntigravityBuiltinSpec` (`internal/providers`), `TestProviderHealth_AntigravityMinVersion` (`internal/wsapi`, rejects `1.5.0` < `1.5.1`, accepts `1.5.20`), and `TestProviderHealth_LoginMessagePerProvider` all pass under `go test -race`.
- **AC2 (Browser Reach & Docs)**: PASS — `TestBrowserReachDriftEveryProviderHasARow`, `TestBrowserReachNoStaleRows`, `TestReachTableNeverWidensTheOldRule`, `TestBrowserDocsNameEveryNoProvider`, and `go test ./internal/hygiene/` all pass. `public-docs/providers.md` and `public-docs/browser.md` updated.
- **AC3 (Per-Model Thinking Options)**: PASS — `TestAntigravity_PerModelThinkingOptions_OrchestratorHasNone` and `TestAntigravity_ResolveLevel_PerModelAndOrchestrator` pass under `go test -race`.
- **AC4 (Initial `available_commands_update`)**: PASS — `TestClientWaitForInitialCommands_LateNotification`, `TestClientWaitForInitialCommands_TimeoutDoesNotHang`, and `TestAntigravity_WaitForInitialCommandsBeforeFirstPrompt` pass under `go test -race`.
- **AC5 (Load-Replay Quiet Period)**: PASS — `TestClientLoadSessionReplay_QuietPeriodCapturesLateUpdates` and `TestAntigravity_LoadReplayQuietPeriod` pass under `go test -race`.
- **AC6 (ACP v1 Deferred-Turn Compat)**: PASS — `TestClientPrompt_DeferTurnOnRunningTool`, `TestClientPrompt_DeferTurnIgnoresDaemonTool`, `TestClientPrompt_DeferTurnIgnoresRecurringSchedule`, and `TestAntigravity_DeferTurn_RunningToolDaemonAndRecurringSchedule` pass under `go test -race`.
- **AC7 (Auto-Accept `full-access` Mode & Default Card-Raising Mode)**: PASS — `TestAntigravity_FullAccessMapsToNativeDefault` and `TestAntigravity_DefaultModeRaisesPermissionCard` pass under `go test -race`. Deliberate deviation from reference: `AutoAcceptMode.Default` is `false` so sMind's permission cards and policy floor stay in the loop by default (ADR-0047/0055).
- **AC8 (Web Icon & Catalog)**: PASS — `provider-catalog.test.ts`, `provider-icon.test.tsx`, `icons.test.ts`, and `tsc -b` pass (covered by `sh scripts/verify.sh`).
- **AC9 (Full Verification)**: PASS — `sh scripts/verify.sh` exited 0 (`build: PASS`, `test: PASS`, `lint: PASS`, `VERIFY: PASS`), and `go test ./internal/hygiene/` exited 0. Live `agy acp` smoke testing is a Human verification step (see PR body).
