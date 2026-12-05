# 1204: close a validation interrupted by a daemon restart

Issue: #1204. Size M. Contract: `1204-interrupted-validation.contract.md`.

## Problem
`validation.Watch` is the only writer of the daemon-owned blocked verdict when a validator ends without one,
and it lives in memory (started by `validationSeat.request`). After a daemon restart nothing re-attaches it, so
the validation stays `running` and `validation.request` is refused (one open validation per task).

## Design
- New daemon-only blocked reason `interrupted` (verdict schema unchanged; a validator may not submit it).
- `validationSeat.reconcile(taskID, startup)`: for each open validation (no verdict; one task, or all):
  - skip if this process already owns it (an in-process `active` set; a request still starting is never closed);
  - no validator task yet: close as `interrupted` (at startup, or when older than 1 minute);
  - otherwise: cancel the validator chat's queued prompts, stop its running run, then close as `interrupted`.
    A validator that survived the restart can never submit: the verdict token lives only in memory and is never
    persisted, and re-issuing one to a run that already started is not safe. So there is no re-watch branch:
    a re-watched validator would only burn MaxMinutes/BudgetUSD and end as a misleading timeout or budget.
    The summary says it was stopped because its token was lost. Never a pass.
- Called once at daemon startup (after the seat is built) and at the start of `validation.request` for the task.
- Store: `ListOpenValidations(taskID)` (taskID 0 = all). No other store change.

## Acceptance criteria and tests
- AC1 orphan closed as blocked/interrupted, never pass: `TestValidationSeat_StartupClosesOrphanedValidation`,
  `TestValidationSeat_ArchivedValidatorWithoutVerdictClosesBlocked`.
- AC2 live validator stopped, queue cancelled, closed interrupted: `TestValidationSeat_StartupStopsLiveValidatorAndCloses`.
- AC3 after closing, `validation.request` on the same head is accepted once:
  `TestValidationRequest_AfterInterruptedValidationAccepted`.

## Out of scope
Validator profile choice, the CI gate (#1193), parentnotify (#1182), any UI, new wsapi methods.

## Progress / Validation
Tests and the three mutations (M1-M3) were run by the Lead: each named test fails under its mutation and passes restored. Supervisor review changed the live-validator branch from re-watch to stop-and-close.
