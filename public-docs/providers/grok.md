---
title: Grok
description: Set up Grok (grok-native) in sMind using the Grok CLI headless stream, including sign-in, models, reasoning effort, permission modes, usage, and troubleshooting.
summary: "This page explains how to run Grok (grok-native) in sMind: installing the grok CLI, signing in through the CLI, configuring default models, reasoning effort and permission modes, reading token usage, and troubleshooting."
order: 38
---

# Grok

Grok (`grok-native`) is sMind's built-in integration for the `grok` CLI in headless NDJSON mode. sMind launches `grok -p - --output-format stream-json` with the prompt on stdin (not ACP), streams assistant text, thinking deltas and tool-call lifecycle events, and resumes sessions per chat with `--resume`.

> **Unverified against a live CLI:** `grok-native` has been tested against a fake executable only, not against a live Grok CLI login or API. This guide follows the daemon code rather than a live run.

## Install

Install the `grok` CLI on the machine running `smind` so that `grok` is on the daemon's `PATH`. sMind does not install `grok` for you.

Check that sMind can find the binary:

```sh
smind account test grok-native
```

`account test` checks that `grok` is on the daemon's `PATH`, prints the login hint (`Authenticate with the grok CLI outside smind`), and notes `not verified against a real login`. It never starts a run and makes no network call.

## Sign in

Grok uses the `grok` CLI's own login. sMind keeps no credentials for `grok-native` and has no browser OAuth login for it.

1. Authenticate with the `grok` CLI in a terminal using the CLI's own login flow.
2. Verify readiness in **Settings → Providers → Grok (native)** with **Test**, or run `smind account test grok-native`.

## Configure

### Models and reasoning effort

sMind does not discover a model list from `grok` automatically. Pick a model in the composer or on an agent profile, or set a default model in `config.yaml` (or with `smind config set providers.grok-native.defaultModel <model-id>`):

```yaml
providers:
  grok-native:
    defaultModel: <model-id>
```

When a model is set, sMind passes `--model <model-id>` to `grok`.

When a thinking level is set, sMind passes `--reasoning-effort <level>`. sMind accepts six values: `minimal`, `low`, `medium`, `high`, `xhigh`, and `max`. Actual model support is decided by the `grok` CLI.

The base `grok-native` provider has no launch-directory field in Settings.

### Permission modes

sMind passes the selected mode id unchanged to `--permission-mode`:

| Mode id | Label | Notes |
| --- | --- | --- |
| `default` | Ask (default) | Default permission mode |
| `acceptEdits` | Accept edits | |
| `plan` | Plan | |
| `auto` | Auto review | Auto-approving; human-only choice |
| `dontAsk` | Pre-approved tools only | |
| `bypassPermissions` | Always approve | Auto-approving; human-only choice |

Enabling auto-accept (for example `smind task send <taskId> grok-native "<prompt>" --auto-accept`) also passes `--always-approve`.

Because the headless stream is read-only NDJSON, sMind cannot answer interactive approval prompts or switch permission modes mid-turn; the `grok` CLI enforces its own native policy.

### Session resume

Each chat stores the `session_id` reported by the CLI stream and passes `--resume <session_id>` on later turns of that chat. Another chat or provider never reuses it. A failed resume fails the run rather than silently starting a fresh conversation.

## Usage and limits

- **Token usage:** When the CLI's terminal `result` event includes a `usage` object, sMind records per-invocation `inputTokens` (uncached input), `cacheReadTokens`, `cacheWriteTokens`, `outputTokens`, and `reasoningTokens` in **Settings → Usage → Token usage**. `smind task runs <taskId>` displays cache reads as `input/cache/output tok (in/cache/out)` when reported. Missing counts stay unknown (shown as a dash), and cost is not estimated.
- **Plan usage:** sMind does not show plan-usage windows for `grok-native`.

## Troubleshooting

- **`grok` not found:** Ensure the `grok` binary is on the `PATH` of the user or service running `smind`. A daemon started from a service or the desktop app may have a shorter `PATH` than your interactive shell. Restart the daemon after updating `PATH` and re-run `smind account test grok-native`.
- **CLI failed or exited without a result:** sMind discards raw `grok` stderr so prompts and credentials cannot leak into logs or events. Run `grok` directly in a terminal to see authentication or CLI errors.
- **Custom ACP `grok` vs built-in `grok-native`:** `grok-native` is separate from any custom ACP `grok` entry under `providers.custom`. `grok-native` is a reserved built-in id and cannot be used as the `id` of a `providers.custom` entry.
- **Unsupported features:** Image attachments, per-run MCP servers, orchestration tool policies, sMind's agent browser tool, and live mid-turn mode switching are not supported on `grok-native`.

## Related

- [Providers](../providers.md)
- [Usage and limits](../usage-and-limits.md)
- [Configuration reference](../configuration.md)
