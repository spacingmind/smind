---
title: Antigravity
description: Set up Google Antigravity CLI (antigravity) in sMind over native ACP, including minimum version, login, permission modes, plan usage, and troubleshooting.
summary: "This page explains how to run Antigravity (antigravity) in sMind: installing agy 1.5.1 or newer, signing in with agy acp --login, configuring models and permission modes, viewing plan usage buckets, and troubleshooting."
order: 30
---

# Antigravity

Antigravity (`antigravity`) is a built-in native ACP provider. sMind launches `agy acp`, supports live mode switching, per-model thinking options, ACP `autoAccept`, and reads Antigravity plan-usage buckets from the CLI.

## Install

Install the official Antigravity CLI (`agy`) version **1.5.1 or newer** from [antigravity.google/docs/getting-started](https://antigravity.google/docs/getting-started?tab=cli). Earlier versions restrict model access for ACP clients, and `smind account test antigravity` flags versions older than 1.5.1.

Check readiness:

```sh
smind account test antigravity
```

## Sign in

Antigravity manages its own login through `agy`:

```sh
agy acp --login
```

sMind never stores Antigravity credentials. Note that SSH sessions may use a separate token file from the OS keyring; sign in from the same environment where `smind` runs.

## Configure

### Models and thinking options

sMind discovers Antigravity's models, per-model thinking options and session modes via ACP when probing `agy acp` (with `NO_BROWSER=true`). To set a default model in `config.yaml`:

```yaml
providers:
  antigravity:
    defaultModel: <model-id>
```

### Permission modes

- **Default:** Keeps sMind's permission cards in the loop for tool approvals.
- **`full-access` (Full access):** Opt-in mode that maps onto Antigravity's `default` wire mode while auto-approving ACP permission requests without asking. Only a human may select an auto-approving mode.

### Instances

To run a second Antigravity configuration (for example with custom environment variables or a different binary path), add an entry under `providers.custom` with `extends: antigravity`.

## Usage and limits

- **Plan usage:** sMind shows Antigravity model-group usage buckets and reset times in **Settings → Usage → Plan usage** by running `agy usage --json`.
- **Token usage:** Token counts reported by ACP usage updates appear in **Settings → Usage → Token usage**.

## Troubleshooting

- **Version too old:** `smind account test antigravity` requires `agy` 1.5.1 or newer. Upgrade `agy` and re-test.
- **Not signed in over SSH:** If `smind` runs in a headless or SSH session where the OS keyring is locked, run `agy acp --login` inside that session so `agy` writes its token file where the daemon can read it.
- **Reserved id error:** `antigravity` is a built-in provider id and cannot be used as the `id` of a `providers.custom` entry.

## Related

- [Providers](../providers.md)
- [Usage and limits](../usage-and-limits.md)
