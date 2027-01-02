---
title: Mistral Vibe
description: Set up Mistral Vibe (vibe-acp) in sMind over native ACP, including install, sign-in, models, permission modes, and troubleshooting.
summary: "This page explains how to run Mistral Vibe in sMind: installing the Vibe CLI, signing in with vibe, and launching the official vibe-acp adapter."
order: 40
---

# Mistral Vibe

Mistral Vibe is a built-in native ACP provider. The Vibe package ships `vibe` and `vibe-acp`. sMind launches `vibe-acp`, supports live permission mode switching and ACP `autoAccept`, and discovers models and session modes via ACP. sMind's Mistral Vibe integration is marked unverified against a real login.

## Install

Install the official Vibe CLI. The installer puts both `vibe` and `vibe-acp` on your `PATH`:

```sh
curl -LsSf https://mistral.ai/vibe/install.sh | bash
```

Check readiness:

```sh
smind account test mistral-vibe
```

`account test` checks that `vibe-acp` is on the daemon's `PATH` and runs `vibe-acp --version` without making a model call. A missing `vibe-acp` is reported as not installed. sMind does not start `vibe-acp` at daemon startup.

## Sign in

Vibe manages its own login. Run `vibe` once and sign in, or set `MISTRAL_API_KEY` for the user that runs the daemon. `vibe-acp` uses that same setup. sMind does not manage Vibe's credentials.

## Configure

### Models and `config.yaml`

sMind discovers Vibe's models and modes from `vibe-acp` on first probe (with `NO_BROWSER=true`). To set a default model:

```yaml
providers:
  mistral-vibe:
    defaultModel: <model-id>
```

### Instances

To run Vibe with custom environment variables or a separate binary path, add an entry under `providers.custom` with `extends: mistral-vibe`.

### Permission modes

Mistral Vibe uses the session modes advertised by `vibe-acp` (defaulting to `default` before discovery) and supports sMind's ACP `autoAccept` toggle when selected by a human.

## Usage and limits

- **Token usage:** Token counts reported by ACP usage updates appear in **Settings → Usage → Token usage**.
- **Plan usage:** sMind does not show plan-usage windows for Mistral Vibe.

## Troubleshooting

- **`vibe-acp` not found:** Confirm `vibe-acp` is on the daemon's `PATH` and run `smind account test mistral-vibe`.
- **Not signed in:** Run `vibe` under the same OS user account that runs `smind`, or set `MISTRAL_API_KEY` there.
- **Reserved id error:** `mistral-vibe` is a built-in provider id and cannot be used as the `id` of a `providers.custom` entry.

## Related

- [Providers](../providers.md)
- [Usage and limits](../usage-and-limits.md)
