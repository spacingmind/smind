---
title: Kimi
description: Set up Kimi (kimi) in sMind using Kimi Code CLI over ACP or a Kimi API key, plus configuration, permission modes, and troubleshooting.
summary: "This page explains how to run Kimi (kimi) in sMind: installing the official Kimi Code CLI, signing in with /login or storing a Kimi API key, configuring models and modes, and troubleshooting."
order: 31
---

# Kimi

Kimi (`kimi`) is a built-in ACP provider. sMind launches `kimi acp`, supports live permission mode switching and ACP `autoAccept`, and discovers models and modes from the Kimi Code CLI.

## Install

Install the official Kimi Code CLI ([`MoonshotAI/kimi-code`](https://github.com/MoonshotAI/kimi-code)):

On macOS / Linux:

```sh
curl -fsSL https://code.kimi.com/kimi-code/install.sh | bash
```

On Windows (PowerShell):

```powershell
irm https://code.kimi.com/kimi-code/install.ps1 | iex
```

The older Python `kimi-cli` is archived and no longer supported by sMind.

## Sign in

You have two options:

1. **Kimi Code CLI login:** Run `kimi` once in a terminal and log in with `/login`. sMind does not perform that login.
2. **Kimi API key stored in sMind:** Register an API key on stdin (sMind has no browser login for Kimi):

```sh
smind account add kimi work < kimi-key.txt
```

Pass `--base-url <url>` if you use a different API address.

Check readiness:

```sh
smind account test kimi
```

For `kimi`, `account test` checks for a stored, unexpired credential without making a network call.

## Configure

### Models and `config.yaml`

sMind discovers models and modes from `kimi acp`. To set a default model:

```yaml
providers:
  kimi:
    defaultModel: <model-id>
```

The base `kimi` provider has no launch-directory field. To point Claude Code at Moonshot's Anthropic-compatible endpoint instead, see the `kimi-moonshot` recipe in [Provider recipes](../provider-recipes.md) (note that its Claude Code base URL is inferred and unverified).

### Permission modes

Kimi uses ACP session modes advertised by `kimi acp` (defaulting to `default` before discovery) and supports sMind's ACP `autoAccept` toggle when selected by a human.

## Usage and limits

- **Token usage:** Token counts reported by Kimi runs appear in **Settings → Usage → Token usage**.
- **Plan usage:** sMind does not currently show plan-usage windows for Kimi.

## Troubleshooting

- **`kimi` not found or wrong CLI installed:** Confirm you installed Kimi Code CLI (`MoonshotAI/kimi-code`) and not the archived Python `kimi-cli`, and that `kimi` is on the daemon's `PATH`.
- **`account test kimi` fails:** Add a Kimi API key with `smind account add kimi <name>` or verify your Kimi Code CLI login by running `kimi` directly.

## Related

- [Providers](../providers.md)
- [Provider recipes](../provider-recipes.md)
- [Write-only secrets](../write-only-secrets.md)
