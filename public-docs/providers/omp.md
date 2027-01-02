---
title: Oh My Pi
description: Set up Oh My Pi (omp) in sMind over native ACP, including install, omp setup, models, permission modes, and troubleshooting.
summary: "This page explains how to run Oh My Pi (omp) in sMind: installing the omp CLI, signing in with omp setup, setting models and ACP modes, and troubleshooting."
order: 42
---

# Oh My Pi

Oh My Pi (`omp`) is a built-in native ACP provider. sMind launches `omp acp`, supports live permission mode switching and ACP `autoAccept`, and discovers models and session modes via ACP. sMind's Oh My Pi integration is marked unverified against a real login.

## Install

Install the official Oh My Pi CLI:

```sh
curl -fsSL https://omp.sh/install | sh
```

Or with Homebrew: `brew install can1357/tap/omp`.

Check readiness:

```sh
smind account test omp
```

`account test` checks that `omp` is on the daemon's `PATH` and runs `omp --version` without making a model call. A missing `omp` is reported as not installed. sMind does not start `omp` at daemon startup.

## Sign in

Oh My Pi manages its own provider and credentials:

```sh
omp setup
```

Run `omp setup` in a terminal to choose a model provider and sign in. sMind does not manage Oh My Pi's credentials.

## Configure

### Models and `config.yaml`

sMind discovers Oh My Pi's models and modes from `omp acp` on first probe (with `NO_BROWSER=true`). To set a default model:

```yaml
providers:
  omp:
    defaultModel: <model-id>
```

### Instances

To run Oh My Pi with custom environment variables or a separate binary path, add an entry under `providers.custom` with `extends: omp`.

### Permission modes

Oh My Pi uses the session modes advertised by `omp acp` (defaulting to `default` before discovery) and supports sMind's ACP `autoAccept` toggle when selected by a human.

## Usage and limits

- **Token usage:** Token counts reported by ACP usage updates appear in **Settings → Usage → Token usage**.
- **Plan usage:** sMind does not show plan-usage windows for Oh My Pi.

## Troubleshooting

- **`omp` not found:** Confirm `omp` is on the daemon's `PATH` and run `smind account test omp`.
- **Provider not configured:** Run `omp setup` under the same OS user account that runs `smind`.
- **No `acp` subcommand:** Upgrade Oh My Pi. Current builds start an ACP server with `omp acp` (also `omp --mode acp`). An older build that has only RPC mode cannot be used as this provider.
- **Reserved id error:** `omp` is a built-in provider id and cannot be used as the `id` of a `providers.custom` entry.

## Related

- [Providers](../providers.md)
- [Pi](pi.md): Pi itself has no ACP mode.
- [Usage and limits](../usage-and-limits.md)
