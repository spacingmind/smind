# smind docs

How smind works **now**. These are living documents: a change that alters behaviour updates the matching doc in the
same PR. They are not dated plans or progress logs.

| Doc | What it covers |
|---|---|
| [architecture.md](architecture.md) | The daemon, stores, WebSocket API, clients, relay, fleet |
| [orchestration.md](orchestration.md) | Task trees, seats and profiles, child events, validators, automations |
| [modes.md](modes.md) | Supervised and Steward Mode per workspace, the Solo / Team / Managed presets, what stays Human-only |
| [permissions.md](permissions.md) | The eight permission scopes, the onboarding that sets them, defaults and floors |
| [permissions-and-safety.md](permissions-and-safety.md) | Policy engine, seat floor, human-only gates, git safety |
| [providers.md](providers.md) | Provider registry, API-key accounts, CLI usage windows, cooldowns |
| [workspaces.md](workspaces.md) | Workspaces, tasks, worktrees, git and no-git projects |
| [remote-access.md](remote-access.md) | Relay and end-to-end encryption, pairing, hosted web client |
| [docs-site.md](docs-site.md) | Public docs URLs, Worker routing, build contract and Human cutover |
| [ui.md](ui.md) | Web and desktop UI, design tokens, frame review rules |
| [glossary.md](glossary.md) | One meaning per term |
| [testing.md](testing.md) | Test isolation, proof script and CI checks |

Also here: [WORKSPACE_PROTOCOL.md](WORKSPACE_PROTOCOL.md) (the multi-agent working protocol), [ROADMAP.md](ROADMAP.md),
[design.md](design.md) (visual design reference), and the release and platform notes
([release-verification.md](release-verification.md), [desktop-macos-signing.md](desktop-macos-signing.md),
[crash-reports.md](crash-reports.md), [homelab.md](homelab.md)).

## How work and decisions flow

| Step | Where |
|---|---|
| A bug, a feature with a spec, or a chore | A GitHub issue from the Bug, Feature or Other form; the PR says `Fixes #N` |
| A design or architecture change | A Discussion in the **Proposals** category; the Human accepts or declines it there |
| An accepted proposal | Becomes a Feature issue that links the Discussion |
| The outcome | Written into the topic doc above, in the PR that implements it |

`decisions/` is a frozen archive of the earlier architecture decision records: read it for history, but the topic docs
are the source of truth for current behaviour. No new records are added. `plans/` is retired: specs now live in
issues. Research notes stay local-only in `research/local/`.
