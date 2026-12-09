---
title: Codex
description: Set up Codex (codex-native) in sMind, configure CODEX_HOME instances, permission presets, OpenAI Responses endpoints, and plan usage windows.
summary: "This page explains how to run OpenAI Codex (codex-native) in sMind: installing the official Codex CLI, signing in with the CLI, configuring CODEX_HOME and permission modes, reading plan usage windows, and troubleshooting."
order: 28
---

# Codex

Codex (`codex-native`) is sMind's built-in integration for OpenAI's official `codex` CLI. sMind runs `codex app-server`, supports image attachments and mid-turn steering, discovers available models from the CLI, and reads Codex plan-usage windows without any separate sMind OAuth login.

## Install

Install the official Codex CLI so that `codex` is on the daemon's `PATH`. sMind does not install `codex` for you.

Check that sMind can find the binary:

```sh
smind account test codex-native
```

This checks that `codex` is on the daemon's `PATH` without making a model call.

## Sign in

Codex uses its own CLI login. sMind has no OpenAI OAuth login of its own and never stores your ChatGPT or Codex subscription tokens.

1. Run `codex` in a terminal and sign in with the CLI's own login flow.
2. Verify in **Settings → Providers → Codex** with **Test**, or run `smind account test codex-native`.

## Configure

### `CODEX_HOME` and multiple logins

Codex keeps its login and settings in `CODEX_HOME` (default `~/.codex`). Set a different directory for the base provider in **Settings → Providers → Codex** or in `config.yaml`:

```yaml
providers:
  codex-native:
    defaultModel: gpt-5.4
    env:
      CODEX_HOME: ~/.codex-work
```

To run another Codex login alongside the base provider, add an instance under `providers.custom` or via **Settings → Providers → Add instance**:

```yaml
providers:
  custom:
    - id: codex-alt
      label: Codex alt
      extends: codex-native
      env:
        CODEX_HOME: ~/.codex-alt
```

Log in once with `CODEX_HOME=~/.codex-alt codex` before running tasks on `codex-alt`.

### Models

sMind probes `codex app-server` to discover available models automatically. Set `providers.codex-native.defaultModel` in `config.yaml` to pin a default model, or leave it empty to use Codex's default.

For an OpenAI Responses-compatible custom endpoint (`endpoint.kind: openai-responses`), `models` is required because sMind does not discover models from custom endpoints; see [Compatible and local endpoints](compatible-endpoints.md).

### Permission modes

sMind maps two Codex presets onto `codex app-server`'s `approvalPolicy` and `sandbox` settings:

| Mode id | Label | Codex settings |
| --- | --- | --- |
| `auto` | Default permissions (default) | `approvalPolicy: "on-request"`, `sandbox: "workspace-write"` |
| `full-access` | Full access | `approvalPolicy: "never"`, `sandbox: "danger-full-access"` (auto-approves; human-only choice) |

Codex does not use the ACP `autoAccept` toggle.

## Usage and limits

- **Plan usage:** sMind shows Codex plan-usage windows (primary and secondary windows with used percentage, plan label and reset time) in **Settings → Usage → Plan usage**. sMind reads these passively from `account/rateLimits/updated` notifications during runs and on demand from `codex app-server`'s `account/rateLimits/read`.
- **Token usage:** Token counts reported by Codex runs appear in **Settings → Usage → Token usage**.

## Troubleshooting

- **`codex` not found:** Ensure `codex` is on the daemon's `PATH` and restart `smind` if you just installed it.
- **Chat-completions endpoint rejected:** Codex only speaks the OpenAI **Responses** API (`openai-responses`). For a vendor that only offers `/v1/chat/completions`, use OpenCode's `chat-completions-via-opencode` recipe instead; see [Compatible and local endpoints](compatible-endpoints.md).
- **Plan usage missing:** Confirm you are signed in with the `codex` CLI in the active `CODEX_HOME` and refresh in **Settings → Usage → Plan usage**.

## Related

- [Providers](../providers.md)
- [Compatible and local endpoints](compatible-endpoints.md)
- [Usage and limits](../usage-and-limits.md)
