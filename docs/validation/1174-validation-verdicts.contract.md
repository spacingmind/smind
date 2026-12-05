---
v: 1
milestone: "validation-verdicts-1174"
base: "origin/develop"
planRef: "https://github.com/spacingmind/smind/issues/1174"
acs:
  - id: CARD
    text: "Validation card shows latest verdict and merge-ready state with reason; flags differing commit."
    covers:
      tests:
        - validation_card_pass_fail_blocked_stale_scope
    visual: true
    visualReason: "Validation card layout and colours."
  - id: HISTORY
    text: "Earlier validations available newest first."
    covers:
      tests:
        - validation_history
  - id: PRBADGE
    text: "PR panel shows validation badge."
    covers:
      tests:
        - pr_panel_validation_badge
  - id: RPC
    text: "validation.list RPC works for task view."
    covers:
      tests:
        - TestValidationReads_OpenOverRelayAndScopedForAgents
tests:
  - name: validation_card_pass_fail_blocked_stale_scope
    run: "cd web/packages/ui && bun run test src/components/validation/validation-card.test.tsx"
    timeoutSec: 120
  - name: validation_history
    run: "cd web/packages/ui && bun run test src/components/validation/validation-history.test.tsx"
    timeoutSec: 120
  - name: pr_panel_validation_badge
    run: "cd web/packages/ui && bun run test src/components/pr-panel/pr-panel-validation-badge.test.tsx"
    timeoutSec: 120
  - name: TestValidationReads_OpenOverRelayAndScopedForAgents
    run: "go test ./internal/wsapi/ -run 'TestValidationReads_OpenOverRelayAndScopedForAgents' -count=1"
    timeoutSec: 300
mutations: []
frames:
  - id: validation-card-task-1280
    surface: "web #/workspace/1/task/1"
    state: "validation-card"
    viewport: [1280, 900]
    theme: [light, dark]
    harness: "repo qaframes harness; scenarios docs/validation/1174-validation-verdicts.scenarios.json"
  - id: validation-card-task-390
    surface: "web #/workspace/1/task/1"
    state: "validation-card"
    viewport: [390, 900]
    theme: [light, dark]
    harness: "repo qaframes harness; scenarios docs/validation/1174-validation-verdicts.scenarios.json"
  - id: validation-card-pr-1280
    surface: "web #/workspace/1/task/1/pr"
    state: "validation-card"
    viewport: [1280, 900]
    theme: [light, dark]
    harness: "repo qaframes harness; scenarios docs/validation/1174-validation-verdicts.scenarios.json"
  - id: validation-card-pr-390
    surface: "web #/workspace/1/task/1/pr"
    state: "validation-card"
    viewport: [390, 900]
    theme: [light, dark]
    harness: "repo qaframes harness; scenarios docs/validation/1174-validation-verdicts.scenarios.json"



---