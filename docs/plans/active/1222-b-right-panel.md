# #1222 item B: Files and Changes in one right-side panel

Part of #1222 (item B only). Spec source: the item B checklist of the issue; this file holds the decisions and the traceability. (AGENTS.md retired `docs/plans/`; the Human's brief asked for this file explicitly.)

Size: L (7) — scope 2 (shell, tab model, route, keyboard, header), PRs 1, risk 1, decisions 1, verification 2 (light/dark frames at 1280 and 390, transition frames).

## Acceptance criteria

- AC1 One docked panel on the right of the chat holds Files and Changes (two tabs) and is resizable by pointer and keyboard.
- AC2 A header button and `Mod+Shift+E` toggle it; open/closed state, width and the active tab persist per window (keyed by the window label: `main`, `task-N`; `main` on the web).
- AC3 A transcript diff chip opens the panel on Changes; a transcript file mention (or a terminal file link, quick open, an explorer row) opens the panel on that file; the "+ N more files" deliverable link opens Files. None of them opens a tab in the pane tree.
- AC4 Below 768 px the panel is a full-screen sheet with a visible close button.
- AC5 The chat column is a flex sibling of the panel: it never sits under it, and the panel opens/closes by animating its own width with its content at a fixed width, so no frame shows the chat laid out at a wrong width or the panel content reflowing. `prefers-reduced-motion` skips the animation.

## Named tests

- `RightPanel_ToggleShortcut_PersistsPerWindow` (`components/right-panel/right-panel.test.tsx`): the shortcut action toggles, state and width are written under the window's key, a second window label does not see it, a fresh mount restores it.
- `RightPanel_DiffChip_OpensChangesTab` (`components/right-panel/right-panel.test.tsx`): the chip callback opens the panel on Changes (and a file open lands on the file view), with no tab added to the tab model.
- `RightPanel_390_FullScreenSheet` (`components/right-panel/right-panel.test.tsx`): in a compact viewport the panel renders as a sheet with a close button, and closing it clears the open state.
- Supporting: `lib/right-panel.test.ts` (clamp, sanitize, per-window key), `components/tab-registry.test.tsx` and `hooks/use-task-tabs.test.ts` (files/diff/file are no longer tab kinds; a persisted layout holding them loads without them), `lib/route.test.ts` (old deep links still resolve).

## Decisions

1. **The panel replaces the Files, Diff and file tab kinds.** `files`, `diff` and `file` leave `TabKind`; a persisted layout holding them drops them on load (no installed base, nothing to migrate). The URL hash keeps `#/…/files`, `#/…/diff` and `#/…/file/<path>` as deep links that open the panel, so old links work.
2. **State is a plain external store** (`lib/right-panel.ts` + a hook), not React state in App.tsx: the shortcut, the header button, the palette and the transcript callbacks all reach it without prop drilling. Per-window persistence reuses `lib/storage.ts` (`readStored`/`writeStored`); there is no new persistence mechanism.
3. **A file opens inside the panel** (a drill-in view with a back button to the tree), keeping the existing `FileEditorPane` (dirty buffers, find bar, reveal-at-line) unchanged.
4. **No pane-tree changes.** Chat, Terminal, PR, Agents and plugin tabs keep the split tree; the panel sits beside the whole tree.
5. Width: 420 px default, 320 min, 720 max, never above half the content region; the width is written on release and per keypress.

Out of scope: the composer toolbar (#1221), `desktop/` title bar, `github-section.tsx`, `daemon-query-provider.tsx`.

## Reference studied (read-only, not copied)

`refs/paseo/packages/app/src/workspace-tabs/explorer-sidebar.ts` (one Explorer with `changes | files | pr` views; `dock` on wide layouts, `overlay` on compact; `openExplorerSidebarView` reveals a view), `workspace-tabs/compact-sheet.ts` (compact reveals land in a sheet), `stores/panel-store/state.ts` (width clamp constants, persisted explorer tab, compact-only overlay target). What carries over is the interaction model only; markup, tokens and icons are smind's.

## Progress

- [ ] store + persistence
- [ ] panel, handle, sheet
- [ ] shell wiring and tab removal
- [ ] header button, shortcut, palette
- [ ] frames
- [ ] PR, CI, validation

## Validation

Filled in at the end (contract: `1222-b-right-panel.contract.md`).
