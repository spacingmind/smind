---
v: 1
milestone: blocked-browser-journeys
base: origin/develop
planRef: '#1077'
acs:
  - id: J44
    text: Automations list, create form and history work against the fixture daemon in light/dark at 1280/390, with no automation fired.
    visual: true
    visualReason: Layout and control visibility must be inspected in both themes at desktop and narrow widths.
    covers:
      tests: [J44_automations]
      mutations: [automation-create]
      frames: [J44-list, J44-form, J44-history]
  - id: J55
    text: A real two-page PDF opens from task Files in the sandboxed viewer; pages/text render and zoom/page controls work at all four theme/viewport combinations with no browser/CSP errors.
    visual: true
    visualReason: Layout and control visibility must be inspected in both themes at desktop and narrow widths.
    covers:
      tests: [J55_pdf_preview]
      mutations: [pdf-viewer]
      frames: [J55-preview]
tests:
  - name: J44_automations
    run: cd web/e2e && env -u PW_CHROMIUM_PATH E2E_FULL=1 bunx playwright test specs/blocked-journeys.spec.ts -g J44 --workers=1
    timeoutSec: 240
  - name: J55_pdf_preview
    run: cd web/e2e && env -u PW_CHROMIUM_PATH E2E_FULL=1 bunx playwright test specs/blocked-journeys.spec.ts -g J55 --workers=1
    timeoutSec: 240
mutations:
  - id: automation-create
    file: web/packages/ui/src/components/automations/automations-page.tsx
    change: Temporarily prevent the New automation button from opening the create form (replace setEditing("new") with a no-op), rebuild UI and fixture binary, observe J44 fail, restore and rebuild.
    expectFail: [J44_automations]
  - id: pdf-viewer
    file: web/packages/ui/src/components/pdf-preview/pdf-viewer-frame.tsx
    change: Temporarily replace the iframe src with about:blank so the real PDF viewer never initializes; rebuild UI and binary, observe J55 fail on rendering, restore and rebuild.
    expectFail: [J55_pdf_preview]
frames:
  - id: J44-list
    surface: Automations page
    state: Settled rule list with no firing
    viewport: [1280, 800]
    theme: [light, dark]
    harness: E2E_FULL=1 JOURNEY_FRAMES_DIR under ~/.smind/dogfood, also capture 390x844
  - id: J44-form
    surface: New automation form
    state: Create form open, no submit/fire
    viewport: [390, 844]
    theme: [light, dark]
    harness: Same fixture suite, also capture 1280x800
  - id: J44-history
    surface: Automation history dialog
    state: History opened from fixture rule
    viewport: [390, 844]
    theme: [light, dark]
    harness: Same fixture suite, also capture 1280x800
  - id: J55-preview
    surface: Sandboxed PDF file preview
    state: Real PDF rendered with page controls and readable text
    viewport: [1280, 800]
    theme: [light, dark]
    harness: Same fixture suite, also capture 390x844
commands:
  - id: builds
    run: go build ./... && GOOS=windows go build ./... && go vet ./...
    timeoutSec: 300
  - id: lint
    run: task lint && cd web/e2e && bunx tsc --noEmit --strict --target ES2022 --module ESNext --moduleResolution Bundler --esModuleInterop --skipLibCheck specs/blocked-journeys.spec.ts fixtures/pdf.ts
    timeoutSec: 300
writeScope:
  paths: [web/e2e, web/packages/ui/src/components/automations, web/packages/ui/src/components/pdf-preview, web/packages/ui/vite.config.ts, web/packages/ui/vite.pdf-viewer.config.ts, web/packages/ui/scripts, docs/ui.md]
limits:
  maxMinutes: 60
  budgetUsd: 1.5
---
Size M (5): scope 1, PR 1, risk 1, decisions 0, verification 2.
Spec source #1077 and historical journey definitions (removed 2026-12-09, see git history) lines J44/J55 (read-only archive). Scope J44 list/create form/history and J55 real PDF rendering/zoom/page controls only. J56 desktop, A-04/A-07 decisions, other leftovers/S-01/S-02 are out of scope. Refs #1077, not Fixes. Start from origin/develop; do not stack on #1082/#1076.
Fixtures: existing Playwright app/daemon (isolated SMIND_HOME/HOME + UAT agent). No real prompt/provider, automation.fire, scheduler firing, live daemon or credentials. Seed rule with engine paused and disabled rule, never trigger it. Use local disposable task and valid multi-page PDF fixture, not mocked viewer messages or routes. Capture settled screenshots at 1280x800 and 390x844 light+dark; inspect personally. Fix only failures demonstrated by specs. Explain cause before production fix.
Validator: cd into YOUR OWN absolute scratch worktree before any read or command and verify pwd + HEAD. Never run against Lead/Peer binary or worktree. Install web dependencies, build UI including pdf-viewer artifact with bun run --filter @smind/ui build, then build YOUR OWN Go fixture binary with an absolute output path under ~/.smind/dogfood and export absolute SMIND_BIN. Mandatory acceptance uses the repo-pinned bundled Playwright Chromium with PW_CHROMIUM_PATH unset. A newer Chrome run is additional evidence only, never a substitute. Export TMPDIR=/Volumes/SN7100/Coding/.local/tmp GOMAXPROCS=4 GOFLAGS=-p=2. Any Go tests use a new temporary SMIND_HOME (#1164). One heavy command at a time, foreground timeouts. Preserve evidence under ~/.smind/dogfood; never /tmp. Kill only recorded PIDs you start. Do not merge.

Scope amendment after initial browser repro: J55 reports real opaque-origin CORS errors because the Astryx main-build plugin injects a cross-origin stylesheet link into copied public/pdf-viewer.html. Fix build integration without weakening sandbox/CSP; do not suppress browser errors. The e2e must assert actual readable page text, canvas zoom dimensions, and paging. No unrelated test casts or fixes; existing e2e-wide typecheck/lint baseline failures must be disclosed rather than hidden.

Validation setup refinement after independent Lead reproduction: full e2e typecheck fails on pre-existing reducedMotion type in astryx-done-feedback.spec.ts:84 and full no-sleep lint fails on pre-existing waitForTimeout in astryx-w2-menus.spec.ts:52. These files are unchanged from origin/develop; do not cast away errors or broaden this PR to fix them. The lint command above requires task lint and strict targeted TypeScript for both new files. Also inspect new spec/fixture for banned fixed sleeps. Report the global e2e baseline failures, do not claim those checks pass.
The redundant main Vite restore hook was rejected; ONLY the separate PDF build restores its own standalone HTML. Verify hosted output does not contain pdf-viewer.html, regular/desktop HTML equals public source, and sandbox/CSP remains unchanged.

Validation 183 failed J55 with data-phase corrupt in bundled Chromium 131. Lead reproduced this with identical viewer artifact hashes; newer Chrome 158 passed. Resolve the real browser compatibility defect (the modern pdf.js bundle relies on APIs absent in pinned Chromium); do not change browser pins, skip tests, add browser-error exceptions or weaken sandbox/CSP. Verify matched main/worker pdf.js compatibility builds at existing pinned package version. Both original stylesheet-injection regression proof and pinned-browser all4 journeys must pass after the fix.
