# Optional tool sets

smind starts lean: tasks, chats, queues, follows, any provider and model. The
heavier workflows are options, off by default. User guide:
[public-docs/tools.md](../public-docs/tools.md).

- **Table.** `internal/toolsets` holds one row per set: id, title, summary, the
  bool config key and the MCP tools it adds. `smind tools`, `tools.list`, the
  `tools_list` MCP tool and Settings > Tools all read it.
- **Switch.** `tools.<name>` in `config.yaml` (plus the older `learning.enabled`,
  `automations.enabled` and `steward.enabled`). Writable through `config.set`, so
  it is Human-only and audited; `smind tools enable|disable` follows the rules of
  `smind config set` (`internal/permpolicy/humanonly.go`).
- **Live.** `toolsets.On(id)` reads the file on each call; while the file cannot
  be read, the last value read counts. The daemon asks through
  `runs.Registry.ToolOn`; a registry nobody wired (tests) has every set on.
- **Agents.** `smind mcp serve` asks `tools.list` when it starts, leaves out the
  tools of sets that are off, refuses their calls, and builds its instructions
  without them. An unanswered `tools.list` counts as all off. Validator, steward
  and goal seats keep their fixed catalogue.
- **Behaviour.** Off also stops what a set does by itself: the goal runner,
  criteria, plans and digest; auto-enqueue; the builder gate; memory entries in a
  first prompt; knowledge indexing; capacity nudges and host-load notices; and the
  seat rules (`childPolicy`, `brief: required`, hidden orchestration tools, the
  exchange cap).
- **Never optional.** Without seat rules an agent may create a task under any
  parent of its own workspace, or none (`parentTaskId: 0`), and prompt any task.
  When its tree has a budget or a goal, it may do neither outside that tree
  (`runs.Registry.SpendEscapes`).

To add a set: a row in `internal/toolsets`, its key in `ToolsConfig`, the config
allowlist and `knownKeys`, and a `ToolOn` check where its behaviour starts.
