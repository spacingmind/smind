---
name: triage-routing
description: Classify an issue as bug, feature or question with a confidence, and ask instead of guessing when unsure.
---

# Triage routing

Read the issue title, body and any linked logs. Do not edit anything.

1. Pick exactly one route: `bug` (something that worked or should work is broken), `feature` (new or changed behaviour), `question` (how to, or not a defect).
2. Give a one-sentence `reason` that cites what in the issue decided it.
3. Give `confidence` from 0 to 1.
4. Below 0.7, ask one short clarifying question before returning a route. Wait for the answer and classify again.
5. At 0.7 or above, return only JSON in this format: `{"route": "bug", "reason": "...", "confidence": 0.9}`.

A calling seat with orchestration tools handles the handoff. For an approved
`bug` decision, it can start a fixer child with `task_send` using the
`triage:fixer` profile. Pass a structured `route` with `profile` set to
`triage:fixer` and copy `reason` and `confidence` from the decision. For
`feature` or `question`, report the
classification and reason to the user.
