---
v: 1
milestone: "ADR-0064 queue: the opt-in done feedback (a self-drawing check)"
base: origin/wave/astryx
planRef: docs/plans/active/astryx-done-feedback.md
acs:
  - id: AC1
    text: "celebrateFinishedWork is false by default, persists, and is exposed by one hook."
    covers: { tests: [celebrate_defaults_off_and_persists], frames: [] }
  - id: AC2
    text: "Settings, Appearance has the Celebrate finished work switch, off by default."
    covers: { tests: [appearance_has_the_celebrate_switch_off_by_default], frames: [] }
  - id: AC3
    text: "DoneCheck draws over 500 ms with ease-out, ends drawn, and is hidden from assistive tech."
    covers: { tests: [done_check_draws_in_500ms_and_ends_drawn, done_check_is_hidden_from_assistive_tech], frames: [] }
  - id: AC4
    text: "Under reduced motion there is no animation and the effect does not run."
    covers: { tests: [done_check_is_static_under_reduced_motion, finished_feedback_is_silent_when_off_or_reduced_motion], frames: [] }
  - id: AC5
    text: "With the preference on, a task going to done (or its PR to merged) shows the check once; with it off, never."
    covers: { tests: [finished_feedback_fires_once_on_done_when_on, finished_feedback_is_silent_when_off_or_reduced_motion], frames: [] }
tests:
  - { name: celebrate_defaults_off_and_persists, run: "cd web/packages/ui && bunx vitest run src/hooks/use-celebrate-finished-work.test.ts -t celebrate_defaults_off_and_persists", timeoutSec: 900 }
  - { name: appearance_has_the_celebrate_switch_off_by_default, run: "cd web/packages/ui && bunx vitest run src/components/settings/appearance-section.test.tsx -t appearance_has_the_celebrate_switch_off_by_default", timeoutSec: 900 }
  - { name: done_check_draws_in_500ms_and_ends_drawn, run: "cd web/packages/ui && bunx vitest run src/components/ui/done-check.test.tsx -t done_check_draws_in_500ms_and_ends_drawn", timeoutSec: 900 }
  - { name: done_check_is_hidden_from_assistive_tech, run: "cd web/packages/ui && bunx vitest run src/components/ui/done-check.test.tsx -t done_check_is_hidden_from_assistive_tech", timeoutSec: 900 }
  - { name: done_check_is_static_under_reduced_motion, run: "cd web/packages/ui && bunx vitest run src/components/ui/done-check.test.tsx -t done_check_is_static_under_reduced_motion", timeoutSec: 900 }
  - { name: finished_feedback_fires_once_on_done_when_on, run: "cd web/packages/ui && bunx vitest run src/hooks/use-finished-feedback.test.tsx -t finished_feedback_fires_once_on_done_when_on", timeoutSec: 900 }
  - { name: finished_feedback_is_silent_when_off_or_reduced_motion, run: "cd web/packages/ui && bunx vitest run src/hooks/use-finished-feedback.test.tsx -t finished_feedback_is_silent_when_off_or_reduced_motion", timeoutSec: 900 }
mutations:
  - { id: M1, file: web/packages/ui/src/hooks/use-celebrate-finished-work.ts, change: "the default becomes true", expectFail: [celebrate_defaults_off_and_persists] }
  - { id: M2, file: web/packages/ui/src/index.css, change: "the reduced-motion block that disables the done-check animation is removed", expectFail: [done_check_is_static_under_reduced_motion] }
  - { id: M3, file: web/packages/ui/src/hooks/use-finished-feedback.ts, change: "the preference check is removed (fires even when off)", expectFail: [finished_feedback_is_silent_when_off_or_reduced_motion] }
frames: []
commands:
  - { id: C1, run: "cd web/packages/ui && bunx tsc -b", timeoutSec: 900 }
  - { id: C2, run: "cd web/packages/ui && bun run test", timeoutSec: 1800 }
  - { id: C3, run: "go test ./internal/hygiene/ -count=1", timeoutSec: 900 }
  - { id: C4, run: "cd web/packages/ui && bun run build:demo && rm -rf dist-demo", timeoutSec: 900 }
limits: { budgetUsd: 3, maxMinutes: 50 }
---

# Done feedback validation contract

Spec: `docs/plans/active/astryx-done-feedback.md`. The e2e spec and the frames (0, 25, 50, 75, 100 percent, light and dark, plus reduced motion) are run and read by the Lead; the validator checks tests, mutations and commands.
