---
v: 1
milestone: "#1077 UAT leftovers (A-14, A-15, B-11)"
base: origin/develop
planRef: "https://github.com/spacingmind/smind/issues/1077"
acs:
  - id: AC1
    text: "TabsContent (role=tabpanel) carries a visible focus ring (focus-visible ring) so the keyboard stop is no longer unstyled."
    covers: { tests: [tabs_content_shows_focus_ring], mutations: [M1] }
  - id: AC2
    text: "The sidebar 'New task' quick action with no selected task and several workspaces opens the command palette with its search prefilled to 'New task' instead of an empty (generic) palette."
    covers: { tests: [A-14 New task with nothing selected opens the palette filtered to New task], mutations: [M2] }
  - id: AC3
    text: "A bad path in the folder picker surfaces the daemon's message as a plain sentence (daemonSentence), not the raw 'method: ...' text."
    covers: { tests: ["an fs.listDir error while navigating shows inline and leaves the previous listing visible"], mutations: [M3] }
tests:
  - { name: tabs_content_shows_focus_ring, run: "cd web/packages/ui && bunx vitest run src/components/ui/tabs.test.tsx -t tabs_content_shows_focus_ring", timeoutSec: 300 }
  - { name: "an fs.listDir error while navigating shows inline and leaves the previous listing visible", run: "cd web/packages/ui && bunx vitest run src/components/folder-picker-dialog.test.tsx -t 'an fs.listDir error while navigating shows inline and leaves the previous listing visible'", timeoutSec: 300 }
  - { name: "A-14 New task with nothing selected opens the palette filtered to New task", run: "cd web && PW_CHROMIUM_PATH=/Applications/Google\\ Chrome.app/Contents/MacOS/Google\\ Chrome E2E_FULL=1 npx playwright test --config=e2e/playwright.config.ts e2e/specs/a14-new-task-no-selection.spec.ts", timeoutSec: 300 }
mutations:
  - { id: M1, file: web/packages/ui/src/components/ui/tabs.tsx, change: "Remove the focus-visible ring classes from TabsContent's className", expectFail: [tabs_content_shows_focus_ring] }
  - { id: M2, file: web/packages/ui/src/components/app-sidebar.tsx, change: "In newTaskFromQuickAction, call setPaletteOpen(true) without the 'New task' query", expectFail: ["A-14 New task with nothing selected opens the palette filtered to New task"] }
  - { id: M3, file: web/packages/ui/src/components/folder-picker-dialog.tsx, change: "In navigate's catch, setError(err.message) instead of daemonSentence(...)", expectFail: ["an fs.listDir error while navigating shows inline and leaves the previous listing visible"] }
frames: []
commands:
  - { id: C1, run: "cd web/packages/ui && bunx vitest run src/components/ui/tabs.test.tsx src/components/folder-picker-dialog.test.tsx", timeoutSec: 300 }
limits: { budgetUsd: 2, maxMinutes: 40 }
---
# UAT leftovers #1077 (AGENT scope)

Fixes A-14 (New task fallback), A-15 (bad-path error wording) and B-11 (chat tabpanel focus ring), plus J44/J55 verification evidence.