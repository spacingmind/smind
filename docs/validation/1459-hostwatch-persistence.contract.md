---
v: 1
milestone: "1459 hostwatch persistence and run.health host block"
base: origin/develop
planRef: "#1459"
acs:
  - id: AC1
    text: "A hostwatch Source sample is persisted to host_samples (known samples only; an unknown sample stores nothing) and run.health reads it back as the host block; the daemon loop samples on orchestration.hostWatch.seconds."
    covers:
      tests: [TestHostWatch_SourceFlowsToRunHealth]
      mutations: [M2, M3]
  - id: AC2
    text: "Retention is bounded: native resolution inside 24h, one sample per bucket beyond, and never more than the fixed row cap."
    covers:
      tests: [TestHostSamples_BoundedRetention, TestHostWatch_PersistPrunesToCap]
      mutations: [M1]
  - id: AC3
    text: "run.health always carries a host block; with no sample it is state unknown (never an error) and the wire shape is pinned. The methods golden is unchanged: run.health is not a new method."
    covers:
      tests: [TestRunHealthRPC_IncludesUnknownHostBlock, TestRunHealth_JSONShapeStable]
      mutations: [M3]
  - id: AC4
    text: "smind run health prints the host block: 'host: unknown', or load/cpus/free space."
    covers:
      tests: [TestRenderRunHealth_HostBlock]
tests:
  - name: TestHostSamples_BoundedRetention
    run: "cd /Volumes/SN7100/Coding/.local/worktrees/smind/4/1459-hostwatch-persistence-and-run-dng1bndckr2o && go test ./internal/store -run '^TestHostSamples_BoundedRetention$' -count=1"
    timeoutSec: 600
  - name: TestRunHealthRPC_IncludesUnknownHostBlock
    run: "cd /Volumes/SN7100/Coding/.local/worktrees/smind/4/1459-hostwatch-persistence-and-run-dng1bndckr2o && go test ./internal/wsapi -run '^TestRunHealthRPC_IncludesUnknownHostBlock$' -count=1"
    timeoutSec: 600
  - name: TestHostWatch_SourceFlowsToRunHealth
    run: "cd /Volumes/SN7100/Coding/.local/worktrees/smind/4/1459-hostwatch-persistence-and-run-dng1bndckr2o && go test ./internal/wsapi -run '^TestHostWatch_SourceFlowsToRunHealth$' -count=1"
    timeoutSec: 600
  - name: TestHostWatch_PersistPrunesToCap
    run: "cd /Volumes/SN7100/Coding/.local/worktrees/smind/4/1459-hostwatch-persistence-and-run-dng1bndckr2o && go test ./internal/wsapi -run '^TestHostWatch_PersistPrunesToCap$' -count=1"
    timeoutSec: 600
  - name: TestRunHealth_JSONShapeStable
    run: "cd /Volumes/SN7100/Coding/.local/worktrees/smind/4/1459-hostwatch-persistence-and-run-dng1bndckr2o && go test ./internal/runhealth -run '^TestRunHealth_JSONShapeStable$' -count=1"
    timeoutSec: 300
  - name: TestRenderRunHealth_HostBlock
    run: "cd /Volumes/SN7100/Coding/.local/worktrees/smind/4/1459-hostwatch-persistence-and-run-dng1bndckr2o && go test ./cmd/smind -run '^TestRenderRunHealth_HostBlock$' -count=1"
    timeoutSec: 600
mutations:
  - id: M1
    file: internal/store/host_samples.go
    change: "delete the second DELETE (the maxRows cap) in PruneHostSamples so rows are never evicted past the cap"
    expectFail: [TestHostSamples_BoundedRetention]
  - id: M2
    file: internal/wsapi/hostwatch_persist.go
    change: "drop the Status != StatusOK guard in hostRowFromSample so unknown samples are persisted as zero rows"
    expectFail: [TestHostWatch_SourceFlowsToRunHealth]
  - id: M3
    file: internal/wsapi/run_health.go
    change: "make hostBlock return state unknown unconditionally"
    expectFail: [TestRunHealthRPC_IncludesUnknownHostBlock, TestHostWatch_SourceFlowsToRunHealth]
commands:
  - id: C1
    run: "cd /Volumes/SN7100/Coding/.local/worktrees/smind/4/1459-hostwatch-persistence-and-run-dng1bndckr2o && go vet ./internal/store ./internal/wsapi ./cmd/smind"
    timeoutSec: 600
writeScope:
  paths: []
limits: { budgetUsd: 2, maxMinutes: 60 }
---

Validation contract for #1459 (phase 2, supersedes #1463). internal/hostwatch (#1458) is consumed
read-only through one adapter, `internal/wsapi/hostwatch_persist.go`.

Out of scope here: the sampler itself, advisories (#1460). The methods golden only lists method names
and `run.health` already existed, so it has no diff; AC3's shape is pinned by the tests above instead.
