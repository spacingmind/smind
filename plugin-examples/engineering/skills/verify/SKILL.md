---
name: verify
description: Run the project's own build, test and lint commands and report a tri-state result — PASS, FAIL or INCONCLUSIVE — before considering any bounded change done. Use whenever asked to "verify", "check the build", or "make sure it still works".
---

Find the project's own commands first: its README, CONTRIBUTING, task runner
or package scripts. Run, in order, whatever the project treats as its
build, its test suite and its lint/typecheck, and record each step's actual
result. Classify each step:

- **PASS**: the command exited 0 and produced a signal. Only an overall PASS
  means the change is verified.
- **FAIL**: something ran and failed — a failing test, a compile or type
  error, a vet or lint finding, a panic, a test binary that hit its own
  deadline. **A flaky test that failed is FAIL.** Nothing retries it or
  downgrades it; "it passed on the second run" is a bug to investigate, not
  a result. An unrecognised non-zero exit is FAIL too. Paste the raw failing
  output and fix the code; never weaken the project's check to work around
  a failure.
- **INCONCLUSIVE**: the step could not run or produced no signal — a
  missing tool, dependencies not installed, no network for a download, disk
  full, a wall-clock timeout, an exit 0 that ran no tests. Name the cause
  with the step.

## What to do with INCONCLUSIVE

**Never report a change as done, ready or verified on INCONCLUSIVE.** Say
"verification inconclusive: <cause>" and either fix the environment
yourself when that is within your remit (install the dependencies, free
disk space) and re-run, or hand it to whoever owns the change with the
cause and the step. A later FAIL or PASS replaces it; nothing else does.

## Spec traceability

If the work has a spec that names test scenarios, check each named scenario
has an actual corresponding test — not just that the suite passes overall,
but that nothing in the list was quietly skipped. Report any scenario with
no matching test explicitly; don't silently pass over the gap.

Report format: one line per step with its result, the overall verdict, the
traceability line (or the gap), and the raw output for any FAIL or
INCONCLUSIVE step.
