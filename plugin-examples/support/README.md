# Support pack

First answers for incoming GitHub issues and Discussions, as drafts only. It
builds on the [triage example](../triage/README.md) and is part of the
goal-driven autopilot proposal (#1571).

This pack is built into the daemon, so it installs with no network and no
repository checkout:

```sh
smind plugin install builtin:support
smind plugin enable support --yes
```

## What it adds

- `support:responder`: the Support seat. A run of this profile gets a fixed
  catalogue of three tools: `goal_read`, `goal_draft_list` and `goal_draft`.
  It cannot post, comment or send anything.
- `support:support-classify`: classify an item as question, bug, feature or
  other, and spot a question asked before.
- `support:support-answer`: find the answer in the docs and draft a first
  reply.
- `support:support-docs-page`: draft a docs page for a question that already
  has two or more earlier drafts.
- `/support-pass`: the prompt that runs one pass over a goal's new items.

## How it fits a goal

1. Create a goal for support (`--pack support`) and grant it the GitHub
   connection read only (`--connections github`), as #1584 describes.
2. Link a task to the goal and run `support:responder` on it once, by hand,
   with `/support-pass`. From then on the goal runner starts the seat on that
   task by itself when new issues or Discussions arrive (looked for at most
   every 10 minutes), one run at a time and never for items from before the
   first look.
3. Each draft waits in the Inbox as a draft approval. The goal page lists the
   drafts and their state.

The sources are GitHub issues and Discussions only. A draft's channel is
`github_issue`, `github_discussion` or `docs_page`; smind refuses any other.
Approving a draft records the Human's yes; smind does not post it.
