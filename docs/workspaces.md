# Workspaces, tasks and worktrees

How projects, tasks and chats are organised on disk and in the daemon. Related:
[orchestration.md](orchestration.md),
[permissions-and-safety.md](permissions-and-safety.md), [ui.md](ui.md),
[architecture.md](architecture.md), [glossary.md](glossary.md).

## Model

| Thing | What it is | Code |
|---|---|---|
| Workspace | one project folder; `vcs` is `git` or `none` | `internal/workspace`, `internal/store/workspaces.go` |
| Task | one unit of work in a workspace; may have a parent task (see [orchestration.md](orchestration.md)) | `internal/workspace/task.go` |
| Chat | one conversation of a task; chats of a task share its folder | `internal/workspace/chat.go` |
| Run | one turn (prompt to answer) of a chat | `internal/runs` |

A task in a git workspace defaults to its own `git worktree` on its own branch
(`smind/task-…`), created by `workspace.Manager.CreateTask`. Worktrees live
under the worktree root, `<root>/<workspace-id>/<slug>`, never inside the
project folder. The root is `worktrees.root` in `config.yaml` (absolute, `~`
expanded; set with `smind config set worktrees.root <path>`, CLI only) and
defaults to `<smind home>/worktrees`. One helper decides it
(`internal/workspace/worktree_root.go`): it creates the root 0700, and a
missing or unwritable root, or one inside a registered workspace, fails task
creation with a message (no silent fallback to the default). `/`, the home
folder and the smind home itself are refused at config load. A change affects
new tasks only; existing worktrees keep their stored path. The removal guard is an allow list: a worktree may be deleted only strictly
below (at least `<root>/<id>/<name>`) the default root, the configured root, or
a root recorded in `<smind home>/worktree-roots` when a task was created there
(so worktrees of an earlier custom root stay removable), or below the OS temp
dir (smind's own throwaway dirs). The root itself, its ancestors, and any other
path stored in a task row are refused; a broken `config.yaml` still leaves the
default and recorded roots usable. A root inside the smind home, or containing
the home or smind home, is refused at config load. `task.create` also accepts a base ref, a branch
and a PR number (start from an existing branch or PR).

A task may also be created with `worktree: "none"` (issue #1107):
no branch, no git worktree. The run's working directory is its own empty
scratch folder under smind's scratch root; the folder is removed when the task
is archived. Git fields and git-only actions (diff, commit, push, PR) are
empty/refused with a typed error, but the task can still read the workspace
repo by absolute path. Default stays `git`; `none` is recommended for
coordination/automation/review tasks and is the default for Supervisor seats
(OrchestrationTools + ChildPolicy `profiles`).

Choose it through `task.create` / MCP `task_new` (`worktree: "none"`),
`smind task new <workspaceId> <title> --no-worktree`, or the new-task form's
**No worktree** option (off by default). RPC/MCP `profileId` and CLI
`--profile <id>` select a profile's `defaultWorktree` (`git` or `none`) at
creation (local MCP tasks); an explicit `worktree` overrides it. This only
chooses isolation; it does not start a run or grant the profile's permissions. Choosing a profile
for a later run does not move an existing task. Base refs, existing branches
and PR starting points cannot be combined with `none`.

This supersedes ADR-0063 choice 6 **for scratch tasks only** (Human,
2026-12-03, #1107). Git tasks still use worktrees; running tasks in place on a
git checkout and spaces without folders remain out of scope. For a non-git
workspace, ordinary tasks still run in place; explicit `none` uses scratch.

Scratch mode skips worktree setup/teardown and port allocation. It has no
Changes tab or branch/PR chip, and shows “No worktree: this task does not
change the repo.” Git-only RPCs return `not_tracked` (the Go manager returns
`workspace.ErrNoVCS`); git/PR background polling and turn snapshots also skip
it, even after `git init` inside scratch. Search and file operations work on
the scratch folder. Archive/delete discard its files, including ignored files;
restoring an archived task creates a fresh empty scratch folder. The workspace
repo is never removed or checkpointed for these tasks. Scratch is isolation
of the working directory, not a read-only filesystem sandbox: writes elsewhere
still go through the normal permission policy.

Every run of every task also gets its own scratch dir as `TMPDIR`
(`<smind home>/scratch/<task id>`); the permission floor exempts exactly that
one dir and nothing else under the smind home (see
[permissions-and-safety.md](permissions-and-safety.md)).

## Git and no-git workspaces

(ADR-0063.) A folder does not need to be a git repository.

| | git workspace | no-git workspace (`vcs: none`) |
|---|---|---|
| Task folder | own worktree and branch | the project folder itself, in place (`Task.InPlace`) |
| Parallel tasks | unaffected (separate worktrees) | one running run per folder at a time; a second run is refused with a `FolderBusyError` naming the busy task |
| Branch, commit, push, PR, ahead/behind | available | hidden; git-only calls return `workspace.ErrNoVCS` |
| Run provenance (head, dirty) | recorded | left empty |
| Permissions | policy and grants as usual | same policy; the agent's working directory is the folder; permission code treats the run as gitless |

The busy check keys the folder by file identity (device and inode after
resolving symlinks), so two spellings of one folder, or two workspace rows,
share a lock (`internal/runs/queue.go`, `folderKey`).

`Manager.RecheckVcs` notices a `.git` entry created after a folder was opened:
future tasks use git, existing in-place tasks keep their identity and path. It
never runs git (`internal/workspace/vcs_recheck.go`).

Not built: a stored baseline with a text diff and undo for no-git folders;
the changes list there is not backed by git. Unverified: what the Changes tab
shows for a no-git task.

## Creating a project

`workspace.create` takes exactly one of:

| Method | Params | Notes |
|---|---|---|
| Existing folder | `path` | a folder without git is accepted |
| New folder | `newFolder {parent, name, git}` | `name` is one path segment; `git` runs init (`internal/workspace/new_folder.go`) |
| Clone | `workspace.clone` (and `workspace.clone.cancel`) | background clone with progress; human-only (`internal/workspace/clone.go`) |

`forge.repos` lists the user's hosted repositories for the clone picker
(human-only). A project can also carry a routing policy and account ids at
creation.

## Setup and teardown scripts, ports

(ADR-0024.) A workspace has an optional `setup_script` and `teardown_script`.

- Stored in the daemon only and edited only by a human: `smind workspace setup
  show|set|clear <id>`, the workspace settings UI, over `workspace.setScripts`.
  No MCP tool reads or writes the text, `task_new` accepts no script, and no file
  in the repo is consulted: a cloned repo gets no code execution from its own
  contents.
- Run with `sh -c`, cwd = the task worktree, in their own process group
  (`internal/workspace/setup_run.go`). Timeouts come from the `worktrees:`
  config block: `setupTimeoutSeconds` (default 600), `teardownTimeoutSeconds`
  (default 120).
- Ports: `worktrees.ports.range` (`"lo-hi"` within 1024–65535; empty disables).
  A task gets one port, exported as `SMIND_PORT` to the scripts and to the
  agent process (`internal/workspace/ports.go`, `setup_run.go`).
- A task from an untrusted source (such as a fork PR) does not run setup until
  the person asks for it explicitly.
- Dev scripts (`dev_scripts`, a list of name, command and `service`) follow the
  same rule: a person writes them (`smind script set|rm`, the workspace settings,
  `workspace.setScripts`) and only `workspace.get` returns the commands.
  `agentScript.start` runs one with `sh -c` as a terminal session in the task's
  worktree, at most one per name and task. A service gets a free port from the
  system in `SMIND_PORT`, in place of the task's own. Archiving the task ends
  them. Agents may start and stop them with the `terminals` set on
  ([tools.md](tools.md)), never on a task from an untrusted source.

## Git and PR state

(ADR-0039.) `internal/gitstate` and `internal/forge` give each task live git
and PR status.

- The task stores its base ref (no longer recovered from the reflog).
- A poller (`internal/gitstate/poller.go`) batches forge calls per repository,
  with a fast cadence for the focused task and a slow one otherwise, and
  publishes the `task.git` topic. RPCs: `task.git`, `task.gitList`,
  `task.gitRefresh`, `task.gitFocus` (`internal/wsapi/git_handlers.go`).
- Forge errors use one `forge_*` vocabulary (`internal/forge/error.go`).
  GitHub is the only forge; `daemon.info.forge` reports the provider and
  whether its CLI is installed. A token login is available
  (`internal/wsapi/forge_auth.go`).
- Create / Update PR and commit are previewed, human-authored actions
  (`task.commit`, `internal/workspace/commit.go`, `pr.go`); smind does not
  merge.
- Archiving a task deletes its `smind/task-*` branch only when it is merged;
  unmerged branches are kept (`internal/workspace/archive_branch.go`).
- Daemon-initiated git runs in stripped mode ([permissions-and-safety.md](permissions-and-safety.md)).
- Read pipelines (`task.files`, `task.diff`, `task.fileDiff`, `task.searchIndex`, the diff stat) share one
  snapshot index per worktree path (`internal/workspace/snapshot.go`): built once and shared only while a reader
  holds it and the real index and HEAD are unchanged (concurrent calls share one build and one git run; a
  sequential read after the last release rebuilds, so edits are always seen). They use the request context, so `task.cancel` or a closed connection kills git (30 s
  cap), and they always run stripped, whatever initiator the request carries. `task.searchIndex` results are
  cached for 2 s. The cold `gitstate` read runs once per task however many callers wait.

## Chat fork and retry

(ADR-0057.) `chat.fork {chatId, atRunId, mode?, kind?}` is human-only and not
an MCP tool (`internal/wsapi/chat_fork.go`). It creates a new chat of the same
task that continues from the end of a finished turn; the parent is never
written.

- `mode: native` (default) forks the provider's own session and is refused
  with `fork_unavailable` when the provider cannot; `mode: seeded` starts a
  fresh session whose first prompt carries a condensed account of earlier turns
  (`chat.forkSeed` returns that text).
- The web client seeds a new fork's composer with the settings of the turn it
  was forked at: provider, model, thinking level and the agent it launched
  with. The permission mode and auto-accept are the source composer's when it
  is on the turn's provider, otherwise the provider's safe default, so a turn
  whose mode was switched live never makes the fork more permissive. A fork
  bound to another provider than the turn's is not seeded. The daemon does not
  copy any of this: it is the composer's stored per-chat run config, written
  when the fork returns. A retry fork is not seeded.
- `kind: retry` is edit-and-retry: the anchor is the turn before the one being
  replaced, and the client sends the edited prompt next.
- `turn.undo {runId, dryRun?, confirmShared?}` restores the files one finished
  turn changed, from git trees under `refs/smind/turns/` (never a revert
  commit). It is human-only, not an MCP tool, and it does not change the chat,
  the index, HEAD, or anything outside the worktree. A changed-since file, a
  secret path, a moved HEAD, or a turn that committed refuses the whole undo.
  The CLI is `smind turn undo <runId> [--dry-run] [--confirm-shared]`. Codex
  still has no native fork until a probe, which this build does not run.

## Prompt attachments

(ADR-0038.) `internal/attach` validates, stores and renders attachments on a
prompt. Kinds: `image`, `file` (client-side, sent inline as base64),
`file_ref` (a path on the daemon machine, optional line range, read by the
agent itself), `pr` and `issue` (forge context fetched by the daemon, with a
`forge` field), `reuse` (an earlier attachment).

Default limits (`attach.DefaultLimits`): 10 items, 5 MiB per image, 10 MiB per
file, 10 MiB total, 8000 px per image side, 20 file refs, 5 forge items.
`forge.search` backs the PR/issue picker. A provider that cannot take images
gets the file rendered by path or refuses with a clear error; Unverified: the
exact per-provider degradation.

## Workspace policy (issue #1137)

Each workspace has a run-start policy: `dataClass` (`open-source` | `private` |
`secret`, default `private`), allow/deny lists for profiles, providers and
models (an empty allow list means all allowed), and `defaultProfileId` /
`defaultModel`. The data-class floor refuses a profile/provider/model that
trains on request data outside `open-source`; allow lists cannot override the
floor. Refusals are typed (`workspace_policy`) and name the rule.

Configuration is human-only: `workspace.policy.get` (any client) and
`workspace.policy.set` (human-only, like `config.set`), plus
`smind workspace policy show|set|clear`. MCP `profile_list` reports per-workspace
`available` and `reason` for the caller's workspace so agents can pick an
allowed profile.

## Agent context: first-prompt snapshot and agent notes (issue #1170)

A new chat's first prompt can start with two blocks about its workspace, for
every provider. Later turns, retries, forks and handoffs never get them again.

- **Workspace snapshot** (on by default, switched off per workspace): git
  branch, ahead/behind and changed-file counts (left out for no-git
  workspaces), a two-level folder tree (hidden entries left out; dependency and
  build folders such as `node_modules`, `vendor`, `dist` not expanded), and the
  build/test/lint commands read from `Taskfile.yml`, `package.json` scripts and
  `Makefile` targets. Each section has its own switch. The snapshot is capped
  (default 1536 bytes, range 256–8192; the tree is cut first) and gets 1.5 s; a
  home or root folder is never scanned. It is taken from the task's worktree
  when the task has one.
- **Agent notes**: the Human's own text (conventions, commands to use, folders
  not to touch), up to 4096 bytes, added whenever it is not empty, even with the
  snapshot off.

Settings → Agents → Agent context edits both and shows the daemon's exact
preview. RPCs: `workspace.agentContext.get` (`workspaceId`, optional `draft` to
preview without storing) and `workspace.agentContext.set` (human-only, on the
human-only list). Agents cannot read or change the notes through these calls.

## Company profile in the first prompt (issue #1573)

The Human writes one company profile per daemon: what the company sells
(`product`), who its customers are (`customers`), how it speaks (`voice`), what
an agent must never do (`neverDo`) and useful `links`. A new chat's first
prompt (seat runs included) opens with it, fenced as
`[Company profile from the Human]` ... `[End of company profile]`, ahead of the
workspace snapshot and notes. Later turns, retries, forks, handoffs and system
runs never get it. Empty fields are left out, and an empty profile adds
nothing.

Each field holds up to 4096 bytes and the profile up to 8192. The prompt
carries at most 3072 bytes of it: a longer profile is cut on a line or
character boundary and ends with `[Profile cut to fit the size cap]`.

Settings → Agents → Company profile edits it and shows the exact preview. From
the CLI: `smind company show [--preview] [--json]`,
`smind company set --product <text> ...` (changes only the fields it names; `-`
reads one field from stdin) and `smind company clear`. RPCs:
`company.profile.get` and `company.profile.set` (human-only). Agents cannot
read or change it through these calls; they only see the prompt text.

## Workspace knowledge search (issue #1298, Discussion #1149)

Each workspace has a local SQLite FTS5 knowledge index (`internal/knowledge`,
stored in `knowledge_chunks`, `knowledge_chunks_fts`, and `knowledge_index_state`
scoped by `workspace_id`) over chunked workspace artifacts:

- **Docs** (`doc`): `README*`, `AGENTS.md`, `CLAUDE.md`, `docs/`, `public-docs/`,
  and top-level markdown/text docs.
- **Plans** (`plan`): `plans/`, `docs/plans/`, `.plans/`, and `*.plan.md`.
- **Handoffs** (`handoff`): `run_handoffs` rows for trusted tasks in the workspace.
- **Memory** (`memory`): active `memory_entries` for the workspace (pending
  entries are never indexed).

Trust, privacy, and ignore rules:

- Scanning respects git ignore rules (`git ls-files -co --exclude-standard`) in
  git workspaces and skips standard build/dependency directories otherwise.
- Symlinks and paths escaping the workspace root are never followed or read.
- Secret files (`.env*`, `*.pem`, `*.key`, `*secret*`, `*credential*`, `smind.db*`,
  etc.) and binary or oversized files are skipped; inline secret values are
  redacted through `internal/redact` before indexing.
- Handoffs and task memory from untrusted tasks (`untrusted_source = 1`) are
  excluded. The index stays strictly local.

Lifecycle and freshness:

- Indexing never blocks run start. `knowledge.rebuild` (Human-only RPC and
  `smind knowledge rebuild --workspace <id>`) rebuilds a workspace's index
  atomically.
- The `knowledge` journal consumer (`internal/knowledge/consumer.go`)
  incrementally updates the index on `memory.changed`, `run.settled` (for
  handoffs), and `workspace.deleted` events.
- Every `knowledge.status` and `knowledge.search` response carries a visible
  `freshness` marker (`fresh`, `stale`, or `empty`, with `lastIndexedAt`,
  `lastJournalSeq`, `headJournalSeq`, `docCount`, and `chunkCount`).

Retrieval and fencing:

- Keyword search via SQLite FTS5 BM25 is the default (`knowledge.embedding.provider: off`).
- Optional embeddings (`openai`, `ollama`, or `openai-compatible` under
  `knowledge.embedding` in `config.yaml`) enable Reciprocal Rank Fusion hybrid
  retrieval and automatically fall back to keyword search when disabled or
  unreachable.
- The read-only MCP tool `knowledge_search` (and `knowledge.search` RPC, scoped
  to the calling run's own workspace) returns bounded, cited results (`path:start-end`
  for files, `recordId@byteStart-byteEnd` for handoffs/memory) fenced under
  `untrusted` alongside `untrustedNotice`.
- CLI: `smind knowledge search|rebuild|status`.

## SSH targets (issue #1297, Discussion #1139)

A workspace (or an individual task) can name a Linux SSH target (`workspace.sshTarget.get|set|clear`, `task.create` `sshTarget`, or `smind workspace ssh` / `smind task new --ssh-target`). Worktree creation, agent execution (`claude-native`), diff read-back, and checkpoint/removal run over SSH while the local daemon keeps ownership of approvals, policy, and history; see `docs/remote-access.md` for transport, host-key, and credential rules.
