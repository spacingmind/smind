# 0013: Desktop bundled UI with a scoped IPC bridge, connecting to any smind daemon

## Status

Accepted (2026-09-25)

Supersedes the "the webview loads the daemon's web UI" commitment of
ADR-0012 (`docs/decisions/0012-desktop-thin-client.md`); the rest of
ADR-0012 (Rust-side tray, notifications, shortcuts, daemon-client
crate) stands.

## Context

ADR-0012's thin client has one window pointed at one daemon
(`desktop/src-tauri/src/lib.rs`, `watch_daemon_and_navigate`), with
`SMIND_DAEMON_URL` as the only knob. The user wants the desktop app to
be a first-class client that can connect to **any** smind daemon — the
local default `http://127.0.0.1:4648`, an arbitrary URL reached through
an SSH tunnel or Tailscale, and the Phase 3 E2EE relay pairing the
mobile app already uses (`mobile/src/relay/*`, `internal/relay/*`,
ADR-0007/ADR-0011) — with a host picker and a persisted connection
list, like a reference workbench's host registry
.

The daemon's HTTP posture constrains any browser-side UI:

- it binds `127.0.0.1` only (`internal/server/server.go`, `Addr`);
- `GET /api/token` is unauthenticated with no CORS
  (`web/packages/ui/src/lib/daemon.ts` fetches it same-origin);
- `/ws?token=` uses gorilla's **default** `CheckOrigin`
  (`internal/wsapi/server.go`), which rejects a mismatched `Origin`.

The web UI assumes same-origin throughout (`daemon.ts` relative
fetches; `ws-client.ts` builds the WS URL from `location.host`). The
decision, already made: the backend does **not** change — no CORS, no
Origin allowlist, no new endpoints — and the desktop app ships a
**bundled** UI with a scoped IPC bridge, like a reference desktop workbench and a reference workbench.

## Decision

1. **Bundled UI, served by a Rust-side loopback proxy.** The desktop
   app embeds the `web/packages/ui` build. On launch, Rust starts an
   HTTP server on `127.0.0.1` that (a) serves the bundled UI as static
   assets and (b) reverse-proxies `/api/*` and `/ws` to the currently
   selected daemon. The webview loads the loopback origin, so the UI's
   same-origin assumptions hold unmodified: `/api/token` is a
   same-origin GET, and `/ws` upgrades same-origin against the daemon.
   Switching hosts in the picker re-points the proxy; the UI can just
   reload. The proxy is a byte pipe, not a second API client. One header
   rule matters: it **drops the `Origin` header** on proxied requests
   (gorilla's default `CheckOrigin` admits requests with no `Origin`,
   the same path the Rust `daemon-client` already relies on), rather
   than depending on `Host` passing through unrewritten.
   For a **relay** connection there is no HTTP daemon to proxy to: the
   Rust side answers `/api/token` itself (relay admission, ADR-0011,
   replaces the daemon token) and bridges `/ws` JSON-RPC frames onto the
   E2EE relay channel, so the bundled UI still sees one same-origin
   `/ws` regardless of transport.
2. **Scoped IPC bridge.** Native capabilities the UI needs (window
   controls, open-URL, dialogs, relay crypto if placed in Rust — see
   open items) are exposed as an explicit **per-command allowlist** in
   the default capability
   (`desktop/src-tauri/capabilities/default.json`, today `local: true`,
   `permissions: []`), granted only to the bundled loopback origin —
   never to any remote/daemon origin. No wildcard `invoke` bridge.
3. **Connection list, persisted client-side.** A registry of saved
   daemons (local default, arbitrary URLs, relay pairings), modeled on
   a reference workbench's `HostConnection` union — directTcp / remoteSsh / relay
   entries with stable ids, plus a picker with "local first" ordering
   — but persisted in desktop app storage, not in the daemon.

## Alternatives considered

- **Direct cross-origin connection** (webview loads
  `http://127.0.0.1:4648` or a tunneled URL directly, UI calls
  `http://daemon:port/api/...`). Rejected: needs daemon changes (CORS
  on `/api/*`, `CheckOrigin` override on `/ws`) that the user has
  ruled out, and still leaves the UI unbundled.
- **Tauri custom-protocol only** (`tauri://` serving the bundled UI,
  no loopback server). The UI assets load, but `ws://` and relative
  `fetch("/api")` cannot target the daemon from the custom origin:
  WebSocket over a custom scheme isn't supported by the webview, and
  cross-origin `/ws` fails `CheckOrigin`. This is why the loopback
  proxy exists.
- **Daemon-served UI plus `remote.urls`** (keep ADR-0012, enumerate
  daemon origins in a capability with IPC grants). Still one-origin-
  per-daemon, gives a remote-content IPC grant to whatever that origin
  serves, and doesn't reach non-HTTP transports (relay) at all.
- **Electron.** Mature multi-origin story, but abandons the existing
  Tauri 2 shell (`desktop/`), Rust daemon-client crate, and plugin
  surface for a heavier runtime — no capability model at all without
  hand-rolling one.

## Sub-decisions (user, 2026-09-25)

- **Relay transport: Rust-side.** Rust holds the E2EE keys and bridges
  `/ws` JSON-RPC frames onto the relay channel, answering `/api/token`
  itself. The bundled UI stays transport-agnostic, and key material
  never enters the webview.
- **Version skew: feature-detect, with a daemon update flow like
  a reference workbench's.** The UI feature-detects what it needs and degrades
  gracefully. When the app is **newer** than a daemon it can manage,
  the UI offers "update daemon and restart". This is modeled on a reference workbench's
  `desktop/src/daemon/daemon-manager.ts` (`shouldRestartForVersion`:
  app version vs the `daemonVersion` the daemon reports) and
  `app/src/desktop/components/desktop-updates-section.tsx`.
  - Remote, tunneled and relay daemons are not the app's to update, so
    for them it only shows a notice.
  - **Version signal (user, 2026-09-25: approved).** This is a small
    additive daemon change and does not change the architecture. The
    version is stamped at build time via `-ldflags`, exposed as
    `smind --version`, and added as a `version` field in the
    `/healthz` JSON. The existing `status`/`service` fields are
    unchanged and no new endpoint is added.
  - **App-managed local daemon (user, 2026-09-25: approved, all three
    hosts).** The app may install, update and restart the *local*
    daemon it manages. There are three hosts:
    - **Windows + WSL2:** runs `wsl.exe` to fetch the Linux binary
      from the GitHub Release, replace it, and restart `smind serve`.
    - **macOS native:** runs the darwin binary as an app-managed
      process, e.g. a launchd agent or a sidecar.
    - **Windows native:** runs a windows binary directly. The former
      `internal/terminal` blocker (`syscall.Kill`; `creack/pty` has no
      ConPTY support) is lifted -- the terminal backend is now
      cross-platform via `charmbracelet/x/xpty`, verified by a real
      `windows-latest` CI job (see
      docs/plans/completed/windows-native-terminal.md). Windows is **not**
      yet a supported daemon host: the rest of the daemon's runtime
      parity on Windows (agent CLI spawn via `.cmd` shims, path
      handling, git worktrees) is follow-up work driven by that plan's
      non-blocking full-suite CI results.

      *Update (2026-10-13, ADR-0030 amendment):* the host matrix is now
      macOS native and Windows native; the WSL2 host is removed, and both
      native hosts take the daemon from the copy bundled in the app
      (Tauri `externalBin`), installed into a managed directory and run
      from there.

    This is where ADR-0012's deferred "sidecar mode" lands.
    Remote/tunneled/relay daemons are never updated by the app. They
    only get a "daemon is older than this app" notice.

- **Proxy port: random port + per-launch secret**, exchanged for an
  `HttpOnly; SameSite=Strict` cookie as described in Security notes.
  *Amendment (2026-10-23):* the port is random only the first time. The app
  remembers the port it bound (`proxy-port` in the app data dir) and tries it
  again on the next launch, falling back to a fresh random port if something
  else holds it. The webview keys `localStorage` by origin, so a port that
  changed on every launch reset every UI preference (theme, pinned tasks, tabs,
  drafts, shortcut overrides, dismissed notices) on every launch. The secret,
  not the port, is what gates the proxy, so a sticky port weakens nothing the
  security notes rely on.

## Consequences

- The desktop app can connect to local, tunneled, and relay daemons
  with zero daemon changes; switching is a picker action that
  re-points the proxy.
- The bundled UI and daemon API can now drift in version — skew
  becomes a real (mitigated) risk ADR-0012 had eliminated by design.
- `web/packages/ui` gains a desktop build target; its same-origin
  assumptions are preserved by construction (loopback origin), not by
  edits.
- The offline fallback page and `SMIND_DAEMON_URL` navigation flow in
  `desktop/src-tauri/src/lib.rs` are replaced by the bundled UI +
  host-picker flow; tray/notify/shortcut behavior is unaffected.
- One more local listener per launch (the proxy), which the security
  notes below bound.

## Security notes

- The proxy binds `127.0.0.1` only, matching the daemon's own
  posture (`internal/server/server.go`).
- The per-launch secret + random port (open item 3) protects the
  proxy from other local processes; it is not a defense against a
  compromised same-user process, which can already read the daemon's
  own token the same way.
- IPC grants stay in the default capability's allowlist and are
  scoped to the bundled origin (`local: true` window list); daemon or
  relay content never receives `invoke` access. This keeps ADR-0012's
  "no remote-content IPC" stance.
- The daemon's `/ws` `CheckOrigin` default sees an upgrade with no
  `Origin` header (the proxy drops it), exactly like the existing Rust
  `daemon-client`; no daemon-side change.
- Through the proxy, a *remote* daemon's `/api/token` becomes reachable
  from this machine's loopback — the per-launch secret is what keeps
  other local processes from using the proxy as a token oracle.
- Relay pairing keys, if Rust-side (recommended), never enter the
  webview; admission auth stays exactly as ADR-0011 defines it.

## Amendment 2026-11-15: task windows (capability scope)

Human decision (via the Supervisor): the desktop app may open a task in its own window, one window per task. The scoped IPC bridge of section 2 widens in exactly one way, and keeps its character:

- **A second capability, not a wider first one.** `capabilities/proxy.json` stays scoped to `"windows": ["main"]` with its exact allowlist. A new task-window capability (now `capability-templates/task-window.json`) grants a task window an explicit, smaller list under `"windows": ["task-*"]`, with the same remote scope as the main capability: `remote.urls` is `http://127.0.0.1:*`, i.e. ANY loopback port, not only the proxy's own port (`local: false`). That scope is inherited from `main` and not narrowed here (narrowed by the origin-guard amendment below); it now also covers eight more windows. `on_navigation` pins only the TOP-LEVEL navigation to the proxy origin, not subframes, so a page served from any loopback port that is rendered in a window (a dev-server preview, another local service shown inside the UI) matches the scope and could call the granted commands. In a task window those are: `open_path_default`, `open_in_editor`, `editors_list`, `open_external`, `connections_get_current`, `window_open_task`, `context_menu_show`, `window_ready`, `window_set_theme` and the core window and event permissions listed below; each is validated in Rust (allowlisted editor ids, a canonicalised path inside the task root, an integer id, fixed label pool). Tightening the scope (pinning the proxy port at launch, checking the caller's URL in commands) was a separate item, done in the origin-guard amendment below. The pattern is the only glob in either capability and matches only the fixed pool labels `task-1` .. `task-8`; no other window can carry such a label because only Rust creates windows and only from that pool.
- **What a task window may call:** window controls (minimize, toggle-maximize, close, drag, is-maximized, is-fullscreen, theme), the first-paint signal and theme mirror (acting on the calling window), `open_external`, `editors_list`, `open_in_editor`, `open_path_default`, the read-only `connections_get_current`, `context_menu_show`, event listen/unlisten, and the new `window_open_task`. **What it may not call:** every connection mutation (`connections_add*`, `connections_remove`, `connections_select`, `connections_relay_set_password`, probes and previews), `app_settings_*`, every daemon lifecycle command (`daemon_*`, `take_over_daemon`), the updater, `app_quit`, `app_menu_action`. Only `main` keeps those.
- **The new command takes an integer.** `window_open_task(task_id)` accepts one positive integer. Rust builds the URL itself from the loopback proxy origin and the per-launch secret and chooses the label from the pool; the page supplies no URL, label, path or option.
- **Identity stays with `main`:** tray, Dock and badge, the single-instance focus, the notification click target and deep-link navigation, and the hide-to-tray close behaviour. Task windows are destroyed on close.
- **The exact-list capability test pins both capabilities** (`capability_tests.rs`): the two lists, the single glob, the loopback-only remote scope, and that no main-only command appears in the task list.

Residuals accepted and stated: the core window permissions a drawn caption bar needs accept a target label, so a task window's page could minimise or toggle-maximize `main` and close other task windows (the page is the bundled UI, and `main`'s close only hides it; a loopback-port subframe could do the same, see the remote scope above); and `core:event:allow-listen` lets a task window hear app-wide events, so events that must not run in every window (the menu action, the update-check request) are emitted to one window, never broadcast.

Consequences: a task window is the same bundled UI on the same origin, so it shares `localStorage` and the proxy with `main`; the web side makes a task window never reach for the main-only commands (no connection picker, no daemon banner, no update badge). Threat model and tests: `docs/plans/completed/desktop-multi-window.md`.

## Amendment 2026-11-15: proxy origin only (enforced in commands and in the ACL)

Human decision (via the Supervisor): the scoped IPC bridge answers to the loopback proxy's own origin only, not to any loopback port. Implemented in `desktop/src-tauri/src/ipc_guard.rs`; spec `docs/plans/completed/desktop-ipc-origin-guard.md`.

- **Two layers, because Tauri shows each a different URL.** The ACL sees the URL of the *calling frame*; a command is not given it (it can read only the webview's top-level URL). So the frame-level rule lives in the ACL and the command-level rule in one guard on the handler.
- **Frame level.** `capabilities/proxy.json` and `capabilities/task-window.json` are now templates in `capability-templates/` with `remote.urls: ["__PROXY_ORIGIN__/*"]`; `setup` adds them at launch (`add_capability`) with `http://127.0.0.1:<port>` written in, once the proxy port is known. The proxy is bound once per process, so that origin is fixed for its life. Permission lists, window scopes and `local: false` are unchanged; only the URL pattern became exact. A subframe on another loopback port (a dev-server preview, another local service shown in the UI) no longer matches any capability and cannot call any command, including the `core:window` and `core:event` permissions, which only this layer covers.
- **Command level.** `ipc_guard::guarded` wraps the single `generate_handler!` list: before any command runs it reads the calling webview's current URL and the managed `ProxyOrigin` (at call time) and refuses unless the scheme is `http`, the host is exactly `127.0.0.1`, the port is the proxy's and there is no userinfo. A missing origin or an unreadable URL refuses. Every command is guarded by default; exempting one needs a name and a reason in `ipc_guard::EXEMPT`, which is empty, and a drift test fails if an exemption names no real command or carries no reason, or if a command is registered but not granted (or granted but not registered, or not declared in `build.rs`).
- **Failure mode.** A capability that cannot be added is not merely logged. An `Err` is logged and that window class gets no IPC, but an unknown permission in a template makes Tauri's `add_capability` panic (`Resolved::resolve(..).unwrap()`) while it holds the authority lock, which aborts launch (a caught panic would leave the lock poisoned, so it is not caught). Two tests pin both templates against the real compiled ACL so a broken template fails in CI, not at a user's launch.
- **Install exactly once.** `add_capability` only accumulates; it never replaces. `install` therefore runs once per process, and a second call panics (tested), because a later call with another port (a connection switch, a restart) would leave the first origin valid. A future change of the proxy port at runtime needs a different mechanism, not a second `install`.
- **Two different layers.** The ACL checks the calling frame's URL; the command guard checks the webview's top-level URL. The plugin and core commands (`core:window`, `core:event`) are ACL-only: they never pass through the guard.

Residuals, stated: (1) any page served at the proxy origin itself is the app and is trusted, so the guard does not separate pages within one origin (the daemon's own UI, anything the daemon serves under the proxy); (2) the command-level check sees the top-level frame only, so subframe protection rests on the ACL pattern (tested against the real manifest for every app command; the `core:window` and `core:event` permissions are not exercised by those tests, only reasoned from the same pattern, and on Linux the per-launch invoke key injected into the main frame only is what keeps a cross-origin subframe from forming a request at all); (3) a frame at `http://user@127.0.0.1:<port>/` is the same origin as the proxy (userinfo is not part of an origin) and matches the ACL pattern, while the command-level guard refuses a webview whose top-level URL carries userinfo; (4) the core window permissions still accept a target label, as the task-window amendment already says.

## Cross-references

- `docs/decisions/0012-desktop-thin-client.md` — superseded in part.
- `docs/decisions/0007-relay-architecture.md`,
  `docs/decisions/0011-relay-admission-auth.md` — relay transport and
  admission this ADR builds on without change.
- `internal/server/server.go`, `internal/wsapi/server.go`,
  `web/packages/ui/src/lib/daemon.ts`,
  `web/packages/ui/src/lib/ws-client.ts` — the same-origin posture
  the loopback proxy preserves.
- A local reference clone — host
  registry model referenced for the connection list.
