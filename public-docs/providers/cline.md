---
title: Cline
description: Set up Cline CLI (cline) in sMind over native ACP, including install, authentication, models, permission modes, and troubleshooting.
summary: "This page explains how to run Cline (cline) in sMind: installing the Cline CLI, authenticating with cline auth or CLINE_API_KEY, configuring models and ACP modes, and troubleshooting."
order: 35
---

# Cline

Cline (`cline`) is a built-in native ACP provider. sMind launches `cline --acp`, supports live permission mode switching and ACP `autoAccept`, and discovers models and session modes via ACP. sMind's Cline integration is marked unverified against a real login.

## Install

Install the official Cline CLI:

```sh
npm i -g cline
```

Check readiness:

```sh
smind account test cline
```

`account test` checks that `cline` is on the daemon's `PATH` and runs `cline --version` without making a model call.

## Sign in

Cline uses its own provider configuration and authentication:

- Run `cline auth` in a terminal to configure your model provider and key, or
- Provide `CLINE_API_KEY` via the daemon's environment or a provider instance's write-only secret.

sMind does not manage Cline's login.

## Configure

### Models and `config.yaml`

sMind discovers Cline's models and modes from `cline --acp` on first probe (with `NO_BROWSER=true`). To set a default model:

```yaml
providers:
  cline:
    defaultModel: <model-id>
```

### Instances

To store `CLINE_API_KEY` write-only in sMind for a dedicated Cline instance, add an entry under `providers.custom`:

```yaml
providers:
  custom:
    - id: cline-work
      label: Cline work
      extends: cline
      env:
        CLINE_API_KEY: { secret: cline-work-key }
```

### Permission modes

Cline uses the session modes advertised by `cline --acp` (defaulting to `default` before discovery) and supports sMind's ACP `autoAccept` toggle when selected by a human.

## Usage and limits

- **Token usage:** Token counts reported by ACP usage updates appear in **Settings → Usage → Token usage**.
- **Plan usage:** sMind does not show plan-usage windows for Cline.

## Troubleshooting

- **`cline` not found:** Ensure `npm i -g cline` placed `cline` on the daemon's `PATH` and restart `smind` if needed.
- **Authentication errors:** Re-run `cline auth` from the same user account running `smind`, or verify `CLINE_API_KEY` is set on the instance.
- **Reserved id error:** `cline` is a built-in provider id and cannot be used as the `id` of a `providers.custom` entry.

## Related

- [Providers](../providers.md)
- [Write-only secrets](../write-only-secrets.md)
