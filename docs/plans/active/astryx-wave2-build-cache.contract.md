---
v: 1
milestone: "ADR-0064 queue: a disk cache for the Astryx StyleX transform (warm build time)"
base: origin/wave/astryx
planRef: docs/plans/active/astryx-wave2.md
acs:
  - id: AC1
    text: "A cached build equals a cold build byte for byte (CSS and JS)."
    covers: { tests: [stylex_cache_hit_equals_a_cold_build_byte_for_byte], frames: [] }
  - id: AC2
    text: "The cache key changes with an Astryx or StyleX version, the plugin options and the file content."
    covers: { tests: [stylex_cache_key_changes_with_versions_options_and_content], frames: [] }
  - id: AC3
    text: "A corrupt or missing cache entry falls back to the normal transform."
    covers: { tests: [stylex_cache_falls_back_when_corrupt], frames: [] }
  - id: AC4
    text: "Existing builds and suites are unaffected."
    covers: { tests: [], frames: [], commands: [C1, C2, C3, C4] }
tests:
  - { name: stylex_cache_hit_equals_a_cold_build_byte_for_byte, run: "cd web/packages/ui && node --test --test-name-pattern stylex_cache_hit_equals scripts/stylex-cache.test.mjs", timeoutSec: 1200 }
  - { name: stylex_cache_key_changes_with_versions_options_and_content, run: "cd web/packages/ui && node --test --test-name-pattern stylex_cache_key_changes scripts/stylex-cache.test.mjs", timeoutSec: 600 }
  - { name: stylex_cache_falls_back_when_corrupt, run: "cd web/packages/ui && node --test --test-name-pattern stylex_cache_falls_back scripts/stylex-cache.test.mjs", timeoutSec: 1200 }
mutations:
  - { id: M1, file: web/packages/ui/scripts/stylex-cache.mjs, change: "the cache key ignores the file content", expectFail: [stylex_cache_key_changes_with_versions_options_and_content] }
  - { id: M2, file: web/packages/ui/scripts/stylex-cache.mjs, change: "a cache hit does not restore the module's StyleX rules into the shared store", expectFail: [stylex_cache_hit_equals_a_cold_build_byte_for_byte] }
frames: []
commands:
  - { id: C1, run: "cd web/packages/ui && bunx tsc -b", timeoutSec: 900 }
  - { id: C2, run: "cd web/packages/ui && bun run test", timeoutSec: 1800 }
  - { id: C3, run: "cd web/packages/ui && node --test scripts/*.test.mjs", timeoutSec: 1800 }
  - { id: C4, run: "cd web/packages/ui && bun run build:demo && rm -rf dist-demo", timeoutSec: 900 }
limits: { budgetUsd: 3, maxMinutes: 50 }
---

# StyleX transform cache validation contract

Spec: `docs/plans/active/astryx-wave2.md` (build-time cache). The Lead reports the warm build time before and after.
