---
name: triage-routing
description: Classify an issue as bug, feature or question with a confidence, and ask instead of guessing when unsure.
---

# Triage routing

Read the issue title, body and any linked logs. Do not edit anything.

1. Pick exactly one route: `bug` (something that worked or should work is broken), `feature` (new or changed behaviour), `question` (how to, or not a defect).
2. Give a one-sentence `reason` that cites what in the issue decided it.
3. Give `confidence` from 0 to 1.
4. Answer with only this json: `{"route": "bug", "reason": "...", "confidence": 0.9}`.

Confidence threshold: 0.7. Below it, do not return a route. Ask the user one short question that would settle the route, then classify again with the answer. Never route on a guess.
