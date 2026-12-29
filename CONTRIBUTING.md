# Contributing

Thanks for your interest in `smind`. This is a small, early-stage project
(1-2 maintainers, no formal governance) — the process below is
intentionally lightweight.

## Building and testing locally

```sh
task build      # build the web UI, then the smind binary (bin/smind)
task test       # the whole suite (affected-only when SMIND_TEST_BASE is set, as scripts/verify.sh does)
task lint       # go vet + gofmt check
```

Tests have tiers (unit, integration, e2e): see [docs/testing.md](docs/testing.md). A test
that starts a process or a server calls `testutil.Integration(t)` (Go) or is named
`*.int.test.ts[x]` (web); `go test -short` and `vitest --project unit` run only the fast
tier, and drift guards fail a unit test that spawns a process.

While developing:

```sh
task dev        # daemon + web UI with hot reload (one Ctrl+C)
task dev:go     # run the Go daemon with hot reload
task dev:web    # run the Vite dev server, proxying /healthz to :4648
task docs:cli   # regenerate the CLI summary in public-docs/cli-reference.md
```

Each task gets a fresh git worktree with no `node_modules`.
[`scripts/task-setup.sh`](scripts/task-setup.sh) is a sample workspace setup
script for this repo that installs `web/` and `mobile/`; register it with
`smind workspace setup set <workspaceId> --setup-file scripts/task-setup.sh`.

User documentation lives in `public-docs/`; `task test` checks its links,
front matter, forbidden strings and `smind ...` commands (see
`cmd/smind/docs_drift_test.go`). `docs/` is for contributors (decision
records, plans). The same pages are published as a static site (VitePress,
config in `docs-site/`, `task docs:site` builds it locally): every page needs
`title`, `description`, `summary` and `order` front matter, and `task test`
checks that each one is in the generated `llms.txt`.

The desktop updater: `daemon_survives_app_update`
(`desktop/src-tauri/src/daemon_survival_test.rs`) proves a managed daemon keeps
its pid, port and in-flight terminal across an app update; run it against a
real daemon with `SMIND_REAL_DAEMON_BIN=<built smind> cargo test --lib daemon_survi`.
The updater's signing key is the repository secret `TAURI_SIGNING_PRIVATE_KEY`,
used only by the release build.

Tests and harnesses never listen beyond loopback: any listener a test, test
helper or harness script opens names its host (`127.0.0.1` or `[::1]`), never
`:0`, `:port` or `0.0.0.0`. A process listening on every interface makes Windows
Defender Firewall (and the macOS application firewall) ask the person at the
keyboard to allow it, and leaves a rule behind for each freshly built test
binary. `internal/hygiene` fails the build on a wildcard or host-less listen
address outside a reviewed allow-list. The one test that needs a daemon beyond
loopback (`TestServeDirectConnectionEndToEnd`, "from the LAN address") runs only
on CI or with `SMIND_TEST_LAN=1`; the guard behaviour it exercises is also
covered in-process in `internal/server/direct_test.go`.

Before opening a PR, run the tests of what you changed: `go test ./internal/<pkg>`,
or `SMIND_TEST_BASE=origin/develop scripts/test-affected.sh`. The full
`task build && task test && task lint` sequence is run by hand from time to
time, not for every PR.

## Branching model

- **`develop` is the single integration branch.** Base your feature/fix
  branch on `develop` and open your PR against `develop`.
- **Releases happen on `develop`.** release-please opens
  `chore(develop): release X.Y.Z` PRs against `develop` (version bump +
  changelog from Conventional Commits); merging one creates the `vX.Y.Z`
  tag + GitHub Release, builds the binaries, and attaches them.
- **`master` is a read-only pointer to the latest release** — the
  release workflow fast-forwards it to each release tag. Never open PRs
  against it and never push to it directly.
- Don't push tags by hand; the release PR is the only path to a tag.

### History (why this shape)

The earlier model — a release-only `master` promoted from `develop`,
synced back by a workflow — broke twice for real: the v0.6.0→v0.7.0
metadata clobber (PR #135/#136/#137), and then a structural stall:
sync-develop's own merge commits made `develop` impossible to
rebase-merge onto master (whose ruleset only allowed rebase), forcing a
125-commit squash promotion that left release-please blind ("No user
facing commits") with 187 commits stuck unreleased. The guards that
existed only patched the first failure. Single-branch releases remove
the failure mode instead of guarding it: the release commit lands on
`develop` and can't be clobbered by a promotion that no longer exists.

## Conventional Commits

PRs are squash-merged, so **the PR title becomes the commit message that
lands in the repo's history** — and eventually, when `develop` is released
into `master`, the changelog entry `release-please` generates. PR titles
must follow [Conventional Commits](https://www.conventionalcommits.org/):

- `feat: ...` — a new feature
- `fix: ...` — a bug fix
- `feat!: ...` or a `BREAKING CHANGE:` footer — a breaking change
- `chore: ...`, `docs: ...`, `ci: ...`, `test: ...` — maintenance work
  release-please excludes from the changelog

Individual commits on your feature branch don't need to follow this
strictly, but the PR title does — it feeds the release PR's version
bump and the changelog.

Before 1.0 the bump is (`release-please-config.json`):

- `fix:` and `feat:` raise the patch version (0.29.0 → 0.29.1);
- a breaking change (`!` or `BREAKING CHANGE:`) raises the minor version
  (0.29.1 → 0.30.0);
- `chore:`, `docs:`, `ci:` and `test:` alone cut no release.

## Specs for nontrivial changes

A spec is optional (see `AGENTS.md`, rule (c)). Use one when work spans
several people or sessions and the reader needs it: a Feature issue or a
written spec with concrete acceptance criteria. Update the living docs under
`docs/` in the same PR when behaviour changes. Small, self-contained fixes
don't need one — use your judgment.

If a change materially affects the data model, routing behavior, the
`/ws` wire protocol, or public API shape, pick the simplest option that can
be undone, say so in the PR, and ask the Human first only for a choice that is
hard to undo — see `AGENTS.md` rule (d).

## Opening a PR

- Target `develop`, not `master`.
- Give the PR a Conventional Commits-style title.
- Fill out the PR template checklist.
