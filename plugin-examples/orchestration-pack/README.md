# orchestration-pack

The Managed preset's operating rules as a data-only example plugin (ADR-0042,
#1352). It spawns no process and needs no runtime: everything it adds is plain
files.

The [Managed preset](../../docs/modes.md) switches on a standing Supervisor, a
Sentinel automation and Steward Mode. It does not teach the Supervisor how to
run a team. This pack is that teaching, packaged so a new workspace starts with
it.

## What it adds

- **`skills/supervisor`** - the operating rules: merge rule, validation,
  wake-ups, run-time watch with `run_health`, resume after a daemon restart,
  dispatch, reports and what stays Human-only. Each rule names the smind tools
  it uses.
- **`skills/lead-brief`** - the typed brief a seat is dispatched with: goal,
  acceptance criteria, constraints and decisions, open questions, exact files,
  proof commands, the exact push form, host safety, out of scope and the json
  handoff.
- **`profiles/supervisor.json`** - the Supervisor seat: orchestration tools on,
  `childPolicy: profiles`, and a starter child allowlist of this pack's lead
  and validator.
- **`profiles/lead.json`** - a bounded Lead: one issue, one pull request, no
  orchestration tools.
- **`profiles/validator.json`** - the validator seat: judges one commit against
  its contract, read-only.
- **`commands/brief.md`** (`/brief`) - draft a typed brief with the lead-brief
  skill; it only writes text.
- **`commands/sentinel-tick.md`** (`/sentinel-tick`) - the hourly check-in:
  machine readings, team state, capacity, stalled leads, and one combined nudge.
- **`commands/resume-held.md`** (`/resume-held`) - resume the runs a restart
  held, in their own chats.
- **`commands/release-check.md`** (`/release-check`) - a milestone's items all
  merged and develop CI green, reported; it never merges.

## Pair it with Managed and Steward Mode

1. Apply the Managed preset to the workspace (Settings > Workspace mode, or
   `smind workspace preset <id> managed`). It sets Steward Mode, the `rule`
   merge rule, the Supervisor's child allowlist and the Sentinel automation.
2. Install and enable this pack. Its skills and commands become available to
   your seats, and its profiles appear as `orchestration-pack:supervisor`,
   `orchestration-pack:lead` and `orchestration-pack:validator`.
3. Managed wires the allowlist on **your** supervisor profile, not on the
   pack's read-only one. To use the pack's rules on your own seat, copy them
   into your profile's instructions (or reference the skills
   `orchestration-pack:supervisor` and `orchestration-pack:lead-brief`).
4. Steward Mode answers in-worktree permission asks; floors still go to you.
   The pack's rules assume that split and never try to answer an ask.
5. The Sentinel automation is created disabled. Enable it yourself when you
   want the hourly tick, and use `/sentinel-tick` as its prompt if you want the
   full checklist.

## Permission scopes

The loop needs these scopes from onboarding (#1335), and nothing more:

- **commit** and **add** in the task worktree;
- **push of the task branch** (exactly `git push origin <task branch>`);
- **pull-request create**;
- read-only **`gh pr view`**, **`gh pr checks`** and **`gh pr diff`**.

It does not need force push, tags, releases, merges, settings changes or
package installs. Merging, releasing and changing settings stay Human-only.

## What stays with the Human

Releases, money and billing, infrastructure, architecture decisions, merges to
protected branches, force pushes, installs, secrets and every permission a
floor denies. The Supervisor reports and prepares; it does not work around a
refusal.

## Provider neutrality

No model is pinned. A profile must name a provider, so the three profile files
name one; set `provider` in each to a provider you have installed before you
enable the pack. The skills and commands are provider-neutral text.

## One brief, two packs

`skills/lead-brief` and the starter pack's `handoff-brief` skill (#1285)
describe the same typed brief. The headings stay aligned - goal, constraints
and decisions, open questions, files, commands, out of scope, json handoff - so
a brief written for one is readable by the other. This pack is self-contained:
it does not require the starter pack to be installed.

## Try it

```sh
smind plugin install plugin-examples/orchestration-pack
smind plugin enable orchestration-pack --yes
smind plugin show orchestration-pack
```

Clean up:

```sh
smind plugin disable orchestration-pack
smind plugin remove orchestration-pack
```
