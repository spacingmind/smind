# Mobile: aware of workspaces without git and in-place tasks (ADR-0063 follow-up)

Size S, mobile only, no daemon or wire change. Contract: `docs/plans/active/mobile-in-place.contract.md`. Native screenshots are a Human item: this PR is verified by unit tests only and says "not verified on device".

## What is true today (read on develop 5a0cd1bc0)
- The wire already has `workspace.vcs` ("git" | "none") and `task.inPlace` (ADR-0063 slice 1); the mobile `Workspace` and `Task` types (`mobile/src/api.ts`) declare neither.
- The mobile app has **no** git, PR, branch or diff control today: `TaskDetailScreen`, `NewTaskScreen` and `StartModeField` (renders nothing) contain none; the only git-shaped surface is `StartMode` / `startModeParams` / `createTask` in `api.ts` (baseRef, branch, prNumber), which no screen reaches except the HEAD default. So "hide the git controls" means: keep it that way on purpose, behind one helper, and never send a git start mode for a folder without git.
- The web app hides everything git behind `taskHasGit` / `workspaceHasGit` (`web/packages/ui/src/lib/vcs.ts`) and shows "Runs directly in your folder. Changes can't be undone yet." in the task header for an in-place task.

## Decisions
- D1 Types: `Workspace.vcs?: 'git' | 'none'` and `Task.inPlace?: boolean`, both optional (an older daemon omits them: treated as git / not in place).
- D2 One pure module `mobile/src/vcs.ts`: `workspaceHasGit(ws)`, `taskHasGit(task)` (same meaning as the web helpers, missing field = has git) and the two sentences: `IN_PLACE_NOTE = "Runs directly in your folder. Changes can't be undone yet."` (task screen) and `NO_GIT_FOLDER_NOTE = "This folder isn't a git repository. sMind runs tasks directly in it, and changes can't be undone yet."` (new-task form). Wording matches the web.
- D3 `createTask` / `startModeParams` never send `baseRef`, `branch` or `prNumber` for a workspace without git: `createTask` takes an optional `vcs` of the workspace and drops the start mode when it is `'none'`. `StartModeField` renders nothing for such a workspace (it already renders nothing today; the guard is for the day it renders something).
- D4 `NewTaskScreen` shows `NO_GIT_FOLDER_NOTE` under the workspace choice when the chosen workspace has `vcs: 'none'`.
- D5 `TaskDetailScreen` reads the task once (`task.get`, failure ignored: no note, no error) and shows `IN_PLACE_NOTE` as a muted one-line note when `task.inPlace` is true, in the same style and place family as the existing fork banner / header notes. All logic is in pure modules (`vcs.ts`, a `taskNote` view function); the screens stay thin views, as the repo's other mobile screens do.
- D6 No new colours (the `noHardcodedColors` test stays green), no new dependency.

## Acceptance criteria
- AC1 `workspaceHasGit` / `taskHasGit` answer from the wire fields and default to "has git" when the field is absent.
- AC2 `createTask` for a `vcs: 'none'` workspace sends no baseRef/branch/prNumber even if a start mode is passed; for a git workspace it is unchanged.
- AC3 The new-task view model returns the no-git note only for a `vcs: 'none'` workspace.
- AC4 The task view model returns the in-place note only for `inPlace: true`, and nothing while the task is not loaded or the load failed.
- AC5 `getTask` calls `task.get` with the task id and returns the typed task.
- AC6 Typecheck, the whole mobile vitest suite and `noHardcodedColors` pass.

## Test scenarios (named)
`mobile/src/__tests__/vcs.test.ts`: `workspaceHasGit_and_taskHasGit_default_to_git`, `createTask_drops_the_start_mode_for_a_folder_without_git`, `createTask_keeps_the_start_mode_for_a_git_workspace`, `new_task_note_only_for_a_workspace_without_git`, `task_note_only_for_an_in_place_task`, `getTask_calls_task_get`.

## Mutations
M1 `taskHasGit` ignores `inPlace` -> `workspaceHasGit_and_taskHasGit_default_to_git` / `task_note_only_for_an_in_place_task` fail. M2 `createTask` stops dropping the start mode -> `createTask_drops_the_start_mode_for_a_folder_without_git` fails.

## Not verified (said in the PR)
No device or simulator run, no screenshots (Human item); the screens are exercised through their pure view functions only.

## Staffing
Peer (Codex, GLM and peer-sonnet in that order of availability) writes it; the Lead reviews every line, runs the mutations, requests the validator.

## Progress
- Spec and contract first.

## Validation
- Pending.
