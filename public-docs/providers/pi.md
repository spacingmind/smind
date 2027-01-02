---
title: Pi
description: Why Pi is not a built-in sMind provider, and how to add it through a community ACP adapter.
summary: "Pi's own CLI does not speak the Agent Client Protocol. This page says why sMind has no built-in Pi provider, and how to add a community ACP adapter under providers.custom."
order: 41
---

# Pi

Pi (`pi`, from [pi.dev](https://pi.dev)) is not a built-in provider. Its CLI speaks text, JSON, and its own RPC mode (`pi --mode rpc`). It does not speak the Agent Client Protocol. The Pi project does not ship an ACP command or an official adapter, and sMind does not add a protocol adapter of its own.

sMind only starts agents that speak ACP (or their own native protocol, for Claude Code, Codex, and Grok).

## A community adapter

Community packages speak ACP and launch `pi --mode rpc` underneath. One of them is [`@geohar/pi-acp`](https://www.npmjs.com/package/@geohar/pi-acp), which installs a `pi-acp` command. It is not the Pi project's own program, so look at it before you install it.

Install Pi, sign in with it, install the adapter, and add the adapter's command under `providers.custom`. The steps and the config are in [Provider recipes](../provider-recipes.md#pi-through-a-community-acp-adapter).

sMind has not checked the adapter against a real login.

## Related

- [Oh My Pi](omp.md): a separate CLI that does speak ACP (`omp acp`).
- [Provider recipes](../provider-recipes.md)
- [Providers](../providers.md)
