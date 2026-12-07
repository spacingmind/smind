---
v: 1
milestone: "#1160 desktop appearance controls"
base: origin/develop
planRef: docs/ui.md
acs:
  - id: AC1
    text: "User can toggle sidebar vibrancy and choose its material."
    covers: { tests: [desktop_vibrancy_toggle_applies], frames: [] }
  - id: AC2
    text: "Window opacity is adjustable within safe bounds."
    covers: { tests: [desktop_window_opacity_bounds], frames: [] }
  - id: AC3
    text: "A task window can override the theme without affecting main."
    covers: { tests: [desktop_task_window_theme_override], frames: [] }
  - id: AC4
    text: "Settings persist per machine and are restored on launch."
    covers: { tests: [desktop_settings_persist_and_restore], frames: [] }
  - id: AC5
    text: "Launch stays hidden with an opaque matching background (no white flash)."
    covers: { tests: [desktop_launch_no_white_flash], frames: [] }
tests:
  - { name: desktop_vibrancy_toggle_applies, run: "cargo test --manifest-path /Volumes/SN7100/Coding/.local/worktrees/smind/4/lead-savant-1160-desktop-appearance-dnefg8pnnti8/desktop/src-tauri/Cargo.toml --lib appearance::tests::desktop_vibrancy_toggle_applies", timeoutSec: 1200 }
  - { name: desktop_window_opacity_bounds, run: "cargo test --manifest-path /Volumes/SN7100/Coding/.local/worktrees/smind/4/lead-savant-1160-desktop-appearance-dnefg8pnnti8/desktop/src-tauri/Cargo.toml --lib appearance::tests::desktop_window_opacity_bounds", timeoutSec: 1200 }
  - { name: desktop_task_window_theme_override, run: "cargo test --manifest-path /Volumes/SN7100/Coding/.local/worktrees/smind/4/lead-savant-1160-desktop-appearance-dnefg8pnnti8/desktop/src-tauri/Cargo.toml --lib appearance::tests::desktop_task_window_theme_override", timeoutSec: 1200 }
  - { name: desktop_settings_persist_and_restore, run: "cargo test --manifest-path /Volumes/SN7100/Coding/.local/worktrees/smind/4/lead-savant-1160-desktop-appearance-dnefg8pnnti8/desktop/src-tauri/Cargo.toml --lib appearance::tests::desktop_settings_persist_and_restore", timeoutSec: 1200 }
  - { name: desktop_launch_no_white_flash, run: "cargo test --manifest-path /Volumes/SN7100/Coding/.local/worktrees/smind/4/lead-savant-1160-desktop-appearance-dnefg8pnnti8/desktop/src-tauri/Cargo.toml --lib appearance::tests::desktop_launch_no_white_flash", timeoutSec: 1200 }
mutations:
  - { id: M1, file: desktop/src-tauri/src/appearance.rs, change: "make clamp_opacity return value unchanged (no clamp)", expectFail: [desktop_window_opacity_bounds] }
  - { id: M2, file: desktop/src-tauri/src/appearance.rs, change: "make remembers_surface always return true", expectFail: [desktop_task_window_theme_override] }
frames: []
commands:
  - { id: C1, run: "cd /Volumes/SN7100/Coding/.local/worktrees/smind/4/lead-savant-1160-desktop-appearance-dnefg8pnnti8/web/packages/ui && bunx tsc -b --pretty false", timeoutSec: 900 }
limits: { budgetUsd: 3, maxMinutes: 50 }
---

# #1160 desktop appearance

Issue #1160, PR #1358. Frames (main and task window, light and dark, 1280) captured by the Lead in /Volumes/SN7100/Coding/.local/tmp-1160/*.png.
