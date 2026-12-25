---
title: Inbox
description: One list of permissions, host pairings, validator verdicts and stalled work that need you, on the web and on a phone.
summary: "This page explains the inbox in sMind: one list of permission requests, host pairing requests and host link problems, validator verdicts and stalled task trees that need a person, on the web and on a phone. It is for anyone who runs agents and wants one place to look instead of watching each task."
order: 8
---

# Inbox

The inbox is one list of what needs a person. It is derived live from the real
state of the daemon on every read: the permissions a run is waiting on, the
validator verdicts waiting for your decision, the task trees that have gone
quiet, and, when connected hosts are on, the pairing requests and host links that
need a look. Nothing is stored except what you did to an item: seen, snoozed or
resolved. An item that no longer derives (a permission answered, a verdict
superseded, a stall cleared) leaves the list on its own, and a restart cannot
lose or duplicate anything because there is no stored list to drift.

## What appears here

The kinds of item:

| Kind | What it is | When it leaves |
|---|---|---|
| **permission** | A tool a run wants to use and is waiting for you to allow. The row shows a redacted line (the tool and, for a file, its path); the full request stays in the card. | When you answer it, or the run ends and retires it. It cannot be snoozed, resolved or hidden: it blocks a run. |
| **verdict** | The newest validator verdict of a task that needs you: a fail, a blocked verdict or a scope violation, or a pass at the current commit that is ready for your merge decision. The validator itself is described in [Orchestration](orchestration.md). | By itself when it is superseded: a push makes its commit stale, a newer validation replaces it. Or when you resolve it. |
| **pr** | A change on a pull request you [watch](git-and-prs.md#watch-a-pull-request): CI failed, a review or comment arrived, a merge conflict appeared, or it merged or closed. A failed check, changes requested, a conflict and a merge are marked high attention. The web groups them under **Pull requests**. | When CI is green again, when the watch ends, or when you resolve it (the next change is a new row). |
| **stall** | A task tree with unfinished work but no run and no queued prompt for a while. | When the tree runs again, or when you resolve it. |
| **host_pair** | Another host asked to pair with this one and waits for you to approve it. Compare the code both hosts show, then approve or reject on the Hosts page (see [Hosts](hosts.md)). | When you approve or reject it. |
| **host_refused** | A link to a paired host was refused: the host's key changed, or its smind version does not support what this link needs. The row carries the update guidance. | When the cause is fixed and the link comes up, or when you resolve it. |
| **host_down** | A link to a paired host has been down for more than five minutes. A brief reconnect never shows here. | When the link comes back, or when you resolve it. |
| **review** | A finished [Steward review](steward-review.md) of a task, labelled **Steward review**. The row carries the verdict as its chip, the pull request and head commit, and the gates that failed; a BLOCKED review is marked high attention. Open it for the review card. | When its head commit moves, a newer contract or review replaces it, or you resolve it. An open review with no verdict yet never shows. |
| **run_failed** | A run that failed with a class that has a next step (`auth_expired`, `model_not_in_plan`, `plan_window_exhausted`, `rate_limited`, or a `transient_429` that is not already being retried). The row shows the next step (for example **Sign in again**, or the models the plan allows) as a button, and `auth_expired` and `model_not_in_plan` are marked high attention. `cli_exited` keeps the **Continue** button on the run instead. See [Why a run failed](usage-and-limits.md#why-a-run-failed-and-what-to-do). | When a later run of the task replaces it, or you resolve it. |
| **plugin_notice** | A line a plugin with the `ui.notify` capability sent, titled `[plugin <id>] ...`. It is text only: it has no button and smind runs nothing because of it. See [What a plugin may call](plugins.md#what-a-plugin-may-call). | When you resolve it. |
| **handoff_blocked** | A root task (no parent, nobody following it) whose latest handoff says it is blocked, or asks for a reopen or a dependency, and nobody has reviewed it. Marked high attention. | When a later handoff replaces it, a Lead reviews it, or you resolve it. |
| **run_interrupted** | A run that a daemon restart, a host sleep or a lost process stopped, when it may have changed things before it stopped, or when it was already resumed once and was interrupted again. Marked high attention; review the task and continue it. | When a later run of the task replaces it, or you resolve it. |
| **merge_ready** | A pull request whose validation passed at its current head and whose checks are green, so it is ready for your merge decision. Marked high attention. The web row opens the task; it has no enqueue button. Auto-enqueue (on by default) normally adds the pull request to the merge queue by itself. | When the pull request merges or its head moves, or when you resolve it. |
| **line_stop** | A line stop is active in a workspace: no new run starts there. Marked high attention. | When the stop is released (only you can), or when you resolve the row. |
| **connectivity_down** | A provider or host the daemon could not reach for more than five minutes. Marked high attention. | When it is reachable again, or when you resolve it. |
| **host_pressure** | An advisory that this computer is busy (load, free space or disk). It is raised once per running chat and changes nothing: no run is stopped or blocked. It is high attention only when the level is red. | After an hour, or when you resolve it. |

Host rows only exist when connected hosts are turned on. A remote host's
permission request is not a host row: it is an ordinary **permission** row,
shown on the host that runs the agent.

On the web every kind has its own group, in this order: **Needs you now**
(permissions), **Questions**, **Goal decisions**, **Daily digest**, **Runs that
need you**, **Interrupted runs**, **Work stopped**, **Blocked tasks**,
**Steward decisions**, **Ready to merge**, **Host pairing**, **Hosts
refused**, **Hosts unreachable**, **Offline**, **Computer busy**, **Steward
reviews**, **Validator verdicts**, **Stalled**, **Pull requests** and **Plugin
notices**. An item of a kind this version does not know, filed by a newer
daemon, is never hidden: it appears under **Other**, last, and can be marked
seen, snoozed and resolved like the rest. The badge counts every kind, so the
list always shows what the badge counts.

## Open it

On the web, the sidebar footer has an **Inbox** button with a badge; it opens
the inbox screen over the app. On a phone, the Tasks screen's header has an
**Inbox** button with the same badge (see
[Mobile and relay pairing](mobile-and-relay.md)).

## Act on an item

A **permission** can only be answered, one request at a time. On the web the
row has **Review request**, which expands the same permission card the task
page shows, with the full request, path and diff, and you answer it there. On a
phone the row opens the task and you answer on the task screen. There is no
approve-all, and no snooze, resolve or hide for a permission.

A **verdict**, a **stall** or a **host** row can be:

- marked **seen**;
- **snoozed** — on the web for 1 hour, 4 hours or Tomorrow (24 hours); on a
  phone for 1 hour, 4 hours or until tomorrow. Every snooze is under 24 hours,
  and when the time has passed the item is new again;
- **resolved**, which takes it out of the list;
- opened: **Open task** goes to the task the item is about; a host row has
  **Review hosts** instead, which opens the Hosts page (Settings → Hosts on the
  web, the Hosts screen on a phone).

## Keyboard (web)

`j`/`k` and the arrow keys move between rows. `Enter` opens the focused row:
for a permission it expands the request, for anything else it opens the task.
`s` snoozes with the first option (1 hour) and `e` resolves. `s` and `e` never
act on a permission.

## Who can do what

Reading the inbox works over the relay too, so a paired phone sees the same
list. `seen`, `snooze` and `resolve` change only your own view, so they work
from a phone as well, but every inbox call is refused for agents and for tasks
an automation started: no run can touch your inbox. Answering a permission
from the inbox goes through the same path as on the task page, with the same
checks; the inbox adds no new way to answer one. The inbox never merges
anything, and a paused automation is not an inbox item (see
[Automations](automations.md)).

## Badge

The badge on the Inbox button counts the new items plus every pending
permission: a permission always counts, even once the row is marked seen. A
snoozed item is not counted until its time has passed. Over 99 the badge shows
99+.
