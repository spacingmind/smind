---
v: 1
milestone: "config reload follow-ups (#1247)"
base: origin/develop
planRef: "#1247"
acs:
  - id: AC1
    text: "A restart-only change stays in restartRequired on every reload until the daemon restarts."
    covers: { tests: [TestConfigReload_RestartOnlyKey_StaysPendingAcrossReloads] }
  - id: AC2
    text: "Concurrent config.reload calls do not race."
    covers: { tests: [TestConfigReload_Concurrent_NoRace] }
  - id: AC3
    text: "An empty previous value is compared as empty, not replaced by the default."
    covers: { tests: [TestConfigReload_EmptyPreviousValue_ComparedAsEmpty] }
tests:
  - { name: TestConfigReload_RestartOnlyKey_StaysPendingAcrossReloads, run: "go test -race ./internal/wsapi -run '^TestConfigReload_RestartOnlyKey_StaysPendingAcrossReloads$' -count=1", timeoutSec: 180 }
  - { name: TestConfigReload_Concurrent_NoRace, run: "go test -race ./internal/wsapi -run '^TestConfigReload_Concurrent_NoRace$' -count=1", timeoutSec: 180 }
  - { name: TestConfigReload_EmptyPreviousValue_ComparedAsEmpty, run: "go test -race ./internal/wsapi -run '^TestConfigReload_EmptyPreviousValue_ComparedAsEmpty$' -count=1", timeoutSec: 180 }
mutations:
  - { id: M1, file: internal/wsapi/config_reload_handler.go, change: "advance the restart-only baseline on reload", expectFail: [TestConfigReload_RestartOnlyKey_StaysPendingAcrossReloads] }
  - { id: M2, file: internal/wsapi/config_reload_handler.go, change: "remove the mutex", expectFail: [TestConfigReload_Concurrent_NoRace] }
  - { id: M3, file: internal/wsapi/config_reload_handler.go, change: "restore the default substitution", expectFail: [TestConfigReload_EmptyPreviousValue_ComparedAsEmpty] }
limits:
  budgetUsd: 1.0
---

Run every command in the foreground; never end your turn on a background job.
