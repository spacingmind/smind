---
{
  "v": 1,
  "milestone": "Desktop connection host state and title bar (#1222 items C and E)",
  "base": "origin/develop",
  "planRef": "docs/plans/active/1222-c-e-desktop-host.md",
  "acs": [
    {
      "id": "AC1",
      "text": "Switching the desktop connection hands the UI a fresh daemon QueryClient (the previous one cleared) so forge.* and task.git re-fetch from the newly selected host.",
      "covers": { "tests": ["DesktopConnectionSwitch_ForgeStatusFromNewHost"], "frames": [] }
    },
    {
      "id": "AC2",
      "text": "Settings -> GitHub decides 'this machine' from the desktop connection kind, not window.location.hostname, and names the connected host; no 'this machine' hint on a remote connection.",
      "covers": { "tests": ["GithubSection_RemoteConnection_NoThisMachineHint"], "frames": ["github-remote"] }
    },
    {
      "id": "AC3",
      "text": "The desktop title bar has no back/forward buttons.",
      "covers": { "tests": ["DesktopTitlebar_NoBackForward"], "frames": ["titlebar"] }
    }
  ],
  "tests": [
    { "name": "DesktopConnectionSwitch_ForgeStatusFromNewHost", "run": "cd web/packages/ui && bunx vitest run src/lib/query/daemon-query-provider.test.tsx -t DesktopConnectionSwitch_ForgeStatusFromNewHost", "timeoutSec": 180 },
    { "name": "GithubSection_RemoteConnection_NoThisMachineHint", "run": "cd web/packages/ui && bunx vitest run src/components/settings/github-section.test.tsx -t GithubSection_RemoteConnection_NoThisMachineHint", "timeoutSec": 180 },
    { "name": "DesktopTitlebar_NoBackForward", "run": "cd web/packages/ui && bunx vitest run src/components/desktop-chrome.test.tsx -t DesktopTitlebar_NoBackForward", "timeoutSec": 180 },
    { "name": "cargo_desktop_client_proxy", "run": "cd desktop/daemon-client && cargo test --lib proxy 2>&1 | tail -20", "timeoutSec": 300 },
    { "name": "tsc_b", "run": "cd web/packages/ui && bunx tsc -b", "timeoutSec": 300 }
  ],
  "mutations": [
    { "id": "M1", "file": "web/packages/ui/src/lib/query/daemon-query-provider.tsx", "change": "revert the identity keying so the cache stays keyed on window.location", "expectFail": ["DesktopConnectionSwitch_ForgeStatusFromNewHost"] },
    { "id": "M2", "file": "web/packages/ui/src/components/settings/github-section.tsx", "change": "restore isLocalDaemon to the window.location.hostname rule", "expectFail": ["GithubSection_RemoteConnection_NoThisMachineHint"] },
    { "id": "M3", "file": "web/packages/ui/src/components/window-sidebar-toggle.tsx", "change": "re-add the nav prop rendering of WindowNavButtons", "expectFail": ["DesktopTitlebar_NoBackForward"] }
  ],
  "frames": [
    { "id": "titlebar", "surface": "desktop title bar", "state": "no back/forward buttons", "viewport": [1280, 390], "theme": ["light", "dark"] },
    { "id": "github-remote", "surface": "Settings -> GitHub on a remote connection", "state": "no this-machine hint", "viewport": [1280, 390], "theme": ["light", "dark"] }
  ],
  "commands": [
    { "id": "C1", "run": "cd web/packages/ui && bunx tsc -b", "timeoutSec": 300 }
  ],
  "limits": { "budgetUsd": 0.5, "maxMinutes": 30 }
}
---
# Desktop connection host state and title bar (#1222 items C and E)

Frames captured under `~/.smind/dogfood/1222-ce/`: title bar and Settings -> GitHub on a remote connection, light+dark at 1280 and 390.