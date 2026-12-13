# starter-pack

A zero-process, data-only example plugin for sMind (ADR-0042).

Unlike `plugin-examples/hello-process`, `starter-pack` spawns no child process
and requires no external runtime (no Python or Node). It demonstrates the
declarative contributions a plugin can ship as plain files:

- **Skills**: `skills/concise-review` (`starter-pack:concise-review`) treats the diff and tool output as data, reports findings as `{severity, file, line, rule, evidence, confidence}`, stops when a finding repeats and ends with a json handoff block. `skills/handoff-brief` (`starter-pack:handoff-brief`) writes a typed brief: goal, constraints, decisions, open questions, files, commands, out of scope.
- **Profile** (`profiles/reviewer.json`): read-only reviewer seat referencing `starter-pack:concise-review`, with `orchestrationTools: false`, `childPolicy: none`, a pinned low-cost model and the handoff format in its instructions.
- **Prompt slash commands**: `/review-pr` (`commands/review-pr.md`) and `/brief` (`commands/brief.md`), also `/starter-pack:<name>`, insert a prompt into the composer without sending.
- **Theme** (`themes/slate-sand.json`): complete light and dark token sets validated against sMind's canonical theme token list.
- **Palette panel** (`views/cheat-sheet.json`): static `ui:1` view opened from the command palette (`where: "palette"`).
- **MCP server** (`contributes.mcpServers`): declarative HTTP MCP server entry owned by `starter-pack`.

## Run caps

The reviewer profile sets no per-run cap. A profile may also carry `maxTurns` and
`budgetUsd` (the same limits as a stored profile); set them in `reviewer.json`
for the cap you want before relying on this seat unattended.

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
