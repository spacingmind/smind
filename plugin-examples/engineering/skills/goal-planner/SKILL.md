---
name: goal-planner
description: Break a goal into a plan of concrete work items and submit it with goal_plan_submit. Use when your task is linked to a goal and you are asked to plan it, or to "make a plan for this goal". Not for a single change's spec (use plan).
---

A goal says what success looks like, by when and for how much. A plan is
your proposal for the work that gets there. You propose; the Human decides.
The first plan of every goal waits for the Human, and so does every plan
below autonomy L3. At L0 agents do not plan: the Human assigns the work.

## Read before you plan

1. Read the goal with `goal_read` (your task's goal id is in your brief, or
   ask the Human). Note its criteria, deadline, budget, autonomy level and
   the plans and decisions it already has.
2. If a plan is already waiting for the Human, stop: do not submit another.
3. If the goal's criteria are a script (`script:<name>`), read
   `.smind/criteria/<name>` in the checkout so each item names the effect it
   should have on what the script measures. Do not edit the script: it is
   the Human's.
4. Read what was already tried (earlier plans, linked tasks, memory) so the
   plan builds on it instead of repeating it.

## Write the plan

- At most 10 items, and a total size of at most 30 points (S=1, M=3, L=5).
  Fewer, smaller items are better: a plan is easier to approve when each
  item can be checked on its own.
- Each item has:
  - **title**: one line, what gets done.
  - **function**: the pack that owns the work (for example `engineering`),
    when it is not this one.
  - **scope**: what the item covers and what it leaves out.
  - **effect**: the expected effect on the goal's criteria, as a number
    where the criteria measure one ("signups +20/week"), otherwise in words.
  - **size**: S, M or L.
- A short **summary** says why this order and what you left out.
- Spend: say in the summary if the plan likely needs more than the goal's
  remaining budget. Do not plan work the goal's granted connections cannot
  reach.

## Submit

Call `goal_plan_submit` with the goal id, the summary and the items. The
answer is the stored plan and, when it waits, the Inbox decision. Report the
plan's state to whoever asked. Do not start any item until the plan is
approved; a rejected plan stays rejected, so read the Human's reason before
you plan again.
