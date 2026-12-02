# Per-turn file undo (#1053, ADR-0057 PR 3/4)

Status: implementation on the group branch. Validation is requested after the commit. mergeReady is not claimed until a verdict. One group branch for this batch. Size L: store migration, wsapi, permissions, web and mobile.

Issue: https://github.com/spacingmind/smind/issues/1053
Decision: `docs/decisions/0057-chat-fork-edit-retry-and-turn-file-undo.md`.
Contract: `docs/plans/active/turn-file-undo.contract.md`.

## Decisions taken for this batch

The ADR recommendations that do not spend money:

- D1: tree snapshots under `refs/smind/turns/<runId>/{before,after}`. Not provider rewind, not per-turn commits, not a shadow repo, not file copies.
- D2: one refusal refuses the whole undo and writes nothing.
- D3: a fork stays in the same task. Files stay as they are. Undo is offered, not done automatically. No fork into a new task.
- D4: providers that cannot fork keep the existing seeded fallback. Codex stays refused with `fork_unsupported` until a probe. This build does not probe and does not spend.
- D5: over 20 000 paths or 500 MiB of changed content, the turn records `too_large` and anchors nothing.
- D6: a turn whose `base_sha` differs from `head_sha` is `turn_committed`. No revert commit, no history rewrite, no stash. A snapshot does not touch the index or HEAD.

Undo never touches a path the turn did not change, never discards a later edit (`changed_since`), never follows a symlink, and never restores a secret path. It is human-only (`turn.undo`), refused to run-scoped connections, and not an MCP tool. A workspace without git has no snapshot; the action is hidden where the task is in place.

Retry on mobile, fork-of-fork grandparent turns, and a live `claude --fork-session` check are out of scope.

## Acceptance criteria

- AC1. A capture anchors a tree and leaves the real index and HEAD untouched. Ignored files are not in the tree. A capture that times out records nothing and does not change the run status.
- AC2. Undo restores the before blobs. A dry run writes nothing. The chat title, the prompt, and HEAD stay as they were.
- AC3. A file edited after the turn refuses the whole undo. A sibling the turn also changed is left as it is.
- AC4. Restoring a path that is now a symlink removes the symlink and writes the old file. The symlink target outside the worktree is not modified.
- AC5. A moved HEAD is `head_moved`. A turn that committed is `turn_committed`. Neither writes files.
- AC6. An overlapping user run is `shared_worktree` until `confirmShared`.
- AC7. A file the turn created is deleted.
- AC8. Any secret path refuses the whole undo. The result lists only those paths and includes no file contents.
- AC9. A second undo is `already_undone`.
- AC10. `refs/smind/turns` is not part of a branch push. Retention and task delete or archive drop the refs.
- AC11. `turn.undo`, `chat.fork`, and `chat.forkSeed` are human-only and not run-scoped. Codex fork stays `fork_unsupported`.
- AC12. Web offers Undo files only on a done turn, and inside the fork and retry dialogs, without confirming those dialogs. Mobile uses the same visibility rule. No browser frames: component tests are the check.

## Not verified here

Light and dark frames. A Codex `thread/fork` probe. A live provider run. Mobile retry.
