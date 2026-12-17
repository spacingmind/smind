# board-sync

A process plugin for smind. Python 3, standard library only.

It keeps a GitHub Project board in step with pull requests:

- an issue that an open pull request closes (`Fixes #N`, `Closes #N` or
  `Resolves #N` in the title or body) moves to **In Progress**;
- a closed issue moves to **Done**.

The plugin asks smind for nothing (no capability). It reads the repository and
writes the Project through the GitHub API with the token you set, so it can do
exactly what that token can, and nothing smind can. Every move is logged
(`smind plugin logs board-sync`) and appended to `audit.jsonl` in the plugin's
data directory.

| Piece | What it does |
|---|---|
| `settings` | `repo` (owner/name), `projectOwner` (empty: the repository owner), `project` (the number in the Project URL), `token`, the two status names, `pollSeconds` (0 turns polling off) |
| `contributes.rpc` `planMoves` | the rule alone: `{issues, pulls}` in, `{moves}` out, no network |
| `contributes.rpc` `sync` | reads open pull requests and recently closed issues and applies the moves; `{"dryRun": true}` only plans |

An issue that is not on the Project, or a status name the Project does not have,
is skipped and reported in the result.

```sh
smind plugin install plugin-examples/board-sync
smind plugin enable board-sync
```
