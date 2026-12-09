---
title: OpenCode
description: Set up OpenCode (opencode) in sMind over native ACP, including install, permissions, custom chat-completions endpoints, and troubleshooting.
summary: "This page explains how to run OpenCode (opencode) in sMind: installing the official CLI, signing in or using built-in free models, how sMind enforces permission prompts, chat-completions instances, and troubleshooting."
order: 29
---

# OpenCode

OpenCode (`opencode`) is a built-in native ACP provider. sMind launches `opencode acp`, supports image attachments, live permission mode switching and ACP `autoAccept`, and discovers models and modes from OpenCode itself.

## Install

Install the official OpenCode CLI:

```sh
npm i -g opencode-ai
```

Or on macOS with Homebrew:

```sh
brew install sst/tap/opencode
```

Check readiness:

```sh
smind account test opencode
```

`account test` verifies that `opencode` is on the daemon's `PATH` and checks `opencode --version` without making a model call.

## Sign in

- OpenCode's built-in free models work with no login required.
- For your own provider API keys, run `opencode providers login` in a terminal or configure OpenCode's own config files. sMind does not manage OpenCode's login.

## Configure

### Permissions and launch environment

By default, OpenCode auto-allows shell and edit tools. When sMind starts `opencode acp`, it sets environment variables so sMind's permission cards stay in the loop:

- `OPENCODE_DISABLE_AUTOUPDATE=1`
- `OPENCODE_PERMISSION={"bash":"ask","edit":"ask"}`
- `OPENCODE_CONFIG_CONTENT={"permissions":[{"action":"shell","resource":"*","effect":"ask"},{"action":"edit","resource":"*","effect":"ask"}]}`

Because OpenCode is an ACP provider, you can also enable sMind's `autoAccept` option per run when a human approves it, or switch between modes advertised by OpenCode.

### Models and `config.yaml`

sMind discovers OpenCode's models and session modes on first probe (with `NO_BROWSER=true`). To pin a default model:

```yaml
providers:
  opencode:
    defaultModel: <model-id>
```

### Chat-completions instances

sMind can also run an isolated OpenCode instance against any OpenAI chat-completions endpoint (`endpoint.kind: chat-completions`) using the `chat-completions-via-opencode` recipe or `providers.custom`. The instance gets its own private XDG home under `<SMIND_HOME>/providers/<id>/opencode`, ignores the repository's `opencode.json`, and keeps the API key in sMind's write-only secret store. See [Compatible and local endpoints](compatible-endpoints.md).

## Usage and limits

- **Token usage:** When OpenCode reports token counts in ACP usage updates, sMind records them in **Settings → Usage → Token usage**.
- **Plan usage:** sMind does not show plan-usage windows for OpenCode.

## Troubleshooting

- **Sessions do not resume after a daemon restart:** Keep the same `HOME` and XDG data directory across daemon restarts so OpenCode can find its session store.
- **No models listed yet:** OpenCode models are discovered lazily on first probe. Verify `opencode --version` works on the daemon's `PATH` and run `smind account test opencode`.
- **Reserved id error:** `opencode` is a built-in provider id and cannot be used as the `id` of a `providers.custom` entry. Rename any custom entry to a different id.

## Related

- [Providers](../providers.md)
- [Compatible and local endpoints](compatible-endpoints.md)
- [Provider recipes](../provider-recipes.md)
