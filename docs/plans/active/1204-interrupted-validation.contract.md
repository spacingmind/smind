---
v: 1
milestone: "Close a validation interrupted by a daemon restart (#1204)"
base: origin/develop
planRef: "#1204"
acs:
  - id: AC1
    text: "An open validation whose validator task has no running run and no queued prompt (or is archived, or never got a validator task) is closed at startup with a daemon-owned blocked verdict, reason interrupted. It is never a pass."
    covers: { tests: [TestValidationSeat_StartupClosesOrphanedValidation, TestValidationSeat_ArchivedValidatorWithoutVerdictClosesBlocked], mutations: [M1] }
  - id: AC2
    text: "An open validation whose validator run is still running or has queued prompts at startup is stopped (run stopped, queued prompts cancelled) and closed blocked/interrupted at once, because its verdict token was lost in the restart. Never a pass."
    covers: { tests: [TestValidationSeat_StartupStopsLiveValidatorAndCloses], mutations: [M2] }
  - id: AC3
    text: "validation.request on a task whose previous validation was interrupted closes it first and then accepts the request once on the same head."
    covers: { tests: [TestValidationRequest_AfterInterruptedValidationAccepted], mutations: [M3] }
tests:
  - { name: TestValidationSeat_StartupClosesOrphanedValidation, run: "cd \"$(git rev-parse --show-toplevel)\" && go test ./internal/wsapi -run '^TestValidationSeat_StartupClosesOrphanedValidation$' -count=1", timeoutSec: 300 }
  - { name: TestValidationSeat_ArchivedValidatorWithoutVerdictClosesBlocked, run: "cd \"$(git rev-parse --show-toplevel)\" && go test ./internal/wsapi -run '^TestValidationSeat_ArchivedValidatorWithoutVerdictClosesBlocked$' -count=1", timeoutSec: 300 }
  - { name: TestValidationSeat_StartupStopsLiveValidatorAndCloses, run: "cd \"$(git rev-parse --show-toplevel)\" && go test ./internal/wsapi -run '^TestValidationSeat_StartupStopsLiveValidatorAndCloses$' -count=1", timeoutSec: 300 }
  - { name: TestValidationRequest_AfterInterruptedValidationAccepted, run: "cd \"$(git rev-parse --show-toplevel)\" && go test ./internal/wsapi -run '^TestValidationRequest_AfterInterruptedValidationAccepted$' -count=1", timeoutSec: 300 }
mutations:
  - { id: M1, file: internal/wsapi/validation_seat.go, change: "Start with `cd <your own absolute worktree path> &&`. In reconcileAll make the body return immediately, so no startup reconcile runs. Finish with `git checkout -- internal/wsapi/validation_seat.go`.", expectFail: [TestValidationSeat_StartupClosesOrphanedValidation] }
  - { id: M2, file: internal/wsapi/validation_seat.go, change: "Start with `cd <your own absolute worktree path> &&`. In settle delete the line `s.stopTask(vid)`, so a live validator run is left running. Finish with `git checkout -- internal/wsapi/validation_seat.go`.", expectFail: [TestValidationSeat_StartupStopsLiveValidatorAndCloses] }
  - { id: M3, file: internal/wsapi/validation_seat.go, change: "Start with `cd <your own absolute worktree path> &&`. In request delete the call to s.reconcile for the task, so an open interrupted validation still refuses the request. Finish with `git checkout -- internal/wsapi/validation_seat.go`.", expectFail: [TestValidationRequest_AfterInterruptedValidationAccepted] }
writeScope:
  paths:
    - internal/validation
    - internal/wsapi/validation_seat.go
    - internal/wsapi/validation_seat_test.go
    - internal/wsapi/server.go
    - internal/store
    - docs
limits:
  budgetUsd: 1
  maxMinutes: 60
---

#1204. No frames: no UI changes. Broad suites are covered by CI.
