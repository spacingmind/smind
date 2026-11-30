---
v: 1
milestone: "ADR-0064 follow-up: replace remaining native <select> elements with Astryx Select"
base: origin/wave/astryx
planRef: docs/plans/active/astryx-final-wave.md
acs:
  - id: AC1
    text: "All 4 Settings > Profiles seat-contract/rate-limit selects (Orchestration tools, Child policy, On rate limit, Fallback profile) use the shared Select wrapper with identical values, labels, disabled states, and keyboard/a11y behavior."
    covers: { tests: [profile_contract_selects_use_shared_wrapper], frames: [] }
  - id: AC2
    text: "All remaining native selects in web/packages/ui/src (AutomationForm workspace/profile/mode, AutomationHistory audit filter, PluginView select field) use the shared Select wrapper with identical values, labels, and keyboard/a11y behavior."
    covers: { tests: [automation_form_selects_use_shared_wrapper, automation_audit_filter_select_uses_shared_wrapper, plugin_view_select_uses_shared_wrapper], frames: [] }
  - id: AC3
    text: "No native <select> remains in web/packages/ui/src outside src/components/ui/select.tsx (enforced by drift test), and hosted bundle does not grow vs base."
    covers: { tests: [forbids_native_select_outside_select_wrapper], commands: [C2], frames: [] }
  - id: AC4
    text: "Full repository tests, desktop build, and lint pass."
    covers: { commands: [C1, C3, C4], tests: [], frames: [] }
tests:
  - { name: profile_contract_selects_use_shared_wrapper, run: "cd web/packages/ui && bunx vitest run src/components/settings/profiles-section.test.tsx -t profile_contract_selects_use_shared_wrapper", timeoutSec: 900 }
  - { name: automation_form_selects_use_shared_wrapper, run: "cd web/packages/ui && bunx vitest run src/components/automations/automations-page.test.tsx -t automation_form_selects_use_shared_wrapper", timeoutSec: 900 }
  - { name: automation_audit_filter_select_uses_shared_wrapper, run: "cd web/packages/ui && bunx vitest run src/components/automations/automations-page.test.tsx -t automation_audit_filter_select_uses_shared_wrapper", timeoutSec: 900 }
  - { name: plugin_view_select_uses_shared_wrapper, run: "cd web/packages/ui && bunx vitest run src/test/plugin-view.test.tsx -t plugin_view_select_uses_shared_wrapper", timeoutSec: 900 }
  - { name: forbids_native_select_outside_select_wrapper, run: "cd web/packages/ui && bunx vitest run src/lib/astryx-drift.test.ts -t forbids_native_select_outside_select_wrapper", timeoutSec: 900 }
mutations:
  - { id: M1, file: web/packages/ui/src/components/settings/profile-contract-fields.tsx, change: "remove disabled={toolsOff} from the Leaf and Profiles SelectItem elements", expectFail: [profile_contract_selects_use_shared_wrapper] }
  - { id: M2, file: web/packages/ui/src/components/settings/automation-history.tsx, change: "replace v === ALL_DECISIONS ? '' : v with v directly in setDecision", expectFail: [automation_audit_filter_select_uses_shared_wrapper] }
frames: []
commands:
  - { id: C1, run: "GOMAXPROCS=2 TMPDIR=/tmp VITEST_MAX_WORKERS=4 GOFLAGS=-parallel=2 task test", timeoutSec: 3600 }
  - { id: C2, run: "cd web/packages/ui && bun run build:hosted", timeoutSec: 900 }
  - { id: C3, run: "cd web/packages/ui && bun run build:desktop", timeoutSec: 900 }
  - { id: C4, run: "GOMAXPROCS=2 TMPDIR=/tmp task lint", timeoutSec: 1800 }
limits: { budgetUsd: 4, maxMinutes: 60 }
---

# Native `<select>` retirement validation contract

Settled light/dark frames at 1280 and 390 are captured under `~/.smind/dogfood/astryx-wave3/native-select/` as supporting evidence.
