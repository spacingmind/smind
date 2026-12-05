# AGENTS.md

Repository protocol entrypoint for agents working in this repo.

## Project overview

See [README.md](README.md) for what smind is and how to build/run it.

## Workspace map

- `cmd/` — Go binary entrypoints (`cmd/smind` is the daemon).
- `internal/config` — config loading (`~/.smind/config.yaml`, `SMIND_HOME` override).
- `internal/server` — HTTP server: API routes + embedded web UI (`internal/server/dist`).
- `web/` — bun workspace root for the web UI (`web/packages/ui`, React + Vite).
- `docs/` — living topic docs (start at [docs/README.md](docs/README.md)): how the system works now, updated in the
  same PR as the code. `docs/decisions/` is a frozen archive of ADRs (history, no new ones); `docs/plans/` is retired.
  New research notes (competitor/reference studies, pplx findings) go in
  `docs/research/local/` — gitignored, never committed; issues and docs may cite
  them as local-only.
- `refs/` — read-only reference clones of other projects for pattern lookup (see below).

- `.agents/skills/` (symlinked into `.claude/skills/`, pinned in `skills-lock.json`) — agent skills: frontend (`web-design-guidelines`, `vercel-composition-patterns`, `vercel-react-best-practices`, `frontend-design`, `anti-ui-slop` — design direction + render-and-inspect finish gate, `emil-design-eng` — interaction polish and animation decisions), mobile (`expo-*`, `sleek-design-mobile-apps`, `vercel-react-native-skills`), Go (`golang-*`), process (`plan`, `adr`, `verify`, `diagnosing-bugs`, `writing-for-agents`, `retro`, `wizard`, `code-review`, `single-agent-loop` — audit/fold multi-agent setups, notes in `docs/plans/completed/single-loop/`), learning (`reflect`, `correct`, `principle-encode-lessons-in-structure`, `show-me-your-work`). Agents that don't auto-load skills should read the relevant `SKILL.md` before UI work.

## Workflow rules

**(a) Read-only questions.** Inspect the smallest relevant surface for the
question, then answer with evidence (file paths, line numbers, quoted code).
Don't guess at behavior you haven't read.

**(b) Bounded changes.** Make the smallest coherent change that satisfies the
request. Run `task test` and `task lint` before considering the change done (`sh scripts/verify.sh` runs them with a PASS / FAIL / INCONCLUSIVE result; INCONCLUSIVE, such as a missing tool or no network, is never "done": see the `verify` skill).

**(c) Multi-session work — spec in a GitHub Feature issue.** Before
implementation starts, open a Feature issue (`.github/ISSUE_TEMPLATE/feature_request.yml`)
whose body is the spec: problem, acceptance criteria, named test scenarios,
decisions for the Human, out of scope. See the `plan` skill. Progress goes in
issue comments, not in commits or files. The PR says `Fixes #N` and updates, in
the same PR, the living docs under `docs/` that describe the changed behaviour.
Bugs use the Bug form, chores the Other form; blank issues are disabled.

**(d) Material ambiguity.** If a choice materially affects architecture (data
model, routing behavior, public API shape, etc.) and is not already described
in the living docs, STOP: open a Discussion in the **Proposals** category
(`.github/DISCUSSION_TEMPLATE/proposals.yml`) and wait for the Human to accept
or decline it there. Do not decide architecture unilaterally. An accepted
proposal becomes a Feature issue that links the Discussion, and its outcome is
written into the relevant living doc. See the `adr` skill. Discussions has
three categories: **Announcements** (maintainers post releases), **Q&A**
(questions) and **Proposals** (design and architecture proposals; the only one
where the Human accepts or declines).

**Old folders.** `docs/decisions/` is a frozen archive: do not add ADRs; code
comments may keep citing `ADR-NNNN`. `docs/plans/` is retired: do not add or
edit plans there; open issues instead. Existing plans move to
`docs/plans/completed/` and keep a header pointing at their issue.

**(e) Multi-agent work.** When work is delegated (Human/Steward → Lead →
optional Peers), follow [docs/WORKSPACE_PROTOCOL.md](docs/WORKSPACE_PROTOCOL.md):
complexity-point sizing, one owner per write scope, the brief and the Peer's
json handoff block (`status` done/blocked/failed), explicit accept/reject, and
process safety (isolated sandboxes; kill only the PIDs you started).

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
- `show-me-your-work`: keep the trail in the gitignored `docs/research/local/`
  (for example `docs/research/local/trails/<topic>.tsv`), never `/tmp`;
  commit it only when a PR reviewer needs it.

## refs/

`refs/` holds local, read-only reference clones; see `refs/README.local.md` on your machine.

Day-to-day style (Go idioms, React/TS conventions) is enforced by linters
(`go vet`/`gofmt`, and ESLint/Prettier once added to `web/`), not by reading
refs/. Reach for refs/ when stuck on a specific hard pattern (routing,
worktree lifecycle, ACP wiring), or when a dependency's own docs are the
better source of truth.
