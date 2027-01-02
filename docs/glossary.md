# Glossary

One meaning per term. The UI label wins; use these words in code, docs, issues and agent briefs. Topic docs go deeper:
[architecture](architecture.md), [orchestration](orchestration.md), [permissions and safety](permissions-and-safety.md),
[providers](providers.md), [workspaces](workspaces.md), [remote access](remote-access.md), [UI](ui.md).

## Work

- **Workspace** — A project the daemon works in: one directory (a git repository, or a plain folder) plus its settings
  (default base, setup and teardown scripts, routing policy). Stored in `internal/store`; git operations live in
  `internal/workspace`. See [workspaces.md](workspaces.md).
- **Task** — A unit of agent work inside a workspace. A git workspace defaults to a worktree and branch; a
  workspace without git uses the folder directly. A `worktree: "none"` task uses its own scratch folder with no branch. A task can have a parent, which forms the **task tree**
  (`internal/tasktree`).
- **Chat** — One conversation with an agent inside a task. A task can hold several chats; a chat can be forked.
- **Run** — One prompt-to-answer turn of a chat. Runs end `done`, `error`, `stopped` or `interrupted`; a failed run
  carries a **failure class** (`internal/runs/failure`).
- **Worktree** — A git worktree smind creates for a task under its configured worktree root.
- **Task tree** — Tasks linked by parent and child (a Lead's Peers). The daemon computes status counts and usage
  rollups per subtree.
- **Goal** — The Human's statement of an outcome an autopilot pursues: title, success criteria, deadline, budget,
  autonomy level (`L0` to `L3`), granted connections and an optional parent goal. States: `draft`, `active`,
  `paused`, `met`, `missed`, `stopped`. Only the Human writes goals; agents read them. Rules in `internal/goal`,
  rows in `internal/store`. See [orchestration.md](orchestration.md#goals-issue-1572).

## Roles (seats)

- **Human** — Owns goals, priority, cost, external effects and architecture choices.
- **Steward** — A delegate that briefs Leads and reads their PRs for the Human; advisory, never authoritative. In Steward Mode, the seat that answers in-worktree permission requests.
- **Lead** — Owns one work item end to end: spec, implementation, tests, review, PR.
- **Peer** — Does one bounded outcome from a Lead's brief; has no orchestration tools.
- **Validator** — A fresh-context seat that judges one exact commit against a stored validation contract.
- **Seat** — A role slot the daemon hosts; each is backed by a **profile**.
- **Profile** — A named agent configuration (provider, model, permission mode, instructions, skills, child policy): the
  contract of a role. Stored in `internal/store` (`agent_profiles.go`), managed in `internal/profiles`.
- **Child event** — The message the daemon sends a parent task when a child run finishes or fails.
- **Validation contract** — A document (YAML front matter) listing acceptance criteria, named tests, mutation checks,
  frames and commands for a milestone; stored through `internal/validation`.
- **Verdict** — The validator's structured pass, fail or blocked result, bound to one commit. `mergeReady` is a label
  for the Human; smind never merges.
- **Inbox** — The list of things waiting on a human (`internal/inbox`).

## Providers and accounts

- **Provider** — A coding agent backend smind can run (a CLI or ACP agent). See [providers.md](providers.md).
- **Account** — An API-key credential for a provider (`internal/accounts`).
- **Usage window** — A provider's quota period (for example a five-hour window) read from official CLI sources (`internal/quota`).

## Permissions

- **Permission mode** — How a run asks before acting (provider-native or smind's policy). See
  [permissions-and-safety.md](permissions-and-safety.md).
- **Policy engine** — Decides allow, deny or ask for a requested action (`internal/permpolicy`).
- **Seat floor** — The minimum restrictions a seat keeps whatever its profile asks for.
- **Human-only / loopback-only** — Methods that only a person, or only a local caller, may use; an agent cannot approve
  itself.

## Connectivity

- **Daemon** — The single Go process (`cmd/smind`) serving the API and the embedded web UI.
- **Relay** — A rendezvous server that forwards end-to-end encrypted traffic between a client and a daemon that are not
  on the same network (`internal/relay`). It cannot read the traffic. See [remote-access.md](remote-access.md).
- **Device** — A paired client (a phone, a browser, another machine) identified by its key.
- **Host** — A daemon that another client or daemon is connected to. **Fleet** is the optional set of connected hosts
  (`internal/fleet`); it is off by default.

## Process

- **Feature issue** — A GitHub issue whose body is the spec for a change. See `AGENTS.md`.
- **Proposal** — A GitHub Discussion in the Proposals category: a design change waiting for the Human's decision.
- **Living doc** — A topic document under `docs/` describing how the system works now.
