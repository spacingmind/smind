# AGENTS.md

Repository protocol entrypoint for agents working in this repo.

## Project overview

See [README.md](README.md) for what smind is and how to build/run it.

## Workspace map

- `cmd/` — Go binary entrypoints (`cmd/smind` is the daemon).
- `internal/config` — config loading (`~/.smind/config.yaml`, `SMIND_HOME` override).
- `internal/server` — HTTP server: API routes + embedded web UI (`internal/server/dist`).
- `web/` — bun workspace root for the web UI (`web/packages/ui`, React + Vite).
- `macos/` — native macOS client trial (Swift package: `SmindKit` core, `SmindMac` SwiftUI/AppKit app); see `macos/README.md`.
- `docs/` — living topic docs (start at [docs/README.md](docs/README.md)): how the system works now, updated in the
  same PR as the code. New research notes (competitor/reference studies, pplx findings) go in
  `docs/research/local/` — gitignored, never committed; issues and docs may cite
  them as local-only.
- `refs/` — read-only reference clones of other projects for pattern lookup (see below).

- `.agents/skills/` (symlinked into `.claude/skills/`, pinned in `skills-lock.json`) — agent skills: frontend (`web-design-guidelines`, `vercel-composition-patterns`, `vercel-react-best-practices`, `frontend-design`, `anti-ui-slop` — design direction + render-and-inspect finish gate, `emil-design-eng` — interaction polish and animation decisions), mobile (`expo-*`, `sleek-design-mobile-apps`, `vercel-react-native-skills`), Go (`golang-*`), process (`plan`, `verify`, `diagnosing-bugs`, `writing-for-agents`, `retro`, `wizard`, `code-review`, `single-agent-loop` — audit/fold multi-agent setups), learning (`reflect`, `correct`, `principle-encode-lessons-in-structure`, `show-me-your-work`). Agents that don't auto-load skills should read the relevant `SKILL.md` before UI work.

## Workflow rules

**(a) Read-only questions.** Inspect the smallest relevant surface for the
question, then answer with evidence (file paths, line numbers, quoted code).
Don't guess at behavior you haven't read.

**(b) Bounded changes.** Make the smallest coherent change that satisfies the
request. Run only the tests of what you changed (`go test ./internal/<pkg>`, or
`SMIND_TEST_BASE=origin/develop scripts/test-affected.sh`). Full suites
(`task test`, `task lint`, `sh scripts/verify.sh`) are run by hand from time to
time, not for every change.

**(c) Specs.** A Feature issue or a written spec is optional. Use one when
work spans several people or sessions and the reader needs it. The PR still
updates the living docs that describe the changed behaviour.

**(d) Material ambiguity.** Pick the simplest option that can be undone, say
so in the PR, and go on. Ask the Human first only for a choice that is hard to
undo: stored data formats, security boundaries, public API removal, money,
releases.

**(e) Multi-agent work.** [docs/WORKSPACE_PROTOCOL.md](docs/WORKSPACE_PROTOCOL.md)
is an optional playbook. Two rules always apply: one owner per write scope,
and stop only the processes you started.

## Vendored process skills

`diagnosing-bugs`, `writing-for-agents`, `retro`, `wizard` and `code-review`
are vendored unmodified (MIT, see `NOTICE`); smind-specific meaning is mapped
here, never edited into the skill files:

- "issue tracker" means GitHub PRs and issues, with the Feature issue body as
  the spec source (what `code-review` calls the originating issue/spec).
- `GLOSSARY.md` is optional; when it is absent, skip it.
- `code-review`'s fixed point defaults to `origin/develop`.
- The vendor's repo-setup skill is not used; this section replaces it.

`reflect`, `correct`, `principle-encode-lessons-in-structure` and
`show-me-your-work` are vendored unmodified from pstack (MIT, see `NOTICE`),
together with its harness adapter at `.agents/docs/harness/claude-code.md`,
which their relative links point to. Their smind meaning:

- Upstream tool, path and model names map through that adapter. Steps that
  need a pstack skill not vendored here (`poteto-mode`, `unslop`, model rule
  files) are skipped; say so in one line.
- `reflect`: route each learning to a skill smind owns under `.agents/skills/`
  (`plan`, `adr`, `verify`, ...) and edit it in a PR. A learning about a
  vendored skill goes into this mapping, never into the skill file. A learning
  about using smind itself goes to `smind learn` as a proposal. Never edit a
  plugin cache.
- `correct`: "agent instruction file" is this `AGENTS.md`; keep its rule table
  in an `## Enforced rules` section here.
- `show-me-your-work`: its default location applies (`decisions.tsv`, or
  `.audit/<task-slug>.tsv`, in the task's worktree); both are gitignored.

## refs/

`refs/` holds local, read-only reference clones; see `refs/README.local.md` on your machine.

Day-to-day style (Go idioms, React/TS conventions) is enforced by linters
(`go vet`/`gofmt`, and ESLint/Prettier once added to `web/`), not by reading
refs/. Reach for refs/ when stuck on a specific hard pattern (routing,
worktree lifecycle, ACP wiring), or when a dependency's own docs are the
better source of truth.
