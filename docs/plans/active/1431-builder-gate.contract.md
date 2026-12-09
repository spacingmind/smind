---
v: 1
milestone: "Builder gate: run the workspace verify command on the candidate SHA before a delivered handoff is accepted (#1431)"
base: origin/develop
planRef: "#1431"
acs:
  - id: AC1
    text: "A delivered handoff on a SHA whose gate fails is refused with the failing output tail, and nothing is stored."
    covers: { tests: [TestBuilderGate_FailRefusesHandoff], mutations: [M1] }
  - id: AC2
    text: "A passing gate attaches its result to the handoff (verification.verified, result gate summary) and the validator prompt receives it as evidence."
    covers: { tests: [TestBuilderGate_PassAttachesResult] }
  - id: AC3
    text: "INCONCLUSIVE (exit 2 or timeout) never counts as a pass: it is stored as unknown, never verified, and the result says validatorRequired."
    covers: { tests: [TestBuilderGate_InconclusiveIsNotPass, TestBuilderGate_Timeout], mutations: [M2] }
  - id: AC4
    text: "A second submit on the same SHA reuses the stored result without running the gate again."
    covers: { tests: [TestBuilderGate_SameShaCached], mutations: [M3] }
  - id: AC5
    text: "A workspace with no gate configured behaves as today."
    covers: { tests: [TestBuilderGate_Unconfigured_NoChange] }
  - id: AC6
    text: "The gate runs in the task worktree at exactly the candidate SHA with a scrubbed environment (no SMIND_*, token or ssh-agent variables) and an isolated HOME (a gate-owned temp dir, never the user home); Go caches are pinned explicitly."
    covers: { tests: [TestBuilderGate_RefusesWrongHead, TestBuilderGate_RunsWithIsolatedHome], commands: [gateenv], mutations: [M4] }
tests:
  - { name: TestBuilderGate_FailRefusesHandoff, run: "go test ./internal/wsapi -run '^TestBuilderGate_FailRefusesHandoff$' -count=1", timeoutSec: 600 }
  - { name: TestBuilderGate_PassAttachesResult, run: "go test ./internal/wsapi -run '^TestBuilderGate_PassAttachesResult$' -count=1", timeoutSec: 600 }
  - { name: TestBuilderGate_InconclusiveIsNotPass, run: "go test ./internal/wsapi -run '^TestBuilderGate_InconclusiveIsNotPass$' -count=1", timeoutSec: 600 }
  - { name: TestBuilderGate_SameShaCached, run: "go test ./internal/wsapi -run '^TestBuilderGate_SameShaCached$' -count=1", timeoutSec: 600 }
  - { name: TestBuilderGate_Unconfigured_NoChange, run: "go test ./internal/wsapi -run '^TestBuilderGate_Unconfigured_NoChange$' -count=1", timeoutSec: 600 }
  - { name: TestBuilderGate_Timeout, run: "go test ./internal/wsapi -run '^TestBuilderGate_Timeout$' -count=1", timeoutSec: 600 }
  - { name: TestBuilderGate_RefusesWrongHead, run: "go test ./internal/wsapi -run '^TestBuilderGate_RefusesWrongHead$' -count=1", timeoutSec: 600 }
  - { name: TestBuilderGate_RunsWithIsolatedHome, run: "go test ./internal/wsapi -run '^TestBuilderGate_RunsWithIsolatedHome$' -count=1", timeoutSec: 300 }
  - { name: TestBuilderGate_GateEnvScrubbed, run: "go test ./internal/wsapi -run '^TestBuilderGate_GateEnvScrubbed$' -count=1", timeoutSec: 300 }
mutations:
  - { id: M1, file: "internal/wsapi/builder_gate.go", find: "if g.State != store.GateFail {", replace: "if true {", expectFail: [TestBuilderGate_FailRefusesHandoff] }
  - { id: M2, file: "internal/wsapi/builder_gate.go", find: "case r.ExitCode == 2:", replace: "case r.ExitCode == 2 && false:", expectFail: [TestBuilderGate_InconclusiveIsNotPass] }
  - { id: M3, file: "internal/wsapi/builder_gate.go", find: "} else if found && cached.Command == cfg.Command {", replace: "} else if false && found && cached.Command == cfg.Command {", expectFail: [TestBuilderGate_SameShaCached] }
  - { id: M4, file: "internal/wsapi/builder_gate.go", find: "u == \"HOME\", u == \"SSH_AUTH_SOCK\"", replace: "u == \"SSH_AUTH_SOCK\"", expectFail: [TestBuilderGate_GateEnvScrubbed] }
commands:
  - { id: gateenv, run: "go test ./internal/wsapi -run '^TestBuilderGate_GateEnvScrubbed$' -count=1" }
writeScope:
  paths:
    - internal/wsapi
    - internal/store
    - internal/crash/policy_table_test.go
    - docs/orchestration.md
    - docs/plans/active
    - .smind/gate.json
limits:
  budgetUsd: 1
  maxMinutes: 60
---

#1431. No frames: no UI changes. Broad suites are covered by CI.
