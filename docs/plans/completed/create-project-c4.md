# Create-project C4: Clone from your GitHub account

Size: M (5) — scope 2 (daemon + web), PRs 1, risk 1 (auth gating, rate-limit discipline, no token leak), decisions 0 (inputs & C3 already settled), verify 1 (unit tests + light/dark UI frames).

## Goal

In the Add project dialog's **Clone from Git** method (C3, #1034), add an inline GitHub repository picker fed by the GitHub account the daemon host is already signed in to: the human searches/browses their accessible repositories (owned + organization + collaborator), picks one, and the existing C3 clone flow runs unchanged with that repository's URL and folder name. Typing or pasting a URL continues to work identically.

## Inputs & References

- `~/.smind/dogfood/ui-audit-1126/part5-create-project-design.md` §2.4, §5, §6 item 4 (local research note).
- C3 implementation: `internal/workspace/clone.go`, `internal/wsapi/workspace_clone.go`, `web/packages/ui/src/components/add-project/clone-step.tsx`, `add-project-dialog.tsx`, `use-clone-project.ts`.
- Existing forge integration: `internal/forge/`, `internal/ghctx/`, `internal/wsapi/forge.go`, `internal/wsapi/forge_auth.go`, `web/packages/ui/src/components/git/forge-settings-link.tsx`, `web/packages/ui/src/components/composer/forge-picker.tsx`.

## Architecture & Wire Contract

### 1. New RPC: `forge.repos`

- **Request**: `{ "query"?: string, "cursor"?: string, "limit"?: number }`
  - Strict JSON decoding (`DisallowUnknownFields`, single JSON value); unknown fields or malformed JSON return `invalid_params` with a fixed message (never echoing input).
  - `query`: optional, trimmed, max 200 chars.
  - `cursor`: optional opaque pagination cursor, trimmed, max 256 chars, printable non-whitespace ASCII.
  - `limit`: optional page size; defaults to `30`, bounded to `[1, 50]` (values > 50 clamped to 50; <= 0 defaults to 30).
- **Response**:
  ```json
  {
    "forge": "github",
    "items": [
      {
        "fullName": "owner/repo",
        "description": "Short description",
        "private": true,
        "defaultBranch": "main",
        "cloneUrl": "https://github.com/owner/repo.git",
        "sshUrl": "git@github.com:owner/repo.git",
        "updatedAt": "2026-11-30T10:00:00Z"
      }
    ],
    "nextCursor": "opaque-cursor",
    "hasMore": true
  }
  ```
  - `items` is always a JSON array (`[]`, never `null`).
  - `nextCursor` is omitted when empty / `!hasMore`.
  - No token, credential, or auth header ever enters any field or error detail. `cloneUrl` is verified `https://` without userinfo; `description` and `sshUrl` are scrubbed via `forge.Scrub` and `description` is clipped.

### 2. Access Control & Never-Lists

- **Human-only**: `"forge.repos"` is added to `permpolicy.HumanOnlyRPCs` (so the policy floor denies shell commands naming it and `humanonly_table_test.go` enforces it stays off `RunScopedMethods`).
- **Not run-scoped**: refused on `runScoped` connections (`codeForbidden`), both at connection dispatch and defensively inside `handleForgeRepos`.
- **Refused for plugins**: `"forge."` is in `pluginNeverPrefixes` (and `"forge.repos"` is verified refused by `pluginSession.Request`).
- **Refused for fleet**: refused on `hostPrincipal` (`pairing`, `pending`, `approved`) connections (`codeForbidden`).
- **Method golden**: `internal/wsapi/testdata/methods.golden` updated with `forge.repos`.

### 3. Forge Client (`internal/forge/repos.go` & `internal/ghctx/repos.go`)

- Separate interface `forge.RepoLister` in `internal/forge/repos.go` (`ListRepos(ctx context.Context, q forge.RepoListQuery) (forge.RepoListResult, error)`), following the `forge.WorkflowRunLister` pattern so existing `forge.Provider` fakes keep their shape.
- `*ghctx.Client` implements `forge.RepoLister` using `gh api graphql` (argv only, no shell, `GH_PROMPT_DISABLED=1`, 15 s timeout, daemon host's existing `gh` credentials only):
  - Queries `viewer.repositories(first: $first, after: $after, affiliations: [OWNER, ORGANIZATION_MEMBER, COLLABORATOR], orderBy: {field: UPDATED_AT, direction: DESC})`.
  - When `query == ""`: `first = limit` (bounded <= 50), direct cursor pagination.
  - When `query != ""`: `first = 100` (single bounded GraphQL call — never loops), case-insensitive multi-term substring match against `fullName` and `description`, returns up to `limit` matches with `nextCursor` when `hasNextPage` is true.
- **Rate-limit discipline**:
  - Single-flight per normalized `(query, cursor, limit)` key via dedicated generation-scoped repository flights with independent caller cancellation and a bounded 15-second operation context.
  - 60-second TTL cache (`c.repoList`, maximum 64 entries) storing successes only (errors never cached).
  - Cache invalidated on `forge.setToken` / `forge.logout` (`forgeAuth.afterChange` calls `gh.c.InvalidateRepoList()`).
  - 403 / 429 handling: `http 429`, `rate limit`, or `http 403` rate/secondary/abuse errors map to `forge.CodeRateLimited` ("GitHub is rate-limiting requests. Try again later.") with `RetryAt`; non-rate-limit `http 403` surfaces a clear permission/forbidden sentence without retrying. Never retries automatically.

### 4. Web UI (`web/packages/ui/src/`)

- **Hook**: `useForgeRepos` (`web/packages/ui/src/hooks/use-forge-repos.ts`) using TanStack React Query (`useInfiniteQuery` with `queryKeys.forgeRepos(query)`, `staleTime: 60_000`, `gcTime: 300_000`, `retry: false`, `retryOnMount: false`, `refetchOnMount: true`) so N renders / re-renders for the same query make 1 RPC call and 403/429 never triggers a retry storm.
- **Query keys & event bridge**: `queryKeys.forgeRepos(query)` + `queryKeys.forgeReposAll()` in `lib/query-keys.ts`; `applyDaemonEvent` invalidates `queryKeys.forgeReposAll()` on `forge.status` events.
- **Component**: `GitHubRepoPicker` (`web/packages/ui/src/components/add-project/github-repo-picker.tsx`) rendered inline inside `CloneStep` when toggled open via a **"Pick from GitHub"** button (no unsolicited `forge.repos` call when the user just types a URL).
  - Protocol choice: `SegmentedControl` with **HTTPS** (default) and **SSH**; clearly states the choice and fills `cloneUrl` (HTTPS) by default or `sshUrl` when SSH is selected.
  - Search `Input` (`role="combobox"`, 300 ms debounce, `ArrowDown`/`ArrowUp`/`Enter`/`Escape` keyboard navigation; `Enter` selects without submitting the surrounding form).
  - List (`role="listbox"`) showing `fullName`, visibility badge (`Private`/`Public` via `StatusBadge`), truncated `description`, and relative `updatedAt` (`formatRelativeTime`), plus a `"Load more"` button when `hasMore && nextCursor`.
  - States: loading (`LoadingRows` / `InlineSpinner`), empty (`EmptyState` or muted status), not signed in / `gh` missing (`forge_unauthenticated` / `forge_cli_missing` → explains on `<hostName>` and renders `ForgeSettingsLink` which closes the Add project dialog and opens Settings > GitHub; URL input below stays usable), error / 403 / 429 (clear `Alert` sentence, no retry storm).
  - Picking a repo fills `value.url` (HTTPS or SSH per choice) and `value.name` (repo name segment after `/`, respecting hand-edited name override), then collapses the picker so the normal C3 clone flow runs unchanged.
  - Uses only existing Astryx-era primitives (`Button`, `Input`, `SegmentedControl`, `StatusBadge`, `Alert`, `LoadingRows`, `ForgeSettingsLink`); zero new dependencies.

## Decisions

1. **Default clone URL protocol**: **HTTPS by default**, with an explicit **HTTPS / SSH** `SegmentedControl` inside the picker so users who prefer SSH can switch before picking. Rationale: matches C3's shorthand expansion (`https://github.com/owner/repo.git`) and works out-of-the-box with the daemon host's `gh` HTTPS credential helper (`forgeAuth.networkGit`).
2. **Inline toggleable picker in `CloneStep`**: Opened by clicking **"Pick from GitHub"** rather than firing `forge.repos` on mount. Rationale: avoids unnecessary GitHub API calls when typing/pasting a URL (rate-limit discipline) and preserves C3 tests unchanged.
3. **Separate `forge.RepoLister` interface**: Follows `forge.WorkflowRunLister` so `forge.Provider` stays minimal and existing test fakes are unaffected.

## Acceptance Criteria & Named Tests

| AC | Requirement | Named Tests |
|---|---|---|
| AC1 | `forge.repos` is human-only, not run-scoped, refused for agent runs / plugins / fleet; strict params; never leaks token into response or error. | `TestForgeRepos_AuthScope`, `TestForgeRepos_NoTokenLeak` |
| AC2 | `forge.repos` returns paged `{fullName, description, private, defaultBranch, cloneUrl, sshUrl, updatedAt}` (owned + org + collaborator), respects bounded page size, supports query filtering and cursor pagination, using fake runner (plus one opt-in skipped live test). | `TestListRepos_PagingAndQuery`, `TestListRepos_LiveIntegration` |
| AC3 | Rate-limit discipline: single-flight per query, 60 s TTL cache (invalidated on auth change), 403/429 mapped to clear error without retry storm. | `TestListRepos_SingleFlightAndCache`, `TestListRepos_RateLimitAndForbidden`, `TestForgeRepos_CacheInvalidatedOnAuthChange` |
| AC4 | Web picker: N renders make 1 `forge.repos` call; debounced search; list displays name/visibility/description/updated; keyboard navigation; loading/empty/429 error states without retry storm. | `github_repo_picker_single_fetch_on_rerenders`, `github_repo_picker_search_keyboard_and_states`, `github_repo_picker_rate_limit_no_retry` |
| AC5 | Not signed in on that host: picker explains and links to Settings > GitHub on that host; URL input still works. | `github_repo_picker_unauthenticated_links_settings` |
| AC6 | Picking a repo fills URL (HTTPS default, SSH when toggled) and folder name (repo name), then C3 clone flow runs unchanged. | `add_project_clone_pick_github_repo_and_clone` |

## Write Scope & Ownership

- **Go Peer (`peer-codex`, profile 10)**:
  - `internal/forge/repos.go`
  - `internal/ghctx/ghctx.go`, `internal/ghctx/repos.go`, `internal/ghctx/repos_test.go`
  - `internal/permpolicy/humanonly.go`
  - `internal/wsapi/forge.go`, `internal/wsapi/forge_auth.go`, `internal/wsapi/forge_repos.go`, `internal/wsapi/forge_repos_test.go`, `internal/wsapi/server.go`, `internal/wsapi/testdata/methods.golden`
- **Web Peer (`peer-glm`, profile 8)**:
  - `web/packages/ui/src/lib/types.ts`, `web/packages/ui/src/lib/query-keys.ts`, `web/packages/ui/src/lib/query/event-bridge.ts`
  - `web/packages/ui/src/hooks/use-forge-repos.ts`
  - `web/packages/ui/src/components/add-project/github-repo-picker.tsx`, `web/packages/ui/src/components/add-project/github-repo-picker.test.tsx`
  - `web/packages/ui/src/components/add-project/clone-step.tsx`, `web/packages/ui/src/components/add-project/add-project-dialog.tsx`, `web/packages/ui/src/components/add-project/add-project-dialog.test.tsx`

## Progress

- [x] Spec and validation contract written.
- [x] Go peer implementation (`forge.repos`, gating, single-flight, cache, tests).
- [x] Web peer implementation (`GitHubRepoPicker`, `useForgeRepos`, `CloneStep` integration, tests).
- [x] Lead review, integration, `sh scripts/verify.sh` PASS.
- [x] Mutation checks killed.
- [ ] Validator pass on exact head.
- [x] Fresh reviewer (`peer-codex`) + P1/P2 fixes.
- [x] Settled light + dark UI frames (1280 + 390) under `~/.smind/dogfood/create-project-c4/`.
- [ ] PR opened to `develop`.

## Validation

- Staffing: Antigravity Lead authored the spec and integrated the work; Go peer #926 used peer-codex. Web peer #927 started on peer-glm but hit its 5-hour quota before producing commits; peer-codex completed that task. Codex Lead took over task #925 after Antigravity exhausted its weekly quota. No further implementation peers were launched.
- ACCEPT Go candidate `b6b374fe8`, `b6beb0f5e` and web candidate `ef235c495`, `47780283d`, `a8de50f9f`: reviewed implementation and tests, with subsequent review corrections below. Both implementation peer tasks are archived.
- ACCEPT fresh reviewer #929's report at exact commit `55d0a84f40e856aac617b1815b714fc56777fcce`: 2 P1, 7 P2, 1 P3 findings; no edits. Review evidence retained at `~/.smind/dogfood/create-project-c4/fresh-review.txt`.
- All 10 findings addressed by `f5b2ce01a` and `0ad6fee4b`: preserve matching search items via edge cursors; isolate caller cancellation; bound Go/web caches; suppress error retries on remount; refresh stale successes; expose a permission-specific 403 sentence; scroll keyboard selection into view; intercept Escape throughout picker; make single-flight overlap deterministic; normalize and validate cursor/query correctly.
- Previous Lead killed mutations M1 (remove human-only registration), M2 (remove flight sharing), M3 (return unsanitized description) after the review fixes. Handoff transcript retained at `~/.smind/dogfood/create-project-c4/previous-lead.log`; validator independently repeats them on the final commit.
- Frame harness: `web/e2e/specs/create-project-c4.spec.ts`, mocking only `forge.repos` over the browser WebSocket while using an isolated real daemon. Covers signed-in list, search, held loading, empty, picked, not-signed-in, 403, and rate limit. TypeScript and no-sleep lint passed.
- Live GitHub and an actual network clone are deliberately not exercised; unit tests use fake GitHub runners and the live integration test remains opt-in.

- Full verification PASS: `GOMAXPROCS=4 GOFLAGS=-p=2 TMPDIR=/tmp sh scripts/verify.sh` (build/test/lint PASS), started at load 10.83 with no validator running. Logs: `~/.smind/dogfood/create-project-c4/verify2/` and `verify2-result.log`. UI suite: 557 files / 6076 tests passed; relay client 232, relay web 33.
- Initial full run (started at load 11.93) failed only `TestArchivePreviewLookup_SecondPreviewInTheFloorMakesNoSecondCall`: host load rose above 65; test took 8.56s while asserting a real 5s cache floor. Three isolated reruns passed, then the entire suite passed with bounded Go concurrency. Initial logs retained in `verify/` and `verify-result.log`; no unrelated test was changed.

- AC1–AC6 confirmed by the full test run: the named Go and web tests are included in `task test`. Auth refusals and token scrubbing, bounded paging/filtering, single-flight/cache/auth invalidation, picker cache/search/keyboard/error states, host-specific setup link, and HTTPS/SSH selection into the existing clone flow all pass.
- Browser validation: `TMPDIR=/tmp E2E_FULL=1 C4_FRAMES_DIR=$HOME/.smind/dogfood/create-project-c4 E2E_LOG_DIR=$HOME/.smind/dogfood/create-project-c4/e2e-logs bun run --cwd web/e2e test specs/create-project-c4.spec.ts --workers=1`: 4 passed (50.5s). Every frame was opened by the Codex Lead: eight states × light/dark × 1280/390 = 32 PNGs. Names: `UC-C4-01-picker-{list,search,loading,empty,picked,unauth,forbidden,ratelimit}-{light,dark}-{1280,390}.png`.
- Visual review: list names/badges fit both widths, long descriptions truncate; permission/rate-limit text wraps on mobile, rate-limit retry is disabled, sign-in link and URL input remain available. Existing dialog scrolling accommodates the longer picker form. No additional UI fixes required.
- All acceptance criteria are confirmed; this plan moves to completed. PR publication and independent validator verdict are release gates tracked in the PR/final handoff so recording the verdict does not invalidate its commit. The two remaining workflow checkboxes above intentionally await those external results.
