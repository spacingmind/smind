# Provider docs drift: list every built-in provider

Size: S (2) — scope 1 (README + public-docs), PRs 0, risk 0 (docs),
decisions 0 (spec given), verify 1 (docs gates + repo verify).

## Why

The provider registry gained Antigravity (#1022) and the native ACP built-ins
(OpenCode, Copilot, Cline, Goose, Cursor) after some docs pages were written.
The README's Supported-agents table and three public-docs pages still describe
the old four-provider world (`claude-native`, `codex-native`, `glm`, `kimi`),
so a reader cannot tell which agents smind actually runs.

## Facts (from `internal/providers/providers.go`, pinned by
`TestBuiltinsAreRegistered`)

Display order: `claude-native` (Claude Code, claude-native runner), `glm`
(GLM, ACP), `kimi` (Kimi, ACP), `codex-native` (Codex, codex-native runner),
`opencode` (`opencode acp`), `copilot` (`copilot --acp`), `cline`
(`cline --acp`), `goose` (`goose acp`), `cursor` (`cursor-agent acp`),
`antigravity` (`agy acp`) — the last six all ACP.

`internal/config.DefaultModelProviders = providers.BuiltinIDs()`: every
built-in id accepts `providers.<id>.defaultModel` (env keys stay
claude-native/codex-native only, per `internal/config/provider_env.go`).

## Acceptance criteria

1. README's Supported-agents table lists all ten built-in providers, one row
   each with the command smind starts for it, matching the registry.
2. No page claims the provider id set is `claude-native`, `codex-native`,
   `glm` or `kimi`: getting-started.md's `task send` note and
   configuration.md's `providers.<id>.defaultModel` row cover all ten
   built-ins.
3. index.md's Providers bullet names the agents the page covers (all ten).
4. No non-integrated competitor product is named anywhere (project rule);
   no marketing claim that cannot be pointed to in code.
5. `go test ./internal/hygiene/...` and `sh scripts/verify.sh` (TMPDIR=/tmp)
   pass.

## Test scenarios (named)

- `internal/hygiene` `TestPublicTextHasNoForeignProductNames`,
  `TestPublicTextHasNoLocalPaths`, `TestBacktickedRepoPathsExist` — the docs
  gates over the edited files.
- `cmd/smind` `TestDocsLinksResolve`, `TestDocsFrontMatter`,
  `TestDocsCommandsExist`, `TestDocsForbiddenStrings`,
  `TestCLIReferenceMatchesHelp` — the public-docs drift suite.
- `internal/providers` `TestBuiltinsAreRegistered` — the source of truth the
  docs must match (read-only here).
- `sh scripts/verify.sh` — build + test + lint tri-state.

## Decisions

- One row per provider in the README table (same style as
  public-docs/providers.md's table) rather than the old grouped
  "OpenCode, GitHub Copilot, Cline, Goose, Cursor" row: the grouped row is
  the drift, and per-row commands are verifiable in the registry.
- Verified/unverified wording follows the code's `Health.Unverified` flags:
  OpenCode tested; Copilot, Cline, Goose, Cursor, Antigravity not verified
  against a real login. GLM and Kimi are not called unverified.

## Progress

- [x] Registry inventory and docs comparison.
- [x] README + public-docs edits.
- [x] Checks run (see Validation).

## Validation

- `go test ./internal/hygiene/...` → `ok github.com/spacingmind/smind/internal/hygiene 1.106s`.
- `go test ./cmd/smind/ -run 'TestDocs'` → `ok github.com/spacingmind/smind/cmd/smind 0.592s`
  (TestDocsLinksResolve, TestDocsFrontMatter, TestDocsCommandsExist,
  TestDocsForbiddenStrings, TestCLIReferenceMatchesHelp).
- `go test ./internal/providers/` → `ok` (TestBuiltinsAreRegistered: the
  registry the docs were checked against).
- `TMPDIR=/tmp sh scripts/verify.sh` → `build: PASS`, `test: PASS`
  (`@smind/ui test: Test Files 558 passed (558)`, `Tests 6097 passed (6097)`,
  199 Go packages `ok`), `lint: PASS`, `VERIFY: PASS`.
  First run failed in the web suite only: an esbuild "The service was stopped"
  startup error plus 4 timeout-class flakes (client-state-catalog,
  no-git-surfaces, file-mention, attachments-encode); all four pass alone
  (`bun vitest run <4 files>` → 29/29) and the full re-run is green. The
  change touches no web file.
- README/provider rows cross-checked line by line against
  `internal/providers/providers.go` (builtins table) and the command sources
  `internal/acp/glm.go`, `internal/acp/kimi.go`, `internal/codex/codex.go`.
