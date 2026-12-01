# Mid-turn steering (#1049, ADR-0021 amendment)

Status: implementation committed on the group branch. Validation is requested after this commit; mergeReady is not claimed until a verdict. One group PR for this batch (not the four-PR split in the retired plan). Size L: wsapi, a store event JSON field, provider runners, web and mobile.

Issue: https://github.com/spacingmind/smind/issues/1049
Decision: `docs/decisions/0021-per-chat-prompt-queue.md` (amendment 2026-11-09).
Contract: `docs/plans/active/mid-turn-steering.contract.md`.

## Decisions taken for this batch

The batch brief accepts the ADR recommendations that do not spend money. Recorded here so the implementation does not wait:

- D1: add `whenBusy: "steer"`.
- D2: a provider or a moment that cannot steer degrades to `queue` with `steerFallback` and a reason. The text is never dropped.
- D3: only `human` and `orchestrator` steer. `agent`, `remote`, and any other source degrade to `queue`.
- D4: Claude `interrupt` stays Stop-and-resume. `supportsInterrupt` is true only for claude-native.
- D5: deferred. Codex does not gain `turn/interrupt`. `supportsInterrupt` is false for Codex.
- D6: deferred. ACP does not gain `session/cancel` as interrupt.
- D7: a separate Steer control. Enter still queues. The alternate shortcut still interrupts. The control is absent when `supportsSteer` is false.
- D8: deferred. No live Codex probe. Fake app-server only.
- D9: deferred. No live Claude probe. Fake CLI only.
- D10: Claude runs pass `--replay-user-messages` so the CLI echo can anchor the steer.

No contract probes: no spending.

## Acceptance criteria

- AC1. On a busy claude-native chat, `whenBusy: "steer"` injects the text into the running turn. The same run continues. The result is `{steered: true, runId, steerId}`.
- AC2. Codex does the same through `turn/steer` with the turn id returned by `turn/start`. A mismatch or a missing turn falls back to the queue.
- AC3. A provider without steer, or a chat with no live turn (setup busy, folder busy, ACP), degrades to `queue` with `steerFallback: "queue"` and a reason.
- AC4. A steer is never lost and never duplicated. Write failure, a finish race, or an unacked `sent` steer at finish enqueues the text exactly once and records `user_steer` state `queued`.
- AC5. `user_steer` carries steerId, text, source, and state `sent`, `echoed`, `queued`, or `failed`. Claude passes `--replay-user-messages`. A replayed user line equal to the pending steer becomes `echoed`. An old decoder ignores the event. Event type number is 15, appended after `question_resolved` (14).
- AC6. Agent and remote sources are downgraded to the queue and the provider is not called. A steer changes no setting, grants no permission, and cannot answer a permission or a question.
- AC7. Text only, at most 65536 bytes, one steer in flight per run. Attachments, or a model, mode, autoAccept, or thinking level that differs from the running run, return an error and enqueue nothing.
- AC8. Catalog flags `supportsSteer` and `supportsInterrupt` (additive, omitempty). Claude-native and codex-native support steer; instances inherit the base. Custom ACP stays steer-false. Only claude-native supports interrupt. Web composer and mobile send sheet show Steer only where it works. CLI `--when-busy=steer` and MCP `whenBusy` accept the mode.
- AC9. `interrupt` still enqueues at priority 1 and stops the run. No Codex `turn/interrupt`. No ACP `session/cancel`.
- AC10. A Claude steer that lands while the turn is running stays on that run, and the turn still produces one result.

Idle chats start normally for every mode, including steer. That result is a started run, not a steered result.

## Design

`StartWhenBusy` keeps today's idle path. On a busy chat, `whenBusy: "steer"` goes through `internal/runs/steer.go` instead of the generic enqueue.

Order on the busy path:

1. Source other than human or orchestrator: enqueue once, reason `source`, do not call the provider.
2. Non-empty attachments, text over 65536 bytes, or model / mode / autoAccept / explicit thinking different from the running run: error, no enqueue.
3. Provider `supportsSteer` false, or no live turn: enqueue once with a reason (`unsupported` or `no_live_turn`).
4. A steer already in state `sent` on that run: error `a steer is already pending`.
5. Record `user_steer` state `sent` before the provider write.
6. Write. Claude: `Client.Query` via a type assert on the live session (do not widen `claudeBackend`). Codex: `turn/steer` with the active turn id. Tests may replace the write with `Registry.testSteer`.
7. Claude success leaves state `sent` until the replayed user line matches, then `echoed`. Codex success records `echoed` immediately with the turn id.
8. Write error or the run already finished: enqueue exactly once, record state `queued`, return the queued outcome and the same steerId.

`finish` enqueues an unacked `sent` steer once before the terminal status.

The steered wsapi result is `{steered, runId, steerId}`. `handleTaskPrompt` returns it without `attachAndStream`. Web `submitPrompt` checks `steered` before `runId`, so a steer does not append a RunEntry or open a new stream. A queued fallback has no new runId and may include `steerFallback`, `steerFallbackReason`, and `steerId`.

`user_steer` is persisted as an additive JSON field on `persistedEvent`. No schema migration. User-message text equal to the run prompt stays dropped. Any other Claude user line is emitted. `record` turns a line that equals the pending steer into `user_steer` state `echoed` and does not also keep it as a user message.

`--replay-user-messages` is added to the existing Claude `WithExtraArgs` map. `WithExtraArgs` replaces the map, so the bypass flag and the replay flag share one map.

Composer: a Steer button (`data-testid=chat-steer-button`) while a run is live and the provider supports steer. Enter stays queue. Send now stays interrupt. Task-detail resubmit and failover stay `whenBusy: "queue"`. Mobile: `composerActions` gains a steer action only when `supportsSteer` is true and a run is live. The button is absent otherwise, not disabled.

## Tests

Named tests and the five mutations are in the validation contract. Claude injection uses the re-exec fake CLI (`FAKE_CLAUDE_SCENARIO=steer-hold`): it emits a short assistant line, then reads later stdin into `steer-stdin` and echoes a user line. Write failure, the finish race, one-in-flight, source downgrade, and the unsupported provider use `testSteer` or the existing GLM hang so the mutation sits in `steer.go`. Codex uses the existing fake app-server. No live provider process.

## Out of scope

ACP steering, attachments or setting changes mid-turn, Codex `turn/interrupt`, ACP `session/cancel`, live probes, and rewriting git history.

## Progress

- 2026-12-01: decisions D1–D4, D7, D10 taken by the batch brief. D5, D6, D8, D9 deferred. Spec and contract written before code.
- 2026-12-01: steer inject, catalog flags, queue fallback, wsapi `user_steer`, CLI and MCP `whenBusy=steer`, web Steer button and timeline marker, mobile steer action. No live probes. Local mutation checks M1–M5 failed the named tests and the sources were restored. UI commands in the contract use `bunx vitest` (there is no `vitest` package script). No light or dark frames.
