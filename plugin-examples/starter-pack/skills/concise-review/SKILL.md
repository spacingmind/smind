---
name: concise-review
description: Short, evidence-first code review checklist for pull requests.
---

# Concise Review

When reviewing a diff:

1. Check correctness and edge cases first.
2. Check security boundaries (auth, path confinement, command arguments, secrets in logs).
3. Verify tests fail when the fix is reverted.
4. Report only concrete findings with file paths and line numbers.
