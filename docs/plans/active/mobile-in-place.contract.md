---
v: 1
milestone: "ADR-0063 follow-up: the mobile app knows workspaces without git and in-place tasks"
base: origin/develop
planRef: docs/plans/active/mobile-in-place.md
acs:
  - id: AC1
    text: "workspaceHasGit and taskHasGit answer from the wire fields and default to git when absent."
    covers: { tests: [workspaceHasGit_and_taskHasGit_default_to_git], frames: [] }
  - id: AC2
    text: "createTask for a vcs none workspace sends no baseRef/branch/prNumber; a git workspace is unchanged."
    covers: { tests: [createTask_drops_the_start_mode_for_a_folder_without_git, createTask_keeps_the_start_mode_for_a_git_workspace], frames: [] }
  - id: AC3
    text: "The new-task note shows only for a workspace without git."
    covers: { tests: [new_task_note_only_for_a_workspace_without_git], frames: [] }
  - id: AC4
    text: "The task note shows only for an in-place task."
    covers: { tests: [task_note_only_for_an_in_place_task], frames: [] }
  - id: AC5
    text: "getTask calls task.get."
    covers: { tests: [getTask_calls_task_get], frames: [] }
tests:
  - { name: workspaceHasGit_and_taskHasGit_default_to_git, run: "cd mobile && bunx vitest run src/__tests__/vcs.test.ts -t \"workspaceHasGit and taskHasGit default to git\"", timeoutSec: 900 }
  - { name: createTask_drops_the_start_mode_for_a_folder_without_git, run: "cd mobile && bunx vitest run src/__tests__/vcs.test.ts -t \"createTask drops the start mode for a folder without git\"", timeoutSec: 900 }
  - { name: createTask_keeps_the_start_mode_for_a_git_workspace, run: "cd mobile && bunx vitest run src/__tests__/vcs.test.ts -t \"createTask keeps the start mode for a git workspace\"", timeoutSec: 900 }
  - { name: new_task_note_only_for_a_workspace_without_git, run: "cd mobile && bunx vitest run src/__tests__/vcs.test.ts -t \"new task note only for a workspace without git\"", timeoutSec: 900 }
  - { name: task_note_only_for_an_in_place_task, run: "cd mobile && bunx vitest run src/__tests__/vcs.test.ts -t \"task note only for an in place task\"", timeoutSec: 900 }
  - { name: getTask_calls_task_get, run: "cd mobile && bunx vitest run src/__tests__/vcs.test.ts -t \"getTask calls task get\"", timeoutSec: 900 }
mutations:
  - { id: M1, file: mobile/src/vcs.ts, change: "taskHasGit ignores inPlace", expectFail: [workspaceHasGit_and_taskHasGit_default_to_git, task_note_only_for_an_in_place_task] }
  - { id: M2, file: mobile/src/api.ts, change: "createTask keeps the start mode for a folder without git", expectFail: [createTask_drops_the_start_mode_for_a_folder_without_git] }
frames: []
commands:
  - { id: C1, run: "cd mobile && bunx tsc --noEmit", timeoutSec: 900 }
  - { id: C2, run: "cd mobile && bun run test", timeoutSec: 1800 }
  - { id: C3, run: "go test ./internal/hygiene/ -count=1", timeoutSec: 900 }
---

Mobile in-place awareness contract; see the plan. Not verified on a device.
