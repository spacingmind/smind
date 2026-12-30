# Optional tool sets

smind starts lean: tasks, chats, queues, follows, any provider and model. The
heavier workflows are options, off by default. User guide:
[public-docs/tools.md](../public-docs/tools.md).

- **Table.** `internal/toolsets` holds one row per set: id, title, summary, the
  bool config key and the MCP tools it adds. `smind tools`, `tools.list`, the
  `tools_list` MCP tool and Settings > Tools all read it.
- **Switch.** `tools.<name>` in `config.yaml` (plus the older
  `automations.enabled`). Writable through `config.set`, so
  it is Human-only and audited; `smind tools enable|disable` follows the rules of
  `smind config set` (`internal/permpolicy/humanonly.go`).
- **Live.** `toolsets.On(id)` reads the file on each call; while the file cannot
  be read, the last value read counts. The daemon asks through
  `runs.Registry.ToolOn`; a registry nobody wired (tests) has every set on but
  the ones below that lift a protection.
- **Web UI.** What belongs to a set that is off is not shown (`useToolSetOn`; a
  settings section names its set in `toolSet`). Hidden: the Goals and Automations
  sidebar rows and palette entries, Settings > Automations and > Memory, the
  Auto-enqueue panel, and a profile's Orchestration tools and Child policy
  (`seat-rules`). Data is kept, results on a task stay, and a direct link or open
  page still works. A daemon without `tools.list` shows everything. The list is
  re-read when the window gets focus because `smind tools` only edits the file.
- **Agents.** `smind mcp serve` asks `tools.list` when it starts, leaves out the
  tools of sets that are off, refuses their calls, and builds its instructions
  without them. An unanswered `tools.list` counts as all off. Validator
  and goal seats keep their fixed catalogue.
- **Behaviour.** Off also stops what a set does by itself: the goal runner,
  criteria, plans and digest; auto-enqueue; the builder gate; memory entries in a
  first prompt; knowledge indexing; capacity nudges and host-load notices; and the
  seat rules (`childPolicy`, `brief: required`, hidden orchestration tools, the
  exchange cap).
- **Never optional.** Without seat rules an agent may create a task under any
  parent of its own workspace, or none (`parentTaskId: 0`), and prompt any task.
  When its tree has a budget or a goal, it may do neither outside that tree
  (`runs.Registry.SpendEscapes`), whatever is on.

## Sets that lift a protection

Three rows have `Loosens` set. They add no workflow; on, a guard stops refusing.
`smind tools enable all` leaves them out, `ToolOn` is false for them on an
unwired registry, and `tools.list` sends `loosens` with the allowlist's `confirm`
sentence, which Settings > Tools shows before it turns one on.

| Set | On, agents may | Where | What still holds |
|---|---|---|---|
| `full-auto` | pick a mode that approves tool calls, or `autoAccept`, for a run | `runs.Registry.MayAutoApprove`, asked by `StartWhenBusy` and `run.setPermissionMode` | every other source is refused: plugins, paired hosts, automations (their templates have `automations.allowUnattendedModes`) |
| `any-workspace` | create tasks in another workspace (a root task unless a parent there is named) and read archived history outside their own tasks | `task.create`, `admitArchivedRead` | `SpendEscapes`; with `seat-rules` on, a new task stays under its creator |
| `auto-continue` | start a run on a chat whose last run a restart interrupted after it may have changed things; the hold is lifted for every source, plugins and paired hosts too | `chatHeldForHuman` | the daemon's own auto-resume still skips such a run |

`auto-continue` also frees prompts already queued on such a chat. They go out at
the next delivery pass (a run ends, the daemon starts), not at the switch.

To add a set: a row in `internal/toolsets`, its key in `ToolsConfig`, the config
allowlist and `knownKeys`, and a `ToolOn` check where its behaviour starts. Set
`Loosens` when it lifts a protection.
