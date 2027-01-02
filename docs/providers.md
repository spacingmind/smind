# Providers, accounts and routing

A **provider** is an agent backend smind can launch (Claude Code, Codex, an ACP agent). An **account** is a credential a
provider uses. The registry, the accounts store and the router are separate layers.

## Provider registry

`internal/providers` is the single source of provider specs. A `Spec` carries an id, label, a **runner**, capability flags and
an optional overlay.

| Runner | Meaning |
|---|---|
| `claude-native` | Claude Code's headless CLI protocol |
| `codex-native` | Codex's app-server protocol |
| `acp` | any agent that speaks the Agent Client Protocol over stdio (`internal/acp`) |

Specs come from four sources, merged by `internal/providers.Registry`:

1. **Built-ins** (the table in `internal/providers/providers.go`).
2. **Instances / custom providers**: `providers.custom` in `config.yaml` (`internal/config/providers_custom.go`). An entry with
   `extends: <built-in>` copies the base and applies only an overlay (label, launch env, command, models, disallowed tools).
   An entry without `extends` is a generic ACP provider defined by `command`.
3. **Plugin providers**: a plugin can contribute specs, id `<plugin>/<provider>` (`Registry.SetPlugins`; plugin code in `internal/plugins`).
4. **Tests**: `Registry.Register` / `Unregister`.

Built-in ids may not be reused by a custom entry (`ReservedID`).

### Provider layer v2 (ADR-0046): accepted; the GLM swap is dropped

ADR-0046 is **accepted** (the Human accepted all ten decisions on 2026-12-17, #1074). They describe shipped, validated
behaviour: spec + harness + overlay, typed env, the provider secret store, recipes as data, the recipe catalog in
`recipes.yaml`, Codex endpoints, the vendor rate-limit profile, and the human-approved `provider.updateInstance`
amendment. The ADR file itself stays in the frozen `(removed 2026-12-09, see git history)` archive; this section is its
living record.

Decision 9's one open item, swapping the built-in `glm` provider from the ACP `glm-acp-agent` to Claude Code on Z.AI
(the `zai-glm` recipe), is **dropped**. The Human's condition was that existing GLM profiles keep working with no
action from the user, and they do not:

1. **Credentials.** The built-in GLM runs `glm-acp-agent` with its own login; the recipe path needs an
   `ANTHROPIC_AUTH_TOKEN` pasted into smind's secret store. Every existing GLM user would provision a key by hand.
2. **Pinned models.** `ResolveModel` passes a profile's requested model through verbatim; ids discovered by the old
   ACP catalog are not guaranteed on the Z.AI endpoint, so pinned profiles would fail at run time instead of migrating.
3. **Permission modes.** A stored mode is validated against the provider's catalog
   (`ValidatePermissionSettings`); an ACP-only mode id (the synthetic auto-accept) does not exist under the
   claude-code harness and would be refused.

The swap would also buy no new capability: the `zai-glm` recipe already delivers Claude-Code-on-GLM as an instance
("Z.AI GLM Coding Plan") for anyone who wants it, and the built-in `glm` keeps running `glm-acp-agent`. Changing the
default later needs its own issue (a one-release legacy window per the ADR plus a credential/mode/model migration note
to GLM users), not a silent swap.

### Built-in providers

| Id | Label | Runner |
|---|---|---|
| `claude-native` | Claude Code | `claude-native` |
| `codex-native` | Codex | `codex-native` |
| `grok-native` | Grok (native) | `grok-native` |
| `glm` | GLM | `acp` |
| `kimi` | Kimi | `acp` |
| `opencode` | OpenCode | `acp` |
| `copilot` | GitHub Copilot | `acp` |
| `cline` | Cline | `acp` |
| `goose` | Goose | `acp` |
| `cursor` | Cursor | `acp` |
| `antigravity` | Antigravity | `acp` |
| `omp` | Oh My Pi | `acp` |
| `mistral-vibe` | Mistral Vibe | `acp` |

Capability flags on a spec drive the UI and the runner: auto-accept support, live permission-mode switching, image input
(`yes`/`no`/`unknown`), tool events and reflection. The set of built-in ids is `internal/providers.BuiltinIDs`.

### Launch environment and secrets

- An instance's env values are literal, a **secret reference** (name of a secret stored in `smind.db`, `provider_secrets`,
  resolved into the child env at launch and never written to `config.yaml`) or **passthrough** (copied from the daemon's
  environment) (`internal/config/provider_env.go`, `internal/store/provider_secrets.go`).
- Listings show only a fingerprint (last four hex characters) of a secret, never the value.
- Provider secrets are write-only over the API: reads return names and a fingerprint (`internal/wsapi/provider_secrets.go`).
  Unverified: that every secret method is restricted to a human principal.
- **Claude Code Mode (`CLAUDE_CODE_EXPERIMENTAL_CODE_MODE`)**: explicitly disabled (`"0"`) on all smind-launched Claude runs
  (`claudeSettings` inline `--settings` in `internal/taskrunner/claude_git_settings.go`, and process env on isolated runs in
  `internal/taskrunner/isolated.go`), and omitted from the Claude env allowlist (`internal/config/provider_env_kinds.go`).
  A user's global `~/.claude/settings.json` or shell opt-in cannot silently enable Anthropic's CLI REPL for smind seats
  (#1105, #1224). Instead, smind provides its own harness-agnostic opt-in Code Mode (PTC) MCP runtime (`smind-code` /
  `smind mcp code`, profile `codeMode`, #1695) that attaches across Claude Agent SDK (`claude-native`), Codex, OpenCode,
  and ACP while keeping `CLAUDE_CODE_EXPERIMENTAL_CODE_MODE=0` pinned for Claude.

### Compatible-provider recipes

`internal/providers/recipes.yaml` (embedded in `internal/providers/recipes.go`) is a hand-curated catalog of templates for
`providers.custom` instances: env overlay, model list, disallowed tools and a vendor profile. A recipe names secrets and never
holds a key. Env entry kinds: `literal`, `secret`, `secretDefault`, `userBaseURL`. Recipes served through
`internal/wsapi/provider_recipes.go`:

| Recipe | Endpoint |
|---|---|
| `zai-glm` | Z.AI GLM coding plan |
| `qwen-dashscope` | Alibaba Coding Plan |
| `deepseek` | DeepSeek |
| `kimi-moonshot` | Moonshot Kimi |
| `minimax` | MiniMax |
| `openrouter` | OpenRouter |
| `ollama` | local Ollama |
| `lm-studio` | local LM Studio |
| `litellm` | LiteLLM proxy |
| `anthropic-compatible` | any Anthropic-shaped URL (you supply URL and models) |
| `openai-responses-compatible` | any OpenAI Responses-shaped URL |
| `chat-completions-via-opencode` | a chat-completions endpoint driven through OpenCode |

### Vendor profiles

A spec's `Vendor` (`zai`, `anthropic`, `openai`, `generic`) selects which backend's rate-limit wording the failure classifier
reads (`internal/providers/vendor.go`, `internal/runs/failure`). Built-in vendors: Claude → anthropic, Codex → openai,
GLM → zai, Kimi → generic.

## Settings screen

Settings → Providers lists every provider with one summary line and a status word, grouped Needs attention / Ready /
Not set up, and drills into a detail with a status banner and its one action. Precedence of the summary: cooling down,
not installed, not signed in, error text, checking, ready. CLI-login providers (built-in CLI agents, instances) say
"Ready · CLI login" and their accounts are optional (they route the `/v1` proxy only); "Not installed" is inferred from the
`provider.test` text until a typed `installed` flag exists. The detail shows the status once, in the banner; the row
marks are the family logos where one exists (Claude, Codex, GLM/Z.AI, Kimi, OpenCode, Copilot, Cline, Cursor), the
initial monogram otherwise. Layout and frames: `docs/ui.md`.

## Models

Each provider exposes a model catalog through `provider.list` (static list plus what the agent itself advertises over ACP).
A chat or profile can pin a model; a model can be switched live where the provider allows it. A `claude-native` launch is never
unpinned: the configured `providers.<id>.defaultModel` is applied on every start path (ADR-0025).
Defaults are managed with `smind config` and the provider default-model RPCs (`internal/wsapi/provider_default_model.go`).
The composer resolves effort against the selected provider and model. Applying or resetting a profile uses the
provider default when its saved effort is absent or unsupported. Changing models drops unsupported effort.
A profile cannot change a bound chat’s provider. An explicit cross-provider model pick can still stage a switch
where the chat supports one. While staged, profile and effort changes are unavailable.

The composer picker's "shown first" models (#1130) are a client-side display preference per daemon connection and
provider: they reorder the list on this client only and never change `provider.list`, a profile's model or a provider's
default model, and they never select a model. A model that is selected or pinned by a profile but missing from the
catalog stays labelled and selectable in the composer picker. See `docs/ui.md` (Composer).

A chat is bound to the provider of its first run on a single daemon-owned timeline (#1146, #1295). The composer can stage a different provider for the next turn, together with model, thinking level, permission mode, and provider options. The switch is applied atomically when that prompt is sent (or when a queued switch is delivered, never interrupting a running turn): on success the chat rebinds to the new provider, records a boundary in `chat_timeline_boundaries`, and preserves the outgoing provider's session handle in `chat_provider_sessions` so switching back can resume it natively. When the target provider has no saved handle for the chat, the daemon seeds its fresh session with bounded history (recent turns verbatim plus an extractive summary of older turns with an omission marker, capped to `chat.switchBudget`, default 6000 estimated tokens) and the task's brief, keeping the owning task, chat, profile and permission policy unchanged. On failure the chat stays unchanged and the staged choice remains in the composer for retry or cancel. Unconfigured providers and unsupported permission modes are refused before a run is created, with a readable reason. Switching and rewinding (`chat.boundaries`, `chat.rewind`) are human-only and stay on the owning host. Rewinding to a boundary retires turns from that boundary onward (`runs.retired_at`, never deleting history), restores the prior provider (and its saved handle if still valid; otherwise the next turn carries a fresh seeded summary), and clears handles invalidated by retired turns.

Claude reasoning effort (#1061): a claude-native `thinkingLevel` may be one of the model's advertised effort ids
(`low|medium|high|xhigh|max`), sent to the CLI as `--effort` — distinct from the thinking-budget levels
(`off|standard|extended`), which stay as they were. `ResolveLevel` gates per model: an explicit unsupported id is rejected
naming the supported ones, an inherited one is dropped with a note, and a model that lists no efforts sends none. The applied
effort is read back from the CLI's `system/init.effort` frame into the run header; a downgrade records a session note. An
instance with a custom base URL offers only the safe subset `low|medium|high`.

### Suggest a model

Run `smind model suggest --kind quick` for a short task, `--kind deep` for complex work, or omit
`--kind` for `default`. Add `--json` for the ranked pairs and skipped models. The read-only MCP tool
`model_suggest` and RPC `model.suggest` take `kind` and optional `workspaceId`, `limit` and `allowFree`.
A workspace filters choices by its policy. A matching profile is named when available.

Suggestions use configured and already discovered models, cached quota and provider gates. No provider
is contacted. Within a fit tier, fresh quota wins over stale quota. Models within five percentage points
of the most remaining quota in each group favor the earliest reset. Unknown quota can still appear.
The highest score ranks first. Skipped entries include the reason and reset time when known.

Free endpoints may retain prompts. **Do not send private code.** Opt in with `--free` or `allowFree: true`
to include OpenCode models ending in `-free` and models explicitly priced at zero in the local price table.
They rank first for quick work and after paid models for default and deep work.

## Permission modes

Each provider declares a catalog of its own native permission modes; smind maps its modes onto them and, for ACP agents that have
no native auto mode, adds a synthetic auto-accept mode that approves ACP permission requests itself (ADR-0019,
`internal/providers/providers.go` `ACPAutoAcceptMode`). Every request still passes the policy engine and its floor
(`internal/permpolicy`).

A claude-native instance with a custom base URL (`endpoint.baseUrl` or `ANTHROPIC_BASE_URL` in its resolved env — the instance
spec only, never the daemon's own env) lists `auto` **disabled with a reason** (#1061): naming it explicitly is refused with
that message, an inherited `auto` drops to the instance default (`acceptEdits`, never anything more permissive) with a session
note, and `bypassPermissions` is unchanged. Every picker (composer, profile editor, mobile) shows the disabled entry with its
reason and will not select it, and the composer's Shift+Tab mode cycle steps over it. A human can re-enable it per instance with the `allowGatewayAuto` opt-in
(`provider.updateInstance`, human-only); the instance editor is the only writer. A gateway whose CLI cannot answer Anthropic's
auto-mode safety check refuses actions; that refusal classifies as `gateway_auto_unavailable` — a human-fix failure whose action
is to use `default` or `acceptEdits`.

## Accounts

`internal/accounts` and the `accounts` table hold minimal API-key credentials (for example Kimi, Z.AI and custom API-key
providers). Agent runs authenticate through each CLI's own login (`claude`, `codex app-server`, `agy acp`, `opencode`,
`grok agent stdio`); smind does not perform subscription OAuth login or proxy model requests.

- An account has a provider, a label, an `api_key` credential (with optional `base_url` override), and optional model globs.
- Account management is over `account.*` RPCs (`account.add`, `account.list`, `account.rename`, `account.updateCredential`,
  `account.updateModels`, `account.remove`) and `smind account add|ls|rm|test|usage`.

## Usage windows

`run_usage` (one row per run) holds what the agent itself reported for a run -- tokens, cache reads/writes, context used/size and cost -- normalized from provider events by `internal/taskrunner` (ADR-0020). Every field is nullable and never estimated: a missing count stays unknown, and no consumer may read it as 0. The daemon's wake-up meter (`internal/runs/wakemeter.go`, #1122) reads this table for the receiving chat's last reported context, its latest turn tokens and its cumulative cost; the cache share is cache reads over prompt tokens (input + cache read + cache write) and is omitted when that denominator is zero.

`internal/quota` reads plan usage windows from official CLI sources (`agy usage --json`, Codex `account/rateLimits/read` via
app-server) and Z.AI's API-key quota endpoint, exposing them through `smind account usage`, the `account_usage` MCP tool, and
the Usage overview UI.

Claude Code (`claude-native`, and custom instances that extend it with their own `CLAUDE_CONFIG_DIR`) is passive and
ToS-compliant: `internal/quota` merges the `rate_limit_event` windows the official `claude` CLI emits in stream-json
during a normal run (no extra network request, no HTTP probe, no reading `~/.claude` or `CLAUDE_CONFIG_DIR` credentials).
Windows are merged by type, expired windows are pruned, and the latest snapshot per instance is persisted in `smind.db`
so it survives a daemon restart until its reset time passes. Before the first event, the instance reports a waiting hint.

The usage UI may show a pace estimate per plan window (#1119; see [ui.md](ui.md#plan-usage-pace-estimate-issue-1119)).
It is computed in the web UI from the cached report's `usedPct`/`remainingPct`, `durationSeconds`, `resetsAt` and
`fetchedAt` only, is labelled an estimate with its sample age, and is display-only: it triggers no usage fetch, and
routing, gates and cooldowns never read it.

Usage history (#1131; see [ui.md](ui.md#usage-history-issue-1131)) is recorded smind activity, kept apart from plan
usage limits: daily tokens come from `usage.summary` (`scope: runs`) per local day and recent sessions from the runs
the daemon still holds in memory, so the session list is a labelled sample, not complete history. Opening it reads the
plan usage cache only and starts no provider call. The Usage overview's cost estimates stay in Settings → Usage →
Token usage, with the list-price/subscription caveat, and a missing price stays unknown; the History tab, sidebar
summaries, run chips and composer controls show no cost estimate.

Gate freshness (#1070): when a plan window (or any gate) has a known end time, the gate source arms one timer at the earliest
pending edge and publishes `provider.updated` once when it passes — an open picker's stale gate clears itself without a poll and
without any provider call. A second tick publishes nothing; the startup seed records the state without publishing.

On mobile, Clear cooldown refreshes the provider list while keeping the draft workspace and valid picker choices.
`mobile/src/__tests__/newTaskGate.test.tsx` covers picker labels, notices, theme colors and Clear retries in the React tree.
Native layout and tap behavior still need an iOS and Android device check. Issue #1070 deferred `gate.window` and
the `switch_profile` action for `out_of_plan` and `cooling_down` until requested.

## Run failure classes and failover

A failed run is classified by `internal/runs/failure` from a structured backend signal and/or the final error text (ADR-0050):

`plan_window_exhausted`, `transient_429`, `auth_expired`, `model_not_in_plan`, `rate_limited`, `context_window_exceeded`,
`session_budget_exceeded`, `too_many_denials`, `account_blocked`, `cli_exited`, `gateway_auto_unavailable`,
`memory_limit`.

`memory_limit` (#1141) is set from the run's own systemd scope, never from text: with `runs.memoryMax` on a Linux host
that can enforce it (`docs/homelab.md`), a turn whose scope systemd reports as `oom-kill` and that ended in an error is
this class, whatever else the dying agent printed. It is a human-fix class (exit code 7, never retried, failed over or
continued); its action `raise_memory_limit` says to raise the cap or send lighter work.

Each class maps to a next action shown to the human. A profile's `on_rate_limit` setting then decides what happens
automatically (`internal/runs/failover.go`):

| `on_rate_limit` | Behaviour |
|---|---|
| `none` (default) | nothing automatic; the run ends with its action |
| `wait` | queue a retry after the limit's reset plus a 30 s grace |
| `fallback` | start a successor on `fallback_profile_id`, unless the run already streamed output; with `chat.fallbackInPlace` on (#1295), switches providers in place on the same chat with a `fallback` timeline boundary and seeded history instead of forking a sibling chat |

Transient retries use fixed backoff and apply only to profile or agent-sourced runs, never to a plain human send.
A provider that hit a limit is listed by `smind cooldown ls`; `smind cooldown clear <provider>` (human only) resets it and
retries held runs.

## Agent profiles

A profile (`agent_profiles`, `internal/profiles`) is a named launch configuration: provider, model, permission mode, thinking
level, instructions, skills, rate-limit behaviour, child policy and `trainsOnData`. The profile-as-role contract for
orchestration lives in `docs/orchestration.md`. `trainsOnData` marks a profile whose provider/model trains on request
data; the workspace policy floor refuses it outside an `open-source` workspace (see `docs/workspaces.md`).

## Not built

- ACP v2 alongside v1: the client speaks ACP protocol version 1 only (`internal/acp/client.go`) (ADR-0065 is a proposal).

### Grok headless execution (`grok-native`, #1095)

`grok-native` launches `grok -p - --output-format stream-json` in the task's working directory,
with the prompt on stdin. It uses the CLI's own authentication and configuration. This is a
separate provider from the existing custom ACP `grok` entry; no profiles are migrated.
The installed CLI's headless stream is read-only NDJSON, not ACP.

Each chat stores the stream's `session_id` as soon as the CLI reports it, including on a failed
turn. Later turns of that chat pass `--resume <id>`; another chat or provider never reuses it.
A failed resume is reported as a failed run rather than silently starting a fresh conversation.
Profiles pass their model through `--model` and thinking level through `--reasoning-effort`
(`minimal`, `low`, `medium`, `high`, `xhigh`, `max`; actual model support is decided by the CLI).

Permission mode ids pass unchanged to `--permission-mode`: `default` (the default),
`acceptEdits`, `plan`, `auto`, `dontAsk`, `bypassPermissions`. `auto` and `bypassPermissions`
are marked auto-approving in the catalog. The separate auto-accept setting adds
`--always-approve`. The headless stream cannot answer approval prompts or change mode
mid-turn; the CLI enforces its native policy. Per-run MCP servers and smind browser tools
are not wired for this provider. Text, thinking deltas and tool lifecycle events are streamed;
partial-message mode is deliberately omitted because it would duplicate whole messages.

A successful terminal result records per-invocation `usage.inputTokens` (uncached input),
`cacheReadTokens`, `cacheWriteTokens`, `outputTokens` and `reasoningTokens` when present,
with source `grok_result`. Counts are not session totals and are not differenced on resume.
Missing counts stay unknown, and missing usage uses `not_reported`; cost is not estimated.
`smind task runs` displays reported cache reads as `input/cache/output tok (in/cache/out)`.
Runs whose CLI does not report cache reads keep the existing `input/output tok` display.
Malformed output, missing results and nonzero exits fail the run; cancellation stops and
reaps the CLI. Raw CLI stderr is not surfaced because it can contain prompts or credentials.

Validation uses a fake executable only. Live Grok/API compatibility remains a Human check
after 2026-12-04; the implementation has not made a live model request.

## Plugin provider availability (#1071)

Plugin ACP provider ids are `<plugin>/<provider>`. Installed inactive rows are
available via `provider.list {includeInactive: true}`; they carry `plugin`,
`inactive`, `pluginState`, `secretSlots` and a hard `plugin_unavailable` gate.
Missing required secrets instead produce `not_signed_in`. Send rejects an
unavailable id with typed `provider_unavailable` before creating a run.
Disable/remove and global-off stop the existing child group with `cli_exited`
and a plugin-labelled note. Updating a plugin leaves its in-flight child alone.
Removal deletes provider secrets; disable preserves them and historical usage.

Web Settings shows ownership, manifest configuration and write-only secret
controls. Mobile's new-task picker shows ownership and read-only slot status,
keeps inactive providers visible and directs enable/secret actions to the web
or CLI. It never calls `provider.setSecret`. CLI `provider set-secret` reads
stdin; `provider list --include-inactive` prints slot status and gate actions.
MCP `provider_list` carries plugin ownership, slots and gates; its optional
`includeInactive` flag also lists disabled rows and their enable actions. A plugin-owned
profile cannot fall back to another plugin provider; a fallback profile must
explicitly name an available plugin provider.

The public authoring reference documents the manifest keys and scrubbed
version-only health probe. `plugin-examples/hello-provider` exercises ACP with
scripted output and no model or network. Regression coverage lives in
`plugin_provider_pd2b_test.go`, `failover_plugin_test.go`, web
`plugin-providers.test.tsx` / `picker-plugin-gates.test.tsx`, mobile
`pluginProviders.test.ts`, and the docs drift/example tests.

## Optional embedding providers for knowledge search

Workspace knowledge search (`docs/workspaces.md`) is keyword-first (SQLite FTS5)
and does not require any cloud provider. Optional dense embeddings are configured
under `knowledge.embedding` in `config.yaml` (`provider`: `off` by default, or
`ollama`, `openai`, `openai-compatible`; `model`, `baseUrl`, `apiKeyEnv`,
`timeoutSeconds`). When disabled or unreachable, retrieval falls back cleanly to
keyword search.
