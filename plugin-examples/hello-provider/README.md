# hello-provider

A tiny plugin-contributed ACP provider for smind. Python 3, standard library only, no network, no model, no build step.

| Piece | What it shows |
|---|---|
| `contributes.providers[]` | one provider, registered as `hello-provider/echo` |
| `acp.command` | `python3` plus a one-line loader that runs the installed `agent.py` |
| `models` / `modes` | a static model list and two permission modes, default `ask` |
| `agent.py` | newline-delimited JSON-RPC 2.0 ACP: `initialize`, `session/new`, then `session/prompt` streaming `Hello, ` and `world!` before `stopReason: end_turn` |

The agent runs with its working directory set to the task worktree, and a relative `agent.py` argument would be looked up there. A command path has to be a clean relative path that contains a slash (`bin/agent`), so a file at the plugin root cannot be argv[0]. The manifest starts `python3` (looked up on the fixed PATH) and the `-c` loader walks up from the private `HOME` to the installed plugin directory and runs `agent.py`. That `HOME` is `<smind home>/plugins/hello-provider/data/providers/echo/home` after `plugin install`. `plugin link` does not copy `agent.py` next to that data directory, so install this example; do not link it. Leave `inheritHome` unset, or `HOME` is your real home and the loader cannot find the script.

Try it (plugins must be on: `plugins.enabled: true` in `config.yaml`):

```sh
smind plugin install plugin-examples/hello-provider
smind plugin enable hello-provider
```

Enable prints the consent summary and asks you to confirm. For this plugin that summary says code runs as you, and it lists one ACP provider:

```text
Runs code:    YES, as you, with your files and credentials
ACP provider: hello-provider/echo: python3 -c <loader>
May call:     nothing
```

A non-interactive shell does not confirm on its own. Pass `--yes` only after you have read that summary.

Send a prompt to the namespaced id (replace `<taskId>` with a task you already have):

```sh
smind task send <taskId> hello-provider/echo "say hello"
```

The reply is the two chunks `Hello, ` and `world!`, then the turn ends. The same id is what you pick in the provider list while the plugin is enabled.

If plugins are off, or this plugin is disabled or removed, a send to `hello-provider/echo` is refused before anything starts. The authoring guide's [Plugin-contributed providers](../../public-docs/plugins-authoring.md#plugin-contributed-providers) section is the manifest reference.
