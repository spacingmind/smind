# Desktop connection host state and title bar (#1222 items C and E)

Size: M (scope 2, PRs 1, risk 1, decisions 1, verify 1) — desktop Rust plus web UI.

Issue: https://github.com/spacingmind/smind/issues/1222 (items C and E only; A/B/D out of scope).

Contract: `docs/plans/active/1222-c-e-desktop-host.contract.md`.

## Goal

After switching the desktop connection, `forge.*` and `task.git` come from the newly selected host. Settings → GitHub decides "this machine" from the desktop connection kind and names the connected host. The desktop title bar loses its back/forward buttons; the smind name/logo stays in the sidebar header.

## Decisions

- C1 mechanism: reload is NOT forced. Instead (a) key the daemon query cache on the connection identity (connection id + kind + base URL) rather than `window.location`, so a switch hands the UI a fresh `QueryClient` and clears the old one; (b) the desktop `selectConnection` path closes every live `/ws` bridge in the loopback proxy (tracked handles aborted) so the webview's socket drops and re-dials against the new upstream; (c) the web side re-runs its connect/reconnect loop on the `smind:connection-changed` event. This keeps a live run's events from being lost: the daemon still owns the run, and the UI re-subscribes on the new socket; nothing is cancelled daemon-side. Reloading the whole webview was rejected because it tears down in-flight UI state and the composer draft (#1221) for a connection switch that the proxy can absorb.
- C2: "this machine" = `connection.kind === "local"` on desktop (fall back to the loopback hostname rule in a plain browser build). The hint text names the connected host's label.
- E: remove the back/forward pair from `WindowSidebarToggle` (stop passing `nav` from App.tsx). Keep the sidebar toggle and the smind name/logo in the sidebar header (`app-sidebar.tsx` already renders it). Keyboard shortcuts `nav.back`/`nav.forward` remain wired for power users but produce no visible chrome.

## Acceptance criteria

- AC1. Switching desktop connection creates a new daemon `QueryClient` (old cleared) so `forge.*`/`task.git` re-fetch. `DesktopConnectionSwitch_ForgeStatusFromNewHost`.
- AC2. Settings → GitHub shows no "this machine" hint on a remote connection and names the connected host. `GithubSection_RemoteConnection_NoThisMachineHint`.
- AC3. Desktop title bar has no back/forward buttons. `DesktopTitlebar_NoBackForward`.

## Out of scope

Chat/task-detail layout, files/diff panels (item B, task 1196), composer (#1221), provider plan usage (item D).