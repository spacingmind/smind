---
v: 1
milestone: "chat compaction (#1151)"
base: origin/develop
planRef: "#1151"
acs:
  - id: AC1
    text: "A chat can be compacted manually: the older turns become a stored summary and the newest turns are kept verbatim."
    covers: { tests: [TestChatCompact_ReplacesOldTurnsWithSummary, TestChatCompact_KeepsRecentTurnsVerbatim], mutations: [M3, M8] }
  - id: AC2
    text: "Run start uses the compacted view once, in front of the prompt, within the configured token budget."
    covers: { tests: [TestChatCompact_RunStartDeliversView, TestChatCompact_WithinTokenBudget], mutations: [M4, M7] }
  - id: AC3
    text: "Full history stays in storage and the compaction can be restored or redone."
    covers: { tests: [TestChatCompact_FullHistoryRestorable], mutations: [M1] }
  - id: AC4
    text: "Compaction is recorded (when, turns summarised and kept, size) and shown in the UI: the Compact action, the banner, the summary on demand, Restore."
    covers: { tests: [compact_action_calls_chat_compact_and_shows_the_banner, summary_and_omission_note_are_shown_on_demand, restore_calls_chat_compactRestore_and_clears_the_banner, restore_is_disabled_once_a_run_started_from_the_view], mutations: [M9], frames: [F1, F2, F3, F4] }
  - id: AC5
    text: "Nothing is dropped without a marker: every seed names the omitted tool calls, failures and permission decisions, and no tool payload enters the summary."
    covers: { tests: [TestChatCompact_MarkersForOmittedToolResults], mutations: [M2] }
  - id: AC6
    text: "Automatic compaction is off by default, a live key in the reload registry, and a run start does not compact by default."
    covers: { tests: [TestChatCompact_AutoOffByDefault, TestChatCompact_AutoOffByDefault_RunStart], mutations: [M5, M6] }
  - id: AC7
    text: "Diff review 1/4, line by line, one finding per file (none counts): cmd/smind/serve.go; internal/config/allowlist.go, chat_compact_test.go, config.go; internal/permpolicy/humanonly.go; internal/store/chat_compactions.go, chat_compactions_test.go, schema.sql. Migration: one additive CREATE TABLE."
    covers: { tests: [TestChatCompact_FullHistoryRestorable] }
  - id: AC8
    text: "Diff review 2/4, line by line, one finding per file (none counts): internal/runs/compact.go, compact_test.go, rebuild.go, registry.go; internal/wsapi/chat_compact.go, chat_compact_test.go, chat_fork.go, config_reload_handler.go, handlers.go, testdata/methods.golden."
    covers: { tests: [TestChatCompact_FullHistoryRestorable] }
  - id: AC9
    text: "Diff review 3/4, line by line, one finding per file (none counts): web/e2e/chat-compaction-frames.mjs; web/packages/ui/chat-compaction-frames.html; web/packages/ui/src/: components/chat-compaction.tsx, chat-compaction.test.tsx, task-detail.tsx; hooks/use-chat-compaction.ts; lib/types.ts; test/chat-compaction-frames.tsx."
    covers: { tests: [TestChatCompact_FullHistoryRestorable] }
  - id: AC10
    text: "Diff review 4/4, line by line, one finding per file (none counts): docs/architecture.md, docs/orchestration.md, docs/ui.md; docs/plans/active/1151-chat-compaction.contract.md."
    covers: { tests: [TestChatCompact_FullHistoryRestorable] }
tests:
  - { name: TestChatCompact_ReplacesOldTurnsWithSummary, run: "go test ./internal/runs -run '^TestChatCompact_ReplacesOldTurnsWithSummary$' -count=1", timeoutSec: 600 }
  - { name: TestChatCompact_KeepsRecentTurnsVerbatim, run: "go test ./internal/runs -run '^TestChatCompact_KeepsRecentTurnsVerbatim$' -count=1", timeoutSec: 600 }
  - { name: TestChatCompact_FullHistoryRestorable, run: "go test ./internal/runs -run '^TestChatCompact_FullHistoryRestorable$' -count=1", timeoutSec: 600 }
  - { name: TestChatCompact_MarkersForOmittedToolResults, run: "go test ./internal/runs -run '^TestChatCompact_MarkersForOmittedToolResults$' -count=1", timeoutSec: 600 }
  - { name: TestChatCompact_WithinTokenBudget, run: "go test ./internal/runs -run '^TestChatCompact_WithinTokenBudget$' -count=1", timeoutSec: 600 }
  - { name: TestChatCompact_RunStartDeliversView, run: "go test ./internal/runs -run '^TestChatCompact_RunStartDeliversView$' -count=1", timeoutSec: 600 }
  - { name: TestChatCompact_AutoOffByDefault_RunStart, run: "go test ./internal/runs -run '^TestChatCompact_AutoOffByDefault_RunStart$' -count=1", timeoutSec: 600 }
  - { name: TestChatCompact_AutoOffByDefault, run: "go test ./internal/config -run '^TestChatCompact_AutoOffByDefault$' -count=1", timeoutSec: 600 }
  - { name: compact_action_calls_chat_compact_and_shows_the_banner, run: "bun --cwd web/packages/ui run test src/components/chat-compaction.test.tsx -t compact_action_calls_chat_compact_and_shows_the_banner", timeoutSec: 600 }
  - { name: summary_and_omission_note_are_shown_on_demand, run: "bun --cwd web/packages/ui run test src/components/chat-compaction.test.tsx -t summary_and_omission_note_are_shown_on_demand", timeoutSec: 600 }
  - { name: restore_calls_chat_compactRestore_and_clears_the_banner, run: "bun --cwd web/packages/ui run test src/components/chat-compaction.test.tsx -t restore_calls_chat_compactRestore_and_clears_the_banner", timeoutSec: 600 }
  - { name: restore_is_disabled_once_a_run_started_from_the_view, run: "bun --cwd web/packages/ui run test src/components/chat-compaction.test.tsx -t restore_is_disabled_once_a_run_started_from_the_view", timeoutSec: 600 }
mutations:
  - id: M1
    file: internal/store/chat_compactions.go
    change: "compaction deletes the chat's run events instead of clearing the session"
    find: 'UPDATE chats SET agent_session = NULL WHERE id = ?'
    replace: 'DELETE FROM run_events WHERE run_id IN (SELECT id FROM runs WHERE chat_id = ?)'
    expectFail: [TestChatCompact_FullHistoryRestorable]
  - id: M2
    file: internal/runs/compact.go
    change: "drop the omission marker from the seed"
    find: 'marker = omissionMarker(om)'
    replace: 'marker = ""'
    expectFail: [TestChatCompact_MarkersForOmittedToolResults]
  - id: M3
    file: internal/runs/compact.go
    change: "keep zero recent turns"
    find: 'keep := opt.KeepTurns'
    replace: 'keep := 0'
    expectFail: [TestChatCompact_KeepsRecentTurnsVerbatim]
  - id: M4
    file: internal/runs/compact.go
    change: "ignore the token budget"
    find: 'budget := opt.BudgetTokens * compactBytesPerToken'
    replace: 'budget := 1 << 30'
    expectFail: [TestChatCompact_WithinTokenBudget]
  - id: M5
    file: internal/runs/compact.go
    change: "auto compaction on by default in the registry"
    find: 'return CompactSettings{Auto: false, KeepTurns: 6, Budget: 6000}'
    replace: 'return CompactSettings{Auto: true, KeepTurns: 6, Budget: 6000}'
    expectFail: [TestChatCompact_AutoOffByDefault_RunStart]
  - id: M6
    file: internal/config/allowlist.go
    change: "chat.autoCompact defaults to true"
    find: '{Key: "chat.autoCompact", Kind: kindBool, Default: "false", Reload: "live"},'
    replace: '{Key: "chat.autoCompact", Kind: kindBool, Default: "true", Reload: "live"},'
    expectFail: [TestChatCompact_AutoOffByDefault]
  - id: M7
    file: internal/runs/registry.go
    change: "run start never claims the compaction seed"
    find: 'if seed, ok, cerr := reg.st.ClaimChatCompactionSeed(r.chatID, time.Now()); cerr != nil {'
    replace: 'if seed, ok, cerr := "", false, error(nil); cerr != nil || seed != "" {'
    expectFail: [TestChatCompact_RunStartDeliversView]
  - id: M8
    file: internal/runs/compact.go
    change: "the stored seed carries no summary"
    find: 'seed := compactSeed(summary, marker, keptText)'
    replace: 'seed := compactSeed("", marker, keptText)'
    expectFail: [TestChatCompact_ReplacesOldTurnsWithSummary]
  - id: M9
    file: web/packages/ui/src/components/chat-compaction.tsx
    change: "Restore stays enabled after a run started from the view"
    find: 'const canRestore = !compaction.delivered;'
    replace: 'const canRestore = true;'
    expectFail: [restore_is_disabled_once_a_run_started_from_the_view]
frames:
  - { id: F1, surface: "task chat header", state: "Compact action, no compaction", viewport: [1280, 800], theme: [light, dark], harness: "isolated fixture (web/e2e/chat-compaction-frames.mjs), frames in /tmp/smind-1151-frames-v3/action-*.png" }
  - { id: F2, surface: "task chat", state: "keep-recent panel open", viewport: [390, 800], theme: [light, dark], harness: "isolated fixture, /tmp/smind-1151-frames-v3/panel-*.png" }
  - { id: F3, surface: "task chat", state: "compacted banner", viewport: [1280, 800], theme: [light, dark], harness: "isolated fixture, /tmp/smind-1151-frames-v3/compacted-*.png" }
  - { id: F4, surface: "task chat", state: "banner with summary and omission note", viewport: [390, 800], theme: [light, dark], harness: "isolated fixture, /tmp/smind-1151-frames-v3/summary-*.png" }
limits: { budgetUsd: 4, maxMinutes: 60 }
---

# #1151 chat compaction validation contract

Spec: Feature issue #1151 (manual compaction first; automatic behind chat.autoCompact, default off). The schema change is one additive table, `chat_compactions`; it lands after E3 (#1309) and E5 (#1302).

Running the four vitest tests: the contract parser only accepts the `bun --cwd web/packages/ui run test <file> -t <name>` form and runs it with the directory set. Typed literally into a shell, bun 1.2.5 prints usage for it. The equivalent that works in a shell is `cd web/packages/ui` then `bun run test src/components/chat-compaction.test.tsx -t <name>`; run that if the literal form prints usage.
