---
v: 1
milestone: "#1160 desktop appearance controls"
base: origin/develop
planRef: docs/ui.md
acs:
  - id: AC1
    text: "A task window uses its own pinned theme and never writes main's stored preference."
    covers: { tests: [pinned_task_window_override], frames: [] }
  - id: AC2
    text: "Without an override the stored preference stays in charge."
    covers: { tests: [no_override_stored_preference], frames: [] }
tests:
  - { name: pinned_task_window_override, run: "bun run --cwd /Volumes/SN7100/Coding/.local/worktrees/smind/4/lead-savant-1160-desktop-appearance-dnefg8pnnti8/web/packages/ui test src/hooks/use-theme-desktop.test.tsx -t pinned", timeoutSec: 900 }
  - { name: no_override_stored_preference, run: "bun run --cwd /Volumes/SN7100/Coding/.local/worktrees/smind/4/lead-savant-1160-desktop-appearance-dnefg8pnnti8/web/packages/ui test src/hooks/use-theme-desktop.test.tsx -t leaves", timeoutSec: 900 }
mutations:
  - { id: M1, file: web/packages/ui/src/hooks/use-theme.tsx, change: "set effective = preference (ignore the override)", expectFail: [pinned_task_window_override] }
frames: []
commands: []
limits: { budgetUsd: 3, maxMinutes: 50 }
---

# #1160 desktop appearance

PR #1358. Rust tests (cargo is not accepted by the contract runner, CI runs them): desktop_vibrancy_toggle_applies, desktop_window_opacity_bounds, desktop_task_window_theme_override, desktop_settings_persist_and_restore, desktop_launch_no_white_flash in desktop/src-tauri/src/appearance.rs. Frames (main and task window, light and dark, 1280): /Volumes/SN7100/Coding/.local/tmp-1160/*.png.
