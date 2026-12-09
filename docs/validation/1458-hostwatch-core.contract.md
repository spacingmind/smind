---
v: 1
milestone: "hostwatch core: sampler, Source contract and config (#1458)"
base: origin/develop
planRef: "#1458"
acs:
  - id: AC1
    text: "New package internal/hostwatch exposes Sample (load1, load15, logicalCPU, per-disk throughput/tps where available, free space for worktrees/smind_home/gocache roots) and a Source interface with a fake-friendly Reader boundary that tests stub deterministically."
    covers: { tests: [TestHostSampler_LoadsFromFakeReader], mutations: [M1] }
  - id: AC2
    text: "Darwin implementation gathers loadavg via sysctl, logical CPU count, and per-volume/per-disk stats via pure-Go platform APIs; fixture parse tests cover Darwin sysctl and iostat output shapes; the non-Darwin (Linux) stub returns unknown fields and never an error."
    covers: { tests: [TestDarwinParse_LoadavgAndIOStat, TestStubSource_ReturnsUnknownNoError], commands: [C1] }
  - id: AC3
    text: "Config orchestration.hostWatch defines seconds (default 30, minimum 5) and thresholds (load1Multiplier 2, sustainedSamples 2, freeSpaceMinGB 10, freeSpaceMinPct 5, diskTpsMax 0), validated on load and reload with allowlist entries and living docs."
    covers: { tests: [TestHostWatchConfig_Validated], mutations: [M2], commands: [C2] }
tests:
  - { name: TestHostSampler_LoadsFromFakeReader, run: "go test ./internal/hostwatch -run '^TestHostSampler_LoadsFromFakeReader$' -count=1", timeoutSec: 120 }
  - { name: TestDarwinParse_LoadavgAndIOStat, run: "go test ./internal/hostwatch -run '^TestDarwinParse_LoadavgAndIOStat$' -count=1", timeoutSec: 120 }
  - { name: TestStubSource_ReturnsUnknownNoError, run: "go test ./internal/hostwatch -run '^TestStubSource_ReturnsUnknownNoError$' -count=1", timeoutSec: 120 }
  - { name: TestHostWatchConfig_Validated, run: "go test ./internal/config -run '^TestHostWatchConfig_Validated$' -count=1", timeoutSec: 120 }
mutations:
  - id: M1
    file: internal/hostwatch/sample.go
    change: "Drop load1 from Sample when ReadLoadAvg succeeds so fake-reader sampling fails to populate load1."
    find: "\tif la, ok, err := s.reader.ReadLoadAvg(ctx); err == nil && ok {\n\t\tl1 := la.Load1\n\t\tl15 := la.Load15\n\t\tout.Load1 = &l1\n\t\tout.Load15 = &l15\n\t\tanyKnown = true\n\t}"
    replace: "\tif la, ok, err := s.reader.ReadLoadAvg(ctx); err == nil && ok {\n\t\tl15 := la.Load15\n\t\tout.Load15 = &l15\n\t\tanyKnown = true\n\t}"
    expectFail: [TestHostSampler_LoadsFromFakeReader]
  - id: M2
    file: internal/config/config.go
    change: "Relax orchestration.hostWatch.seconds minimum from 5 to 1 so seconds < 5 is no longer rejected."
    find: "\tif n := cfg.Orchestration.HostWatch.Seconds; n < 5 {\n\t\treturn cfg, fmt.Errorf(\"config %s: orchestration.hostWatch.seconds must be >= 5, got %d\", path, n)\n\t}"
    replace: "\tif n := cfg.Orchestration.HostWatch.Seconds; n < 1 {\n\t\treturn cfg, fmt.Errorf(\"config %s: orchestration.hostWatch.seconds must be >= 5, got %d\", path, n)\n\t}"
    expectFail: [TestHostWatchConfig_Validated]
commands:
  - { id: C1, run: "go build ./internal/hostwatch ./internal/config", timeoutSec: 120 }
  - { id: C2, run: "git diff --stat origin/develop...HEAD", timeoutSec: 60 }
writeScope:
  paths:
    - internal/hostwatch
    - internal/config
    - docs
limits:
  budgetUsd: 1.5
  maxMinutes: 30
---

#1458 (Part of #1451). No frames: no UI change. Recorded Human decisions (2026-12-09 on #1451):
- Cadence: `orchestration.hostWatch.seconds`, default 30, minimum 5.
- Thresholds: `load1Multiplier: 2` (load1 > 2x logical CPUs), `sustainedSamples: 2`, `freeSpaceMinGB: 10`, `freeSpaceMinPct: 5`, `diskTpsMax: 0` (per-platform / opt-in); negative thresholds rejected on load and reload.
- Out of scope: persistence & `run.health` exposure (#1459), advisory injection (#1460), capacity nudge (#1422), `internal/wsapi`, public-docs site.
Broad suites are covered by CI.
