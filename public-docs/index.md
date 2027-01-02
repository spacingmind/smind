---
title: sMind documentation
description: What smind is and where to read next.
summary: "sMind is an AI Agent Orchestration Platform, delivered as one Go binary with a web app, desktop app, command line and mobile access. This page is for developers who run coding agents every day and want them on their own machine under their own accounts."
order: 1
---

# smind

## What smind is

sMind is an AI Agent Orchestration Platform. It is one Go binary
that serves both the API and a web interface, and it spreads agent traffic
across your own provider accounts instead of a single shared pool. Each task
runs in its own isolated git worktree, so several agents can work on one
repository without stepping on each other. You use it from the web app, the
desktop app, the command line or a phone.

It is for developers who run coding agents every day and want them on their own
machine or server, under their own accounts, with a clear view of what each
agent is doing and what it costs.

## Where to read next

- [Getting started](getting-started.md): install smind, start the daemon, create your first workspace and task.
- [Providers](providers.md): log in the coding agents sMind runs — Claude Code, Codex, Grok, GLM, Kimi, OpenCode, GitHub Copilot, Cline, Goose, Cursor, Antigravity, Oh My Pi and Mistral Vibe.
- [Provider recipes](provider-recipes.md): add a login for Z.AI, DeepSeek, OpenRouter or a local model server from a built-in template.
- [Why a provider or model is greyed out](model-picker-gates.md): the Signed out, Plan used up, Cooling down, Not in plan and Unsupported labels, and which ones block a send.
- [Dictation](dictation.md): speak into the prompt box through a transcription service you choose.
- [Write-only secrets](write-only-secrets.md): how provider keys are stored, what you can see afterwards and what is not protected.
- [Workspaces and tasks](workspaces-and-tasks.md): the daily workflow, chats, attachments and the queue.
- [Git and pull requests](git-and-prs.md): branches, publishing, updating from base and opening pull requests.
- [Mobile and relay pairing](mobile-and-relay.md): pair a phone, what end-to-end encryption protects, push notifications.
- [Orchestration](orchestration.md): run a Lead that launches Peers, with budgets, alerts and permission rules.
- [The validator seat and review rows](validator-and-review.md): a fresh-context check of a commit against a contract, and its verdicts in the inbox.
- [Inbox](inbox.md): one list of permissions, verdicts, reviews, failed runs and stalled work that need you, on the web and on a phone.
- [Scripting and permissions](scripting-and-permissions.md): drive agents from scripts, permission modes, the MCP server.
- [Permission policy](permission-policy.md): answer routine permission requests from a file, with a fixed floor of always-denied commands.
- [Run the daemon](running-the-daemon.md): run it as a service, reach it from other devices, Docker, updates, backups.
- [Usage and limits](usage-and-limits.md): what your accounts have used and what happens at a rate limit.
- [Z.AI usage meter](zai-usage-meter.md): the 5-hour and weekly windows of a Z.AI coding plan.
- [CLI reference](cli-reference.md): every `smind` command.
- [Troubleshooting](troubleshooting.md): fix a daemon that will not start, login problems and reconnects.
- [Configuration reference](configuration.md): the keys in `config.yaml` and their defaults.
- [Plugins](plugins.md): install MCP servers, skills, profiles, commands, themes and plugin processes, and see what they do first.
- [Writing a plugin](plugins-authoring.md): the manifest reference, capabilities, hooks, RPCs and a worked example.
- [Automations](automations.md): start a task on a schedule or when a workflow fails.
- [Connected hosts](hosts.md): pair two daemons and choose which direction works.
- [The agent browser](browser.md): let an agent open and read pages on your machine, per workspace, with a permission card for each step.

## How the docs are organised

The pages are listed in reading order: first orientation and install, then
daily work, then mobile and orchestration, then reference pages you look things
up in. Each page stands on its own and links to the pages it relies on. Commands
are shown in copy-pasteable blocks; run `smind help` for the everyday
commands of the version you have installed, or `smind help --all` for all of them.
