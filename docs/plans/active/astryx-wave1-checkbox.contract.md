---
v: 1
milestone: "ADR-0064 Wave 1.2: Checkbox on Astryx behind the same props"
base: origin/wave/astryx
planRef: docs/plans/active/astryx-wave1.md
acs:
  - id: AC1
    text: "Toggling, data-state and aria-checked (mixed for indeterminate) hold on the queried element."
    covers: { tests: [checkbox_toggles_and_keeps_data_state_and_aria_checked, checkbox_indeterminate_reports_mixed, checkbox_indeterminate_draws_a_dash_on_the_primary_fill], frames: [] }
  - id: AC2
    text: "Disabled blocks the toggle and shows the hint as the title."
    covers: { tests: [checkbox_disabled_blocks_and_shows_the_hint_as_title], frames: [] }
  - id: AC3
    text: "No live region survives inside the checkbox; its label text renders once."
    covers: { tests: [checkbox_leaves_no_live_region_that_defeats_aria_hidden, checkbox_label_text_is_rendered_once], frames: [] }
  - id: AC4
    text: "No call site changed and the whole suite still passes."
    covers: { tests: [no_call_site_changed_for_the_four_wrappers], frames: [], commands: [C1, C2, C3] }
tests:
  - { name: checkbox_toggles_and_keeps_data_state_and_aria_checked, run: "cd web/packages/ui && bunx vitest run src/components/ui/checkbox.test.tsx -t checkbox_toggles_and_keeps_data_state_and_aria_checked", timeoutSec: 900 }
  - { name: checkbox_indeterminate_reports_mixed, run: "cd web/packages/ui && bunx vitest run src/components/ui/checkbox.test.tsx -t checkbox_indeterminate_reports_mixed", timeoutSec: 900 }
  - { name: checkbox_indeterminate_draws_a_dash_on_the_primary_fill, run: "cd web/packages/ui && bunx vitest run src/components/ui/checkbox.test.tsx -t checkbox_indeterminate_draws_a_dash_on_the_primary_fill", timeoutSec: 900 }
  - { name: checkbox_disabled_blocks_and_shows_the_hint_as_title, run: "cd web/packages/ui && bunx vitest run src/components/ui/checkbox.test.tsx -t checkbox_disabled_blocks_and_shows_the_hint_as_title", timeoutSec: 900 }
  - { name: checkbox_leaves_no_live_region_that_defeats_aria_hidden, run: "cd web/packages/ui && bunx vitest run src/components/ui/checkbox.test.tsx -t checkbox_leaves_no_live_region_that_defeats_aria_hidden", timeoutSec: 900 }
  - { name: checkbox_label_text_is_rendered_once, run: "cd web/packages/ui && bunx vitest run src/components/ui/checkbox.test.tsx -t checkbox_label_text_is_rendered_once", timeoutSec: 900 }
  - { name: no_call_site_changed_for_the_four_wrappers, run: "cd web/packages/ui && bunx vitest run src/lib/astryx-wave0-scope.test.ts -t no_call_site_changed_for_the_four_wrappers", timeoutSec: 900 }
mutations:
  - { id: M1, file: web/packages/ui/src/components/ui/checkbox.tsx, change: "the live-region cleanup in the layout effect is removed", expectFail: [checkbox_leaves_no_live_region_that_defeats_aria_hidden] }
  - { id: M2, file: web/packages/ui/src/components/ui/checkbox.tsx, change: "data-state is no longer set on the wrapper span and the input", expectFail: [checkbox_toggles_and_keeps_data_state_and_aria_checked] }
  - { id: M3, file: web/packages/ui/src/components/ui/checkbox.tsx, change: "the indeterminate state draws Icons.check instead of Icons.dash", expectFail: [checkbox_indeterminate_draws_a_dash_on_the_primary_fill] }
frames: []
commands:
  - { id: C1, run: "cd web/packages/ui && bunx tsc -b", timeoutSec: 900 }
  - { id: C2, run: "cd web/packages/ui && bun run test", timeoutSec: 1800 }
  - { id: C3, run: "go test ./internal/hygiene/ -count=1", timeoutSec: 900 }
limits: { budgetUsd: 3, maxMinutes: 50 }
---

# Checkbox validation contract

Spec: `docs/plans/active/astryx-wave1.md` (W1-2). Frames (light and dark: checked, unchecked, disabled+checked, keyboard focus) are captured by the Lead in `/tmp/astryx-wave1/w12`; the validator checks tests, mutations and commands. The branch also carries the layer-order commits of PR #1009 until it merges.
