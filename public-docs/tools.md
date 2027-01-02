---
title: Optional tools
description: The workflows sMind keeps off until you turn them on, and how to switch them.
summary: "sMind starts with tasks, chats and any model you like. The heavier workflows (validation, gates, goals, memory, seat rules and more) are options, off by default. This page lists them and shows how to turn one on."
order: 39
---

# Optional tools

sMind starts simple: create a task, pick any provider and model, send a prompt.
Everything else is an option, and every option is off until you turn it on.

```sh
smind tools                      # what exists and what is on
smind tools enable goals memory  # turn sets on
smind tools disable goals        # turn one off
```

The same switches are in **Settings > Tools**.

| Set | What it does |
| --- | --- |
| `validation` | A second agent checks a finished change against a written contract. |
| `builder-gate` | Runs the workspace's check command before a finished change is accepted. |
| `auto-enqueue` | Puts a validated pull request with green checks in the merge queue. |
| `handoffs` | Agents report results in a fixed format that the parent accepts or rejects. |
| `goals` | Agents plan and work toward goals you write, with a daily digest. |
| `supervision` | Run health, line stop and Inbox tools, capacity nudges and host-load notices. |
| `memory` | Agents keep notes that later chats start with. |
| `knowledge` | Agents search the workspace's indexed docs. |
| `tree-channel` | A shared message channel for the agents of one task tree. |
| `seat-rules` | Profiles limit which agents a seat may start and require a structured brief. |
| `dictation` | A microphone button in the prompt box that turns speech into text ([Dictation](dictation.md)). |
| `automations` | Starts runs on a schedule or on a signal. Agents get [schedules and heartbeats](automations.md#schedules-and-heartbeats-for-agents). |

## Sets that lift a protection

Each of these sets lets agents do something sMind otherwise refuses.

| Set | What it allows | The risk |
| --- | --- | --- |
| `full-auto` | Agents may use modes that approve tool calls without asking you. | Commands and file changes happen without anyone asking you. |
| `any-workspace` | Agents may create tasks in your other workspaces and read archived history outside their own tasks. | What is private to one project can reach another. |
| `auto-continue` | Agents may continue a task that a restart interrupted mid-change, without waiting for you. | A half-done change can be repeated or built on before you have looked at it. |
| `permission-answers` | An agent can allow once or deny a request from a task below its own. | A child can act without your review. Explicit `ask` rules still wait for you. |
| `workspaces` | Agents can register Git checkouts and rename or remove idle workspaces added by agents. | Removal drops the workspace and its task history from sMind. Files stay on disk. |
| `terminals` | Agents open terminals and start your [dev scripts](workspaces-and-tasks.md#dev-scripts-and-terminals) in the worktrees of their own task tree. | What an agent types there is not asked about command by command. |

`smind tools enable all` leaves these off. Turn one on by its name:

```sh
smind tools enable full-auto
```

**Settings > Tools** asks you to confirm first. `full-auto` is for your agents
only: plugins and paired hosts still cannot pick such a mode, and automations
have their own setting (`automations.allowUnattendedModes`).

`auto-continue` lifts the wait for everything that can start work on such a task:
prompts already in its queue, plugins and paired hosts too.

## What off means

- Agents do not see the set's tools, and their guide does not mention them.
- Nothing the set does by itself runs.
- The web UI hides the set's pages and settings. A direct link still opens them,
  and results already on a task stay visible.
- Your own commands still work: `smind goal ls` shows your goals while `goals`
  is off.
- Nothing is deleted. Turn the set on again and your data is there.

Agents see a change from their next run.

While `seat-rules` is off, a profile is a preset: it fills in the provider, model
and permission mode, and does not limit what the agent may start.

## What is not an option

Only a person can answer questions, save permission grants or change settings.
A task budget covers all the work its agents start. Secrets stay out of
transcripts. Agents cannot archive a task with uncommitted work. An agent
can list the tool sets, but only you can turn one on.

With `full-auto` on, a run in an auto-approving mode rarely asks. See
[Permission policy](permission-policy.md) for who can answer a request.

## Upgrading

If you used one of these before, turn it on once. For the setup of earlier
versions:

```sh
smind tools enable validation builder-gate auto-enqueue handoffs goals supervision memory knowledge tree-channel seat-rules
```

Learned skills, saved workflows and Steward reviews are gone. Their old rows stay
in the database and nothing reads them, and their old keys in `config.yaml` are
ignored. Steward Mode and the permission policy still work. An automation that
started a saved workflow now fails with a message that says so: delete it and
create one that starts a task.

Task trees have no depth or concurrency limit by default. The old defaults were
`orchestration.maxDepth: 2` and `orchestration.maxConcurrentRunsPerTree: 4`; put
them in `config.yaml` to keep them. If you had set `maxDepth: 0` to forbid child
tasks, note that `0` now means no limit.
