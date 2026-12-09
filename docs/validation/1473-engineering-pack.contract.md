---
v: 1
milestone: "engineering-pack-1473"
base: "origin/develop"
planRef: "https://github.com/spacingmind/smind/issues/1473"
acs:
  - id: MANIFEST
    text: "plugin-examples/engineering/smind-plugin.json validates with the existing manifest checks and contains the skills (plan, verify, code-review, diagnosing-bugs, writing-for-agents, retro, reflect, show-me-your-work, correct, wizard, supervisor, lead-brief, lead, comment-pass), the 9 commands and the 3 profiles; the pack ships a NOTICE that keeps the MIT license text of the vendored skills."
    covers:
      tests: [TestEngineering_ManifestValidates]
      mutations: [M_PACK_SKILL_DROP]
  - id: HYGIENE
    text: "No file in the pack names a competing product, links to docs/research/local/ or ~/.smind/dogfood, or depends on smind-repo paths or `task` targets; a hygiene test walks every file of the pack (repo dir and embedded copy)."
    covers:
      tests: [TestEngineering_PackHasNoRepoPaths]
      mutations: [M_REPO_PATH, M_TASK_TARGET]
  - id: BUILTIN-INSTALL
    text: "The daemon embeds the pack; `plugin.install` with builtin:engineering works in a fresh home with no repository and no network; an unknown builtin:<name> fails with an error listing the builtins this smind ships."
    covers:
      tests: [TestBuiltin_InstallOfflineFreshHome, TestBuiltin_UnknownNameListsAvailable, TestPluginBuiltins_ListsAndInstallsOverRPC]
      mutations: [M_BUILTIN_UNKNOWN]
  - id: BUILTIN-UPDATE
    text: "plugin.update on a builtin install re-copies from the running binary and records the running daemon's version; plugin.list reports source builtin:engineering."
    covers:
      tests: [TestBuiltin_UpdateRecopiesFromBinary, TestBuiltin_ListReportsSource]
      mutations: [M_DAEMON_STAMP]
  - id: FOLD
    text: "orchestration-pack/ and playbooks/ are removed and their content lives in engineering/; every live reference (code, tests, docs, READMEs) points at engineering instead: the C_OLD_REFS grep must print nothing. Historical records (CHANGELOG.md, docs/validation/) keep their original wording; the bare word 'playbooks' for the playbook workflow the pack still ships is legitimate."
    covers:
      commands: [C_OLD_REFS]
  - id: CARD
    text: "Settings -> Plugins shows the Recommended engineering card when the pack is not installed, hides it when installed, its Install button calls plugin.install with builtin:engineering, and with the global switch off the card explains that and offers the existing config switch, which asks for confirmation before config.set."
    covers:
      tests: [recommended_card_shows_when_not_installed, recommended_card_hidden_when_installed, recommended_install_calls_builtin_source, recommended_card_switch_off_needs_confirm]
      mutations: [M_CARD_SOURCE, M_CARD_VISIBILITY]
  - id: FRAMES
    text: "Light and dark frames of the three card states (switch on, switch off, after install) captured from the fixture page; the Lead reviewed every frame."
    covers:
      commands: [C_FRAMES]
  - id: DOCS
    text: "public-docs/plugins.md gains an Engineering pack section (what it is, install from the app and the CLI, enable/consent, update, remove) and its example list names engineering; public-docs/plugins-authoring.md's example list names engineering."
    covers:
      commands: [C_DOCS]
tests:
  - name: TestEngineering_ManifestValidates
    run: "cd <repo-root> && go test ./internal/plugins -run '^TestEngineering_ManifestValidates$' -count=1"
    timeoutSec: 300
  - name: TestEngineering_PackHasNoRepoPaths
    run: "cd <repo-root> && go test ./internal/plugins -run '^TestEngineering_PackHasNoRepoPaths$' -count=1"
    timeoutSec: 300
  - name: TestBuiltin_InstallOfflineFreshHome
    run: "cd <repo-root> && go test ./internal/plugins -run '^TestBuiltin_InstallOfflineFreshHome$' -count=1"
    timeoutSec: 300
  - name: TestBuiltin_UnknownNameListsAvailable
    run: "cd <repo-root> && go test ./internal/plugins -run '^TestBuiltin_UnknownNameListsAvailable$' -count=1"
    timeoutSec: 300
  - name: TestBuiltin_UpdateRecopiesFromBinary
    run: "cd <repo-root> && go test ./internal/plugins -run '^TestBuiltin_UpdateRecopiesFromBinary$' -count=1"
    timeoutSec: 300
  - name: TestBuiltin_ListReportsSource
    run: "cd <repo-root> && go test ./internal/plugins -run '^TestBuiltin_ListReportsSource$' -count=1"
    timeoutSec: 300
  - name: TestPluginBuiltins_ListsAndInstallsOverRPC
    run: "cd <repo-root> && go test ./internal/wsapi -run '^TestPluginBuiltins_ListsAndInstallsOverRPC$' -count=1"
    timeoutSec: 300
  - name: recommended_card_shows_when_not_installed
    run: "cd <repo-root>/web && bun run --filter '@smind/ui' test src/components/settings/plugins-section.test.tsx -t 'recommended'"
    timeoutSec: 300
  - name: recommended_card_hidden_when_installed
    run: "cd <repo-root>/web && bun run --filter '@smind/ui' test src/components/settings/plugins-section.test.tsx -t 'recommended'"
    timeoutSec: 300
  - name: recommended_install_calls_builtin_source
    run: "cd <repo-root>/web && bun run --filter '@smind/ui' test src/components/settings/plugins-section.test.tsx -t 'recommended'"
    timeoutSec: 300
  - name: recommended_card_switch_off_needs_confirm
    run: "cd <repo-root>/web && bun run --filter '@smind/ui' test src/components/settings/plugins-section.test.tsx -t 'recommended'"
    timeoutSec: 300
mutations:
  - id: M_PACK_SKILL_DROP
    file: plugin-examples/engineering/smind-plugin.json
    find: '"skills/plan",'
    replace: ''
    expectFail: [TestEngineering_ManifestValidates]
  - id: M_REPO_PATH
    file: plugin-examples/engineering/README.md
    find: "# Engineering pack"
    replace: "# Engineering pack (see /Users/agent/code/engineering)"
    expectFail: [TestEngineering_PackHasNoRepoPaths]
  - id: M_TASK_TARGET
    file: plugin-examples/engineering/skills/plan/SKILL.md
    find: "Commit the spec, or file it in the tracker, before any code is written,"
    replace: "Commit the spec, or file it in the tracker, then run `task test` before any code is written,"
    expectFail: [TestEngineering_PackHasNoRepoPaths]
  - id: M_BUILTIN_UNKNOWN
    file: internal/plugins/source.go
    find: 'if !contains(BuiltinNames(), name) {'
    replace: 'if false {'
    expectFail: [TestBuiltin_UnknownNameListsAvailable]
  - id: M_DAEMON_STAMP
    file: internal/plugins/manager.go
    find: 'st.cons.DaemonVersion = m.version'
    replace: 'st.cons.DaemonVersion = ""'
    expectFail: [TestBuiltin_UpdateRecopiesFromBinary]
  - id: M_CARD_SOURCE
    file: web/packages/ui/src/components/settings/plugins-section.tsx
    find: 'RECOMMENDED_BUILTIN_SOURCE = "builtin:engineering"'
    replace: 'RECOMMENDED_BUILTIN_SOURCE = "dir:engineering"'
    expectFail: [recommended_install_calls_builtin_source]
  - id: M_CARD_VISIBILITY
    file: web/packages/ui/src/components/settings/plugins-section.tsx
    find: 'const installed = plugins.some((p) => p.id === "engineering")'
    replace: 'const installed = false'
    expectFail: [recommended_card_hidden_when_installed]
commands:
  - id: C_OLD_REFS
    run: "cd <repo-root> && git grep -n -e orchestration-pack -e 'plugin-examples/playbooks' -e 'playbooks:' -- ':!CHANGELOG.md' ':!docs/validation/'"
    timeoutSec: 60
  - id: C_DOCS
    run: "cd <repo-root> && grep -n 'Engineering pack' public-docs/plugins.md && grep -n 'engineering' public-docs/plugins-authoring.md"
    timeoutSec: 60
  - id: C_FRAMES
    run: "cd <repo-root>/web && node e2e/plugins-recommended-frames.mjs ../tmp/frames-1473 && ls ../tmp/frames-1473"
    timeoutSec: 300
writeScope:
  paths: ["internal/plugins/", "internal/wsapi/", "cmd/smind/", "plugin-examples/", "web/packages/ui/", "web/e2e/", "public-docs/", "docs/", "scripts/ciselect/"]
limits: { budgetUsd: 1.5, maxMinutes: 40 }
---

Size: L (7 — scope 2, PRs 1, risk 1, decisions 1, verify 2). Spec: #1473. The
pack is data-only; the builtin source kind adds one read-only path into the
plugin trust boundary (the embedded FS is compiled in, never user-supplied),
and the web change adds one read RPC plus one card. The four web tests run as
one vitest invocation each; a single run of the plugins-section test file
covers all four names.
