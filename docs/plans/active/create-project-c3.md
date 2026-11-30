# C3: Clone from Git by URL

Size: L (8) — scope 2, PRs 1, risk 2, decisions 1, verification 2. HIGH-RISK.
Owner: Lead A, task 912. Base: origin/develop (C2 #1033 merged).
Contract: `docs/plans/active/create-project-c3.contract.md`.

## Acceptance criteria and named tests

- AC1: Human-only asynchronous `workspace.clone {url,parent,name,title?}` returns `{id}`; `workspace.clone.cancel {id}` cancels it. Run-scoped callers, plugins and fleet are refused for both methods, matching workspace.create. Named tests: `TestWorkspaceClone_AuthScope`, `TestWorkspaceClone_EventsAndCancel`.
- AC2: Accept HTTPS, SSH, scp user@host:path and owner/repo shorthand (https://github.com/owner/repo.git). Reject file/ext/fd/local/option-leading/helper forms, credential-bearing HTTPS, malformed hosts, whitespace/control injection. SSH user names are allowed, passwords are not. Tests: `TestClone_URLAllowlist`, `TestClone_URLRefusals` (subcase for each class).
- AC3: Reuse C2 single-segment name and absolute/existing/resolved-parent validation. Refuse any existing target before work and atomically at publication, including broken symlinks and a target appearing during clone. Clone only into a hidden random directory created under the parent. Test: `TestClone_DestinationValidation`, `TestClone_ExistingTargetAtPublish`.
- AC4: Failure, cancellation, timeout and registration failure register nothing and clean only the created staging tree, anchored with directory handles/identity checks against symlink and ancestor substitution. Never recursively delete the published target. Tests: `TestClone_Cleanup`, `TestClone_SymlinkSafety`.
- AC5: Git uses gitsafe stripped daemon mode and clone-specific hardening. No submodules, templates, hooks, interactive prompts or injected environment selectors. Only host-owned trusted git/gh login is used. Tests: `TestClone_Hardening`, `TestClone_ProgressCap`, `TestClone_CancelTimeout`.
- AC6: Successful clone registers vcs=git and detects its default branch, emits exactly one terminal done event carrying the workspace; failed clone emits failed and no workspace. Tests: `TestClone_RegistersGitAndDefaultBranch`, `TestWorkspaceClone_EventsAndCancel`. Network integration: `TestClone_HTTPSIntegration` opt-in only, skipped by default.
- AC7: Live Clone from Git card; URL with owner/repo hint; parent typed or FolderPickerDialog; derived editable folder name; optional title; ask destination each time. Current connection only. Pending Cloning… and Cancel; inline errors preserve fields, authentication errors direct sign-in to git/gh on the named host; C2 done state and recents for completed workspace only. Tests: `add_project_clone_form_and_defaults`, `add_project_clone_submit_progress_done`, `add_project_clone_cancel_and_error`, `add_project_clone_parent_picker`, `add_project_clone_resets_destination`.
- AC8: verify.sh PASS, own mutations killed, two fresh reviews with P1/P2 fixed, exact-head validator verdict, light/dark 1280/390 settled frames for form/progress/error/cancel/done. Browser scenario `UC-C3-01` covers these states with mocked transport and no network.

## Decisions

Human decisions: destination asked each time (no remembered parent); only daemon-host credentials; current connection only, no fleet rows. ADR-0063/C2 validation and rollback discipline reused; ADR-0048 no fleet filesystem access.

Wire contract shared between independent peers:
- Start response `{id: string}`.
- Events `workspace.clone.progress {id, output: string}`, `workspace.clone.done {id, workspace: Workspace}`, `workspace.clone.failed {id, error: string, cancelled?: boolean}`. Event payload follows existing wsapi event envelope conventions.
- Cancellation response `{cancelled: boolean}`; unknown/terminal operation is handled clearly and never affects other operations. Start subscribes before execution can publish terminal events (UI subscribes before RPC and buffers early events).
- Operations bound to initiating human connection; disconnect cancels work and API Close drains workers. No persistent operation schema/store migration.
- Ten-minute timeout; 64 KiB total retained/forwarded progress, batched/bounded events; safe generic auth guidance, no credentials in errors/events.
- gitsafe.StrippedArgs and StrippedEnv, plus protocol.allow=never, protocol.https.allow=always, protocol.ssh.allow=always; `clone --no-recurse-submodules --template= --progress -- <url> <staging>` (option boundary). Disable recursive config too. Disable URL rewrite/helper bypasses and inherited GIT_CONFIG/selector/transport environment injections. Preserve trusted host global credential helpers as supported by gitsafe, never repo-supplied helpers. No UI/RPC tokens.
- GIT_TERMINAL_PROMPT=0, GIT_ASKPASS=true, SSH_ASKPASS=true; controlled GIT_SSH_COMMAND=ssh -o BatchMode=yes; ignore inherited GIT_SSH / SSH variants. Strip repository/object/index/template selectors as C2 does.
- Process-group cancellation kills only the group created for this operation, waits before cleanup; timeout and output cap exercised with injected runner, no wall-clock races.
- Atomic no-replace rename required: existence-check followed by ordinary replacing rename is insufficient. Reuse platform patterns/dependency if present. Staging cleanup anchored to os.Root with identity checks; registration failure must not recursively delete the final target.
- Default branch via safe local ref detection. Empty upstream must return a clear error if it cannot support registering a git workspace; no synthesized initial commit.
- UI follows C2 layout/tokens and accessibility (frontend-design skill; established design takes precedence over redesign). Hide/disable competing submits/method switches while pending; teardown unsubscribes and cancels operation, ignores late events.

## Mutations

- M1: remove URL scheme/transport refusal in `internal/workspace/clone.go`; `TestClone_URLRefusals` must fail.
- M2: skip staging cleanup on failure; `TestClone_Cleanup` must fail.
- M3: remove publication no-replace protection; `TestClone_ExistingTargetAtPublish` must fail and protect existing contents.
- M4: enable submodule recursion/remove no-recurse flag; `TestClone_Hardening` must fail.
- M5: remove clone/cancel from human-only gate; `TestWorkspaceClone_AuthScope` must fail.
- M6: ignore clone done or error event in UI; `add_project_clone_submit_progress_done` or `add_project_clone_cancel_and_error` must fail.

## Staffing and scope ownership

Go: peer-codex profile 10, internal/workspace, internal/wsapi, internal/gitsafe; gating fixtures elsewhere only as required. Web: peer-glm profile 8, add-project UI, necessary web types/client and C3 e2e; no Go writes. Lead exclusively owns spec/contract/evidence/integration/mutations/PR. Fallback order per Human: profile 13 then 6, recorded truthfully. At most two peers live. Two fresh reviewers after integration: profile 10 transport/cleanup; profile 13 (6 fallback) gates/UI.

## Progress

- Spec and contract committed first (`0c3db54f7`).
- Go peer (#913, `peer-codex` profile 10) implemented staged clone, gitsafe isolation, atomic publication, and connection-bound async wsapi handlers across 3 commits (`f5d656314`, `4ac1929a8`, `4408a9abe`) before hitting Codex workspace credit limit. Reviewed, accepted, cherry-picked onto Lead branch (`8c42be58a`, `afb6588cd`, `7348a03f3`), polished with safe sentinel error mapping + subprocess plugin refusal coverage (`4b2dabaac`), and archived #913.
- Web peer (#914, `peer-glm` profile 8) hit 5h window during step 2, resumed after 14:03 reset, completed steps 1–3 (`c4acd92d0`, `3091502f4`, `0c1a661ba`, `6a8191937`) including Lead review fixes (late-id cancel on unmount, host-named redacted error guidance) and 20 settled light/dark 1280/390 frames. Reviewed, accepted, cherry-picked (`880bdf061`, `c209e3aab`, `01b588c84`, `2cfc994a5`), polished (`0d6fa6c10`: shorthand alignment + disabled inputs while pending), and archived #914.
- Lead handoff: original Codex Lead hit credit limit; Antigravity Lead (Gemini 4 Neon) took over task #912 to integrate, verify, review, mutate, and open PR.
- First `verify.sh` caught repo-wide guard tests (`internal/crash` goroutine coverage & `goSitePolicy`, `internal/fsutil` `IsLink` guard, macOS `/tmp` realpath assertion in `TestClone_RegistersGitAndDefaultBranch`) — fixed in `d4b28f0b6`.
- Two fresh independent read-only reviewers ran on `0d6fa6c10` and archived (#916 `peer-sonnet` profile 6 as Codex fallback: P0=0, P1=0, P2=5, P3=9; #917 `peer-agy-sonnet` profile 13: P0=0, P1=0, P2=4, P3=9).
- All actionable P2 findings (and selected P3 hardening) fixed in `7f0d2bf8c` (Go: system/Xcode credential helper discovery for macOS `osxkeychain`, skip `=` credential keys, distinct `ErrClonePublishFailed` vs `EEXIST`, process-group drain wait + real descendant `ESRCH` assertion, uppercase scheme + bidi/zero-width `Cf` URL refusals, non-droppable terminal clone events on subscriber queue overflow) and `88599d7dd` (Web: `mountedRef` guard against unmount during `~` home lookup, queued cancel before `{id}`, keep terminal listener after cancel so racing `done` isn't discarded, 2.5s terminal-drop fallback timer, `role="status"` progress region, e2e aligned to real redacted daemon guidance and distinct `opId`s). Residual P2 note: R1-P2-4 (SIGKILL mid-publish crash recovery) is intentionally retained as-designed to preserve AC4's invariant that registration failure never deletes a published target.

## Validation

- Mutations M1–M6 all KILLED locally (zero survivors):
  - M1 (`internal/workspace/clone.go` drop scheme check) -> `TestClone_URLRefusals` FAIL.
  - M2 (`internal/workspace/clone.go` skip staging cleanup) -> `TestClone_Cleanup` FAIL.
  - M3 (`internal/workspace/clone_publish_darwin.go` drop `unix.RENAME_EXCL`) -> `TestClone_ExistingTargetAtPublish` FAIL (`published over target`).
  - M4 (`internal/workspace/clone.go` enable `--recurse-submodules`) -> `TestClone_Hardening` FAIL.
  - M5 (`internal/permpolicy/humanonly.go` remove `workspace.clone`/`workspace.clone.cancel`) -> `TestWorkspaceClone_AuthScope` FAIL.
  - M6 (`web/packages/ui/src/components/add-project/add-project-dialog.tsx` no-op `onDone`) -> `add_project_clone_submit_progress_done` FAIL.
- Settled light/dark 1280/390 frames (20 PNGs: form, progress, error, cancel, done) captured via `UC-C3-01` under `~/.smind/dogfood/create-project-c3/frames/` and visually inspected.
- Validator (`validation_request`): deferred pending Supervisor notice that validator profile fix is ready.
- Real-window desktop macOS capture and opt-in live HTTPS network clone (`TestClone_HTTPSIntegration`) not run (documented as not verified).
