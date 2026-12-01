---
v: 1
milestone: "Per-turn file undo (#1053, ADR-0057 PR 3/4)"
base: origin/develop
planRef: docs/plans/active/turn-file-undo.md
acs:
  - id: AC1
    text: "A capture anchors a tree and leaves the real index and HEAD untouched. Ignored files are excluded. A timed-out capture records nothing and leaves the run done."
    covers: { tests: [TestCapture_TreeBeforeAfterLeavesIndexAndHeadUntouched, TestCapture_IgnoredFilesExcluded, TestCapture_TimeoutRecordsNothingAndRunUnaffected], mutations: [M1] }
  - id: AC2
    text: "Undo restores the before blobs. A dry run writes nothing and records nothing. The chat title, the prompt, and HEAD are unchanged."
    covers: { tests: [TestUndo_RestoresBeforeBlobs] }
  - id: AC3
    text: "A file edited after the turn refuses the whole undo. A sibling file the turn also changed stays at its after content."
    covers: { tests: [TestUndo_RefusesWhenFileChangedSince, TestUndo_AtomicNothingTouchedOnAnyRefusal], mutations: [M2] }
  - id: AC4
    text: "Undo removes a symlink at the restored path and writes the old file. The file outside the worktree that the symlink named is not modified."
    covers: { tests: [TestUndo_NeverFollowsSymlinks], mutations: [M3] }
  - id: AC5
    text: "A HEAD that moved after the turn is head_moved. A turn whose base_sha differs from head_sha is turn_committed. Neither call writes the files."
    covers: { tests: [TestUndo_RefusesWhenHeadMoved, TestUndo_RefusesCommittedTurn] }
  - id: AC6
    text: "An overlapping user run refuses with shared_worktree until confirmShared, which then restores."
    covers: { tests: [TestUndo_SharedWorktreeNeedsConfirm] }
  - id: AC7
    text: "A file the turn created is deleted on undo."
    covers: { tests: [TestUndo_DeletesFilesTheTurnCreated] }
  - id: AC8
    text: "A secret path refuses the whole undo. The result lists only the secret paths and contains no file contents. The sibling file is unchanged."
    covers: { tests: [TestUndo_SecretPathNeverRestored] }
  - id: AC9
    text: "A second undo of the same turn is already_undone and does not write again."
    covers: { tests: [TestUndo_Twice_IsRefused] }
  - id: AC10
    text: "A branch push refspec cannot carry refs/smind/turns. Retention drops the refs. Task delete and archive drop them too."
    covers: { tests: [TestTurnRefs_NeverReachAPush, TestTurnRefs_PrunedWithRetention, TestTurnRefs_DroppedOnTaskDelete] }
  - id: AC11
    text: "turn.undo, chat.fork, and chat.forkSeed are human-only and not run-scoped. A run-scoped turn.undo is forbidden. Codex fork stays fork_unsupported."
    covers: { tests: [TestRPC_ForkRetryUndoAreHumanOnly, TestForkAnchorOf_RefusalsAreReasons], mutations: [M4] }
  - id: AC12
    text: "Web shows Undo files only on a done turn when the callback is set, and offers it inside the fork and retry dialogs without confirming those dialogs. Mobile shows it only for a done turn that is not live. No browser frames."
    covers: { tests: [undo_files_only_on_done_turn, undo_offered_on_fork_and_retry, mobile_undo_files_only_on_done_turn] }
tests:
  - { name: TestCapture_TreeBeforeAfterLeavesIndexAndHeadUntouched, run: "go test ./internal/workspace -run '^TestCapture_TreeBeforeAfterLeavesIndexAndHeadUntouched$' -count=1", timeoutSec: 180 }
  - { name: TestCapture_IgnoredFilesExcluded, run: "go test ./internal/workspace -run '^TestCapture_IgnoredFilesExcluded$' -count=1", timeoutSec: 180 }
  - { name: TestCapture_TimeoutRecordsNothingAndRunUnaffected, run: "go test ./internal/runs -run '^TestCapture_TimeoutRecordsNothingAndRunUnaffected$' -count=1", timeoutSec: 180 }
  - { name: TestUndo_RestoresBeforeBlobs, run: "go test ./internal/runs -run '^TestUndo_RestoresBeforeBlobs$' -count=1", timeoutSec: 180 }
  - { name: TestUndo_RefusesWhenFileChangedSince, run: "go test ./internal/runs -run '^TestUndo_RefusesWhenFileChangedSince$' -count=1", timeoutSec: 180 }
  - { name: TestUndo_AtomicNothingTouchedOnAnyRefusal, run: "go test ./internal/runs -run '^TestUndo_AtomicNothingTouchedOnAnyRefusal$' -count=1", timeoutSec: 180 }
  - { name: TestUndo_NeverFollowsSymlinks, run: "go test ./internal/runs -run '^TestUndo_NeverFollowsSymlinks$' -count=1", timeoutSec: 180 }
  - { name: TestUndo_RefusesWhenHeadMoved, run: "go test ./internal/runs -run '^TestUndo_RefusesWhenHeadMoved$' -count=1", timeoutSec: 180 }
  - { name: TestUndo_RefusesCommittedTurn, run: "go test ./internal/runs -run '^TestUndo_RefusesCommittedTurn$' -count=1", timeoutSec: 180 }
  - { name: TestUndo_SharedWorktreeNeedsConfirm, run: "go test ./internal/runs -run '^TestUndo_SharedWorktreeNeedsConfirm$' -count=1", timeoutSec: 180 }
  - { name: TestUndo_DeletesFilesTheTurnCreated, run: "go test ./internal/runs -run '^TestUndo_DeletesFilesTheTurnCreated$' -count=1", timeoutSec: 180 }
  - { name: TestUndo_SecretPathNeverRestored, run: "go test ./internal/runs -run '^TestUndo_SecretPathNeverRestored$' -count=1", timeoutSec: 180 }
  - { name: TestUndo_Twice_IsRefused, run: "go test ./internal/runs -run '^TestUndo_Twice_IsRefused$' -count=1", timeoutSec: 180 }
  - { name: TestTurnRefs_NeverReachAPush, run: "go test ./internal/workspace -run '^TestTurnRefs_NeverReachAPush$' -count=1", timeoutSec: 180 }
  - { name: TestTurnRefs_PrunedWithRetention, run: "go test ./internal/runs -run '^TestTurnRefs_PrunedWithRetention$' -count=1", timeoutSec: 180 }
  - { name: TestTurnRefs_DroppedOnTaskDelete, run: "go test ./internal/workspace -run '^TestTurnRefs_DroppedOnTaskDelete$' -count=1", timeoutSec: 180 }
  - { name: TestRPC_ForkRetryUndoAreHumanOnly, run: "go test ./internal/wsapi -run '^TestRPC_ForkRetryUndoAreHumanOnly$' -count=1", timeoutSec: 180 }
  - { name: TestForkAnchorOf_RefusalsAreReasons, run: "go test ./internal/runs -run '^TestForkAnchorOf_RefusalsAreReasons$' -count=1", timeoutSec: 180 }
  - { name: undo_files_only_on_done_turn, run: "cd web/packages/ui && bunx vitest run src/components/timeline/run-timeline.test.tsx -t undo_files_only_on_done_turn", timeoutSec: 180 }
  - { name: undo_offered_on_fork_and_retry, run: "cd web/packages/ui && bunx vitest run src/components/fork-chat-dialog.test.tsx -t undo_offered_on_fork_and_retry", timeoutSec: 180 }
  - { name: mobile_undo_files_only_on_done_turn, run: "cd mobile && bunx vitest run src/__tests__/undoFiles.test.ts -t mobile_undo_files_only_on_done_turn", timeoutSec: 180 }
mutations:
  - { id: M1, file: internal/workspace/turntree.go, change: "Replace both envWithIndex(tmpName) arguments on the git add and git write-tree calls with nil. Leave update-ref unchanged. The file must still compile.", expectFail: [TestCapture_TreeBeforeAfterLeavesIndexAndHeadUntouched] }
  - { id: M2, file: internal/runs/turnundo.go, change: "In planUndo, when a path matches neither blob, append Action restore instead of Reason changed_since.", expectFail: [TestUndo_RefusesWhenFileChangedSince] }
  - { id: M3, file: internal/workspace/turntree.go, change: "In RestoreEntry, do not remove a symlink at the final path. Write the restored bytes with os.WriteFile so the symlink is followed.", expectFail: [TestUndo_NeverFollowsSymlinks] }
  - { id: M4, file: internal/wsapi/turn_undo.go, change: "Replace refuseAgent(m, rc) with error(nil). Leave the if statement. The file must still compile, and a run-scoped caller is no longer rejected there.", expectFail: [TestRPC_ForkRetryUndoAreHumanOnly] }
writeScope:
  paths:
    - internal/workspace
    - internal/runs
    - internal/store
    - internal/wsapi
    - internal/permpolicy
    - cmd/smind
    - web/packages/ui
    - mobile/src
    - docs/plans/active
    - docs/workspaces.md
limits:
  budgetUsd: 1
  maxMinutes: 90
---

#1053 per-turn file undo. No Codex thread/fork probe and no spend. Frames are omitted: this session has no browser, and the undo controls are covered by the component tests named above. The confirm copy says the undo does not change the chat, does not commit, and does not undo anything outside the worktree.

Each mutation is one substitution and the file must still compile. Apply one mutation, run only its expectFail test, then restore that file with git checkout before the next mutation. M1 replaces the two envWithIndex(tmpName) arguments with nil. M4 replaces refuseAgent(m, rc) with error(nil).
