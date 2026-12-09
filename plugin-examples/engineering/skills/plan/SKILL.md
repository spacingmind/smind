---
name: plan
description: Write the spec before the code for multi-session or non-trivial work — acceptance criteria and named test scenarios first, in the project's own tracker. Use when starting work that will span more than one session, when handing work to another agent, or when asked to "make a plan", "write a spec" or "track this work".
---

Spec-driven development: for anything beyond a trivial change, the spec —
acceptance criteria and concrete test scenarios — gets written down *before*
implementation starts, not inferred from the code afterward. This keeps an
implementing agent from writing a test that just confirms whatever it built,
and keeps a review grounded in what was asked for.

The spec lives where the project keeps specs: an issue in its tracker, a
ticket, or a spec file the project has designated. Use the project's own
form or template when it has one.

## Writing the spec

1. If the work needs an architecture choice the project's decision records
   do not already settle, stop: take it to the project's own decision
   process (a proposals discussion, an ADR) and wait for the owner. Do not
   decide architecture unilaterally.
2. Write the spec with these sections, in this order (Acceptance criteria
   and Test scenarios are the spec):
   - **Problem or use case**
   - **Proposed solution** (link the accepted proposal, if any)
   - **Acceptance criteria**: a checklist of concrete, checkable statements,
     not "handles errors well" but "returns 404 for a missing workspace id".
   - **Test scenarios**: the named cases (happy path, empty input, missing
     id, concurrent calls, cancellation, failure modes worth a regression
     test).
   - **Decisions for the owner**: each with your recommendation, or "None".
   - **Out of scope**
   - **Docs to update**: the living documents that describe the behaviour
     the change touches.
3. Commit the spec, or file it in the tracker, before any code is written,
   and link it from the branch or issue.

## While working

- Progress, findings and changed decisions go in the spec's thread (issue
  comments, the ticket), not in commits or code files. Tick the acceptance
  checklist as items are confirmed.
- Another agent's brief is grounded in the spec's acceptance criteria and
  test scenarios (link it), not a fresh ad-hoc restatement.
- The pull request says which issue it fixes and lists, per acceptance
  criterion, how it was confirmed: which test, which manual check.
- Update, in the same change, the living docs that describe the behaviour
  you changed. The docs say how the system works now; the spec says what
  this change had to achieve.

## Finishing

The merge of the change closes the spec's issue. Do not write a completion
log anywhere; the issue thread and the updated living docs are the record.
