---
v: 1
milestone: "C2: New project (workspace.create newFolder + UI)"
base: origin/develop
planRef: docs/plans/active/create-project-c2.md
acs:
  - id: AC1
    text: "name is a single path segment; rejects empty, ., .., separators, NUL, leading/trailing spaces, and existing targets."
    covers: { tests: [TestNewFolder_RejectsInvalidName, TestNewFolder_RejectsExistingTarget], frames: [] }
  - id: AC2
    text: "parent must be an absolute, existing directory; symlinks resolved once; non-dir rejected."
    covers: { tests: [TestNewFolder_ParentValidation], frames: [] }
  - id: AC3
    text: "git=false creates plain folder with vcs=none; git=true creates git repo + initial empty commit with vcs=git and worktree creation succeeds."
    covers: { tests: [TestNewFolder_CreatesPlainFolderWhenGitFalse, TestNewFolder_CreatesGitRepoAndEmptyCommitWhenGitTrue, UC-C2-01, UC-C2-02], frames: [] }
  - id: AC4
    text: "git init and initial commit run through gitsafe stripped mode; fallback daemon identity used only when repo has none configured."
    covers: { tests: [TestNewFolder_GitInitUsesStrippedModeAndFallbackIdentity], frames: [] }
  - id: AC5
    text: "Atomic-ish cleanup: if git init or registration fails after mkdir, remove only what we created and register nothing."
    covers: { tests: [TestNewFolder_CleanupOnGitInitFailure, TestNewFolder_CleanupOnRegistrationFailure], frames: [] }
  - id: AC6
    text: "workspace.create rejects both path and newFolder; same auth/scope (refused for agents, plugins, fleet hosts); no fs.mkdir or workspace.initRepo RPC."
    covers: { tests: [TestWorkspaceCreate_NewFolder_RejectsBothPathAndNewFolder, TestWorkspaceCreate_NewFolder_AuthScope], frames: [] }
  - id: AC7
    text: "Web Add project dialog has live New project card with parent picker, name field, unlocked git toggle defaulting to true, inline validation and daemon errors."
    covers: { tests: [add_project_new_folder_card_is_live_and_switches_step, add_project_new_folder_git_toggle_default_and_copy, add_project_new_folder_submits_with_git_true_and_false, add_project_new_folder_validates_name_and_parent_inline, add_project_new_folder_daemon_error_stays_open_inline, add_project_new_folder_parent_browse_sets_parent, UC-C2-03], frames: [] }
tests:
  - { name: TestNewFolder_RejectsInvalidName, run: "go test ./internal/workspace/ -run '^TestNewFolder_RejectsInvalidName$' -count=1", timeoutSec: 300 }
  - { name: TestNewFolder_RejectsExistingTarget, run: "go test ./internal/workspace/ -run '^TestNewFolder_RejectsExistingTarget$' -count=1", timeoutSec: 300 }
  - { name: TestNewFolder_ParentValidation, run: "go test ./internal/workspace/ -run '^TestNewFolder_ParentValidation$' -count=1", timeoutSec: 300 }
  - { name: TestNewFolder_CreatesPlainFolderWhenGitFalse, run: "go test ./internal/workspace/ -run '^TestNewFolder_CreatesPlainFolderWhenGitFalse$' -count=1", timeoutSec: 300 }
  - { name: TestNewFolder_CreatesGitRepoAndEmptyCommitWhenGitTrue, run: "go test ./internal/workspace/ -run '^TestNewFolder_CreatesGitRepoAndEmptyCommitWhenGitTrue$' -count=1", timeoutSec: 300 }
  - { name: TestNewFolder_GitInitUsesStrippedModeAndFallbackIdentity, run: "go test ./internal/workspace/ -run '^TestNewFolder_GitInitUsesStrippedModeAndFallbackIdentity$' -count=1", timeoutSec: 300 }
  - { name: TestNewFolder_CleanupOnGitInitFailure, run: "go test ./internal/workspace/ -run '^TestNewFolder_CleanupOnGitInitFailure$' -count=1", timeoutSec: 300 }
  - { name: TestNewFolder_CleanupOnRegistrationFailure, run: "go test ./internal/workspace/ -run '^TestNewFolder_CleanupOnRegistrationFailure$' -count=1", timeoutSec: 300 }
  - { name: TestWorkspaceCreate_NewFolder_RejectsBothPathAndNewFolder, run: "go test ./internal/wsapi/ -run '^TestWorkspaceCreate_NewFolder_RejectsBothPathAndNewFolder$' -count=1", timeoutSec: 300 }
  - { name: TestWorkspaceCreate_NewFolder_AuthScope, run: "go test ./internal/wsapi/ -run '^TestWorkspaceCreate_NewFolder_AuthScope$' -count=1", timeoutSec: 300 }
  - { name: add_project_new_folder_card_is_live_and_switches_step, run: "cd web/packages/ui && bunx vitest run src/components/add-project/add-project-dialog.test.tsx -t add_project_new_folder_card_is_live_and_switches_step", timeoutSec: 600 }
  - { name: add_project_new_folder_git_toggle_default_and_copy, run: "cd web/packages/ui && bunx vitest run src/components/add-project/add-project-dialog.test.tsx -t add_project_new_folder_git_toggle_default_and_copy", timeoutSec: 600 }
  - { name: add_project_new_folder_submits_with_git_true_and_false, run: "cd web/packages/ui && bunx vitest run src/components/add-project/add-project-dialog.test.tsx -t add_project_new_folder_submits_with_git_true_and_false", timeoutSec: 600 }
  - { name: add_project_new_folder_validates_name_and_parent_inline, run: "cd web/packages/ui && bunx vitest run src/components/add-project/add-project-dialog.test.tsx -t add_project_new_folder_validates_name_and_parent_inline", timeoutSec: 600 }
  - { name: add_project_new_folder_daemon_error_stays_open_inline, run: "cd web/packages/ui && bunx vitest run src/components/add-project/add-project-dialog.test.tsx -t add_project_new_folder_daemon_error_stays_open_inline", timeoutSec: 600 }
  - { name: add_project_new_folder_parent_browse_sets_parent, run: "cd web/packages/ui && bunx vitest run src/components/add-project/add-project-dialog.test.tsx -t add_project_new_folder_parent_browse_sets_parent", timeoutSec: 600 }
  - { name: UC-C2-01, run: "cd web/e2e && E2E_FULL=1 bunx playwright test specs/create-project-c2.spec.ts -g UC-C2-01 --project=light-1280", timeoutSec: 900 }
  - { name: UC-C2-02, run: "cd web/e2e && E2E_FULL=1 bunx playwright test specs/create-project-c2.spec.ts -g UC-C2-02 --project=light-1280", timeoutSec: 900 }
  - { name: UC-C2-03, run: "cd web/e2e && E2E_FULL=1 bunx playwright test specs/create-project-c2.spec.ts -g UC-C2-03 --project=light-1280", timeoutSec: 900 }
mutations:
  - { id: M1, file: internal/workspace/new_folder.go, change: "remove .. and separator validation in validateNewFolderName", expectFail: [TestNewFolder_RejectsInvalidName] }
  - { id: M2, file: internal/workspace/new_folder.go, change: "skip folder cleanup on registration failure", expectFail: [TestNewFolder_CleanupOnRegistrationFailure] }
  - { id: M3, file: internal/workspace/new_folder.go, change: "skip initial empty commit when git is true", expectFail: [TestNewFolder_CreatesGitRepoAndEmptyCommitWhenGitTrue] }
  - { id: M4, file: web/packages/ui/src/components/add-project/add-project-dialog.tsx, change: "hardcode git: true ignoring the toggle value", expectFail: [add_project_new_folder_submits_with_git_true_and_false] }
frames: []
commands:
  - { id: C1, run: "go test ./internal/workspace/ ./internal/wsapi/ ./internal/hygiene/ -count=1", timeoutSec: 900 }
  - { id: C2, run: "cd web/packages/ui && bunx tsc -b && bun run test", timeoutSec: 1200 }
limits: { budgetUsd: 4, maxMinutes: 60 }
---

# C2 validation contract

Spec: `docs/plans/active/create-project-c2.md`. Daemon + web UI. Frames are captured by the Lead under `~/.smind/dogfood/create-project-c2/`.
