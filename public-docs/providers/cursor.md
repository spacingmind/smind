---
title: Cursor
description: Set up Cursor CLI (cursor) in sMind over native ACP, including minimum version, login, models, permission modes, and troubleshooting.
summary: "This page explains how to run Cursor (cursor) in sMind: installing cursor-agent (2026 build or newer), signing in with cursor-agent login or CURSOR_API_KEY, configuring models and modes, and troubleshooting."
order: 33
---

# Cursor

Cursor (`cursor`) is a built-in native ACP provider. sMind launches `cursor-agent acp`, supports live permission mode switching and ACP `autoAccept`, and discovers models and session modes via ACP. Note that sMind's Cursor integration is marked unverified against a real login.

## Install

Install the official Cursor CLI (`cursor-agent`), version **2026.01.01 or newer**:

```sh
curl https://cursor.com/install -fsS | bash
```

Earlier builds (such as `2025.09.18`) do not include the `acp` subcommand, and `smind account test cursor` reports that the CLI is too old.

Check readiness:

```sh
smind account test cursor
```

`account test` checks that `cursor-agent` is on the daemon's `PATH` and checks `cursor-agent --version` without making a model call.

## Sign in

Cursor requires a paid Cursor account and manages its own authentication:

- Run `cursor-agent login` in a terminal, or
- Export `CURSOR_API_KEY` in the daemon's environment (or pass it through an instance's `env` with `{secret: ...}` or `{passthrough: true}`).

sMind has no Cursor OAuth login of its own.

## Configure

### Models and `config.yaml`

Models and modes are discovered from `cursor-agent acp` on first probe (with `NO_BROWSER=true`). To set a default model:

```yaml
providers:
  cursor:
    defaultModel: <model-id>
```

### Instances

To run Cursor with a separate stored API key or custom environment without touching the daemon's global environment, add an instance under `providers.custom` with `extends: cursor` and reference a write-only secret for `CURSOR_API_KEY`:

```yaml
providers:
  custom:
    - id: cursor-work
      label: Cursor work
      extends: cursor
      env:
        CURSOR_API_KEY: { secret: cursor-work-key }
```

### Permission modes

Cursor uses the session modes advertised by `cursor-agent acp` (defaulting to `default` before discovery) and supports sMind's ACP `autoAccept` toggle when approved by a human.

## Usage and limits

- **Token usage:** Token counts reported by ACP usage updates appear in **Settings → Usage → Token usage**.
- **Plan usage:** sMind does not show plan-usage windows for Cursor.

## Troubleshooting

- **Version too old / missing `acp` subcommand:** Upgrade `cursor-agent` to a 2026 build (`2026.01.01` or newer) and run `smind account test cursor`.
- **Unverified notice in `account test`:** `smind account test cursor` notes that Cursor has not been verified against a real login; this is informational and does not block runs.
- **Reserved id error:** `cursor` is a built-in provider id and cannot be used as the `id` of a `providers.custom` entry.

## Related

- [Providers](../providers.md)
- [Write-only secrets](../write-only-secrets.md)
