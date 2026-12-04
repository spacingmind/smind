---
v: 1
milestone: "#1161 reduced motion and high contrast appearance accessibility"
base: origin/develop
planRef: docs/ui.md
acs:
  - id: AC1
    text: "Reduced-motion preference is honoured by default and can be overridden (more or less motion) in settings."
    covers: { tests: [appearance_reduced_motion_default_from_os, appearance_reduced_motion_override], frames: [] }
  - id: AC2
    text: "A high-contrast variant is available for both light and dark."
    covers: { tests: [appearance_high_contrast_light_and_dark], frames: [] }
  - id: AC3
    text: "All non-essential animations and transitions respect the effective preference."
    covers: { tests: [appearance_animations_respect_preference], frames: [] }
  - id: AC4
    text: "The celebrate finished work feature and any confetti/motion effects obey it."
    covers: { tests: [appearance_celebrate_respects_preference], frames: [] }
tests:
  - { name: appearance_reduced_motion_default_from_os, run: "cd web/packages/ui && bunx vitest run src/components/settings/appearance-section.test.tsx -t appearance_reduced_motion_default_from_os", timeoutSec: 900 }
  - { name: appearance_reduced_motion_override, run: "cd web/packages/ui && bunx vitest run src/components/settings/appearance-section.test.tsx -t appearance_reduced_motion_override", timeoutSec: 900 }
  - { name: appearance_high_contrast_light_and_dark, run: "cd web/packages/ui && bunx vitest run src/components/settings/appearance-section.test.tsx -t appearance_high_contrast_light_and_dark", timeoutSec: 900 }
  - { name: appearance_animations_respect_preference, run: "cd web/packages/ui && bunx vitest run src/components/settings/appearance-section.test.tsx -t appearance_animations_respect_preference", timeoutSec: 900 }
  - { name: appearance_celebrate_respects_preference, run: "cd web/packages/ui && bunx vitest run src/hooks/use-finished-feedback.test.tsx -t appearance_celebrate_respects_preference", timeoutSec: 900 }
mutations:
  - { id: M1, file: web/packages/ui/src/hooks/use-finished-feedback.ts, change: "remove the effective reduced-motion check so celebrate can fire while motion is reduced", expectFail: [appearance_celebrate_respects_preference] }
  - { id: M2, file: web/packages/ui/src/lib/settings-preferences.ts, change: "resolve system motion preference to false even when OS prefers reduced motion", expectFail: [appearance_reduced_motion_default_from_os] }
frames: []
commands:
  - { id: C1, run: "cd web/packages/ui && bunx tsc -b --pretty false", timeoutSec: 900 }
limits: { budgetUsd: 3, maxMinutes: 50 }
---

# #1161 reduced motion and high contrast

Issue: https://github.com/spacingmind/smind/issues/1161. PR: https://github.com/spacingmind/smind/pull/1192. Frames captured by Lead under `~/.smind/dogfood/1161/`: light/dark high-contrast at 1280 and 390, and one reduced-motion control frame.
