---
v: 1
milestone: "#1107 tasks without a worktree"
base: origin/develop
planRef: "#1107"
acs:
  - id: AC1
    text: "worktree none has no branch or worktree, runs in task scratch, archive removes scratch."
    covers: { tests: [lifecycle], mutations: [scratch-mode] }
  - id: AC2
    text: "Task and run git fields remain empty and git-only actions return typed errors."
    covers: { tests: [git-actions, run-provenance] }
  - id: AC3
    text: "RPC, CLI, MCP, automation template, profile defaults and web expose scratch mode; automation archiveWhenDone works with it."
    covers: { tests: [entrypoints, automation, profiles, web] }
  - id: AC4
    text: "Defaults stay git except Supervisor profiles; explicit mode overrides defaults."
    covers: { tests: [profiles, entrypoints] }
  - id: AC5
    text: "Living docs supersede ADR-0063 choice 6 for scratch tasks and describe controls and lifecycle."
    covers: { commands: [docs] }
tests:
  - { name: lifecycle, run: "go test -p 2 ./internal/workspace -run 'Test(CreateTask_WorktreeNone|ArchiveTask_WorktreeNone)' -count=1", timeoutSec: 180 }
  - { name: git-actions, run: "go test -p 2 ./internal/workspace ./internal/wsapi -run 'TestGitActions_WorktreeNone' -count=1", timeoutSec: 180 }
  - { name: run-provenance, run: "go test -p 2 ./internal/runs -run 'Test.*WorktreeNone' -count=1", timeoutSec: 180 }
  - { name: entrypoints, run: "go test -p 2 ./cmd/smind ./internal/wsapi -run 'Test(TaskNew_CLI_NoWorktreeFlag|MCPTaskNew_WorktreeParam|TaskCreate_Worktree)' -count=1", timeoutSec: 180 }
  - { name: automation, run: "go test -p 2 ./cmd/smind ./internal/automation -run 'TestAutomation.*WorktreeNone' -count=1", timeoutSec: 180 }
  - { name: profiles, run: "go test -p 2 ./internal/store ./internal/profiles ./internal/wsapi -run 'Test.*(DefaultWorktree|WorktreeDefault)' -count=1", timeoutSec: 180 }
  - { name: web, run: "cd web/packages/ui && bun run test -- src/components/task-new-worktree-option.test.tsx src/components/task-no-worktree-panel.test.tsx src/components/settings/automations.test.tsx", timeoutSec: 180 }
mutations:
  - id: scratch-mode
    file: internal/workspace/task.go
    change: "Change the scratch-mode branch condition from p.worktreeMode == none to false, forcing git task creation."
    expectFail: [lifecycle]
commands:
  - { id: docs, run: "rg -n '1107|supersed|defaultWorktree|no-worktree' docs/workspaces.md docs/automations.md", timeoutSec: 30 }
  - { id: build, run: "go build ./... && GOOS=windows go build ./...", timeoutSec: 600 }
  - { id: vet, run: "go vet ./...", timeoutSec: 600 }
  - { id: go-tests, run: "go test -p 2 ./internal/workspace/... ./internal/wsapi/... ./internal/automation/... ./internal/runs/... ./internal/store/... ./internal/profiles/... ./cmd/smind", timeoutSec: 1200 }
  - { id: lint, run: "task lint", timeoutSec: 600 }
limits: { budgetUsd: 5, maxMinutes: 120 }
---

Size: L (7): scope 2, PRs 1, risk 2, decisions 0, verification 2.
Spec: https://github.com/spacingmind/smind/issues/1107.
Human accepted recommended decisions on 2026-12-03: task-owned scratch folders,
Supervisor defaults none, folderless spaces out of scope. No in-place git tasks.
Inherited checkpoint code must be critically reviewed, corrected and tested.
Validation runs with TMPDIR=/Volumes/SN7100/Coding/.local/tmp and GOMAXPROCS=4.
