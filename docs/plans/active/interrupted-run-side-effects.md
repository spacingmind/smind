# After a crash, a run that had side effects is never continued behind the human's back

Status: active. Size M. **High-risk** (daemon behaviour after a crash or restart; it decides what the daemon starts on its own): validation contract, a validator on the exact head, two fresh reviewers, the Lead's own mutations. Handoff P1 item 7.

## What happens today (read 2026-11-29 on develop a0ad9fcca)

- On startup `runs.New` (`internal/runs/registry.go:362-390`) marks every run still `running` as `interrupted` (`store.MarkRunningRunsInterrupted`, `internal/store/runs.go:153-195`), with stop reason `daemon_restart` (the chat has a stored session) or `daemon_restart_fresh`. **Nothing re-launches the agent or re-sends the interrupted prompt**: ADR-0021 decision 5 says "The interrupted run is not retried"; the only resume is a person (or a Lead) sending a follow-up such as "continue" on the stored session. A parent task is told about an interrupted child once (`NotifyPendingChildren`).
- The paths that CAN start work after a crash without a person are queue items: `DeliverQueued` at startup (`internal/runs/queue.go:442`, called from `internal/wsapi/server.go:286`) starts the oldest queued prompt of every chat on the chat's resumed session; held items (`not_before`) are woken by `armQueueWake`; and failover retries (`enqueueRetry`, `enqueueTransientRetry`, `enqueueRateLimitRetry` in `internal/runs/failover.go`) are persisted queue items that re-send a failed run's own prompt. So a queued prompt, or a retry of the run's own prompt, can run straight after a crash on top of a half-finished task whose commands, browser actions or push may or may not have happened.
- The daemon stores every tool call (`EventTypeToolCall` in `run_events`: tool name, input, status), but has no run-level notion of "had side effects". `internal/runs/runs.go:34-56`, `disposition.go` and the web run footer only know "Interrupted when the daemon restarted" and the `needs-continue` action.
- `task_wait` over MCP and the CLI treat only `done`, `error`, `stopped` as terminal (`cmd/smind/mcp_run_tools.go` `isTerminalRunStatus`, `cmd/smind/task.go:1404`), so an orchestrator waiting on a run that was interrupted may never return. (The survey flagged it; a test confirms it first.)
- No document states a rule that "pure-read runs resume": today nothing resumes by itself. This slice does not change that.

## Decision (this plan; no ADR changes: it refines ADR-0021 decision 5)

**D1 Classify at reconciliation.** `MarkRunningRunsInterrupted` records `side_effects` on each interrupted run: `none` when every tool call of the run is a read-only kind that finished or failed cleanly, `some` otherwise. Conservative by construction: a tool call still `running` when the daemon died (its outcome is unknown), any shell command, any file write or edit, any browser ACT tool, any MCP tool that is not a known read tool, and any tool the daemon cannot classify count as `some`. Read-only kinds: `Read`, `Grep`, `Glob`, `LS`, `WebFetch`, `WebSearch`, `TodoWrite`-style bookkeeping, the ACP kinds `read`, `search`, `fetch`, `think`, and the browser READ tools (snapshot, screenshot, console, tabs, wait: ADR-0061). A shell command is `none` only when the existing read-only grant classification (`internal/permpolicy` `GrantReadOnly`) accepts every command of the call; if that helper cannot be reused cheaply, shell is `some` (stated in the PR). A run that never reached a tool call is `none`. Stored as a new column `runs.side_effects TEXT NOT NULL DEFAULT ''` (empty for runs that did not end in a restart; existing rows unaffected).
**D2 Hold the chat for the human.** A chat whose LATEST run is `interrupted` with `side_effects = 'some'` delivers nothing by itself: `deliverOne` (every caller: startup `DeliverQueued`, the finish-time retry, the wake timer, the failover queue items) returns without starting a queued item or a retry item. The items stay `queued` (nothing is cancelled and nothing is lost). The hold ends when a person starts a new run on the chat (for example "continue"): the interrupted run is then no longer the chat's latest run, and delivery follows the normal rules after that run. A chat whose latest interrupted run is `none` behaves exactly as today (queued items still start): the rule does not become stricter than the code for runs that changed nothing.
**D3 Say so.** The run carries `sideEffects` on the wire (`none`/`some`/empty); the web run footer for an interrupted run with `some` reads "Interrupted when the daemon restarted. It may have changed things (it ran commands or used the browser). Check before continuing." with the same Continue action; each held queue item carries a computed `heldFor {runId, reason: "interrupted_run"}` on the queue listing (like `waitingFor`, not persisted) and the composer shows "On hold: the previous run was interrupted and may have changed things." The parent notification text for an interrupted child with `some` says the same (the parent still decides).
**D4 Waiting tools.** `isTerminalRunStatus` (MCP `task_wait`) and the CLI wait loop treat `interrupted` as terminal; the CLI exits 1 as today's default branch with the message "interrupted (daemon_restart…)"; the MCP result carries the stop reason, `sideEffects` and `disposition`.
**D5 Not changed:** the interrupted run itself is still never retried by the daemon; automations' one catch-up fire; a fallback is still never started after streamed output; the question closing (ADR-0055).

## Acceptance criteria

- AC1 A run interrupted by a restart is classified: only read-only tool calls -> `none`; a shell command, a file write/edit, a browser ACT tool, an unknown or MCP tool, or a tool call still running at death -> `some`; no tool calls -> `none`.
- AC2 After a restart, a queued prompt (and a held or failover retry item) of a chat whose latest run is `interrupted` with `some` is NOT started by the daemon, not at startup, not at a later finish, not by the wake timer; it stays queued with the reason visible.
- AC3 Today's behaviour is kept where nothing changed: after an interrupted run with `none`, queued items still start; with no interruption queue delivery is unchanged; an interrupted run is still never retried.
- AC4 A person starting a new run on the held chat ends the hold; the queue then follows the normal rules.
- AC5 `sideEffects` is on the wire, in the run footer and on held queue items; the parent notification says it.
- AC8 (added after review) A non-human send (agent, orchestrator, plugin, paired host) to a held chat is refused with `HeldError`; the human's own send starts a run and ends the hold. `Test_a_non_human_send_to_a_held_chat_is_refused`, `Test_a_human_send_to_a_held_chat_starts_a_run`. Classifier hardening: MCP tools are read-only only for the built-in `smind-browser` server; an undecodable event row counts as `some`.
- AC6 `task_wait` (MCP and CLI) returns for an interrupted run.
- AC7 Migration is safe: existing databases get the column with an empty default and nothing else changes.

## Test scenarios (named)

`internal/store`: `Test_migration_adds_runs_side_effects_with_a_safe_default`, `Test_mark_running_runs_interrupted_records_side_effects`.
`internal/runs`: `Test_interrupted_run_with_a_shell_call_has_side_effects`, `Test_interrupted_run_with_only_reads_has_none`, `Test_interrupted_run_with_a_browser_act_tool_has_side_effects`, `Test_interrupted_run_with_a_tool_still_running_has_side_effects`, `Test_interrupted_run_with_no_tool_calls_has_none`, `Test_queued_item_is_not_delivered_after_a_side_effect_interrupt`, `Test_queued_item_is_still_delivered_after_a_pure_read_interrupt`, `Test_held_retry_item_is_not_replayed_after_a_side_effect_interrupt`, `Test_wake_timer_does_not_release_a_held_chat`, `Test_a_new_human_run_ends_the_hold`, `Test_queue_listing_says_why_the_chat_is_held`, `Test_parent_notification_says_the_child_may_have_changed_things`, `Test_queue_delivery_is_unchanged_without_an_interrupt`.
`internal/wsapi`: `Test_run_status_carries_side_effects`.
`cmd/smind`: `Test_task_wait_returns_for_an_interrupted_run` (CLI and MCP).
`web/packages/ui`: `run_footer_says_an_interrupted_run_may_have_changed_things`, `queue_item_shows_why_it_is_held`.

## Mutations (the Lead on committed code; the validator and reviewers repeat them)

M1 classify every shell call as read-only -> `..._shell_call_has_side_effects`; M2 remove the hold check in `deliverOne` -> `..._not_delivered_after_a_side_effect_interrupt` (and the retry and wake tests); M3 hold after `none` too -> `..._still_delivered_after_a_pure_read_interrupt`; M4 ignore tool calls still `running` -> `..._tool_still_running_has_side_effects`; M5 make the hold survive a new run -> `Test_a_new_human_run_ends_the_hold`; M6 drop `interrupted` from the wait terminal set -> `Test_task_wait_returns_for_an_interrupted_run`.

## Staffing
Go by Codex or GLM (Codex has no credits at the moment of writing; GLM resets soon; peer-sonnet only with a logged reason in the PR); the classifier and the hold gate are written test-first and reviewed by me line by line; UI by a peer in two small steps. Two fresh reviewers (one only on the hold gate and every path that starts a run on its own) and the validator.

## Progress
- Plan and contract first.
- S7a classifier+store (GLM), S7b hold gate, S7c task_wait, S7d UI (peer-sonnet; GLM rate-limited until 12:17, Codex out of credits). Lead fixed the sideEffects wire (rehydrated runs dropped it), removed a committed binary, and after two fresh reviews added the non-human send refusal, the MCP read-name hole, the undecodable-row case.
- Known limit: runs interrupted before this migration have side_effects '' and are not held; the hold is per chat, not per task.

## Validation
- Pending.
