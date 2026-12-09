---
title: Goose
description: Set up Goose CLI (goose) in sMind over native ACP, including install, goose configure, models, permission modes, and troubleshooting.
summary: "This page explains how to run Goose (goose) in sMind: installing block-goose-cli, configuring a model provider with goose configure, setting models and ACP modes, and troubleshooting."
order: 36
---

# Goose

Goose (`goose`) is a built-in native ACP provider. sMind launches `goose acp`, supports live permission mode switching and ACP `autoAccept`, and discovers models and session modes via ACP. sMind's Goose integration is marked unverified against a real login.

## Install

Install the official Goose CLI with Homebrew:

```sh
brew install block-goose-cli
```

Or install the binary from [block.github.io/goose](https://block.github.io/goose).

Check readiness:

```sh
smind account test goose
```

`account test` checks that `goose` is on the daemon's `PATH` and runs `goose --version` without making a model call.

## Sign in

Goose manages its own provider and API key configuration:

```sh
goose configure
```

Run `goose configure` in a terminal to choose a model provider and store its key. sMind does not manage Goose's credentials.

## Configure

### Models and `config.yaml`

sMind discovers Goose's models and modes from `goose acp` on first probe (with `NO_BROWSER=true`). To set a default model:

```yaml
providers:
  goose:
    defaultModel: <model-id>
```

### Instances

To run Goose with custom environment variables or a separate binary path, add an entry under `providers.custom` with `extends: goose`.

### Permission modes

Goose uses the session modes advertised by `goose acp` (defaulting to `default` before discovery) and supports sMind's ACP `autoAccept` toggle when selected by a human.

## Usage and limits

- **Token usage:** Token counts reported by ACP usage updates appear in **Settings → Usage → Token usage**.
- **Plan usage:** sMind does not show plan-usage windows for Goose.

## Troubleshooting

- **`goose` not found:** Confirm `goose` is on the daemon's `PATH` and run `smind account test goose`.
- **Provider not configured:** Run `goose configure` under the same OS user account that runs `smind`.
- **Reserved id error:** `goose` is a built-in provider id and cannot be used as the `id` of a `providers.custom` entry.

## Related

- [Providers](../providers.md)
- [Usage and limits](../usage-and-limits.md)
