---
v: 1
milestone: "#1055 desktop browser host shell"
base: origin/develop
planRef: "https://github.com/spacingmind/smind/issues/1055"
acs:
  - id: AC1
    text: "SelectHost returns desktop only when the daemon is local, a host is registered, that host is idle, and GOOS is not windows. A remote daemon, a missing host, a busy host, and Windows stay headless."
    covers: { tests: [Test_remote_daemon_never_uses_desktop_host], mutations: [M1] }
  - id: AC2
    text: "ProxyOriginDeny reserves 127.0.0.1, localhost, and ::1 on the given port. Port 0 reserves nothing. An allowlist entry does not reopen that origin."
    covers: { tests: [Test_proxy_origin_not_navigable], mutations: [M2] }
  - id: AC3
    text: "After DesktopRegistration.Drop, the next Assigned call that would have been desktop returns ErrDesktopHostGone once and does not select headless for that call. A later call with no registration is headless. A remote daemon does not get that error."
    covers: { tests: [Test_desktop_host_disconnect_fails_the_call], mutations: [M3] }
  - id: AC4
    text: "The agent-browser label is agent-browser and matches no capability window pattern. navigation_decision refuses non-http(s), userinfo, and every loopback spelling of the proxy port. new_window_decision uses that same function. data_store_dir is one directory per workspace id and rejects empty, absolute, dot, and ids containing .., /, or backslash."
    covers: { tests: [browser_host_proxy_origin_not_navigable, host_label_matches_no_capability, browser_host_data_store_per_workspace], mutations: [M4, M5, M6] }
  - id: AC5
    text: "browser.session.stop is a human-only local wsapi method. It closes that workspace session and does not change enabled, allowlist, or profile mode."
    covers: { tests: [TestBrowserSettingsMethodsAreHumanOnly, Test_stop_ends_the_session], mutations: [M7, M8] }
  - id: AC6
    text: "The task-header indicator is absent when no session is live. When a session is live it shows the text agent is controlling the browser, the origin when the daemon sent one, and a Stop button that calls browser.session.stop with the workspace id."
    covers: { tests: [browser_session_indicator_shows_stop], mutations: [M9] }
  - id: AC7
    text: "profileMode persistent keeps one directory per workspace under profile-ws- and does not delete it on close. Ephemeral still deletes its directory. A workspace id with a slash, .., or empty is refused. Two workspace ids never share a directory."
    covers: { tests: [Test_data_store_per_workspace], mutations: [M10] }
tests:
  - { name: Test_remote_daemon_never_uses_desktop_host, run: "go test ./internal/browser/ -count=1 -timeout 180s -run '^Test_remote_daemon_never_uses_desktop_host$'", timeoutSec: 600 }
  - { name: Test_proxy_origin_not_navigable, run: "go test ./internal/browser/ -count=1 -timeout 180s -run '^Test_proxy_origin_not_navigable$'", timeoutSec: 600 }
  - { name: Test_desktop_host_disconnect_fails_the_call, run: "go test ./internal/browser/ -count=1 -timeout 180s -run '^Test_desktop_host_disconnect_fails_the_call$'", timeoutSec: 600 }
  - { name: Test_data_store_per_workspace, run: "go test ./internal/browser/ -count=1 -timeout 180s -run '^Test_data_store_per_workspace$'", timeoutSec: 600 }
  - { name: browser_host_proxy_origin_not_navigable, run: "cargo test --manifest-path desktop/src-tauri/Cargo.toml --lib proxy_origin_not_navigable -- --test-threads=2", timeoutSec: 900 }
  - { name: host_label_matches_no_capability, run: "cargo test --manifest-path desktop/src-tauri/Cargo.toml --lib host_label_matches_no_capability -- --test-threads=2", timeoutSec: 900 }
  - { name: browser_host_data_store_per_workspace, run: "cargo test --manifest-path desktop/src-tauri/Cargo.toml --lib data_store_per_workspace -- --test-threads=2", timeoutSec: 900 }
  - { name: TestBrowserSettingsMethodsAreHumanOnly, run: "go test ./internal/wsapi/ -count=1 -timeout 240s -run '^TestBrowserSettingsMethodsAreHumanOnly$'", timeoutSec: 600 }
  - { name: Test_stop_ends_the_session, run: "go test ./internal/wsapi/ -count=1 -timeout 240s -run '^Test_stop_ends_the_session$'", timeoutSec: 600 }
  - { name: browser_session_indicator_shows_stop, run: "cd web && bun install --frozen-lockfile && cd packages/ui && bunx vitest run --maxWorkers=2 src/components/browser-session-indicator.test.tsx -t \"shows the agent-browser text\"", timeoutSec: 900 }
mutations:
  - { id: M1, file: internal/browser/hostpick.go, change: "In SelectHost, delete the condition goos != \"windows\" so a windows daemon is also returned as desktop.", expectFail: [Test_remote_daemon_never_uses_desktop_host] }
  - { id: M2, file: internal/browser/policy.go, change: "Make ProxyOriginDeny return nil immediately, before it appends any Endpoint.", expectFail: [Test_proxy_origin_not_navigable] }
  - { id: M3, file: internal/browser/hostpick.go, change: "In Assigned, delete the if that returns ErrDesktopHostGone when daemonLocal, idle, and goos is not windows.", expectFail: [Test_desktop_host_disconnect_fails_the_call] }
  - { id: M4, file: desktop/src-tauri/src/browser_host.rs, change: "In navigation_decision, delete the is_loopback_on_port check and its error return.", expectFail: [browser_host_proxy_origin_not_navigable] }
  - { id: M5, file: desktop/src-tauri/src/browser_host.rs, change: "Change host_label to return \"main\" instead of \"agent-browser\".", expectFail: [host_label_matches_no_capability] }
  - { id: M6, file: desktop/src-tauri/src/browser_host.rs, change: "In data_store_dir, delete the for-loop that rejects ids containing .., slash, or backslash.", expectFail: [browser_host_data_store_per_workspace] }
  - { id: M7, file: internal/permpolicy/humanonly.go, change: "Remove the string browser.session.stop from HumanOnlyRPCs.", expectFail: [TestBrowserSettingsMethodsAreHumanOnly] }
  - { id: M8, file: internal/wsapi/browser_settings.go, change: "In sessionStop, delete the call h.closeWorkspace(p.WorkspaceID).", expectFail: [Test_stop_ends_the_session] }
  - { id: M9, file: web/packages/ui/src/components/browser-session-indicator.tsx, change: "After the hooks, replace the sessionLive guard with an unconditional return null so the indicator never renders.", expectFail: [browser_session_indicator_shows_stop] }
  - { id: M10, file: internal/browser/launch.go, change: "In profileDir, change the condition if !o.Persistent to if true, so a persistent launch always uses a fresh temp directory.", expectFail: [Test_data_store_per_workspace] }
frames: []
commands: []
limits: { budgetUsd: 3, maxMinutes: 60 }
---

# Desktop browser host validation contract

This contract judges commit 55ceff63f, the #1055 shell on the group branch. It does not claim a real window, a registration RPC, a Tauri webview created at runtime, or a CDP driver. Tool calls still use the headless session. Windows Job-Object and pipe authentication are out of this contract. Ephemeral remains the default profile mode.
