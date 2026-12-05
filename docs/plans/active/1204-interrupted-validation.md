# 1204: close a validation interrupted by a daemon restart

Issue: #1204. Size M. Contract: `1204-interrupted-validation.contract.md`.

## Problem
`validation.Watch` is the only writer of the daemon-owned blocked verdict when a validator ends without one,
and it lives in memory (started by `validationSeat.request`). After a daemon restart nothing re-attaches it, so
the validation stays `running` and `validation.request` is refused (one open validation per task).

## Design
- New daemon-only blocked reason `interrupted` (verdict schema unchanged; a validator may not submit it).
- `validationSeat.reconcile(taskID, startup)`: for each open validation (no verdict; one task, or all):
  - skip if a watch is already active for it in this process;
  - no validator task yet: close as `interrupted` (at startup, or when older than 1 minute so a request still
    starting is never closed);
  - validator task has a running run or a queued/held prompt: re-attach a `Watch` (wall clock and budget are
    supervised again); never closed. An archived validator with no running run is closed even when queued;
  - otherwise (no running run, nothing queued, or archived): `WriteBlocked(interrupted)`. Never a pass.
- Called once at daemon startup (after the seat is built) and at the start of `validation.request` for the task.
- The verdict token is not persisted, so a re-watched validator cannot submit a verdict: it ends as
  timeout, budget or crashed. This keeps token secrecy intact.
- Store: `ListOpenValidations(taskID)` (taskID 0 = all). No other store change.

## Acceptance criteria and tests
- AC1 orphan closed as blocked/interrupted, never pass: `TestValidationSeat_StartupClosesOrphanedValidation`,
  `TestValidationSeat_ArchivedValidatorWithoutVerdictClosesBlocked`.
- AC2 live validator re-watched, not closed: `TestValidationSeat_StartupRewatchesLiveValidator`.
- AC3 after closing, `validation.request` on the same head is accepted once:
  `TestValidationRequest_AfterInterruptedValidationAccepted`.

## Out of scope
Validator profile choice, the CI gate (#1193), parentnotify (#1182), any UI, new wsapi methods.

## Progress / Validation
Tests and the three mutations (M1-M3) were run by the Lead: each named test fails under its mutation and passes restored.
