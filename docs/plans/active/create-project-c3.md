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

- Read protocol, C2 spec/code, local design notes and ADRs; discovered profiles and workspace.
- Spec/contract prepared before code. No implementation yet.

## Validation

Pending: all tests, mutations, frames, fresh reviews, validator and PR. Evidence under `~/.smind/dogfood/create-project-c3/`. Scratch daemon must use isolated SMIND_HOME and port; track and kill only started PIDs. No real db/config writes, stash, force push or history rewrite. Do not merge.
