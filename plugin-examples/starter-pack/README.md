# starter-pack

A zero-process, data-only example plugin for sMind (ADR-0042).

Unlike `plugin-examples/hello-process`, `starter-pack` spawns no child process
and requires no external runtime (no Python or Node). It demonstrates the
declarative contributions a plugin can ship as plain files:

- **Skill** (`skills/concise-review/SKILL.md`): delivered to agent runs as `starter-pack:concise-review`.
- **Profile** (`profiles/reviewer.json`): read-only reviewer seat referencing `starter-pack:concise-review`.
- **Prompt slash command** (`commands/review-pr.md`): `/review-pr` (or `/starter-pack:review-pr`) inserts a review checklist into the composer without sending.
- **Theme** (`themes/slate-sand.json`): complete light and dark token sets validated against sMind's canonical theme token list.
- **Palette panel** (`views/cheat-sheet.json`): static `ui:1` view opened from the command palette (`where: "palette"`).
- **MCP server** (`contributes.mcpServers`): declarative HTTP MCP server entry owned by `starter-pack`.

## Try it

```sh
smind plugin install plugin-examples/starter-pack
smind plugin enable starter-pack --yes
smind plugin show starter-pack
```

Clean up:

```sh
smind plugin disable starter-pack
smind plugin remove starter-pack
```
