---
v: 1
milestone: "#1059 native app menu enable/disable snapshot"
base: origin/develop
planRef: "https://github.com/spacingmind/smind/issues/1059"
acs:
  - id: AC1
    text: "app_menu_set_state is registered on the invoke handler and allowlisted in build.rs and both capability templates (proxy and task-window). No wildcard."
    covers: { tests: [app_menu_set_state_is_allowlisted_and_registered, capability_allowlist_exact, capability_task_window_allowlist_exact], mutations: [M5] }
  - id: AC2
    text: "The command accepts only id and boolean entries. An extra field, a non-boolean, a duplicate id, an empty or illegal id, or more than 16 entries is rejected."
    covers: { tests: [app_menu_state_validate_table], mutations: [M1] }
  - id: AC3
    text: "Only file-new-tab, file-close-tab and view-find are applied. An unknown id, including file-quit, is ignored. A call from a window that is not focused applies nothing."
    covers: { tests: [app_menu_state_unknown_id_ignored, app_menu_state_from_an_unfocused_window_is_ignored], mutations: [M2] }
  - id: AC4
    text: "One pure function builds the snapshot. New Tab follows a focused pane, Close Tab a closable active tab, Find a visible chat, file or terminal pane. It is sent only when that snapshot changes, and again when the window gains focus."
    covers: { tests: [app_menu_state_snapshot, app_menu_state_is_sent_on_change_only], mutations: [M3, M4] }
tests:
  - { name: app_menu_state_validate_table, run: "cargo test --manifest-path desktop/src-tauri/Cargo.toml --lib app_menu_state_validate_table -- --test-threads=8", timeoutSec: 900 }
  - { name: app_menu_state_unknown_id_ignored, run: "cargo test --manifest-path desktop/src-tauri/Cargo.toml --lib app_menu_state_unknown_id_ignored -- --test-threads=8", timeoutSec: 900 }
  - { name: app_menu_state_from_an_unfocused_window_is_ignored, run: "cargo test --manifest-path desktop/src-tauri/Cargo.toml --lib app_menu_state_from_an_unfocused_window_is_ignored -- --test-threads=8", timeoutSec: 900 }
  - { name: app_menu_set_state_is_allowlisted_and_registered, run: "cargo test --manifest-path desktop/src-tauri/Cargo.toml --lib app_menu_set_state_is_allowlisted_and_registered -- --test-threads=8", timeoutSec: 900 }
  - { name: capability_allowlist_exact, run: "cargo test --manifest-path desktop/src-tauri/Cargo.toml --lib capability_allowlist_exact -- --test-threads=8", timeoutSec: 900 }
  - { name: capability_task_window_allowlist_exact, run: "cargo test --manifest-path desktop/src-tauri/Cargo.toml --lib capability_task_window_allowlist_exact -- --test-threads=8", timeoutSec: 900 }
  - { name: app_menu_state_snapshot, run: "cd web/packages/ui && bunx vitest run src/lib/app-menu-state.test.ts -t app_menu_state_snapshot", timeoutSec: 900 }
  - { name: app_menu_state_is_sent_on_change_only, run: "cd web/packages/ui && bunx vitest run src/lib/app-menu-state.test.ts -t app_menu_state_is_sent_on_change_only", timeoutSec: 900 }
mutations:
  - { id: M1, file: desktop/src-tauri/src/menu.rs, change: "In MenuStateItem, remove deny_unknown_fields so an entry may carry an action field", expectFail: [app_menu_state_validate_table] }
  - { id: M2, file: desktop/src-tauri/src/menu.rs, change: "In decide_apply, delete the early return that yields an empty list when caller_focused is false", expectFail: [app_menu_state_from_an_unfocused_window_is_ignored] }
  - { id: M3, file: web/packages/ui/src/lib/app-menu-state.ts, change: "In appMenuSendDecision, delete the branch that returns send false when the key equals lastSentKey", expectFail: [app_menu_state_is_sent_on_change_only] }
  - { id: M4, file: web/packages/ui/src/lib/app-menu-state.ts, change: "In appMenuState, set the file-close-tab enabled flag to true unconditionally", expectFail: [app_menu_state_snapshot] }
  - { id: M5, file: desktop/src-tauri/capability-templates/proxy.json, change: "Remove the allow-app-menu-set-state permission string", expectFail: [capability_allowlist_exact] }
frames: []
commands:
  - { id: C1, run: "cargo test --manifest-path desktop/src-tauri/Cargo.toml --lib app_menu_state -- --test-threads=8", timeoutSec: 900 }
  - { id: C2, run: "cd web/packages/ui && bunx vitest run src/lib/app-menu-state.test.ts src/lib/platform.test.ts", timeoutSec: 900 }
limits: { budgetUsd: 2, maxMinutes: 40 }
---

# App menu state validation contract

Spec: GitHub issue #1059. The native menu is built once. `app_menu_set_state` carries ids and booleans only. Rust applies the three state-dependent items and ignores every other id. A window that is not focused does not change the shared menu.

Out of this milestone, still open on the issue: a real-window frame of the native menu, and a Windows or Linux run. No frames in this contract.
