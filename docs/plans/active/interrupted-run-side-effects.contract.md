---
v: 1
milestone: "Item 7: a side-effecting interrupted run is never continued behind the human back"
base: origin/develop
planRef: docs/plans/active/interrupted-run-side-effects.md
acs:
  - id: AC1
    text: "A restart-interrupted run is classified: reads only or no tool calls -> none; shell, write/edit, browser ACT, unknown/MCP tool, or a tool still running at death -> some."
    covers: { tests: [interrupted_run_with_a_shell_call_has_side_effects, interrupted_run_with_only_reads_has_none, interrupted_run_with_a_browser_act_tool_has_side_effects, interrupted_run_with_a_tool_still_running_has_side_effects, interrupted_run_with_no_tool_calls_has_none, mark_running_runs_interrupted_records_side_effects], frames: [] }
  - id: AC2
    text: "A queued prompt or retry item of a chat whose latest run was interrupted with side effects is not started by the daemon (startup, finish, wake timer); it stays queued with the reason visible."
    covers: { tests: [queued_item_is_not_delivered_after_a_side_effect_interrupt, held_retry_item_is_not_replayed_after_a_side_effect_interrupt, wake_timer_does_not_release_a_held_chat, queue_listing_says_why_the_chat_is_held], frames: [] }
  - id: AC3
    text: "Today's behaviour is kept: pure-read interrupts still deliver the queue; no interrupt, no change."
    covers: { tests: [queued_item_is_still_delivered_after_a_pure_read_interrupt, queue_delivery_is_unchanged_without_an_interrupt], frames: [] }
  - id: AC4
    text: "A person starting a new run on the held chat ends the hold."
    covers: { tests: [a_new_human_run_ends_the_hold], frames: [] }
  - id: AC5
    text: "sideEffects is on the wire, in the run footer, on held queue items and in the parent notification."
    covers: { tests: [run_status_carries_side_effects, run_footer_says_an_interrupted_run_may_have_changed_things, queue_item_shows_why_it_is_held, parent_notification_says_the_child_may_have_changed_things], frames: [] }
  - id: AC8
    text: "An agent, orchestrator, plugin or paired host cannot start or queue a run on a held chat; only a human send does and it ends the hold."
    covers: { tests: [a_non_human_send_to_a_held_chat_is_refused, a_human_send_to_a_held_chat_starts_a_run], frames: [] }
  - id: AC6
    text: "task_wait (MCP and CLI) returns for an interrupted run."
    covers: { tests: [task_wait_returns_for_an_interrupted_run], frames: [] }
  - id: AC7
    text: "The migration is safe."
    covers: { tests: [migration_adds_runs_side_effects_with_a_safe_default], frames: [] }
tests:
  - { name: migration_adds_runs_side_effects_with_a_safe_default, run: "TMPDIR=/tmp/c5-tmp go test ./internal/store/ -run \"^Test_migration_adds_runs_side_effects_with_a_safe_default$\" -timeout 300s -count=1 -v | grep -E \"^--- PASS\" | grep -q PASS", timeoutSec: 900 }
  - { name: mark_running_runs_interrupted_records_side_effects, run: "TMPDIR=/tmp/c5-tmp go test ./internal/store/ -run \"^Test_mark_running_runs_interrupted_records_side_effects$\" -timeout 300s -count=1 -v | grep -E \"^--- PASS\" | grep -q PASS", timeoutSec: 900 }
  - { name: interrupted_run_with_a_shell_call_has_side_effects, run: "TMPDIR=/tmp/c5-tmp go test ./internal/runs/ -run \"^Test_interrupted_run_with_a_shell_call_has_side_effects$\" -timeout 300s -count=1 -v | grep -E \"^--- PASS\" | grep -q PASS", timeoutSec: 900 }
  - { name: interrupted_run_with_only_reads_has_none, run: "TMPDIR=/tmp/c5-tmp go test ./internal/runs/ -run \"^Test_interrupted_run_with_only_reads_has_none$\" -timeout 300s -count=1 -v | grep -E \"^--- PASS\" | grep -q PASS", timeoutSec: 900 }
  - { name: interrupted_run_with_a_browser_act_tool_has_side_effects, run: "TMPDIR=/tmp/c5-tmp go test ./internal/runs/ -run \"^Test_interrupted_run_with_a_browser_act_tool_has_side_effects$\" -timeout 300s -count=1 -v | grep -E \"^--- PASS\" | grep -q PASS", timeoutSec: 900 }
  - { name: interrupted_run_with_a_tool_still_running_has_side_effects, run: "TMPDIR=/tmp/c5-tmp go test ./internal/runs/ -run \"^Test_interrupted_run_with_a_tool_still_running_has_side_effects$\" -timeout 300s -count=1 -v | grep -E \"^--- PASS\" | grep -q PASS", timeoutSec: 900 }
  - { name: interrupted_run_with_no_tool_calls_has_none, run: "TMPDIR=/tmp/c5-tmp go test ./internal/runs/ -run \"^Test_interrupted_run_with_no_tool_calls_has_none$\" -timeout 300s -count=1 -v | grep -E \"^--- PASS\" | grep -q PASS", timeoutSec: 900 }
  - { name: queued_item_is_not_delivered_after_a_side_effect_interrupt, run: "TMPDIR=/tmp/c5-tmp go test ./internal/runs/ -run \"^Test_queued_item_is_not_delivered_after_a_side_effect_interrupt$\" -timeout 300s -count=1 -v | grep -E \"^--- PASS\" | grep -q PASS", timeoutSec: 900 }
  - { name: queued_item_is_still_delivered_after_a_pure_read_interrupt, run: "TMPDIR=/tmp/c5-tmp go test ./internal/runs/ -run \"^Test_queued_item_is_still_delivered_after_a_pure_read_interrupt$\" -timeout 300s -count=1 -v | grep -E \"^--- PASS\" | grep -q PASS", timeoutSec: 900 }
  - { name: held_retry_item_is_not_replayed_after_a_side_effect_interrupt, run: "TMPDIR=/tmp/c5-tmp go test ./internal/runs/ -run \"^Test_held_retry_item_is_not_replayed_after_a_side_effect_interrupt$\" -timeout 300s -count=1 -v | grep -E \"^--- PASS\" | grep -q PASS", timeoutSec: 900 }
  - { name: wake_timer_does_not_release_a_held_chat, run: "TMPDIR=/tmp/c5-tmp go test ./internal/runs/ -run \"^Test_wake_timer_does_not_release_a_held_chat$\" -timeout 300s -count=1 -v | grep -E \"^--- PASS\" | grep -q PASS", timeoutSec: 900 }
  - { name: a_new_human_run_ends_the_hold, run: "TMPDIR=/tmp/c5-tmp go test ./internal/runs/ -run \"^Test_a_new_human_run_ends_the_hold$\" -timeout 300s -count=1 -v | grep -E \"^--- PASS\" | grep -q PASS", timeoutSec: 900 }
  - { name: queue_listing_says_why_the_chat_is_held, run: "TMPDIR=/tmp/c5-tmp go test ./internal/runs/ -run \"^Test_queue_listing_says_why_the_chat_is_held$\" -timeout 300s -count=1 -v | grep -E \"^--- PASS\" | grep -q PASS", timeoutSec: 900 }
  - { name: parent_notification_says_the_child_may_have_changed_things, run: "TMPDIR=/tmp/c5-tmp go test ./internal/runs/ -run \"^Test_parent_notification_says_the_child_may_have_changed_things$\" -timeout 300s -count=1 -v | grep -E \"^--- PASS\" | grep -q PASS", timeoutSec: 900 }
  - { name: queue_delivery_is_unchanged_without_an_interrupt, run: "TMPDIR=/tmp/c5-tmp go test ./internal/runs/ -run \"^Test_queue_delivery_is_unchanged_without_an_interrupt$\" -timeout 300s -count=1 -v | grep -E \"^--- PASS\" | grep -q PASS", timeoutSec: 900 }
  - { name: run_status_carries_side_effects, run: "TMPDIR=/tmp/c5-tmp go test ./internal/wsapi/ -run \"^Test_run_status_carries_side_effects$\" -timeout 300s -count=1 -v | grep -E \"^--- PASS\" | grep -q PASS", timeoutSec: 900 }
  - { name: task_wait_returns_for_an_interrupted_run, run: "TMPDIR=/tmp/c5-tmp go test ./cmd/smind/ -run \"^Test_task_wait_returns_for_an_interrupted_run$\" -timeout 300s -count=1 -v | grep -E \"^--- PASS\" | grep -q PASS", timeoutSec: 900 }
  - { name: run_footer_says_an_interrupted_run_may_have_changed_things, run: "cd web/packages/ui && NODE_OPTIONS=--no-experimental-webstorage bunx vitest run -t \"run_footer_says_an_interrupted_run_may_have_changed_things\" src/components", timeoutSec: 900 }
  - { name: queue_item_shows_why_it_is_held, run: "cd web/packages/ui && NODE_OPTIONS=--no-experimental-webstorage bunx vitest run -t \"queue_item_shows_why_it_is_held\" src/components", timeoutSec: 900 }
  - { name: a_non_human_send_to_a_held_chat_is_refused, run: "TMPDIR=/tmp/c5-tmp go test ./internal/runs/ -run \"^Test_a_non_human_send_to_a_held_chat_is_refused$\" -timeout 300s -count=1 -v | grep -E \"^--- PASS\" | grep -q PASS", timeoutSec: 900 }
  - { name: a_human_send_to_a_held_chat_starts_a_run, run: "TMPDIR=/tmp/c5-tmp go test ./internal/runs/ -run \"^Test_a_human_send_to_a_held_chat_starts_a_run$\" -timeout 300s -count=1 -v | grep -E \"^--- PASS\" | grep -q PASS", timeoutSec: 900 }
  - { name: an_mcp_tool_named_like_a_read_tool_is_not_read_only, run: "TMPDIR=/tmp/c5-tmp go test ./internal/runs/ -run \"^Test_an_mcp_tool_named_like_a_read_tool_is_not_read_only$\" -timeout 300s -count=1 -v | grep -E \"^--- PASS\" | grep -q PASS", timeoutSec: 900 }
  - { name: an_unreadable_event_row_counts_as_side_effects, run: "TMPDIR=/tmp/c5-tmp go test ./internal/runs/ -run \"^Test_an_unreadable_event_row_counts_as_side_effects$\" -timeout 300s -count=1 -v | grep -E \"^--- PASS\" | grep -q PASS", timeoutSec: 900 }
mutations:
  - { id: M1, file: internal/runs/side_effects.go, change: "classify every shell call as read-only", expectFail: [interrupted_run_with_a_shell_call_has_side_effects] }
  - { id: M2, file: internal/runs/queue.go, change: "remove the hold check in deliverOne", expectFail: [queued_item_is_not_delivered_after_a_side_effect_interrupt, held_retry_item_is_not_replayed_after_a_side_effect_interrupt, wake_timer_does_not_release_a_held_chat] }
  - { id: M3, file: internal/runs/queue.go, change: "hold after a none interrupt too", expectFail: [queued_item_is_still_delivered_after_a_pure_read_interrupt] }
  - { id: M4, file: internal/runs/side_effects.go, change: "ignore tool calls still running", expectFail: [interrupted_run_with_a_tool_still_running_has_side_effects] }
  - { id: M5, file: internal/runs/queue.go, change: "the hold survives a newer run", expectFail: [a_new_human_run_ends_the_hold] }
  - { id: M6, file: cmd/smind/mcp_run_tools.go, change: "drop interrupted from the terminal statuses", expectFail: [task_wait_returns_for_an_interrupted_run] }
  - { id: M7, file: internal/runs/queue.go, change: "let a non-human StartWhenBusy start on a held chat", expectFail: [a_non_human_send_to_a_held_chat_is_refused] }
  - { id: M8, file: internal/runs/side_effects.go, change: "trust any mcp server's read-named tools", expectFail: [an_mcp_tool_named_like_a_read_tool_is_not_read_only] }
frames: []
commands:
  - { id: C1, run: "go build ./... && go vet ./internal/runs/ ./internal/store/ ./internal/wsapi/ ./cmd/smind/", timeoutSec: 900 }
  - { id: C2, run: "TMPDIR=/tmp/c5-tmp go test ./internal/runs/ ./internal/store/ ./internal/wsapi/ ./cmd/smind/ -count=1", timeoutSec: 2400 }
  - { id: C3, run: "cd web/packages/ui && bunx tsc -b && NODE_OPTIONS=--no-experimental-webstorage bunx vitest run src/components src/lib", timeoutSec: 1800 }
  - { id: C4, run: "go test ./internal/hygiene/ -count=1", timeoutSec: 900 }
limits: { budgetUsd: 5, maxMinutes: 120 }
---

# Item 7 validation contract

Spec: `docs/plans/active/interrupted-run-side-effects.md`. HIGH-RISK. Restart is simulated the way the existing tests do: seed a store with a `running` run and its tool-call events, then call `runs.New` again on the same store.
