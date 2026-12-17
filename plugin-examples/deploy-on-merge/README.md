# deploy-on-merge

A process plugin for smind. Python 3, standard library only.

It watches one GitHub pull request. When the pull request has merged, it puts
one text-only notice in your Inbox:

> [plugin deploy-on-merge] PR #42 merged into develop

The notice says the update is yours to run (`smind update --from-source`). The
plugin never runs it, or any other command: it asks for `ui.notify` only, and a
notice has no button or action that smind would carry out. You decide when to
update; resolve the row when you have.

| Piece | What it does |
|---|---|
| `capabilities` `ui.notify` | lets the plugin call `inbox.notify {key, title, body}` |
| `settings` | `repo` (owner/name), `pr`, an optional read-only `token`, `pollSeconds` (0 turns polling off) |
| `contributes.rpc` `check` | checks now; with `{"pull": {...}}` it checks that object instead of asking GitHub |

The notice key is `merged:<number>:<merge commit>`, so polling again adds
nothing new. Once the pull request has merged the plugin stops polling.

```sh
smind plugin install plugin-examples/deploy-on-merge
smind plugin enable deploy-on-merge      # shows what runs and the ui.notify capability
```

Then set `repo` and `pr` on the Plugins page.
