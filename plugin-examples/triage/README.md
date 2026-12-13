# Triage example pack

Routes an issue to `bug`, `feature` or `question`, and hands real bugs to a fixer.

- `triager` profile: read-only (`plan`), low-cost model, `childPolicy: none`, capped by `maxTurns` and `budgetUsd`. It returns `{route, reason, confidence}`. Below confidence 0.7 it asks you one question instead of routing (prose only; there is no structured route yet).
- `fixer` profile: a lead with `childPolicy: leaf`, also capped. Its `fixer-loop` skill needs a failing command before any fix and stops after two failed tries.
- `/triage` command: runs the triager on the issue you paste.

Install from a checkout: `smind plugin install ./plugin-examples/triage`.
