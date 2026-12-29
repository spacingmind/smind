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
| `workflows` | Agents can start your saved multi-step workflows. |
| `supervision` | Run health, line stop and Inbox tools, capacity nudges and host-load notices. |
| `memory` | Agents keep notes that later chats start with. |
| `knowledge` | Agents search the workspace's indexed docs. |
| `tree-channel` | A shared message channel for the agents of one task tree. |
| `seat-rules` | Profiles limit which agents a seat may start and require a structured brief. |
| `learning` | Collects evidence from runs and proposes skills. |
| `automations` | Starts runs on a schedule or on a signal. |
| `steward` | A review seat gives a second opinion on finished work. |

## What off means

- Agents do not see the set's tools, and their guide does not mention them.
- Nothing the set does by itself runs.
- Your own commands still work: `smind goal ls` shows your goals while `goals`
  is off.
- Nothing is deleted. Turn the set on again and your data is there.

Agents see a change from their next run. Learning needs a daemon restart.

While `seat-rules` is off, a profile is a preset: it fills in the provider, model
and permission mode, and does not limit what the agent may start.

## What is not an option

Some protections always apply: only a person answers permission requests and
changes settings, a budget you set on a task holds for all the work its agents
start, secrets are kept out of transcripts, and a task with
uncommitted work cannot be archived by an agent. An agent can list the tool
sets, but only you can turn one on.

## Upgrading

If you used one of these before, turn it on once. For the setup of earlier
versions:

```sh
smind tools enable validation builder-gate auto-enqueue handoffs goals workflows supervision memory knowledge tree-channel seat-rules learning
```

Task trees have no depth or concurrency limit by default. The old defaults were
`orchestration.maxDepth: 2` and `orchestration.maxConcurrentRunsPerTree: 4`; put
them in `config.yaml` to keep them. If you had set `maxDepth: 0` to forbid child
tasks, note that `0` now means no limit.
