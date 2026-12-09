---
title: GitHub Copilot
description: Set up GitHub Copilot CLI (copilot) in sMind over native ACP, including install, login, models, permission modes, and troubleshooting.
summary: "This page explains how to run GitHub Copilot (copilot) in sMind: installing @github/copilot, signing in with /login, configuring models and ACP permission modes, and troubleshooting."
order: 34
---

# GitHub Copilot

GitHub Copilot (`copilot`) is a built-in native ACP provider. sMind launches `copilot --acp`, supports live permission mode switching and ACP `autoAccept`, and discovers models and session modes via ACP. GitHub Copilot's ACP support is a public preview, and sMind's integration is marked unverified against a real login.

## Install

Install the official GitHub Copilot CLI:

```sh
npm i -g @github/copilot
```

Check readiness:

```sh
smind account test copilot
```

`account test` checks that `copilot` is on the daemon's `PATH` and runs `copilot --version` without making a model call.

## Sign in

GitHub Copilot requires a paid GitHub Copilot plan and manages its own login:

1. Run `copilot` once in a terminal.
2. Complete authentication with `/login`.

sMind has no GitHub Copilot OAuth login of its own.

## Configure

### Models and `config.yaml`

sMind discovers GitHub Copilot's models and modes from `copilot --acp` on first probe (with `NO_BROWSER=true`). To set a default model:

```yaml
providers:
  copilot:
    defaultModel: <model-id>
```

### Instances

To run an alternate Copilot configuration (for example with custom environment variables or a different binary path), add an entry under `providers.custom` with `extends: copilot`.

### Permission modes

GitHub Copilot uses the session modes advertised by `copilot --acp` (defaulting to `default` before discovery) and supports sMind's ACP `autoAccept` toggle when selected by a human.

## Usage and limits

- **Token usage:** Token counts reported by ACP usage updates appear in **Settings → Usage → Token usage**.
- **Plan usage:** sMind does not show plan-usage windows for GitHub Copilot.

## Troubleshooting

- **`copilot` not found:** Confirm `@github/copilot` is installed globally and its bin directory is on the daemon's `PATH`.
- **ACP preview issues:** Make sure `@github/copilot` is up to date and supports `--acp` (`copilot --acp --help`), and verify you have signed in via `/login` inside `copilot`.
- **Reserved id error:** `copilot` is a built-in provider id and cannot be used as the `id` of a `providers.custom` entry.

## Related

- [Providers](../providers.md)
- [Usage and limits](../usage-and-limits.md)
