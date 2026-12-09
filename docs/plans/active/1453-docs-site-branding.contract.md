---
v: 1
milestone: "docs-site: logo/download navigation and hidden Cloudflare AI Search branding (#1453, PR #1450)"
base: origin/develop
planRef: "https://github.com/spacingmind/smind/issues/1453"
acs:
  - id: AC1
    text: "Header logo, footer logo (lp-logo) and DownloadButton navigate full-page to https://spacingmind.com and /download: logoLink, the lp-logo anchor and the download anchors carry target: '_self', defeating VitePress's same-origin SPA interception inside /docs/."
    covers: { commands: [docs_site_tests, mut_header_logo_target, mut_footer_logo_target] }
  - id: AC2
    text: "<search-modal-snippet> (AiSearchNav.vue) and <chat-bubble-snippet> (AiChatBubble.vue) set hide-branding=\"true\", hiding the 'Powered by Cloudflare AI Search' footer."
    covers: { commands: [docs_site_tests, mut_search_hide_branding, mut_bubble_hide_branding] }
commands:
  - id: docs_site_tests
    run: npm --prefix docs-site test
    timeoutSec: 300
  - id: mut_header_logo_target
    run: >-
      cd docs-site || exit 1; perl -0pi -e "s/target: '_self'//" .vitepress/config.mts; node --test --test-name-pattern='same-origin landing links' scripts/docs-site.test.mjs; rc=$?; git checkout -- .vitepress/config.mts; test $rc -ne 0
    timeoutSec: 300
  - id: mut_footer_logo_target
    run: >-
      cd docs-site || exit 1; perl -0pi -e "s/href: SITE, target: '_self', class: 'lp-logo'/href: SITE, class: 'lp-logo'/" .vitepress/theme/index.ts; node --test --test-name-pattern='same-origin landing links' scripts/docs-site.test.mjs; rc=$?; git checkout -- .vitepress/theme/index.ts; test $rc -ne 0
    timeoutSec: 300
  - id: mut_search_hide_branding
    run: >-
      cd docs-site || exit 1; perl -0pi -e "s/hide-branding', 'true'/hide-branding', 'false'/" .vitepress/theme/AiSearchNav.vue; node --test --test-name-pattern='ai search components hide' scripts/docs-site.test.mjs; rc=$?; git checkout -- .vitepress/theme/AiSearchNav.vue; test $rc -ne 0
    timeoutSec: 300
  - id: mut_bubble_hide_branding
    run: >-
      cd docs-site || exit 1; perl -0pi -e "s/hide-branding', 'true'/hide-branding', 'false'/" .vitepress/theme/AiChatBubble.vue; node --test --test-name-pattern='ai search components hide' scripts/docs-site.test.mjs; rc=$?; git checkout -- .vitepress/theme/AiChatBubble.vue; test $rc -ne 0
    timeoutSec: 300
writeScope:
  paths:
    - docs-site
---

Validation contract for #1453 / PR #1450 (docs-site: logo and download full-page navigation, hide the
Cloudflare AI Search branding). The PR is the Human's; this contract is the only added commit.

## The named assertions this contract rests on

In `docs-site/scripts/docs-site.test.mjs` (node:test):

- `same-origin landing links set target _self to bypass VitePress SPA router` - `config.mts` keeps
  `logoLink: { link: 'https://spacingmind.com', target: '_self' }`, the footer `lp-logo` anchor keeps
  `target: '_self'`, and the DownloadButton keeps `target: '_self'`.
- `ai search components hide Cloudflare branding` - AiSearchNav.vue and AiChatBubble.vue both call
  `el.setAttribute('hide-branding', 'true')`.

In `docs-site/scripts/check-dist.mjs` (built HTML): the header logo, the `lp-logo` footer logo and the
`/download` anchor all carry `target="_self"`.

## Why `tests` and `mutations` are encoded as commands

The daemon's `ParseTestCommand` accepts only `go test`, `bunx vitest run` and the repo's `bun run test`.
The docs-site suite is a plain `node --test` script, so a `tests` entry was rejected verbatim with:

    test docs_site_same_origin_landing_links: command "node" is not allowed: only `go test` and the repo's vitest entry (`bunx vitest run`, `bun run test`) are accepted

The one schema-valid docs-site form, `bun --cwd docs-site run test`, is what the mutation runner executes
(it strips `--cwd` and runs `bun run test` inside docs-site), but the validator running it literally gets
bun 1.2.5's usage text because the space-separated `--cwd` form needs `--cwd=...`. A `tests` entry there
would be unrunnable, and `mutations` can only reference declared tests. So each mutation is a
self-checking command: it applies one literal change, runs the named assertion, restores the file with
`git checkout --`, and exits 0 only when the assertion failed (a surviving mutation makes the command
exit 1).

## check-dist: recorded inability

`node scripts/check-dist.mjs` needs a VitePress build first. `docs-site/node_modules` is absent in this
worktree and installing dependencies is not allowed, so the build (and check-dist) could not run
locally. CI runs `npm run build && node scripts/check-dist.mjs` on the PR head; the source-level test
above asserts the same three `target: '_self'` strings.

## Local results on the PR head (6d3a0176)

- `npm --prefix docs-site test`: 32 tests, 32 pass, 0 fail.
- `mut_header_logo_target`: exit 0, `same-origin landing links ...` failed.
- `mut_footer_logo_target`: exit 0, `same-origin landing links ...` failed.
- `mut_search_hide_branding`: exit 0, `ai search components hide ...` failed.
- `mut_bubble_hide_branding`: exit 0, `ai search components hide ...` failed.
