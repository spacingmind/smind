---
title: Claude Code
description: Set up Claude Code (claude-native) in sMind, configure separate config directories, permission modes, models, and check usage and troubleshooting.
summary: "This page explains how to run Claude Code (claude-native) in sMind: installing the official CLI, signing in through Claude Code itself, configuring models, permission modes and separate config directories, and what usage data sMind tracks."
order: 27
---

# Claude Code

Claude Code (`claude-native`) is sMind's built-in integration for Anthropic's official `claude` CLI. sMind launches `claude` headlessly per turn, streams tool calls and permission prompts into the sMind UI, and supports image attachments, live permission mode switching, mid-turn steering and interruption, and learned-skill projection.

## Install

Install the official Claude Code CLI on the machine running `smind`, following Anthropic's installation instructions so that `claude` is on the daemon's `PATH`. sMind does not install `claude` for you.

Check that sMind can find the CLI:

```sh
smind account test claude-native
```

This checks that `claude` is on the daemon's `PATH` without making a model call or touching the network.

## Sign in

Claude Code uses its own CLI login. sMind has no Anthropic OAuth login of its own and never stores your Claude Code subscription credentials.

1. Run `claude` in a terminal and complete its login flow.
2. Verify readiness in **Settings → Providers → Claude Code** with **Test**, or run `smind account test claude-native`.

## Configure

### Config directory and multiple logins

Claude Code stores its login and settings in `CLAUDE_CONFIG_DIR` (default `~/.claude`). To use a different login for the base provider, set it in **Settings → Providers → Claude Code** or in `config.yaml`:

```yaml
providers:
  claude-native:
    defaultModel: sonnet
    env:
      CLAUDE_CONFIG_DIR: ~/.claude-work
```

To run two logins side by side (each with its own sessions, usage and cooldowns), add a provider instance under `providers.custom` or via **Settings → Providers → Add instance**:

```yaml
providers:
  custom:
    - id: claude-work
      label: Claude work
      extends: claude-native
      env:
        CLAUDE_CONFIG_DIR: ~/.claude-work
```

Log in once with `CLAUDE_CONFIG_DIR=~/.claude-work claude` before starting runs on `claude-work`.

### Models

Set a default model under `providers.claude-native.defaultModel` (or leave it empty to use Claude Code's own default). On an instance, set `models` to replace the catalog or `additionalModels` to add model ids to it; see [Providers](../providers.md#provider-instances).

### Permission modes

sMind exposes Claude Code's own `--permission-mode` modes:

| Mode id | Label | Behaviour |
| --- | --- | --- |
| `acceptEdits` | Accept file edits (default) | Approves edit-focused tools without prompting; asks before shell and other tools. |
| `default` | Always ask | Prompts for permission the first time a tool is used. |
| `plan` | Plan mode | Analyze the codebase without executing tools or edits. |
| `auto` | Auto mode | Uses Anthropic's model classifier to review permission prompts automatically. Unavailable when `CLAUDE_CODE_USE_BEDROCK` or `CLAUDE_CODE_USE_VERTEX` is set, and disabled by default on third-party gateway instances unless `allowGatewayAuto` is opted in. |
| `bypassPermissions` | Bypass | Skips all permission prompts. Only a human may select auto-approving modes. |

Claude Code does not use the ACP `autoAccept` toggle; pick one of the modes above instead. Mode switches apply live during a session.

## Usage and limits

- **Token usage:** sMind records input, cached, output and reasoning tokens plus estimated USD cost from Claude Code's stream output in **Settings → Usage → Token usage**. Because subscription plans are not billed per token, cost is marked as an API-price estimate.
- **Plan usage:** sMind shows Claude Code plan-usage windows passively in **Settings → Usage → Plan usage**. During a normal `claude` run sMind reads the `rate_limit_event` messages that the official Claude CLI already emits in its stream-json output and merges them by window (for example 5-hour and weekly). sMind makes no extra network requests, no HTTP probe, and reads no credentials from `~/.claude` or `CLAUDE_CONFIG_DIR`. Before the first run emits an event, the card shows that usage updates automatically during Claude runs. Windows survive a daemon restart until their reset time passes.
- **Rate limits:** When a run hits a Claude rate limit, sMind detects the CLI error and places that provider or instance on cooldown.

## Troubleshooting

- **`claude` not found:** Ensure the `claude` binary is on the `PATH` of the user and service running `smind`. Restart the daemon after updating your shell `PATH`.
- **Wrong account used:** Check **Settings → Providers → Claude Code** to see which `CLAUDE_CONFIG_DIR` is active (`set in smind`, `from the daemon's environment`, or `CLI default`) and verify the directory exists.
- **`auto` mode disabled on a custom endpoint:** Third-party gateways usually do not implement Anthropic's safety classifier. Use `acceptEdits` or `default`, or enable `allowGatewayAuto` on the instance if your gateway supports it.
- **Compatible endpoints:** To point Claude Code at Z.AI, DeepSeek, OpenRouter, Ollama, LM Studio, LiteLLM or another Anthropic-compatible server, see [Compatible and local endpoints](compatible-endpoints.md).

## Related

- [Providers](../providers.md)
- [Compatible and local endpoints](compatible-endpoints.md)
- [Usage and limits](../usage-and-limits.md)
