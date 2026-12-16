# Engineering pack

sMind's software-engineering process as one data-only plugin: the process
skills, the Managed preset's operating seats, and the playbooks. It spawns no
process and needs no runtime: everything it adds is text an agent reads.

This pack is built into the daemon, so it installs with no network and no
repository checkout:

```sh
smind plugin install builtin:engineering
smind plugin enable engineering --yes
smind plugin show engineering
```

Settings → Plugins shows the pack under **Recommended** with an Install
button when it is not installed yet.

## What it adds

**Process skills** — the disciplines a spec-driven project runs on, written
to be generic (no repo paths, no project's build commands; they describe the
step and let your project's own commands fill in):

- `engineering:plan` — write the spec (acceptance criteria, named test
  scenarios) before the code, in the project's own tracker.
- `engineering:goal-planner` — break a goal into a plan of at most 10 work
  items and submit it with `goal_plan_submit`; the Human approves it.
- `engineering:verify` — run the project's build, test and lint commands and
  report PASS / FAIL / INCONCLUSIVE; never call unfinished work done.
- `engineering:code-review` — two-axis review of a diff: standards and spec,
  in parallel fresh contexts.
- `engineering:diagnosing-bugs` — the diagnosis loop: build a tight,
  red-capable feedback loop before any hypothesis.
- `engineering:writing-for-agents` — how to write any document an agent
  consumes (also `SKILL-MECHANICS.md` for the skill-specific parts).
- `engineering:retro` — a retrospective on a session, suggesting
  environment improvements.
- `engineering:reflect` — mine the transcript for durable learnings and route
  each to a skill edit.
- `engineering:show-me-your-work` — a TSV decision log for long or
  unattended work, audited against the transcript.
- `engineering:correct` — make repeated agent mistakes impossible:
  architecture first, then types, then a lint, then docs.
- `engineering:wizard` — generate a bash wizard that walks a human through
  steps only they can perform.

**The Managed preset's seats** — the operating rules and profiles of a
supervised workspace:

- `engineering:supervisor` — the merge rule, validation, wake-ups, run
  health with `run_health`, resume after a restart, dispatch, reports and
  what stays Human-only. Each rule names the tools it uses.
- `engineering:lead-brief` — the typed brief a seat is dispatched with:
  goal, acceptance criteria, exact files, proof commands, the exact push
  form, out of scope and the json handoff.
- `engineering:comment-pass` — delete narration in a named diff, change no
  logic.
- `profiles/supervisor.json` — orchestration tools on, `childPolicy:
  profiles`, with a starter child allowlist of this pack's lead and
  validator.
- `profiles/lead.json` — a bounded Lead: one issue, one pull request, no
  orchestration tools.
- `profiles/validator.json` — the validator seat: judges one commit against
  its contract, read-only.
- `/brief`, `/sentinel-tick`, `/resume-held`, `/release-check` — the
  Sentinel, resume and release-check prompts.

**Playbooks** — opt-in units a run works through:

- `engineering:lead` — the playbook steps for one unit.
- `/bug`, `/feature`, `/visual`, `/checklist`, `/comment-pass` — insert a
  short prompt that starts the unit. Nothing is sent until you press send.

## Pair it with Managed

1. Apply the Managed preset to the workspace (Settings > Workspace mode, or
   `smind workspace preset <id> managed`).
2. Install and enable this pack. Its skills and commands become available to
   your seats, and its profiles appear as `engineering:supervisor`,
   `engineering:lead` and `engineering:validator`.
3. Managed wires the child allowlist on **your** supervisor profile, not on
   the pack's read-only one. To use the pack's rules on your own seat, copy
   them into your profile's instructions (or reference the skills
   `engineering:supervisor` and `engineering:lead-brief`).
4. The Sentinel automation is created disabled. Enable it yourself when you
   want the hourly tick, and use `/sentinel-tick` as its prompt for the full
   checklist.

Enable the pack when you want a seat to work this way; leave it disabled and
the default loop is unchanged. Disabling it takes the skills and commands off
the next run. A run already started keeps what it loaded.

## Permission scopes

The loop needs these scopes, and nothing more: **commit** and **add** in the
task worktree; **push of the task branch** (exactly `git push origin <task
branch>`); **pull-request create**; and read-only `gh pr view`, `gh pr
checks` and `gh pr diff`. It does not need force push, tags, releases,
merges, settings changes or package installs. Merging, releasing and
changing settings stay Human-only.

## Provider neutrality

No model is pinned. A profile must name a provider, so the three profile
files name one; set `provider` in each to a provider you have installed
before you enable the pack. The skills and commands are provider-neutral
text.

## Update and remove

A builtin install re-copies from the running binary, so after upgrading the
daemon one command brings the pack up to date:

```sh
smind plugin update engineering
```

Clean up:

```sh
smind plugin disable engineering
smind plugin remove engineering
```

## Licenses

The process skills `code-review`, `diagnosing-bugs`, `retro`, `wizard` and
`writing-for-agents` are adapted from Matt Pocock's skills (MIT);
`reflect`, `correct` and `show-me-your-work` are adapted from pstack
(MIT). See [NOTICE](NOTICE) for the license text. Everything else in this
pack is part of smind and ships under its license.
