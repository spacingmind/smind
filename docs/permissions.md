# Permissions

What an agent may do in a workspace without asking you, in eight scopes. You
answer them once in the **permission setup** (Settings > Permission setup, or
`smind workspace permissions`), and smind writes the matching policy rules for
that workspace. Related: [modes.md](modes.md),
[permissions-and-safety.md](permissions-and-safety.md), [workspaces.md](workspaces.md).

## The setup

The wizard asks, in order:

1. **Preset**: Solo, Team or Managed (see [modes.md](modes.md)).
2. **Mode**: Supervised or Steward Mode. It starts at the preset's default.
3. **One screen per scope**, each with a recommended default and an **Ask me** choice.
4. **The fixed floors**, read-only, so you see what no answer can change.
5. **A summary** of your choices and the generated rules. **Apply** writes the
   workspace's scope answers and sets the mode.

After you create a workspace, a notice offers the setup; it never starts by
itself. Re-run it from Settings at any time: it shows the current values and
changes only what you change. A scope you leave alone keeps its stored answer,
even when you switch the mode.

A workspace that has never run the setup has no generated rules and behaves as
before.

## The scopes

| Scope | Covers | Recommended | Answers |
|---|---|---|---|
| `read` | read files in the workspace, `git status/log/diff/show`, `gh pr/issue view` | allow | allow, ask |
| `write` | edit or create files in the task worktree, formatters | allow | allow, ask |
| `run` | tests, builds, linters and package scripts inside the worktree | allow | allow, ask |
| `git-local` | `git add`, `commit` (no amend), `switch`, `restore` on the task branch | allow | allow, ask |
| `git-remote` | push the task's own branch (never forced), open a PR | allow in Steward Mode, ask in Supervised | allow, ask |
| `network` | `curl`, `wget` | ask | allow, ask, deny |
| `packages` | `go get`, `bun add`, `npm install`, `pip install`, `cargo add` | ask | allow, ask, deny |
| `host` | system tools (`sudo`, `launchctl`, `kill`, `chmod`, `brew`, ...) and anything outside the worktree | ask | ask, deny |

- **allow** generates narrow allow rules: only the lead and peer seats (reading
  also covers validators and supervisors), the exact command, and
  `paths.within: ["{worktree}"]`. They match by seat role, so every profile named
  `lead-...` or `peer-...` is covered; a profile with no seat role still asks.
  `git push` allows only `origin {taskBranch}` and refuses the force and delete flags.
- **ask** generates ask rules for any seat and path. An ask rule beats an allow
  rule, so a request you chose to be asked about stays yours even in Steward Mode.
- **deny** generates deny rules.
- `host` has no allow: an allow rule must be limited to the worktree, and this
  scope is what leaves it.

`git stash` is not part of `git-local`: the `no-stash` floor refuses it.

## What cannot change

The floors are compiled in and stay in force whatever you answer: no stash,
no force push, no merge, tag or release, no install state or daemon changes,
no secrets in the transcript, no destructive commands outside the worktree,
no `curl | sh`, no `git add -A`, no self-approval, no catastrophic commands.
**Money and infra** (`docker`, `kubectl`, `terraform`, the cloud CLIs,
`gh release`) is always asked, in every mode, by an ask rule the setup adds to
every configured workspace. Setting a floor or `money-infra` as a scope is
refused.

The policy engine only judges requests while it is switched on
(`steward.policy.enabled` in `config.yaml`, see
[permissions-and-safety.md](permissions-and-safety.md)); generated rules are used
with, not instead of, your `policy.yaml`. If that file is invalid the engine runs
floor + ask and ignores the generated rules too.

## CLI

Antigravity ACP permission calls titled `MCP Tool <name>` retain the exact
MCP tool name in policy requests and audit rows, even when ACP marks the call
as `execute`. For example, a Human can allow `validation_get` for one seat:

```yaml
version: 1
rules:
  - id: agy-validation-read
    action: allow
    why: read validation status
    match:
      seats: [lead-agy]
      tool: validation_get
```

Use separate exact-name rules for `task_wait`, `task_status` and `task_logs`.
No MCP tool is allowed by default. A provider-qualified name must be matched
as supplied; a bare name does not establish a server identity. Shell command
input still takes precedence over an MCP title. Missing or malformed MCP
names keep the existing ask behavior. `smind policy audit --task <id>` shows
the tool name; `--json` also includes the matched rule's reason.

```
smind workspace permissions <id>                 print the scope table and the floors
smind workspace permissions <id> --rules         also print the generated rules
smind workspace permissions <id> <scope> <allow|ask|deny>   set one scope
```

Setting a scope stores the first-run defaults for the scopes you did not name,
so the whole table is in force. Only you can set a scope: the RPC
`workspace.permissions.apply` refuses agents, relay sessions and proxied
connections, and `smind workspace permissions <id> <scope> <value>` is a policy
floor for agents. `workspace.permissions.get` reads the table (and previews a
draft) for any non-agent caller.
