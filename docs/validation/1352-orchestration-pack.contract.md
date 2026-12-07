---
v: 1
milestone: "orchestration-pack-1352"
base: "origin/develop"
planRef: "https://github.com/spacingmind/smind/issues/1352"
acs:
  - id: LOAD
    text: "The plugin loads and validates; every skill, profile and command the pack ships exists and is referenced from the manifest."
    covers:
      tests: [TestOrchestrationPack_LoadsAndValidates]
      mutations: [M_PACK_LOAD]
  - id: NEUTRAL
    text: "No personal paths, account names, profile ids or other products' names in any file: a test walks every file and greps absolute home paths, drive paths and the daemon home."
    covers:
      tests: [TestOrchestrationPack_NoPersonalPaths]
      mutations: [M_PERSONAL_PATH]
  - id: SUPERVISOR
    text: "The supervisor profile has orchestration tools on and a child allowlist of the pack's seats; the supervisor skill states each rule in its own section, naming run_health, task_follow, validation_request and task_send."
    covers:
      tests: [TestOrchestrationPack_SupervisorProfile_HasOrchestrationTools, TestOrchestrationPack_LoadsAndValidates]
      mutations: [M_SUPERVISOR_TOOLS]
  - id: COMMANDS
    text: "/sentinel-tick and /release-check are read-only except one task_send; /release-check allows no merge tool and names no command that merges, pushes, tags or releases."
    covers:
      tests: [TestOrchestrationPack_CommandsListed, TestOrchestrationPack_ReleaseCheck_NoMergeTool]
      mutations: [M_RELEASE_MERGE, M_COMMAND_RENAMED]
  - id: DOCS
    text: "public-docs/plugins.md lists the pack and docs/modes.md links it from the Managed preset."
    covers:
      commands: [C4]
  - id: DIFF-REVIEW
    text: "Whole-diff review vs the merge base: plugin-examples/orchestration-pack/{smind-plugin.json,README.md,skills/{supervisor,lead-brief}/SKILL.md,profiles/{supervisor,lead,validator}.json,commands/{brief,sentinel-tick,resume-held,release-check}.md}, internal/plugins/orchestration_pack_test.go, public-docs/plugins.md, docs/modes.md, docs/validation/1352-orchestration-pack.contract.md."
    covers:
      commands: [C3]
tests:
  - name: TestOrchestrationPack_LoadsAndValidates
    run: "go test ./internal/plugins -run '^TestOrchestrationPack_LoadsAndValidates$' -count=1"
    timeoutSec: 300
  - name: TestOrchestrationPack_NoPersonalPaths
    run: "go test ./internal/plugins -run '^TestOrchestrationPack_NoPersonalPaths$' -count=1"
    timeoutSec: 300
  - name: TestOrchestrationPack_SupervisorProfile_HasOrchestrationTools
    run: "go test ./internal/plugins -run '^TestOrchestrationPack_SupervisorProfile_HasOrchestrationTools$' -count=1"
    timeoutSec: 300
  - name: TestOrchestrationPack_CommandsListed
    run: "go test ./internal/plugins -run '^TestOrchestrationPack_CommandsListed$' -count=1"
    timeoutSec: 300
  - name: TestOrchestrationPack_ReleaseCheck_NoMergeTool
    run: "go test ./internal/plugins -run '^TestOrchestrationPack_ReleaseCheck_NoMergeTool$' -count=1"
    timeoutSec: 300
mutations:
  - id: M_PACK_LOAD
    file: plugin-examples/orchestration-pack/smind-plugin.json
    find: '"skills": ["skills/supervisor", "skills/lead-brief"]'
    replace: '"skills": ["skills/supervisor"]'
    expectFail: [TestOrchestrationPack_LoadsAndValidates]
  - id: M_PERSONAL_PATH
    file: plugin-examples/orchestration-pack/README.md
    find: "# orchestration-pack"
    replace: "# orchestration-pack (/Users/agent/code/orchestration-pack)"
    expectFail: [TestOrchestrationPack_NoPersonalPaths]
  - id: M_SUPERVISOR_TOOLS
    file: plugin-examples/orchestration-pack/profiles/supervisor.json
    find: '"orchestrationTools": true'
    replace: '"orchestrationTools": false'
    expectFail: [TestOrchestrationPack_SupervisorProfile_HasOrchestrationTools]
  - id: M_COMMAND_RENAMED
    file: plugin-examples/orchestration-pack/smind-plugin.json
    find: '"name": "sentinel-tick"'
    replace: '"name": "sentinel-check"'
    expectFail: [TestOrchestrationPack_CommandsListed, TestOrchestrationPack_LoadsAndValidates]
  - id: M_RELEASE_MERGE
    file: plugin-examples/orchestration-pack/commands/release-check.md
    find: "gh run list; task_send."
    replace: "gh run list; task_send; gh pr merge."
    expectFail: [TestOrchestrationPack_ReleaseCheck_NoMergeTool]
commands:
  - id: C1
    run: "gofmt -l internal/plugins"
    timeoutSec: 120
  - id: C2
    run: "go vet ./internal/plugins"
    timeoutSec: 300
  - id: C3
    run: "git diff --name-only origin/develop...HEAD"
    timeoutSec: 60
  - id: C4
    run: "grep -n 'orchestration-pack' public-docs/plugins.md docs/modes.md"
    timeoutSec: 60
writeScope:
  paths: ["internal/plugins/", "plugin-examples/orchestration-pack/", "public-docs/", "docs/"]
limits: { budgetUsd: 1.0, maxMinutes: 30 }
---

Size: M. Spec: #1352. The pack is data-only (no process, no runtime): the tests
load it through internal/plugins and install it through the plugin manager, and
the mutations change one shipped file each.
