# Claude CLI system notes and hook-heartbeat stall note (Lane A item 8)

Status: active. Medium, runner only (no wire, no UI: a session note is an existing event type).

## What happens today
`runClaudeNative` turns the CLI's `init` frame into session notes for a failed MCP server and a mode mismatch only. The CLI's other system frames are dropped: `system/informational` (a `level` of notice/warning/error and `content`, for example "a hook callback failed", "Git Bash wasn't found"), `plugin_errors` and `plugin_warnings` on `init` (a plugin that did not load), and hook frames are never requested (`--include-hook-events` is off). A plugin that silently failed to load, or a hook that hangs, looks like an agent that is thinking.

CLI facts (read from the 2.1.325 binary, 2026-11-29, not a live call): `init.plugin_errors[] = {plugin, type, message, path?}`, `init.plugin_warnings[]` (same shape), `{type:"system", subtype:"informational", content, level, tag?}`, hook frames `hook_started` / `hook_progress` (the heartbeat, about every 30 s while a hook runs) / `hook_response`, each with `hook_id, hook_name, hook_event`.

## Decisions
- D1 Informational frames with level `warning` or `error` become one session note each (text capped at 300 chars, one line, de-duplicated per run); `notice`/`info` stay silent.
- D2 `plugin_errors` and `plugin_warnings` on `init` become one note per plugin (at most 5, then "and N more"), naming the plugin and its message, never the path or URL.
- D3 `WithIncludeHookEvents()` is passed so the heartbeat is visible. Stall detection is deliberately narrow: while a hook is in flight (`hook_started` without `hook_response`), a heartbeat missing for 90 s (three beats) raises ONE note per silence ("hook X has not reported for 90 s"); a returning beat re-arms it. It never kills or fails a run. Plain model/tool silence is NOT a stall signal (a long tool or thinking is legitimate), so there is no general "quiet" note.

## Acceptance criteria
- AC1 An informational warning/error frame yields a session note; notice-level yields none; the same text twice yields one note.
- AC2 `plugin_errors`/`plugin_warnings` on init yield notes naming the plugin and message, not the path.
- AC3 A hook in flight whose heartbeat stops for 90 s yields one stall note, re-armed by the next beat; a hook that answers produces none; no hook in flight never produces one.
- AC4 Existing notes (MCP failures, mode mismatch) are unchanged.

## Test scenarios (named)
`internal/taskrunner`: `Test_claudeSystemNotes_informational_levels`, `Test_claudeSystemNotes_dedupes_repeats`, `Test_claudeSystemNotes_plugin_errors_hide_paths`, `Test_hookWatch_notes_a_silent_hook_once_and_rearms`, `Test_hookWatch_quiet_without_a_hook_in_flight`, `Test_hookWatch_quiet_after_the_hook_responds`, `TestRunner_RunPrompt_ClaudeNativeSystemNotes` (fakeclaude scenario `system-notes`).

## Progress
- Plan, tests first, implementation (`internal/taskrunner/claude_notes.go`, forwarder wiring in runner.go, fakeclaude scenario `system-notes`), own mutations N1-N4 each fail their test.

- After a fresh review: notes now hide paths, URLs and provider secrets inside the message text (not only the path field); hook frames no longer move the CLI-exit "last event" nor flush the text coalescer.

## Validation
- `go test ./internal/taskrunner/... ./internal/hygiene/` ok; `-race` on the new tests ok; mutations: notice-level noted, no re-arm, no in-flight check, no dedupe: each killed.
- Not verified: no live CLI run (frames read from the 2.1.325 binary, not observed); the heartbeat period (about 30 s) is from the binary, the 90 s limit is a choice.
