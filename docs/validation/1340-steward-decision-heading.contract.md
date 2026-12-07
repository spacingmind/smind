---
v: 1
milestone: "steward-decision-card-heading-1340"
base: "origin/develop"
planRef: "https://github.com/spacingmind/smind/issues/1340"
acs:
  - id: HEADING
    text: "A lone Steward decision card ('Allowed: go test ./... / Override') is grouped under a 'Recent Steward decisions' heading, the empty state keeps one non-duplicated label, and a component test covers the single-card case."
    covers:
      tests: [workspace_mode_lone_steward_decision_heading]
      mutations: [M_HEADING]
  - id: DIFF-REVIEW
    text: "Whole-diff review: every changed file (listed in the contract body) is covered by an AC above; only the Workspace mode settings section and its frames harness changed; nothing widens permissions or lets an agent approve itself."
    covers:
      commands: [C1, C2]
tests:
  - name: workspace_mode_lone_steward_decision_heading
    run: "cd web/packages/ui && bun run test src/components/settings/workspace-mode-settings.test.tsx -t 'groups a lone Steward decision under a section heading'"
    timeoutSec: 300
mutations:
  - id: M_HEADING
    file: web/packages/ui/src/components/settings/workspace-mode-section.tsx
    find: '<SettingsGroup title="Recent Steward decisions" testId="workspace-mode-decisions">'
    replace: '<SettingsGroup testId="workspace-mode-decisions">'
    expectFail: [workspace_mode_lone_steward_decision_heading]
commands:
  - id: C1
    run: "git diff --name-only origin/develop...HEAD"
    timeoutSec: 60
  - id: C2
    run: "cd web/packages/ui && bun run typecheck"
    timeoutSec: 600
writeScope:
  paths: []
limits: { budgetUsd: 3, maxMinutes: 60 }
---

Whole-diff validation contract for #1340 (a lone Steward decision card has no section heading), a non-blocking follow-up from #1334 (Part of #1225).

UI proof: web/packages/ui/src/components/settings/workspace-mode-settings.test.tsx (the named single-card test) runs in CI. Frames: Settings > Workspace mode in light and dark at 1280 and 390 were captured by the Lead from the committed fixture harness (web/packages/ui/workspace-mode-frames.html + src/test/workspace-mode-frames.tsx, captured with web/e2e/workspace-mode-frames.mjs into a scratch directory): all four show the heading above the lone card and dark renders dark.

Changed files (diff review): docs/validation/1340-steward-decision-heading.contract.md, web/e2e/workspace-mode-frames.mjs, web/packages/ui/src/components/settings/workspace-mode-section.tsx, web/packages/ui/src/components/settings/workspace-mode-settings.test.tsx, web/packages/ui/src/test/workspace-mode-frames.tsx, web/packages/ui/workspace-mode-frames.html.
