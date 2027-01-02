<p align="center">
  <img src="web/packages/ui/public/logo.png" width="96" alt="sMind logo" />
</p>

<h1 align="center">sMind</h1>

<p align="center"><strong>Space for your agents, freedom for you.</strong></p>

<p align="center">
  An AI Agent Orchestration Platform: agents run in your workspace, on
  your own provider accounts.
</p>

<p align="center">
  <a href="https://github.com/spacingmind/smind/actions/workflows/ci.yml"><img src="https://github.com/spacingmind/smind/actions/workflows/ci.yml/badge.svg" alt="CI" /></a>
  <a href="https://goreportcard.com/report/github.com/spacingmind/smind"><img src="https://goreportcard.com/badge/github.com/spacingmind/smind" alt="Go Report Card" /></a>
  <a href="LICENSE"><img src="https://img.shields.io/badge/License-AGPLv3-blue.svg" alt="License: AGPL v3" /></a>
</p>

<p align="center">
  <a href="https://www.spacingmind.com">Website</a> |
  <a href="https://www.spacingmind.com/docs">Docs</a> |
  <a href="https://app.spacingmind.com/">Web app</a> |
  <a href="#install">Install</a> |
  <a href="#what-you-can-do">Features</a>
</p>

<p align="center">
  <img src="docs/assets/readme-task.png" width="800" alt="A task in sMind: a prompt, the agent's steps and its answer" />
</p>

> **Status: early / pre-1.0.** The core daemon, CLI, and web UI are usable
> day to day, but expect rough edges and breaking changes before `v1`. Open work is
> tracked in GitHub issues.

## What sMind is

sMind is a self-hosted platform for running coding agents. It is one Go binary
that serves both the API and a web interface, and it spreads agent traffic
across your own provider accounts instead of a single shared pool. Each task
runs in its own isolated git worktree, so several agents can work on one
repository without stepping on each other. You use it from the web app, the
desktop app, the command line or a phone.

## Install

| Platform | Command or download | More |
| --- | --- | --- |
| macOS, Linux | `curl -fsSL https://www.spacingmind.com/install.sh \| sh` | [Pin a version, install as a service](public-docs/getting-started.md) |
| Windows | `irm https://raw.githubusercontent.com/spacingmind/smind/master/scripts/install.ps1 \| iex` | Needs Git for Windows; [details](public-docs/getting-started.md) |
| Desktop app | [Releases](https://github.com/spacingmind/smind/releases): macOS `.dmg` per architecture, Windows `-setup.exe` or `.msi` | macOS build is not notarized yet; [details](public-docs/getting-started.md) |
| Docker | `ghcr.io/spacingmind/smind` (amd64, arm64) | [Run the daemon in Docker](public-docs/running-the-daemon.md) |
| Mobile | Not published yet; build it from source | [Mobile and relay pairing](public-docs/mobile-and-relay.md) |
| From source | `go install github.com/spacingmind/smind/cmd/smind@latest` | [Getting started](public-docs/getting-started.md) |

## Get started

1. [Install](public-docs/getting-started.md) sMind.
2. Start the daemon and open <http://localhost:4648> in a browser:

   ```sh
   smind serve
   ```

3. Connect a provider under Settings → Providers: log in with the agent's own
   CLI, then check it with the Test button or `smind account test`. See
   [Providers](public-docs/providers.md).
4. Add a workspace (a folder; a git repository is the usual case) and create a
   task. In a git repository sMind gives the task its own worktree; in a folder
   without git the task runs directly in the folder. Send your prompt in the
   task's chat. See
   [Workspaces and tasks](public-docs/workspaces-and-tasks.md).

## What you can do

- **Run agents in parallel**: every task works in its own worktree, with
  chats, attachments and a prompt queue.
  [Workspaces and tasks](public-docs/workspaces-and-tasks.md)
- **Stay in control**: [permission modes](public-docs/scripting-and-permissions.md),
  a standing [permission policy](public-docs/permission-policy.md), one
  [inbox](public-docs/inbox.md) for everything that needs you, and
  fresh-context [validator](public-docs/validator-and-review.md) checks.
- **Work with git and pull requests**: publish branches, open pull requests,
  follow checks and review threads, stack sub-tasks.
  [Git and pull requests](public-docs/git-and-prs.md)
- **Spread load across accounts**: see plan usage windows per account, route
  around exhausted ones and fail over on rate limits.
  [Usage and limits](public-docs/usage-and-limits.md)
- **Orchestrate**: a Lead agent launches Peer agents as child tasks, with
  budgets and stall alerts. [Orchestration](public-docs/orchestration.md)
- **Automate**: start a task on a schedule or when a GitHub workflow fails
  ([automations](public-docs/automations.md)); drive sMind from scripts,
  another agent over [MCP](public-docs/scripting-and-permissions.md), or the
  [CLI](public-docs/cli-reference.md).
- **Reach it from anywhere**: desktop app, a phone paired through an
  end-to-end-encrypted relay ([mobile](public-docs/mobile-and-relay.md)), and
  [connected hosts](public-docs/hosts.md).
- **Extend**: plugins add MCP servers, skills, agent profiles, prompt
  commands and themes. [Plugins](public-docs/plugins.md)

## Supported agents

| Agent | How sMind runs it | Login |
| --- | --- | --- |
| Claude Code | the `claude` command | the CLI's own login |
| Codex | `codex app-server` | the CLI's own login |
| Grok (native) | `grok -p - --output-format stream-json` | the CLI's own login |
| GLM | `npx -y glm-acp-agent` (needs Node.js) | managed by GLM's own CLI |
| Kimi | `kimi acp` | a logged-in Kimi Code CLI, or a Kimi API key |
| OpenCode | `opencode acp` | the CLI's own login |
| GitHub Copilot | `copilot --acp` | the CLI's own login |
| Cline | `cline --acp` | the CLI's own login |
| Goose | `goose acp` | the CLI's own login |
| Cursor | `cursor-agent acp` | the CLI's own login |
| Antigravity | `agy acp` | the CLI's own login |
| Oh My Pi | `omp acp` | the CLI's own login |
| Mistral Vibe | `vibe-acp` | the CLI's own login |

Install each agent's own command first; sMind does not install it for you
(GLM downloads through `npx`). OpenCode is tested; Grok (native), GitHub
Copilot, Cline, Goose, Cursor, Antigravity, Oh My Pi and Mistral Vibe are supported but not yet
verified against a real login. Pi has no ACP mode, so it is not a built-in; see
[Pi](public-docs/providers/pi.md). Built-in recipes also point Claude Code or Codex at a
compatible chat-completions endpoint, including local model servers: you paste a
key, and a few recipes need a URL or a model id. See
[Providers](public-docs/providers.md) and
[Provider recipes](public-docs/provider-recipes.md).

## Privacy and data

- State stays on your machine in the sMind home (`~/.smind`, or `SMIND_HOME`):
  the database, `config.yaml` and the daemon log.
  [Configuration](public-docs/configuration.md),
  [Run the daemon](public-docs/running-the-daemon.md)
- Provider keys are stored write-only: after you set one, only a fingerprint
  is ever shown; the value never appears in `config.yaml`, logs or command
  lines. [Write-only secrets](public-docs/write-only-secrets.md)
- Old run history is trimmed to prompts, answers and summaries; for Claude
  Code and Codex runs, **Load full history** reads the complete turn back
  from the provider's own session file on the same machine, on request.
  [Troubleshooting](public-docs/troubleshooting.md)
- The phone relay is end-to-end encrypted: it forwards sealed bytes and cannot
  read your code, prompts or agent output.
  [Mobile and relay pairing](public-docs/mobile-and-relay.md)
- sMind has no telemetry or analytics. Its network use is the providers and
  git hosts you connect, update checks against GitHub releases, a push service
  only when a phone has notifications on, and a relay only if you configure
  one.
- The desktop apps check for updates on their own and ask before downloading.
  [Run the daemon](public-docs/running-the-daemon.md)

## Documentation

User documentation lives in [public-docs/](public-docs/index.md):

- [Getting started](public-docs/getting-started.md)
- [Providers](public-docs/providers.md)
- [Workspaces and tasks](public-docs/workspaces-and-tasks.md)
- [Git and pull requests](public-docs/git-and-prs.md)
- [Mobile and relay pairing](public-docs/mobile-and-relay.md)
- [Orchestration](public-docs/orchestration.md)
- [Scripting and permissions](public-docs/scripting-and-permissions.md)
- [Run the daemon](public-docs/running-the-daemon.md) (service, remote access, Docker, updates)
- [CLI reference](public-docs/cli-reference.md)
- [Configuration](public-docs/configuration.md)
- [Troubleshooting](public-docs/troubleshooting.md)

Architecture, decision records and plans for contributors are in
[docs/](docs/).

## Contributing

See [CONTRIBUTING.md](CONTRIBUTING.md) for the branching model, Conventional
Commits convention, spec-driven development practice, and how to build and
test from source.

To run a development build on your own machine, fetch the branch and run
`smind update --from-source origin/develop` from your checkout. It builds the
ref in its own build worktree, backs up the installed binary and the
database, drains the daemon, swaps the binary, restarts the daemon from a
login shell and rolls back if the new one is not healthy. Add `--app` on
macOS to rebuild the desktop app too (skipped while the app is open).

## License

[AGPL-3.0](LICENSE)
