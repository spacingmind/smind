---
name: lead-brief
description: The typed brief a Supervisor or Lead writes for another seat - goal, acceptance criteria, constraints and decisions, open questions, exact files, proof commands, the exact push form, host safety, out of scope and the json handoff.
---

# Lead brief

Every dispatch starts a fresh seat with no memory of the conversation that
produced it. A brief is typed: the same headings every time, so a missing part
is visible and a seat can start without asking.

## The template

Write these headings in this order. Keep each one short.

1. **Goal** - the observable outcome in one or two sentences, and the issue or
   spec it comes from.
2. **Acceptance criteria** - each one checkable, with the named test that
   proves it. A criterion without a test is a wish.
3. **Constraints and decisions** - what is already decided, what must not
   change, and the size of the item.
4. **Open questions** - what the seat must ask instead of deciding. Write
   "none" when there is none.
5. **Exact files** - the files to read, and the files it may change.
   Everything else is out of scope.
6. **Proof commands** - the exact commands with the expected result: the named
   tests (`go test ./internal/x -run '^TestName$' -count=1`), `go vet`,
   `gofmt -l`, and the repo's verify script when it has one.
7. **Push form** - exactly `git push origin <task branch>`, with the branch
   named. Never a bare push, never `HEAD`, never a force push, never a merge.
8. **Host safety** - no installs, no service commands, no touching the
   daemon's home or another seat's worktree; temp files under the task
   worktree.
9. **Out of scope** - what not to touch and what not to decide.
10. **Handoff** - the json block the seat ends with.

## The handoff block

The final message starts with exactly one fenced json block, before any prose:

```json
{"status":"done","branch":"","commits":["<sha> <subject>"],"tests_run":["<command>: <result>"],"not_verified":[],"notes":""}
```

`status` is `done`, `blocked` or `failed`. A seat that hit a turn limit or a
rate limit, or made no edits, says so and never reports `done`.

## Rules for the writer

- One issue, one pull request, one branch per brief.
- Name the exact tests; "add tests" is not a proof command.
- Say what the rest of the tree is doing when the brief is one part of a
  larger item.
- A brief with no proof command is not ready to send.

This skill and the starter pack's `handoff-brief` skill describe the same typed
brief: keep the headings aligned when either changes (goal, constraints and
decisions, open questions, files, commands, out of scope, json handoff), so a
brief written for one is readable by the other.
