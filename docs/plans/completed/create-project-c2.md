# C2: "New project" — create a new empty folder and register it as a workspace

Size: L (7) — scope 2 (daemon + web), PRs 1, risk 2 (filesystem mkdir/cleanup + git init), decisions 1 (Human decisions recorded below), verify 1 (unit + e2e + light/dark frames).

Contract: `docs/plans/active/create-project-c2.contract.md`.
Supersedes the earlier C2 sketch in `docs/plans/active/create-project-c1.md` and `~/.smind/dogfood/ui-audit-1126/part5-create-project-design.md` where they proposed standalone `fs.mkdir` / `workspace.initRepo` RPCs or a locked git checkbox.

## Human decisions (2026-11-29), recorded

Also recorded as an amendment in `docs/decisions/0063-workspaces-without-a-git-worktree.md`:

1. **API shape:** `workspace.create` gains an optional `newFolder: { parent, name, git }` parameter. The daemon performs `mkdir`, then (only when `git` is `true`) `git init` + an initial empty commit, then registers the workspace. **No standalone `fs.mkdir` RPC and no `workspace.initRepo` RPC.**
2. **Optional git:** `git init` is optional (ADR-0063: a folder without git is a valid workspace whose tasks run in place). The UI checkbox ("Track changes with git") is **checked by default and unlocked** (matches ADR-0063 choice 7: git gives a new project branches, diffs, undo and PRs at no cost, while unchecking creates a plain `vcs: "none"` workspace). The UI must never say the folder "must be a git repository".
3. **Fallback git identity:** When `git: true` runs the initial empty commit, the daemon first checks whether `user.name` and `user.email` are configured (via `gitsafe` stripped `git config --get`). Only for whichever field is missing does the daemon pass a fixed fallback (`-c user.name=sMind` / `-c user.email=smind@local`) on the `commit` invocation itself — without mutating `.git/config`.

## Design and invariants

### Daemon (`internal/workspace`, `internal/wsapi`)

- **`workspace.create` parameters:**
  - Existing: `path`, `title`, `routingPolicy`, `accountIds`.
  - Added: optional `newFolder: { parent: string, name: string, git: bool }`.
  - Supplying both a non-empty `path` and a non-nil `newFolder` is rejected with a clear error.
- **`name` validation (`validateNewFolderName`):**
  - Single path segment only.
  - Reject empty string, `"."`, `".."`, any `/` or `\` (on all OSes), NUL (`\x00`), or leading/trailing whitespace (`strings.TrimSpace(name) != name`).
- **`parent` validation:**
  - Reject empty, NUL, or non-absolute path (`!filepath.IsAbs(parent)`).
  - Resolve symlinks once (`realpath.Resolve(parent)`); verify the resolved path exists and is a directory.
- **Target creation (no reuse of existing paths):**
  - Compute `target = filepath.Join(resolvedParent, name)`.
  - Verify `os.Lstat(target)` does not exist, and create with `os.Mkdir(target, 0o755)` (atomic OS check: fails with `EEXIST` for any existing file, directory, or symlink, including a broken symlink).
- **Git initialization (`git: true`):**
  - Run `git init` and `git commit --allow-empty -m "Initial commit"` inside `target` using `gitsafe` stripped daemon-initiated mode (`gitsafe.StrippedArgs` + `gitsafe.StrippedEnv`, which neutralises hooks, filters, credential helpers, signing, and `protocol.ext`).
  - Check `user.name` and `user.email` with stripped `git config --get`; only supply `-c user.name=sMind` / `-c user.email=smind@local` if unset.
- **Atomic-ish rollback on failure:**
  - Before `mkdir`, check ADR-0063 forbidden paths and workspace overlap where possible.
  - If `git init`, `git commit`, `store.CreateWorkspaceWithVcs`, or `AddWorkspaceAccount` fails after `mkdir` succeeded:
    - If a workspace row was created before `AddWorkspaceAccount` failed, delete that workspace row so no half-registered workspace remains.
    - Remove ONLY what we created: if `gitStarted` is true, remove `filepath.Join(target, ".git")` (verifying it is not a symlink); then call `os.Remove(target)` (which only removes `target` if it is now empty — never `os.RemoveAll(target)`).
- **Auth and scope:**
  - Same callers as `workspace.create`: refused for run-scoped agent connections (`RunScopedMethods`), refused for plugins (`pluginNeverMethods`), refused for fleet hosts (`fleetHostAllowed`), allowed for human connections.
  - No `fs.mkdir` or `workspace.initRepo` method is registered in `wsapi`.

### Web UI (`web/packages/ui/src/components/add-project/`)

- **Method cards (`method-cards.tsx`):**
  - Both "Open a folder" (`add-project-method-open`) and "New project" (`add-project-method-new`) are live selectable buttons with `aria-pressed`.
  - "Clone from Git" and "From a past session" remain disabled with "Coming soon".
- **New project step (`new-folder-step.tsx`):**
  - Parent folder input (`add-project-new-parent-input`) + "Browse…" button (`add-project-new-parent-browse`) reusing `FolderPickerDialog`. Supports `~` expansion using the daemon's home (from `fs.listDir {}`).
  - Folder name input (`add-project-new-name-input`) with inline validation for empty, `.`, `..`, separators (`/` or `\`), and leading/trailing spaces.
  - Optional title disclosure (`Name (optional)`), matching `OpenFolderStep`.
  - Checkbox "Track changes with git" (`add-project-new-git-toggle`), checked by default, unlocked, with plain helper text explaining that unchecking creates a plain folder without git (never saying the folder "must be a git repository").
- **Submit & states (`add-project-dialog.tsx`):**
  - Calls `workspace.create` with `{ newFolder: { parent: expandedParent, name, git }, ...(title ? { title } : {}) }` (no `path` field).
  - On success: records in host recents, notifies `onProjectReady(ws, "created")`, transitions to the done state ("<title> is ready." + "Start a task" / "Done").
  - On daemon error: formats via `daemonSentence`, displays inline (`FormError`), keeps the dialog open with parent, name, title, and git toggle intact.
- Mobile is out of scope.

## Acceptance criteria

- **AC1 (`name` validation):** `name` must be a single path segment; rejects empty, `.`, `..`, `/` or `\`, NUL, leading/trailing spaces, and any already-existing target (dir, file, or symlink).
- **AC2 (`parent` validation):** `parent` must be an absolute, existing directory on the host; symlinks are resolved once; non-dir or missing parent is rejected.
- **AC3 (plain folder & git repo creation):** `git: false` creates an empty folder with `vcs: "none"` and no `.git`; `git: true` creates a folder with `git init` + initial empty commit, `vcs: "git"`, and `CreateTask` can branch a worktree off it.
- **AC4 (gitsafe stripped mode & identity):** `git init` and `git commit` run in `gitsafe` stripped mode (no hooks/filters/helpers/ext); fallback identity (`sMind <smind@local>`) is used only when `user.name`/`user.email` is not configured.
- **AC5 (atomic-ish rollback):** If `git init`, `git commit`, or registration fails after `mkdir`, only what we created (`.git` if started, and the empty directory) is removed and no workspace is registered.
- **AC6 (API shape & auth/scope):** `workspace.create` rejects both `path` and `newFolder` together; auth/scope is unchanged (refused for agent runs, plugins, fleet hosts); no `fs.mkdir` or `workspace.initRepo` RPC exists.
- **AC7 (Web UI New project flow):** "New project" card is live; parent picker reuses `FolderPickerDialog` with `~` support; name validated inline; "Track changes with git" defaults to checked and is unlocked with no "must be a git repository" copy; submits `workspace.create` with `newFolder` and handles success and inline daemon errors.
- **AC8 (Verification & frames):** `sh scripts/verify.sh` passes, mutations M1–M4 are killed, validator passes on exact head, two fresh reviewers sign off, and light+dark screenshots (1280 and 390) are captured under `~/.smind/dogfood/create-project-c2/`.

## Named test scenarios

- `internal/workspace/new_folder_test.go`:
  - `TestNewFolder_RejectsInvalidName`
  - `TestNewFolder_RejectsExistingTarget`
  - `TestNewFolder_ParentValidation`
  - `TestNewFolder_CreatesPlainFolderWhenGitFalse`
  - `TestNewFolder_CreatesGitRepoAndEmptyCommitWhenGitTrue`
  - `TestNewFolder_GitInitUsesStrippedModeAndFallbackIdentity`
  - `TestNewFolder_CleanupOnGitInitFailure`
  - `TestNewFolder_CleanupOnRegistrationFailure`
- `internal/wsapi/workspace_new_folder_test.go`:
  - `TestWorkspaceCreate_NewFolder_RejectsBothPathAndNewFolder`
  - `TestWorkspaceCreate_NewFolder_AuthScope`
- `web/packages/ui/src/components/add-project/add-project-dialog.test.tsx`:
  - `add_project_new_folder_card_is_live_and_switches_step`
  - `add_project_new_folder_git_toggle_default_and_copy`
  - `add_project_new_folder_submits_with_git_true_and_false`
  - `add_project_new_folder_validates_name_and_parent_inline`
  - `add_project_new_folder_daemon_error_stays_open_inline`
  - `add_project_new_folder_parent_browse_sets_parent`
- `web/e2e/specs/create-project-c2.spec.ts`:
  - `UC-C2-01` (new folder with git default -> `.git` + initial commit + done state)
  - `UC-C2-02` (new folder without git -> plain folder, `vcs: "none"`)
  - `UC-C2-03` (existing folder name -> inline error, dialog stays open)

## Mutations

- **M1:** `internal/workspace/new_folder.go` — remove `..` / separator check in `validateNewFolderName` -> `TestNewFolder_RejectsInvalidName` must fail.
- **M2:** `internal/workspace/new_folder.go` — skip folder cleanup when registration fails -> `TestNewFolder_CleanupOnRegistrationFailure` must fail.
- **M3:** `internal/workspace/new_folder.go` — skip initial empty commit when `git: true` -> `TestNewFolder_CreatesGitRepoAndEmptyCommitWhenGitTrue` must fail.
- **M4:** `web/packages/ui/src/components/add-project/add-project-dialog.tsx` — ignore git toggle (hardcode `git: true`) -> `add_project_new_folder_submits_with_git_true_and_false` must fail.

## Staffing

- Go daemon (`internal/workspace/`, `internal/wsapi/`): **peer-codex** (profile 10).
- Web UI (`web/packages/ui/src/components/add-project/`, `web/e2e/specs/create-project-c2.spec.ts` + C1 test update): **peer-glm** (profile 8); Codex fallback if GLM is rate-limited; Sonnet last.
- Lead: spec, ADR-0063 amendment, contract, adversarial review of all peer diffs, verification, mutations, light/dark frames, validator, two fresh reviewers, PR.

## Progress

- [x] Spec, ADR-0063 amendment, and validation contract (#113, v1)
- [x] Go daemon peer (`peer-codex`, task #900 — accepted, merged, archived)
- [x] Web UI peer (`peer-glm`, task #901 — accepted, cherry-picked, archived)
- [x] Lead review, real-browser bug fixes (Checkbox label + blur layout shift), `TMPDIR=/tmp sh scripts/verify.sh` PASS, mutations M1–M4 killed
- [x] Light + dark UI frames (1280 and 390, 20 web-harness settled frames) under `~/.smind/dogfood/create-project-c2/frames/` (REAL-WINDOW desktop frames marked as debt)
- [x] Two fresh reviewers (`peer-codex` task #902: 3 P1 fixed in `81f7a9070`; `peer-agy-sonnet` task #903: 0 P1, 1 P2 + P3s fixed in `e08bf983a`)
- [ ] Validator (profile 5) on exact head
- [ ] PR opened to `develop`

## Validation

- **Full repo verification:** `TMPDIR=/tmp sh scripts/verify.sh` -> `build: PASS`, `test: PASS`, `lint: PASS`, `VERIFY: PASS` (`/tmp/verify.SDS3QY`).
- **Playwright E2E:** `E2E_FULL=1` on `create-project-c2.spec.ts` (`UC-C2-01`..`03`) + `create-project-c1.spec.ts` (`UC-C1-01`) across `light-1280`, `dark-1280`, `light-390`, `dark-390` -> 16/16 passed (`46.5s`).
- **Mutations:** M1 (`TestNewFolder_RejectsInvalidName`), M2 (`TestNewFolder_CleanupOnRegistrationFailure`), M3 (`TestNewFolder_CreatesGitRepoAndEmptyCommitWhenGitTrue`), M4 (`add_project_new_folder_submits_with_git_true_and_false`) — all 4 killed.
- **Fresh Reviewer 1 (`peer-codex`, task #902):** 3 P1 findings (rollback ancestor/target substitution escape; inherited `GIT_DIR`/`GIT_WORK_TREE` redirection; hostile `GIT_TEMPLATE_DIR` symlink writes) — all fixed in `81f7a9070` with `os.OpenRoot`-anchored creation/rollback, sanitized git env + `GIT_CEILING_DIRECTORIES`, `git init --template=`, and regressions.
- **Fresh Reviewer 2 (`peer-agy-sonnet`, task #903):** 0 P1, 1 P2 (missing recents recording assertion in New project unit test), 7 P3s — P2 and clean P3s (submit re-entry guard, failed `~` home lookup error, `aria-describedby` on git checkbox hint) fixed in `e08bf983a`.
- **UI frames:** 20 settled web-harness frames under `~/.smind/dogfood/create-project-c2/frames/` (`UC-C2-01-form`, `UC-C2-01-done`, `UC-C2-02-form`, `UC-C2-02-done`, `UC-C2-03-error` × `{light,dark}-{1280,390}`), visually inspected. REAL-WINDOW macOS desktop frames marked as debt (screen locked / headless environment).
- **Validator:** requested on final head commit via `validation_request` (contract #113, v1).
