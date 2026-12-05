---
v: 1
milestone: "#1222 B: files and changes in one right-side panel"
base: origin/develop
planRef: docs/plans/active/1222-b-right-panel.md
acs:
  - id: AC1
    text: "One docked panel on the right of the chat holds Files and Changes and is resizable by pointer and keyboard."
    covers: { tests: [panel_resize_commits_on_release, store_clamps_width, panel_no_git_files_only], mutations: [M7], frames: [F2, F3, F5] }
  - id: AC2
    text: "A header button and Mod+Shift+E toggle it; open state, width and tab persist per window label."
    covers: { tests: [RightPanel_ToggleShortcut_PersistsPerWindow, store_persists_per_window], mutations: [M1], frames: [F1, F2] }
  - id: AC3
    text: "The diff chip opens the panel on Changes; file mentions, links and deep links open the file inside the panel; no tab of the pane tree is created and persisted Files/Diff/file tabs are dropped."
    covers: { tests: [RightPanel_DiffChip_OpensChangesTab, file_deep_link_opens_file_view, panel_file_opens_inside_and_back, panel_deep_link_file_survives_mount, legacy_tabs_dropped_on_load], mutations: [M2, M5, M6], frames: [F4, F7] }
  - id: AC4
    text: "Below 768 px the panel is a full-screen sheet with a visible close button."
    covers: { tests: [RightPanel_390_FullScreenSheet, panel_compact_sheet_close], mutations: [M3], frames: [F6] }
  - id: AC5
    text: "The chat column never sits under the panel and opening/closing shows no layout jump."
    covers: { tests: [panel_closed_is_zero_width], mutations: [M4], frames: [F8, F9] }
tests:
  - { name: RightPanel_ToggleShortcut_PersistsPerWindow, run: "cd web/packages/ui && NODE_OPTIONS=--no-experimental-webstorage bunx vitest run src/App.test.tsx -t 'RightPanel_ToggleShortcut_PersistsPerWindow'", timeoutSec: 900 }
  - { name: RightPanel_DiffChip_OpensChangesTab, run: "cd web/packages/ui && NODE_OPTIONS=--no-experimental-webstorage bunx vitest run src/App.test.tsx -t 'RightPanel_DiffChip_OpensChangesTab'", timeoutSec: 900 }
  - { name: RightPanel_390_FullScreenSheet, run: "cd web/packages/ui && NODE_OPTIONS=--no-experimental-webstorage bunx vitest run src/App.responsive.test.tsx -t 'RightPanel_390_FullScreenSheet'", timeoutSec: 900 }
  - { name: store_persists_per_window, run: "cd web/packages/ui && NODE_OPTIONS=--no-experimental-webstorage bunx vitest run src/lib/right-panel.test.ts -t 'persists open, width and tab per window label'", timeoutSec: 900 }
  - { name: store_clamps_width, run: "cd web/packages/ui && NODE_OPTIONS=--no-experimental-webstorage bunx vitest run src/lib/right-panel.test.ts -t 'clamps to the min and max'", timeoutSec: 900 }
  - { name: panel_closed_is_zero_width, run: "cd web/packages/ui && NODE_OPTIONS=--no-experimental-webstorage bunx vitest run src/components/right-panel/right-panel.test.tsx -t 'is a closed zero-width aside'", timeoutSec: 900 }
  - { name: panel_file_opens_inside_and_back, run: "cd web/packages/ui && NODE_OPTIONS=--no-experimental-webstorage bunx vitest run src/components/right-panel/right-panel.test.tsx -t 'opens a file inside the panel, and Back returns'", timeoutSec: 900 }
  - { name: panel_deep_link_file_survives_mount, run: "cd web/packages/ui && NODE_OPTIONS=--no-experimental-webstorage bunx vitest run src/components/right-panel/right-panel.test.tsx -t 'keeps a file opened before mount'", timeoutSec: 900 }
  - { name: panel_resize_commits_on_release, run: "cd web/packages/ui && NODE_OPTIONS=--no-experimental-webstorage bunx vitest run src/components/right-panel/right-panel.test.tsx -t 'a drag commits one width on release'", timeoutSec: 900 }
  - { name: panel_compact_sheet_close, run: "cd web/packages/ui && NODE_OPTIONS=--no-experimental-webstorage bunx vitest run src/components/right-panel/right-panel.test.tsx -t 'is a full-screen sheet with a close button'", timeoutSec: 900 }
  - { name: panel_no_git_files_only, run: "cd web/packages/ui && NODE_OPTIONS=--no-experimental-webstorage bunx vitest run src/components/right-panel/right-panel.test.tsx -t 'offers Files only for a task without git'", timeoutSec: 900 }
  - { name: legacy_tabs_dropped_on_load, run: "cd web/packages/ui && NODE_OPTIONS=--no-experimental-webstorage bunx vitest run src/hooks/use-task-tabs.test.ts -t 'drops the Files, Diff and file tabs an older build persisted'", timeoutSec: 900 }
  - { name: file_deep_link_opens_file_view, run: "cd web/packages/ui && NODE_OPTIONS=--no-experimental-webstorage bunx vitest run src/App.test.tsx -t 'a file deep link opens the right-side panel on Files'", timeoutSec: 900 }
mutations:
  - { id: M1, file: web/packages/ui/src/lib/right-panel.ts, change: "persist every window's state under the key main (replace `all[key] = next` with `all[\"main\"] = next`)", expectFail: [store_persists_per_window] }
  - { id: M2, file: web/packages/ui/src/App.tsx, change: "make revealInDiff open the Files tab (rightPanel.show(\"files\") instead of \"changes\")", expectFail: [RightPanel_DiffChip_OpensChangesTab] }
  - { id: M3, file: web/packages/ui/src/components/right-panel/right-panel.tsx, change: "make the header close button do nothing (onClick={() => {}})", expectFail: [RightPanel_390_FullScreenSheet, panel_compact_sheet_close] }
  - { id: M4, file: web/packages/ui/src/components/right-panel/right-panel.tsx, change: "closed docked panel keeps its width (class w-0 becomes w-(--right-panel-width))", expectFail: [panel_closed_is_zero_width] }
  - { id: M5, file: web/packages/ui/src/hooks/use-task-tabs.ts, change: "dropPanelTabs returns the layout unchanged", expectFail: [legacy_tabs_dropped_on_load] }
  - { id: M6, file: web/packages/ui/src/components/right-panel/right-panel.tsx, change: "clear the file view on mount too (delete the `if (shownTask.current === task.ID) return;` guard)", expectFail: [panel_deep_link_file_survives_mount, file_deep_link_opens_file_view] }
  - { id: M7, file: web/packages/ui/src/lib/right-panel.ts, change: "clampRightPanelWidth ignores the minimum (Math.max(RIGHT_PANEL_MIN_WIDTH, width) becomes width)", expectFail: [store_clamps_width] }
frames:
  - { id: F1, surface: "task chat", state: "panel closed, header button visible", viewport: [1280, 800], theme: [light, dark], harness: "isolated daemon, real git worktree" }
  - { id: F2, surface: "right panel", state: "open on Files", viewport: [1280, 800], theme: [light, dark], harness: "isolated daemon, real git worktree" }
  - { id: F3, surface: "right panel", state: "open on Changes with a real diff", viewport: [1280, 800], theme: [light, dark], harness: "isolated daemon, real git worktree" }
  - { id: F4, surface: "right panel", state: "a file open inside the panel with the Back row", viewport: [1280, 800], theme: [light, dark], harness: "isolated daemon, real git worktree" }
  - { id: F5, surface: "right panel", state: "resized wider by dragging the handle", viewport: [1280, 800], theme: [light, dark], harness: "isolated daemon, real git worktree" }
  - { id: F6, surface: "right panel sheet", state: "full-screen sheet with close button (Files, Changes)", viewport: [390, 844], theme: [light, dark], harness: "isolated daemon, real git worktree" }
  - { id: F7, surface: "task chat", state: "diff chip clicked, panel on Changes", viewport: [1280, 800], theme: [light, dark], harness: "isolated daemon, real git worktree" }
  - { id: F8, surface: "right panel", state: "open transition, burst every 25 ms, chat column never under the panel", viewport: [1280, 800], theme: [light, dark], harness: "isolated daemon, real git worktree" }
  - { id: F9, surface: "right panel", state: "close transition, burst every 25 ms", viewport: [1280, 800], theme: [light, dark], harness: "isolated daemon, real git worktree" }
commands:
  - { id: C1, run: "cd web/packages/ui && bunx tsc -b --pretty false", timeoutSec: 900 }
  - { id: C2, run: "cd web/packages/ui && node --test scripts/check-hosted-build.test.mjs", timeoutSec: 300 }
limits: { budgetUsd: 4, maxMinutes: 60 }
---

# #1222 B right-side panel validation contract

Spec: docs/plans/active/1222-b-right-panel.md. Frames captured by the Lead under /Volumes/SN7100/Coding/.local/tmp/1222b-frames/. The hosted-build budget raise (CSS gzip) is the exact measured delta, in both check-hosted-build.mjs and its test.
