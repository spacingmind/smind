# Modes

Two modes decide who answers a permission request that no policy rule allows.
Three presets help you pick one and fill the knobs around it. Both are set per
workspace. Related: [permissions-and-safety.md](permissions-and-safety.md),
[orchestration.md](orchestration.md), [workspaces.md](workspaces.md).

## The two modes

| Mode | Who answers a request no rule allows |
|---|---|
| **Supervised** (default) | You. The request waits in your Inbox; if nobody answers it stays held and the run stays blocked until you approve or deny (`permissions.onAskTimeout: deny` restores the timeout deny). |
| **Steward Mode** | The Steward seat, when the request stays inside the task worktree. Everything else still goes to you. |

In Steward Mode the Steward answers asks whose effects stay inside the task
worktree: edits, heredoc writes, scripts, tests, builds, and git on the task's
own branch. It also judges a Lead's publish step and read-only chains:
`git push [-q|-v|-u] origin HEAD` (or `origin <task branch>`) from the task
worktree while its current branch is the task branch, and `gh pr create` for that
branch with an explicit `--base` equal to the workspace's default base branch (optional
`--head` = the task branch, `--repo` = origin's own repo, title, body, a body
file in the worktree or a temp dir, `--draft`, `--fill`). A publish segment stays
Human-only if an earlier Git segment in the same command could change HEAD's
branch (`checkout`, `switch`, `cherry-pick`, `branch`, or another verb outside
the branch-stable set). Readers and `add`, `commit`, `rm`, `mv` keep publishing
eligible, as does a validated push followed by PR creation. A `cd` outside the
worktree still refuses the whole chain. It also judges read-only git on
fetched refs (`log`, `show`, `diff`, `ls-tree`, `rev-list`, `merge-base`,
`cat-file -p`, `rev-parse` on `origin/*`); `cd` into the worktree; and a dynamic
word only as the argument of `echo`, `printf`, `head`, `tail`, `wc`, `ls`, `cmp`
or `cat`, where it is `$?` or a variable of a `for` over plain literal words.

It also judges two explicit allowlists (#1493):

- **A Supervisor seat's own orchestration commands**, only for a profile whose role
  is `supervisor` (a Lead, Peer, Validator or unnamed seat still goes to you), as
  exactly one command (no `;`, `&&`, pipe, redirect, `$(...)`, env prefix or
  wrapper): `smind task new|ls|send|follow|unfollow|runs|logs|show`,
  `smind task queue ls`, `smind task chat new|ls` and
  `smind validation request|list|show|status|contract show|contract submit`.
  Only the listed flags pass (`--profile`, `--model`, `--base`, `--branch`,
  `--parent`, `--chat`, `--kinds`, `--until`, `--when-busy`, `--tail`,
  `--thinking`, `--commit`, `--detach`, `--follow`, `--json`,
  `--verbose`, `--all`, `--archived`, `--no-seed`, `--no-ci-gate`, `-f`),
  restricted to the verbs that use them, with duplicate flags refused;
  `--host`, `--url`, `--token`, `--space`, `--budget`, `--mode`, `--auto-accept`
  and `--no-worktree` do not. What the request names is scoped to the caller:
  the workspace id of `task new|ls`, the follower of `task follow|unfollow` and
  `--parent` must be its own, and a contract file must sit in the task worktree.
  The daemon resolves task, run, chat and validation IDs from its local records:
  they must belong to the caller's task or descendants in the same workspace.
  Missing ownership records keep the decision with you. `smind stop`, `serve`, `task approve|deny|answer|stop|mode`,
  permission grants and profile or config edits stay yours.
- **Read-only `gh pr list|view|checks|diff` and `gh issue list|view`**, with only
  filter, state, limit and similar flags, number or branch positionals and, when
  given, `--repo` equal to origin's own repo. The argument after `--jq`/`-q` and
  `--template`/`-t` is a filter, never a path. `--web` and `--watch` stay yours.

The Steward judges each ask against the task brief and the policy and answers
allow or deny with a one-line reason. The run log shows the answer as "Allowed
by the Steward" (or "Denied by the Steward"), and every decision is recorded in
the policy audit (`steward_allow`, `steward_deny`) and in the Inbox digest
(group "Steward decisions"). An ask the Steward does not judge is recorded too:
one `steward_skip` row says why it came to you (see Safety rails).

### What stays Human-only in both modes

The floors and Human-only scopes never go to the Steward and are not changed by
any mode or preset:

- install state, the daemon, other worktrees, force push, release, and merges to
  protected branches (the floors deny these);
- anything that leaves the worktree: a path outside it, the network, package
  installs (`npm install`, `pip install`, `go get`, ...), host and system tools
  (`sudo`, `launchctl`, `kill`, ...), money and infra (`docker`, `kubectl`,
  `terraform`, cloud CLIs), and tools smind cannot place (MCP, web fetch);
- git that reaches a remote or rewrites history (`fetch`, `pull`, `reset`,
  `rebase`, ...) and every push or `gh pr create` that is not the exact
  publish step above (another branch, force, delete, `+refspec`, `--mirror`,
  `--all`, `--tags`, another base);
- a request a rule you wrote answers with `ask`, or one you overrode before.

### Steward Mode is not a sandbox

Steward Mode is a policy boundary, not an isolation boundary. The scope check
reads the words and paths of a command; it does not read the code an interpreter
runs. Inline interpreter code, for example a `python3` heredoc started inside the
worktree, passes the scope check, and that code can do anything your user can.
Use Steward Mode to cut approval prompts for work you would approve anyway, not
to contain an untrusted agent. The test
`TestStewardMode_PythonHeredoc_InWorktreeAllowed_NotASandbox` pins this.
The Steward judges each in-worktree ask against the task brief (task title and
prompts) in an isolated, tool-free turn on the `steward` profile (`claude-native`)
and can deny an in-worktree action that the brief does not authorize. When there
is no task brief, no `steward` profile with a model, or the model errors or
returns an unparseable verdict, the ask falls back to you and a `steward_error`
row is recorded.

### Safety rails

- **Why it came to you.** When an ask in Steward Mode is not handed to the
  Steward, one `steward_skip` audit row names the reason: the scope refusal
  (with the offending segment), a rule that asks for you, the hourly cap, or an
  override you recorded before. The same reason is on the request card: the
  Inbox item and `smind task permissions <runId>` show it, and
  `smind policy test --task <id> "<command>"` prints what Steward Mode would do
  (`steward: would judge` or `steward: would skip: <why>`) without running
  anything. A browser gate card and a remote run's request never reach the
  Steward, so they carry no skip row. In Supervised mode no row is written.
- **Override.** Every Steward decision is listed under Settings > Workspace mode
  and in the Inbox. Overriding one records `steward_override`, and from then on
  that exact request (same tool and normalized command) asks you in that
  workspace.
- **Rate cap.** The Steward answers at most 120 asks per workspace per hour
  (`steward.modeMaxPerHour` in `config.yaml`); over the cap, asks wait for you.
- **Errors ask you.** If the Steward fails, answers nothing, or its answer cannot
  be audited, the ask goes to you and a `steward_error` row is recorded.
- **Only you switch it.** The mode RPCs refuse agents, relay sessions and proxied
  connections, and `smind workspace mode|preset` is a policy floor for agents.

## The three presets

| Preset | What it is | Default mode |
|---|---|---|
| **Solo** | One lead seat works toward your goal and its acceptance criteria and verifies against the contract. | Supervised |
| **Team** | You are the supervisor: you steer leads and peers, each with its own model and branch. | Supervised |
| **Managed** | A standing Supervisor plans, dispatches, validates and merges by rule; a Sentinel watches health. | Steward Mode |

The Managed preset's operating rules (merge rule, validation, wake-ups, run
health, resume after a restart, dispatch, reports) are packaged as the
Engineering pack, a plugin built into the daemon: Supervisor, Lead and
validator seats, a typed brief skill and the Sentinel, resume and
release-check commands. Install it with
`smind plugin install builtin:engineering` (or from Settings → Plugins,
where it appears under **Recommended**). The preset switches the knobs on;
the pack teaches the seats the rules.

Applying a preset fills knobs that already exist; it never touches floors or
Human-only scopes:

- (a preset does not turn tool sets on: Managed also needs
  `smind tools enable validation handoffs auto-enqueue supervision seat-rules`)
- the mode and the workspace's merge rule (`human` for Solo and Team, `rule` for
  Managed);
- Managed also sets the Supervisor profile's child allowlist to your lead, peer
  and validator profiles, and creates the **Sentinel** automation (hourly cron on
  the Supervisor profile). The Sentinel is created **disabled**: it spends money,
  so enabling it stays yours (`smind automation enable <id>`; automations also
  need `automations.enabled` in `config.yaml`).

Managed needs a profile named `supervisor` (or `supervisor-...`) with a model and
a profile named `steward`. A missing piece is reported, not invented, and the rest
of the preset still applies.

## How to switch

- **Settings > Workspace mode**: pick the workspace, switch Supervised / Steward
  Mode, or apply a preset. It takes effect live: the next ask is judged under the
  new mode, with no restart.
- **CLI**: `smind workspace mode <id> [supervised|steward]`,
  `smind workspace mode <id> override <requestId>`,
  `smind workspace preset <id> solo|team|managed`.
- **Permission scopes**: [permissions.md](permissions.md) (Settings > Permission setup, `smind workspace permissions`).
- **RPC**: `workspace.mode.get`, `.set`, `.applyPreset`, `.override`.
