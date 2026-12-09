---
title: GLM
description: Set up GLM in sMind via the recommended Z.AI GLM recipe on Claude Code or the built-in glm ACP provider, including Z.AI plan usage windows.
summary: "This page explains how to run GLM in sMind: using the recommended zai-glm recipe with Claude Code (including the Z.AI plan usage meter) or the built-in glm ACP provider, plus configuration, rate limits, and troubleshooting."
order: 32
---

# GLM

sMind supports GLM in two ways:

1. **Recommended — `zai-glm` recipe (Claude Code harness):** Runs Claude Code against Z.AI's Anthropic-compatible endpoint (`https://api.z.ai/api/anthropic`) using a write-only Z.AI API key stored in sMind. This is the default way to add a GLM login and includes Z.AI plan-usage windows.
2. **Built-in `glm` provider (ACP):** Runs `npx -y glm-acp-agent` via Node.js. It stays available for compatibility, manages its own login externally via its CLI, and has no Z.AI usage meter.

## Install

- **For `zai-glm`:** Install the official Claude Code CLI (`claude`); see [Claude Code](claude-code.md).
- **For built-in `glm`:** Install Node.js so `npx` is on the daemon's `PATH` (`npx -y glm-acp-agent` downloads the agent on demand). Check readiness with:

```sh
smind account test glm
```

## Sign in

- **For `zai-glm`:** Open **Settings → Providers → Add from recipe → Z.AI GLM Coding Plan** and paste your Z.AI API key. sMind stores the key write-only in `smind.db` (mapped to `ANTHROPIC_AUTH_TOKEN`, never written to `config.yaml`). See [Write-only secrets](../write-only-secrets.md).
- **For built-in `glm`:** Authenticate through the GLM CLI outside sMind. sMind keeps no credential for built-in `glm` and **Settings → Providers → GLM** shows **Managed externally via CLI**.

## Configure

### `zai-glm` recipe instance

The `zai-glm` recipe configures a Claude Code instance with:

- Endpoint: `https://api.z.ai/api/anthropic` (`ANTHROPIC_AUTH_TOKEN` from secret store)
- Default models: `glm-5.3` (default) and `glm-5.3-flash`
- Private `CLAUDE_CONFIG_DIR` under `<SMIND_HOME>/providers/<id>/claude` (does not touch `~/.claude` unless `inheritClaudeConfig: true` is set)
- `WebSearch` disallowed (third-party endpoints lack hosted search)
- Vendor profile `vendor: zai` (recognises Z.AI's UTC+8 reset phrasing on 429s without affecting `claude-native`)

You can edit models, disallowed tools or `Use ~/.claude` in **Settings → Providers → `<instance>`** or with `smind provider update`.

### Built-in `glm` turn limit

To cap how many turns one prompt may take on the built-in `glm` ACP provider, set `agents.glm.maxTurns` (1 to 10000) in `config.yaml`:

```yaml
agents:
  glm:
    maxTurns: 40
```

### Permission modes

- `zai-glm` uses Claude Code's permission modes (`acceptEdits` default, `default`, `plan`, `bypassPermissions`; `auto` is disabled by default on third-party gateway instances).
- Built-in `glm` uses ACP session modes advertised by `glm-acp-agent` plus the ACP `autoAccept` toggle.

## Usage and limits

- **Plan usage (`zai-glm`):** sMind fetches Z.AI plan usage windows and reset times using the instance's stored API key and displays them in **Settings → Usage → Plan usage**. See [Z.AI usage meter](../zai-usage-meter.md).
- **Rate limits (`zai-glm`):** A Z.AI 429 puts only that instance on cooldown until its UTC+8 reset, leaving other providers running.
- **Token usage:** Both `zai-glm` and built-in `glm` record reported token counts in **Settings → Usage → Token usage**.

## Troubleshooting

- **`npx` not found (built-in `glm`):** Install Node.js and confirm `npx` is on the daemon's `PATH`.
- **Z.AI usage meter shows "no API key set":** Open **Settings → Providers → `<zai-glm instance>`** and set or replace the key under **Keys**.
- **`ANTHROPIC_API_KEY` vs `ANTHROPIC_AUTH_TOKEN`:** Z.AI's Anthropic endpoint uses `ANTHROPIC_AUTH_TOKEN`; the `zai-glm` recipe sets this automatically.

## Related

- [Providers](../providers.md)
- [Provider recipes](../provider-recipes.md)
- [Z.AI usage meter](../zai-usage-meter.md)
- [Write-only secrets](../write-only-secrets.md)
