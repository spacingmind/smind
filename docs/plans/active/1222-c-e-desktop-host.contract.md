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
      "text": "Settings -> GitHub decides 'this machine' from the desktop connection kind, not window.location.hostname, names the connected host, and shows no 'this machine' hint on a remote connection.",
      "covers": { "tests": ["GithubSection_RemoteConnection_NoThisMachineHint"], "frames": [] }
    },
    {
      "id": "AC3",
      "text": "The desktop title bar has no back/forward buttons.",
      "covers": { "tests": ["DesktopTitlebar_NoBackForward"], "frames": [] }
    }
  ],
  "tests": [
    { "name": "DesktopConnectionSwitch_ForgeStatusFromNewHost", "run": "cd web/packages/ui && NODE_OPTIONS=--no-experimental-webstorage bunx vitest run src/lib/query/daemon-query-provider.test.tsx -t DesktopConnectionSwitch_ForgeStatusFromNewHost", "timeoutSec": 180 },
    { "name": "GithubSection_RemoteConnection_NoThisMachineHint", "run": "cd web/packages/ui && NODE_OPTIONS=--no-experimental-webstorage bunx vitest run src/components/settings/github-section.test.tsx -t GithubSection_RemoteConnection_NoThisMachineHint", "timeoutSec": 180 },
    { "name": "DesktopTitlebar_NoBackForward", "run": "cd web/packages/ui && NODE_OPTIONS=--no-experimental-webstorage bunx vitest run src/components/desktop-chrome.test.tsx -t DesktopTitlebar_NoBackForward", "timeoutSec": 180 },
    { "name": "cargo_desktop_client_proxy", "run": "cd desktop/daemon-client && cargo test --lib proxy", "timeoutSec": 300 },
    { "name": "tsc_b", "run": "cd web/packages/ui && bunx tsc -b", "timeoutSec": 300 }
  ],
  "mutations": [],
  "frames": [],
  "commands": [
    { "id": "C1", "run": "cd web/packages/ui && bunx tsc -b", "timeoutSec": 300 }
  ],
  "limits": { "budgetUsd": 0.5, "maxMinutes": 30 }
}
---
# Desktop connection host state and title bar (#1222 items C and E)