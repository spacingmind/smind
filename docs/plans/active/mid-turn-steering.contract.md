---
v: 1
milestone: "Mid-turn steering (#1049, ADR-0021 whenBusy steer)"
base: origin/develop
planRef: docs/plans/active/mid-turn-steering.md
acs:
  - id: AC1
    text: "whenBusy steer on a busy claude-native chat injects the text into the running turn. The same run continues, no new run starts, and the result is steered with that runId and a steerId."
    covers: { tests: [TestSteer_ClaudeInjectsWhileTurnRuns, TestSteer_ClaudeSingleResultStillOneResult] }
  - id: AC2
    text: "Codex steer sends turn/steer with the turn id from turn/start. A matching id steers the live turn. A mismatch or a missing turn falls back to the queue exactly once."
    covers: { tests: [TestCodex_TurnSteerUsesActiveTurnID, TestCodex_TurnSteerMismatchFallsBackToQueue, TestCodex_TurnIDTrackedFromTurnStart], mutations: [M5] }
  - id: AC3
    text: "A provider without steer, or a chat with no live turn, degrades to queue. The result carries steerFallback queue and a reason. The text is enqueued once."
    covers: { tests: [TestSteer_UnsupportedProviderDegradesToQueue, TestSteer_NeverDuplicatesOnFallback] }
  - id: AC4
    text: "A steer is never lost and never duplicated. A write failure, a finish race, or an unacked steer at finish enqueues the text once and records user_steer state queued."
    covers: { tests: [TestSteer_WriteFailureEnqueuesOnce, TestSteer_RunFinishedInRaceEnqueues, TestSteer_NeverDuplicatesOnFallback], mutations: [M1] }
  - id: AC5
    text: "user_steer carries steerId, text, source and state sent, echoed, queued or failed. Claude passes --replay-user-messages. A matching replayed user line becomes echoed. An old decoder ignores the new event type 15."
    covers: { tests: [TestSteer_EchoAnchorsEvent, TestSteer_NewEventIgnoredByOldDecoder], mutations: [M3] }
  - id: AC6
    text: "Only human and orchestrator sources steer. Agent and remote sources degrade to queue and the provider is not called. A steer grants no permission and cannot answer a permission or a question."
    covers: { tests: [TestSteer_AgentAndRemoteSourcesDowngradedToQueue, TestSteer_CannotReachRespondPermission], mutations: [M2] }
  - id: AC7
    text: "Steer is text only, at most 65536 bytes, and one in flight per run. Attachments, or a model, mode, autoAccept or thinking level that differs from the running run, error and enqueue nothing."
    covers: { tests: [TestSteer_OneInFlightPerRun, TestSteer_RejectsAttachmentsAndSettingChanges], mutations: [M4] }
  - id: AC8
    text: "supportsSteer is true for claude-native and codex-native only. supportsInterrupt is true only for claude-native. Web and mobile show Steer only then. CLI and MCP accept whenBusy steer. Idle steer starts a normal run."
    covers: { tests: [TestCatalog_SupportsSteerFlags, TestCLI_TaskSendWhenBusySteer, TestSteer_IdleChatStartsNormally, steer_button_only_when_supported, mobile_steer_action_only_when_supported, timeline_user_steer_marker] }
  - id: AC9
    text: "whenBusy interrupt still enqueues at priority 1 and stops the run. Codex does not gain turn/interrupt. ACP does not gain session/cancel."
    covers: { tests: [TestWhenBusy_InterruptUnchanged, TestCatalog_SupportsSteerFlags] }
  - id: AC10
    text: "A Claude steer that lands while the turn is still running stays on that run. The fake CLI records the injected line, echoes it, and the turn still ends once."
    covers: { tests: [TestSteer_ClaudeInjectsWhileTurnRuns, TestSteer_ClaudeSingleResultStillOneResult, TestClaudeStdinWritesAreSerialized] }
tests:
  - { name: TestSteer_ClaudeInjectsWhileTurnRuns, run: "go test ./internal/runs -run '^TestSteer_ClaudeInjectsWhileTurnRuns$' -count=1", timeoutSec: 180 }
  - { name: TestSteer_ClaudeSingleResultStillOneResult, run: "go test ./internal/runs -run '^TestSteer_ClaudeSingleResultStillOneResult$' -count=1", timeoutSec: 180 }
  - { name: TestSteer_EchoAnchorsEvent, run: "go test ./internal/runs -run '^TestSteer_EchoAnchorsEvent$' -count=1", timeoutSec: 180 }
  - { name: TestSteer_WriteFailureEnqueuesOnce, run: "go test ./internal/runs -run '^TestSteer_WriteFailureEnqueuesOnce$' -count=1", timeoutSec: 180 }
  - { name: TestSteer_RunFinishedInRaceEnqueues, run: "go test ./internal/runs -run '^TestSteer_RunFinishedInRaceEnqueues$' -count=1", timeoutSec: 180 }
  - { name: TestSteer_NeverDuplicatesOnFallback, run: "go test ./internal/runs -run '^TestSteer_NeverDuplicatesOnFallback$' -count=1", timeoutSec: 180 }
  - { name: TestSteer_OneInFlightPerRun, run: "go test ./internal/runs -run '^TestSteer_OneInFlightPerRun$' -count=1", timeoutSec: 180 }
  - { name: TestSteer_RejectsAttachmentsAndSettingChanges, run: "go test ./internal/runs -run '^TestSteer_RejectsAttachmentsAndSettingChanges$' -count=1", timeoutSec: 180 }
  - { name: TestSteer_AgentAndRemoteSourcesDowngradedToQueue, run: "go test ./internal/runs -run '^TestSteer_AgentAndRemoteSourcesDowngradedToQueue$' -count=1", timeoutSec: 180 }
  - { name: TestSteer_CannotReachRespondPermission, run: "go test ./internal/runs -run '^TestSteer_CannotReachRespondPermission$' -count=1", timeoutSec: 180 }
  - { name: TestSteer_UnsupportedProviderDegradesToQueue, run: "go test ./internal/runs -run '^TestSteer_UnsupportedProviderDegradesToQueue$' -count=1", timeoutSec: 180 }
  - { name: TestSteer_IdleChatStartsNormally, run: "go test ./internal/runs -run '^TestSteer_IdleChatStartsNormally$' -count=1", timeoutSec: 180 }
  - { name: TestSteer_NewEventIgnoredByOldDecoder, run: "go test ./internal/runs -run '^TestSteer_NewEventIgnoredByOldDecoder$' -count=1", timeoutSec: 120 }
  - { name: TestClaudeStdinWritesAreSerialized, run: "go test -race ./internal/taskrunner -run '^TestClaudeStdinWritesAreSerialized$' -count=1", timeoutSec: 240 }
  - { name: TestCatalog_SupportsSteerFlags, run: "go test ./internal/taskrunner -run '^TestCatalog_SupportsSteerFlags$' -count=1", timeoutSec: 180 }
  - { name: TestWhenBusy_InterruptUnchanged, run: "go test ./internal/runs -run '^TestWhenBusy_InterruptUnchanged$' -count=1", timeoutSec: 180 }
  - { name: TestCLI_TaskSendWhenBusySteer, run: "go test ./cmd/smind -run '^TestCLI_TaskSendWhenBusySteer$' -count=1", timeoutSec: 180 }
  - { name: TestCodex_TurnSteerUsesActiveTurnID, run: "go test ./internal/codex -run '^TestCodex_TurnSteerUsesActiveTurnID$' -count=1", timeoutSec: 180 }
  - { name: TestCodex_TurnSteerMismatchFallsBackToQueue, run: "go test ./internal/runs -run '^TestCodex_TurnSteerMismatchFallsBackToQueue$' -count=1", timeoutSec: 180 }
  - { name: TestCodex_TurnIDTrackedFromTurnStart, run: "go test ./internal/codex -run '^TestCodex_TurnIDTrackedFromTurnStart$' -count=1", timeoutSec: 180 }
  - { name: steer_button_only_when_supported, run: "cd web && bun run --cwd packages/ui vitest run src/components/composer/composer.test.tsx -t steer_button_only_when_supported", timeoutSec: 180 }
  - { name: mobile_steer_action_only_when_supported, run: "cd mobile && bun run vitest run src/__tests__/composerActions.test.ts -t mobile_steer_action_only_when_supported", timeoutSec: 180 }
  - { name: timeline_user_steer_marker, run: "cd web && bun run --cwd packages/ui vitest run src/hooks/use-run-timeline.steer.test.ts -t timeline_user_steer_marker", timeoutSec: 180 }
mutations:
  - { id: M1, file: internal/runs/steer.go, change: "on a steer write error, return the error and do not enqueue the text", expectFail: [TestSteer_WriteFailureEnqueuesOnce] }
  - { id: M2, file: internal/runs/steer.go, change: "do not downgrade agent or remote sources; call the steer write for them", expectFail: [TestSteer_AgentAndRemoteSourcesDowngradedToQueue] }
  - { id: M3, file: internal/taskrunner/runner.go, change: "do not pass --replay-user-messages to the Claude CLI", expectFail: [TestSteer_EchoAnchorsEvent] }
  - { id: M4, file: internal/runs/steer.go, change: "remove the one-steer-in-flight guard", expectFail: [TestSteer_OneInFlightPerRun] }
  - { id: M5, file: internal/codex/client.go, change: "send expectedTurnId as an empty string instead of the active turn id", expectFail: [TestCodex_TurnSteerUsesActiveTurnID, TestCodex_TurnSteerMismatchFallsBackToQueue] }
writeScope:
  paths:
    - internal/runs
    - internal/taskrunner
    - internal/codex
    - internal/wsapi
    - internal/providers
    - internal/runstats
    - cmd/smind
    - web/packages/ui
    - mobile/src
    - docs/plans/active
limits:
  budgetUsd: 0.5
  maxMinutes: 90
---

#1049 mid-turn steering. No live provider probes and no spend. D5, D6, D8 and D9 stay deferred. The validator runs the named tests and the five mutations. UI checks are component tests: the Steer control is present for a provider that supports it and absent otherwise.
