# Desktop batch: checks still for the Human

Recorded 2026-12-01 on `smind/task-lead-grok-area-desktop-batch-of-5-dn99503b2okg`.
Nothing here was run on a logged-in desktop session. No release was cut, no DMG was
built, no tag was created, and the release dry-run workflow was not started.

#1059 and #1055 stay on this group branch together. Validation 133 passed for
`bae81b735` (#1059). Validation 144 passed for `55ceff63f` (#1055), contract 154,
`mergeReady` true for that commit only. A later commit on this branch makes 144
stale for the new head. It still stands for `55ceff63f`.

## Real window

These need an unlocked, logged-in Mac. Use an isolated `HOME`, `SMIND_HOME`, and
the `.e2e` bundle identifier. Do not point them at the real install or port 4648.

- #1059. Grey New Tab, Close Tab, and Find on the native app menu as the open
  task changes. Confirm an unfocused window does not change the shared menu.
  The same three items on Windows and Linux.
- #1055. The `agent-browser` webview is not created at runtime. `daemonLocal`
  stays false, so a running daemon never selects the desktop host. There is no
  registration RPC and no CDP driver; tool calls still use the headless session.
  Settings has no control that sets `profileMode` to persistent. The RPC accepts
  it. Ephemeral stays the default.
- #1054, in a real window, from issue #1054:
  - `local-update-end-to-end`: the prompt at launch, light and dark; only
    `GET /latest.json` until Update is clicked; then download, install, restart;
    About shows the new version.
  - `local-menu-check`: Check for Updates… on the same version shows an up-to-date
    toast.
  - `local-later-dismiss`: Later and Esc close the prompt and do not request a
    tarball.
  - `local-bad-signature-rejected`: a tampered tarball and a signature from
    another key each show an error toast; the app stays on the old version.
  - `local-endpoint-down-launch-silent`: no dialog or toast at launch; the menu
    check errors.
  - `daemon-survives-app-update` in that window.
  - macOS notification permission after an update. An ad-hoc signature change
    was not measured.
- #1057. A light-theme screenshot of the window. Settings → Daemon: Restart and
  take-over on the banner.

The Rust updater suite already covers feed, check, download, signature, install,
tamper, and replay. Those tests are not a substitute for the window list above.

## Windows

- #1054. A signed NSIS build, a newer published release, and accepting that
  update on a Windows machine. This batch did not run that machine.
- #1055. Windows stays refused. Job-Object membership and pipe server-end
  authentication are not in this branch. `SelectHost` returns headless when
  `GOOS` is windows.
- #1059. The native menu enable and disable snapshot was not run on Windows.
- Linux has no updater in this batch. Deb packaging is out of scope for #1054.

A first real in-app update between two published releases needs the repo signing
secret. Schedule that with the next release. This branch does not publish one.

## Dock

On a logged-in Mac, from issue #1057:

- `close-keeps-dock-reopen`: the red button and Cmd+W hide the window, the Dock
  icon brings it back, Cmd+Q and Dock → Quit quit, and the daemon keeps running.
  Cmd+Shift+S toggles.
- `no-menubar-icon`: no tray icon on macOS.
- `deeplink-open`: `open "smind://..."` routes to the task.
- `fresh-install-autostarts-daemon`, `older-managed-daemon-auto-updated`, and
  `unmanaged-daemon-left-alone` (the banner offers take-over).

## Badge

- `dock-badge-on-permission`: the Dock badge shows the permission count and
  clears at 0. A notification click focuses the app and opens the task. The
  same click works after the window was closed.

## DMG

- `downloaded-dmg-quarantine`: a CI DMG downloaded in a browser is blocked until
  the documented `xattr` command, then it opens.
- Do not build a DMG in this batch for distribution. Do not tag. The release
  dry-run (`workflow_dispatch` of the release workflow, M2.6 and M4.2, workflow
  artifacts only) needs a separate approval. It was not started.

## Window tabbing (#1058)

Leave macOS windows untabbed. Do not set a tabbing identifier and do not add
native Window-menu tab commands.

The probe was not run. On 2026-12-01 the console session was locked
(`CGSSessionScreenIsLocked`), so R1–R7 were not recorded. When the screen is
unlocked, the probe is a throwaway audit build with two passes (task windows
only, then the main window included). Record: the native tab bar against the
48px header and vibrancy, the traffic lights, hide-on-close inside a tab group,
the Window menu items and titles, restore after Cmd+Q, and the native tab strip
against the in-app tabs. Ship tabbing only if that probe shows none of that
chrome breaks. The recommendation until then is to leave windows untabbed.
