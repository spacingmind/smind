# C5: Add project — "From a past session"

Size: L (6) — scope 2, PRs 1, risk 1, decisions 1, verification 1.
Owner: Lead B (workspace 4). Base: `origin/develop`.
Contract: `docs/plans/active/create-project-c5.contract.md`.

## Goal

Promote the Add project dialog's **"From a past session"** card from "Coming soon" to a live flow that lists folders where the human has worked with coding agents on **this daemon host**, ranked by recency and frequency, so they can register (or open) one in a single click via the standard workspace creation path (git or plain folder per ADR-0063).

## Acceptance criteria and named tests

- **AC1 (Human-only RPC & refusal gates):** New RPC `session.projects {limit?}` returns `[{path, lastUsedAt, sessions, providers[], exists, alreadyWorkspace}]`. It is human-only, not run-scoped, in `permpolicy.HumanOnlyRPCs` and `wsapi.pluginNeverMethods`, absent from `RunScopedMethods` and `PluginCapabilityTable`, refused for run-scoped connections, fleet connections (pairing/pending/approved), and plugins (both unit session and real plugin subprocess), and pinned in `internal/wsapi/testdata/methods.golden`.
  - Named tests: `TestSessionProjects_AuthScope`, `TestSessionProjects_PluginSubprocessRefused`.
- **AC2 (Reuse native readers, read-only, bounded, cached, zero content leak):** Reuses `internal/history/native` path-safety, line-scanning, and Claude Code / Codex session format knowledge on the daemon host only. Read-only; bounded by file count cap (`MaxFiles`) and wall-clock time cap (`ScanTimeout`); briefly cached in `wsapi` (TTL 15s, with `alreadyWorkspace` refreshed live on every call). No session message content (prompts, assistant text, thinking, tool calls/results) ever leaves the daemon — only folder paths, counts, timestamps, and provider names.
  - Named tests: `TestDiscoverProjects_NoContentLeak`, `TestDiscoverProjects_BoundsAndCache`.
- **AC3 (Normalization, dedup, missing folders, alreadyWorkspace):** Discovered paths are validated (absolute, no NUL/control chars), normalized via `internal/realpath.Resolve` when existing (or `filepath.Clean` when missing), deduplicated across providers and symlink aliases (summing sessions, taking max `lastUsedAt`, sorted unique `providers`), mark non-existent folders `exists: false` (shown disabled in UI), and mark already-registered folders `alreadyWorkspace: true` (shown as "Open" in UI).
  - Named tests: `TestDiscoverProjects_NormalizeDedupAndMissing`, `TestSessionProjects_AlreadyWorkspace`.
- **AC4 (Ranking & single-select):** Existing folders rank ahead of missing folders; within each group, folders are ranked by combined recency + frequency score with deterministic tie-breakers (`lastUsedAt` desc, `sessions` desc, `path` asc). Single-select flow (no multi-select checkboxes).
  - Named tests: `TestDiscoverProjects_Ranking`.
- **AC5 (Web UI & E2E frames):** "From a past session" card is live in `MethodCards`; selecting it loads `session.projects` and renders a searchable, keyboard-navigable list with folder name/path, last-used time, session count, provider icons (`ProviderIcon` + `@/lib/icons` registry), empty/loading/error states, disabled missing rows, one-click Add (`workspace.create`, git or no-git per ADR-0063) and one-click Open (find-or-switch for `alreadyWorkspace`), landing on the standard Add project done state. Shared Astryx-era primitives only. Browser journey `UC-C5-01` captures settled light+dark frames at 1280 and 390.
  - Named tests: `add_project_session_list_and_search`, `add_project_session_add_and_open`, `add_project_session_missing_and_states`, `add_project_session_keyboard_nav`.

## Decisions

1. **Non-existent folders:** Returned by the RPC with `exists: false` and **shown disabled** in the UI (with a "Folder not found" label and no Add/Open action) rather than silently hidden, so the human sees why an old session folder cannot be added.
2. **Selection mode:** **Single-select** (one click on an existing row adds it via `workspace.create` or opens it via find-or-switch, then shows the standard done state with "Start a task"). Multi-select / pre-checked batch import is explicitly out of scope to keep the flow simple and consistent with C1–C3.
3. **Wire contract (`session.projects`):**
   - Request: `{ limit?: number }` (optional; omitted or `0` defaults to `50`; max `200`; negative values or unknown fields return `invalid_params`).
   - Response: JSON array (empty `[]`, never `null`) of:
     ```json
     {
       "path": "/abs/path",
       "lastUsedAt": "2026-11-30T11:00:00Z",
       "sessions": 4,
       "providers": ["claude-native", "codex-native"],
       "exists": true,
       "alreadyWorkspace": false
     }
     ```
4. **Native reader reuse & source roots:**
   - Implemented in `internal/history/native/projects.go`, reusing `resolveInside`, `openRegular`, `within`, `scanLines`, `rolloutName`, `MaxFileBytes`, and harness constants (`HarnessClaudeCode`, `HarnessCodex`).
   - Reads only the metadata needed to extract `cwd` from the first bounded lines (max 64 lines / 256 KiB) of each Claude Code `<root>/projects/<dir>/*.jsonl` and Codex `<root>/sessions/*/*/*/rollout-*.jsonl` + `<root>/archived_sessions/rollout-*.jsonl`. Never decodes or retains message bodies.
   - `lastUsedAt` uses the session file's `ModTime().UTC()` (reflecting last write to the session; tests control via `os.Chtimes`).
   - Daemon collects roots from `runner.SessionRoots` across registered Claude Code and Codex providers, plus default `$HOME/.claude` and `$HOME/.codex` if not already included, deduplicated by resolved realpath. Tests use isolated fake dirs under `t.TempDir()` and never touch real `~/.claude` or `~/.codex`.
   - ACP providers are not scanned (read-only filesystem discovery only; never spawns an agent process).
5. **Ranking formula:**
   - `exists: true` always ranks before `exists: false`.
   - Score: `(1.0 / (1.0 + ageDays/7.0)) * (1.0 + math.Log2(float64(sessions)))`, where `ageDays = max(0, now.Sub(lastUsedAt).Hours() / 24.0)`.
   - Tie-breakers: `lastUsedAt` desc, `sessions` desc, `path` asc.
6. **Cache semantics:**
   - `wsapi` caches raw discovery results for 15s (configurable in tests) to avoid repeated filesystem scans on rapid dialog opens.
   - `alreadyWorkspace` is computed fresh from `wm.List()` on every RPC call so adding/deleting a workspace updates immediately.
   - Only a scan that ran to its end is cached: one stopped by its own timeout, its file cap, or a canceled request returns its partial rows but is never cached (review fix, otherwise a slow home dir would pin an empty list for 15s).

## Mutations

- **M1:** Remove `"session.projects"` from `permpolicy.HumanOnlyRPCs` in `internal/permpolicy/humanonly.go` → `TestSessionProjects_AuthScope` must fail.
- **M2:** Leak a session's user prompt / content string into the `session.projects` result or struct → `TestDiscoverProjects_NoContentLeak` must fail.
- **M3:** Skip deduplication / realpath normalization in `internal/history/native/projects.go` → `TestDiscoverProjects_NormalizeDedupAndMissing` must fail.

## Staffing and write scopes

- **Lead B (Antigravity / Gemini 4 Neon):** Spec, contract, integration, adversarial review, `verify.sh`, mutations, frames, validator, PR.
- **Go Peer (`peer-codex`, profile 10):** `internal/history/native/projects.go`, `internal/history/native/projects_test.go`, `internal/permpolicy/humanonly.go`, `internal/wsapi/session_projects.go`, `internal/wsapi/session_projects_test.go`, `internal/wsapi/server.go`, `internal/wsapi/plugin_session.go`, `internal/wsapi/testdata/methods.golden` (and `internal/wsapi/plugin_session_test.go` if needed).
- **Web Peer (`peer-glm`, profile 8 if available after 19:04, else `peer-codex` profile 10 sequentially):** `web/packages/ui/src/lib/types.ts`, `web/packages/ui/src/components/add-project/method-cards.tsx`, `web/packages/ui/src/components/add-project/past-session-step.tsx`, `web/packages/ui/src/components/add-project/add-project-dialog.tsx`, `web/packages/ui/src/components/add-project/add-project-dialog.test.tsx`, `web/e2e/specs/create-project-c1.spec.ts`, `web/e2e/specs/create-project-c5.spec.ts`.
- **Fresh Reviewer (`peer-codex`, profile 10):** Read-only review of the integrated head commit.
- **Validator (`validator`, profile 5):** Exact-head validation against `docs/plans/active/create-project-c5.contract.md`.

## Progress

- Spec and contract authored before code.
- Go peer (`peer-codex`, task #931): native discovery (`9f53eac8d`) and the human-only cached RPC (`a70f15cec`); Lead review fixes (`8eb236e76`: no symlinked dir traversal, per-file scan byte cap, clean auth params).
- Web peer (`peer-glm`, task #932): the past-session step, unit tests and the `UC-C5-01` journey (`29057bf66`, `d8c054488`, `ac7b74b48`); prior Lead's review fixes (`52147774e`).
- Fresh review (peer-codex, task #933, read-only at 52147774e): no gate bypass found; three P2 findings, all fixed by the Lead, one commit each:
  - `d590980f7` — an interrupted discovery scan (its own timeout/file cap) is never cached (`DiscoverProjects` now reports completeness).
  - `4adb61d08` — a missing folder is disabled even when the daemon still has it registered (decision 1).
  - `de1e5cd18` — an `alreadyWorkspace` row with no local match refreshes `workspace.list` before creating (the daemon would refuse the duplicate).
  - `419693e6b` — the handler's own human-only guard is now checked directly, behind the connection gate.

## Validation

- Named tests (contract): `TestSessionProjects_AuthScope`, `TestSessionProjects_PluginSubprocessRefused`, `TestSessionProjects_AlreadyWorkspace`, `TestDiscoverProjects_NoContentLeak`, `TestDiscoverProjects_BoundsAndCache`, `TestDiscoverProjects_NormalizeDedupAndMissing`, `TestDiscoverProjects_Ranking` — all PASS at the final head.
- Web named tests: `add_project_session_list_and_search`, `add_project_session_add_and_open`, `add_project_session_missing_and_states`, `add_project_session_keyboard_nav` — PASS (44/44 in the dialog suite).
- Mutations killed (each failed its named test, then restored): M1 drop the human-only gate → `TestSessionProjects_AuthScope` FAIL; M2 leak a session prompt into the result → `TestDiscoverProjects_NoContentLeak` FAIL; M3 skip realpath/dedup → `TestDiscoverProjects_NormalizeDedupAndMissing` FAIL.
- `TMPDIR=/tmp sh scripts/verify.sh` → `VERIFY: PASS` (build/test/lint) at 52147774e, re-run at the final head before the PR.
- E2E `UC-C5-01` (mocked scan, real daemon for `workspace.create`) plus `UC-C1-01…08`: 36/36 PASS across light/dark × 1280/390; settled frames for list/search/error/empty/done/done-open retained under `~/.smind/dogfood/create-project-c5/frames/` (24 frames, all inspected).
- Not verified: no test ever read the real `~/.claude`/`~/.codex` (fixtures only, per the plan); a real-machine scan with large histories is exercised only through the Go fixtures' bounds tests.
