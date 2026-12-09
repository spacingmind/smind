---
title: Compatible and local endpoints
description: Connect sMind to third-party APIs, gateways, and local model servers using Claude Code, Codex, OpenCode recipes, or custom ACP agents.
summary: "This page explains how to connect sMind to Anthropic-compatible APIs, OpenAI Responses APIs, OpenAI chat-completions endpoints, local servers (Ollama, LM Studio, LiteLLM), and custom ACP agents."
order: 37
---

# Compatible and local endpoints

sMind has no model proxy of its own. Instead, you connect third-party APIs, gateways, and local model servers by running one of the built-in CLI harnesses against that endpoint — either through a built-in recipe in **Settings → Providers → Add from recipe** or via `providers.custom` in `config.yaml`.

## Which harness to pick

| Endpoint protocol | Harness | Built-in recipes |
| --- | --- | --- |
| Anthropic Messages API | Claude Code (`claude-native`) | `zai-glm`, `qwen-dashscope`, `deepseek`, `kimi-moonshot`, `minimax`, `openrouter`, `ollama`, `lm-studio`, `litellm`, `anthropic-compatible` |
| OpenAI Responses API (`/v1/responses`) | Codex (`codex-native`) | `openai-responses-compatible` |
| OpenAI Chat Completions API (`/v1/chat/completions`) | OpenCode (`opencode`) | `chat-completions-via-opencode` |
| Custom Agent Client Protocol binary | ACP (`runner: acp`) | Configure directly under `providers.custom` with `command` |

## Install

Install the official CLI for the harness you pick:

- **Claude Code harness:** install `claude` ([Claude Code](claude-code.md)).
- **Codex harness:** install `codex` ([Codex](codex.md)).
- **OpenCode harness:** install `opencode` ([OpenCode](opencode.md)).

## Sign in and secrets

API keys for compatible endpoints are stored write-only in sMind's secret store (`smind.db`), never inline in `config.yaml`:

- In **Settings → Providers → Add from recipe**, paste the key into the password field (leave it empty for keyless local servers such as Ollama or LM Studio).
- For hand-written `providers.custom` entries, reference keys with `{ secret: <name> }` or `{ passthrough: true }` in `env`, then manage stored keys under **Settings → Providers → `<instance>` → Keys**. See [Write-only secrets](../write-only-secrets.md).

## Configure

### Local servers (Ollama and LM Studio)

Both Ollama (`http://localhost:11434`) and LM Studio (`http://localhost:1234`) ship as Claude Code recipes:

1. Start your local server and pull a model that supports tool calls (Ollama recommends 64k+ context).
2. Open **Settings → Providers → Add from recipe**, choose **Ollama (local)** or **LM Studio (local)**, and enter at least one model id.
3. No key is required by default (LM Studio users with "Require Authentication" turned on can set a key under **Keys** after adding).

### Gateways and hosted compatible endpoints

- **Anthropic-compatible (`claude-native`):** Every Claude Code recipe uses an isolated `CLAUDE_CONFIG_DIR` under `<SMIND_HOME>/providers/<id>/claude`, disallows `WebSearch` (third-party endpoints lack hosted search), and hides the thinking control when the endpoint cannot turn thinking off (`thinking: hidden`).
- **OpenAI Responses (`codex-native`):** Set `endpoint.kind: openai-responses`, `endpoint.baseUrl`, and an explicit `models` list. The instance gets an isolated `CODEX_HOME` under `<SMIND_HOME>/providers/<id>/codex`. Codex rejects `chat-completions` endpoints at load time.
- **OpenAI Chat Completions (`opencode`):** Set `endpoint.kind: chat-completions`, `endpoint.baseUrl` (`https`, or loopback `http` for local servers), `models`, and optional `SMIND_OPENCODE_API_KEY: { secret: api-key }`. The instance runs in a private directory under `<SMIND_HOME>/providers/<id>/opencode` and ignores repository `opencode.json`.
- **Custom ACP binary:** Omit `extends` and specify `command` (plus optional `args`, `env`, `models`, `modes`, and `acp.supportsMcpServers: false`); see [Providers](../providers.md#custom-acp-providers).

### Permission modes

Instances inherit the permission modes of their harness:

- **Claude Code instances:** `acceptEdits` (default), `default`, `plan`, `bypassPermissions`. Claude's `auto` mode is disabled by default on third-party gateways because gateways usually lack Anthropic's classifier; a human may opt in per instance with `allowGatewayAuto`.
- **Codex instances:** `auto` (default) and `full-access`.
- **OpenCode / custom ACP:** ACP permission prompts stay enabled (`OPENCODE_PERMISSION` asks on shell and edit), plus optional human-selected `autoAccept`.

## Usage and limits

- **Token usage:** Reported token counts appear under the instance id in **Settings → Usage → Token usage** (grouped by **Provider**).
- **Plan usage:** Only Z.AI (`zai-glm`) has a built-in plan-usage meter ([Z.AI usage meter](../zai-usage-meter.md)). Other compatible and local endpoints report token usage only.
- **Rate limits:** Instances with `vendor: zai` recognise Z.AI's UTC+8 reset phrasing; other compatible endpoints use generic 429 cooldown detection without a reset time.

## Troubleshooting

- **Inline key rejected on load:** Move the key out of `config.yaml` into a `{ secret: <name> }` reference and set the value in **Settings → Providers → `<instance>` → Keys**.
- **Plain `http://` base URL refused on OpenCode:** Non-loopback chat-completions endpoints require `https://` so API keys are not sent in cleartext.
- **Model not found / 400 error:** Custom endpoints do not auto-discover models. Ensure the `models` list matches the exact model ids expected by your server or gateway (for LiteLLM, match `config.yaml` without `[1m]`).
- **Editing an instance:** Update models, disallowed tools, or `Use ~/.claude` live from **Settings → Providers → `<instance>`** or with `smind provider update`.

## Related

- [Providers](../providers.md)
- [Provider recipes](../provider-recipes.md)
- [Write-only secrets](../write-only-secrets.md)
- [Z.AI usage meter](../zai-usage-meter.md)
