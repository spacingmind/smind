---
v: 1
milestone: "config reload (#1235)"
base: origin/develop
planRef: "#1235"
acs:
  - id: AC1
    text: "config.reload applies orchestration.maxConcurrentRunsPerTree live without restart."
    covers: { tests: [TestConfigReload_TreeLimit_AppliesWithoutRestart] }
  - id: AC2
    text: "Restart-only keys are reported, not applied."
    covers: { tests: [TestConfigReload_RestartOnlyKey_ReportedNotApplied] }
  - id: AC3
    text: "Env-owned keys are reported overrideControlled."
    covers: { tests: [TestConfigReload_EnvOverride_ReportedOverrideControlled] }
  - id: AC4
    text: "A failing handler keeps the previous value and reports the error."
    covers: { tests: [TestConfigReload_HandlerError_RollsBack] }
  - id: AC5
    text: "config.reload is human-only."
    covers: { tests: [TestConfigReload_HumanOnly] }
  - id: AC6
    text: "Every allowlist key has a reload kind."
    covers: { tests: [TestConfigRegistry_EveryFieldHasReloadKind] }
tests:
  - { name: TestConfigReload_TreeLimit_AppliesWithoutRestart, run: "go test ./internal/wsapi -run '^TestConfigReload_TreeLimit_AppliesWithoutRestart$' -count=1", timeoutSec: 180 }
  - { name: TestConfigReload_RestartOnlyKey_ReportedNotApplied, run: "go test ./internal/wsapi -run '^TestConfigReload_RestartOnlyKey_ReportedNotApplied$' -count=1", timeoutSec: 180 }
  - { name: TestConfigReload_EnvOverride_ReportedOverrideControlled, run: "go test ./internal/wsapi -run '^TestConfigReload_EnvOverride_ReportedOverrideControlled$' -count=1", timeoutSec: 180 }
  - { name: TestConfigReload_HandlerError_RollsBack, run: "go test ./internal/wsapi -run '^TestConfigReload_HandlerError_RollsBack$' -count=1", timeoutSec: 180 }
  - { name: TestConfigReload_HumanOnly, run: "go test ./internal/wsapi -run '^TestConfigReload_HumanOnly$' -count=1", timeoutSec: 180 }
  - { name: TestConfigRegistry_EveryFieldHasReloadKind, run: "go test ./internal/config -run '^TestConfigRegistry_EveryFieldHasReloadKind$' -count=1", timeoutSec: 180 }
mutations:
  - { id: M1, file: internal/runs/tree_guard.go, change: "SetMaxConcurrentRunsPerTree no-op", expectFail: [TestConfigReload_TreeLimit_AppliesWithoutRestart] }
limits:
  budgetUsd: 1.0

---
