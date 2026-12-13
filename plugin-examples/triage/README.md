# Triage example pack

Classify an issue as `bug`, `feature` or `question` and hand an approved bug to a fixer.

Install from a checkout with `smind plugin install ./plugin-examples/triage`
and enable the pack. Select `triage:triager` in the composer, insert
`/triage`, paste the issue after the prompt and send it.

The read-only triager uses a low-cost model and `childPolicy: none`. It asks
one clarifying question below confidence 0.7. At 0.7 or above it returns
`{route, reason, confidence}`.

For an approved `bug`, you can send the issue to `triage:fixer` in the
composer. An orchestrating seat permitted to launch that profile can also
create a child with `task_new` and start it with `task_send`. Pass the
child's `taskId`, the fixer's `profileId` from `profile_list`, the issue as
`prompt` and the structured routing decision as the `route` argument:

```json
{"profile": "triage:fixer", "reason": "The report includes a reproducible regression.", "confidence": 0.9}
```

Use the triager's actual reason and confidence. If the triager asks a
question, answer it before sending anything to the fixer. If `task_send`
returns `held`, answer the question it posts in the task tree before retrying.

The fixer is a lead with `childPolicy: leaf`. Its skill requires a command
that reproduces the bug before any fix, reruns the same command after each
attempt and stops after two failed attempts.
