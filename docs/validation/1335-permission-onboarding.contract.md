---
v: 1
milestone: "onboarding-permission-scopes-1335"
base: "origin/develop"
planRef: "https://github.com/spacingmind/smind/issues/1335"
acs:
  - id: SCOPES-POLICY
    text: "The scope answers generate rules that load as a policy and decide like a hand-written equivalent; allow rules are seat-role and {worktree} scoped, ask beats a hand-written allow."
    covers:
      tests: [Onboarding_Scopes_GenerateEquivalentPolicy, Onboarding_EngineUsesWorkspaceRules]
      mutations: [M_SEAT, M_ENGINE]
  - id: FLOORS
    text: "Fixed floors and money/infra are not editable and no answer lets a floor or money/infra through; host has no allow."
    covers:
      tests: [Onboarding_FixedFloors_NotEditable]
      mutations: [M_FLOOR_EDIT, M_MONEY]
  - id: RERUN
    text: "Re-running keeps unchanged scopes, changes only the named ones, and a refused request stores nothing."
    covers:
      tests: [Onboarding_Rerun_KeepsUnchangedScopes]
      mutations: [M_KEEP]
  - id: CLI
    text: "smind workspace permissions prints the scope table, --rules prints the rules, and one scope can be set; floors and bad values are refused."
    covers:
      tests: [WorkspacePermissions_CLI_PrintsAndSetsScope]
  - id: HUMAN-ONLY
    text: "workspace.permissions.apply refuses agents, relay and nil callers and is on the human-only list; get previews without storing; the CLI set is a floor for agents."
    covers:
      tests: [WorkspacePermissions_RPC_ApplyIsHumanOnlyAndKeepsUnchanged, TestAutoAcceptFloor_Table]
      mutations: [M_HUMAN_ONLY, M_CLI_FLOOR]
  - id: UI
    text: "The wizard walks preset, mode, eight scopes, floors and summary, applies every scope on a first run and only changes on a re-run, offers no control for a floor. Frames (light and dark at 1280 and 390, all 12 steps) are in /tmp/1335-frames."
    covers:
      tests: [PermissionWizard_UI]
  - id: DOCS
    text: "docs/permissions.md lists the scopes, defaults and floors."
    covers:
      commands: [C3]
  - id: DIFF-REVIEW
    text: "Whole-diff review: every changed file (listed in the contract body) is covered by an AC above; no floor widened; the engine adds generated rules only after the floor and only when the policy file is valid or absent; nothing lets an agent set a scope."
    covers:
      commands: [C1, C2]
tests:
  - name: Onboarding_Scopes_GenerateEquivalentPolicy
    run: "cd /Volumes/SN7100/Coding/.local/worktrees/smind/4/lead-claude-s-1335-onboarding-permission-dnebf8lnnli0 && go test ./internal/wsmode -run '^TestOnboarding_Scopes_GenerateEquivalentPolicy$' -count=1"
    timeoutSec: 300
  - name: Onboarding_EngineUsesWorkspaceRules
    run: "cd /Volumes/SN7100/Coding/.local/worktrees/smind/4/lead-claude-s-1335-onboarding-permission-dnebf8lnnli0 && go test ./internal/wsmode -run '^TestOnboarding_EngineUsesWorkspaceRules$' -count=1"
    timeoutSec: 300
  - name: Onboarding_FixedFloors_NotEditable
    run: "cd /Volumes/SN7100/Coding/.local/worktrees/smind/4/lead-claude-s-1335-onboarding-permission-dnebf8lnnli0 && go test ./internal/wsmode -run '^TestOnboarding_FixedFloors_NotEditable$' -count=1"
    timeoutSec: 300
  - name: Onboarding_Rerun_KeepsUnchangedScopes
    run: "cd /Volumes/SN7100/Coding/.local/worktrees/smind/4/lead-claude-s-1335-onboarding-permission-dnebf8lnnli0 && go test ./internal/wsmode -run '^TestOnboarding_Rerun_KeepsUnchangedScopes$' -count=1"
    timeoutSec: 300
  - name: WorkspacePermissions_CLI_PrintsAndSetsScope
    run: "cd /Volumes/SN7100/Coding/.local/worktrees/smind/4/lead-claude-s-1335-onboarding-permission-dnebf8lnnli0 && go test ./cmd/smind -run '^TestWorkspacePermissions_CLI_PrintsAndSetsScope$' -count=1"
    timeoutSec: 600
  - name: WorkspacePermissions_RPC_ApplyIsHumanOnlyAndKeepsUnchanged
    run: "cd /Volumes/SN7100/Coding/.local/worktrees/smind/4/lead-claude-s-1335-onboarding-permission-dnebf8lnnli0 && go test ./internal/wsapi -run '^(TestWorkspacePermissions_RPC_ApplyIsHumanOnlyAndKeepsUnchanged|TestWorkspaceMode_RPC_HumanOnly)$' -count=1"
    timeoutSec: 600
  - name: TestAutoAcceptFloor_Table
    run: "cd /Volumes/SN7100/Coding/.local/worktrees/smind/4/lead-claude-s-1335-onboarding-permission-dnebf8lnnli0 && go test ./internal/permpolicy -run '^TestAutoAcceptFloor_Table$' -count=1"
    timeoutSec: 300
  - name: PermissionWizard_UI
    run: "cd /Volumes/SN7100/Coding/.local/worktrees/smind/4/lead-claude-s-1335-onboarding-permission-dnebf8lnnli0/web/packages/ui && bun run test:unit src/components/settings/permission-setup.test.tsx"
    timeoutSec: 300
mutations:
  - id: M_SEAT
    file: internal/wsmode/scopes.go
    find: 'm.Seats = seats'
    replace: 'm.Seats = nil'
    expectFail: [Onboarding_Scopes_GenerateEquivalentPolicy]
  - id: M_ENGINE
    file: internal/permpolicy/engine.go
    find: 'extra := e.o.WorkspaceRules(req.WorkspaceID)'
    replace: 'var extra []Rule'
    expectFail: [Onboarding_EngineUsesWorkspaceRules]
  - id: M_FLOOR_EDIT
    file: internal/wsmode/scopes.go
    find: 'if k == f.ID {'
    replace: 'if k == f.ID+"-x" {'
    expectFail: [Onboarding_FixedFloors_NotEditable]
  - id: M_MONEY
    file: internal/wsmode/scopes.go
    find: 'if len(scopes) > 0 {'
    replace: 'if false {'
    expectFail: [Onboarding_FixedFloors_NotEditable]
  - id: M_KEEP
    file: internal/wsmode/onboarding.go
    find: 'want := vals[sc.ID]'
    replace: 'want := sc.Default(cur.Mode) + vals[sc.ID][:0]'
    expectFail: [Onboarding_Rerun_KeepsUnchangedScopes]
  - id: M_HUMAN_ONLY
    file: internal/wsapi/workspace_mode.go
    find: 'case rc == nil || rc.runScoped:'
    replace: 'case false:'
    expectFail: [WorkspacePermissions_RPC_ApplyIsHumanOnlyAndKeepsUnchanged]
  - id: M_CLI_FLOOR
    file: internal/permpolicy/floor_smind.go
    find: 'words[1] == "permissions"'
    replace: 'words[1] == "permissionsX"'
    expectFail: [TestAutoAcceptFloor_Table]
commands:
  - id: C1
    run: "cd /Volumes/SN7100/Coding/.local/worktrees/smind/4/lead-claude-s-1335-onboarding-permission-dnebf8lnnli0 && gofmt -l cmd/smind internal/permpolicy internal/wsmode internal/wsapi internal/store"
    timeoutSec: 120
  - id: C2
    run: "cd /Volumes/SN7100/Coding/.local/worktrees/smind/4/lead-claude-s-1335-onboarding-permission-dnebf8lnnli0 && git diff --name-only origin/develop...HEAD"
    timeoutSec: 60
  - id: C3
    run: "cd /Volumes/SN7100/Coding/.local/worktrees/smind/4/lead-claude-s-1335-onboarding-permission-dnebf8lnnli0 && grep -n 'git-remote\\|money-infra\\|no-force-push\\|Always asked\\|always asked' docs/permissions.md"
    timeoutSec: 60
writeScope:
  paths: []
limits: { budgetUsd: 3, maxMinutes: 60 }
---

Whole-diff validation contract for #1335 (permission onboarding). UI proof: the vitest wizard test above plus 52 frames (12 wizard steps plus the current-values page, light and dark, 1280 and 390) in /tmp/1335-frames from the committed fixture page permission-setup-frames.html.

Changed files (diff review): cmd/smind/workspace.go, cmd/smind/workspace_mode_test.go, cmd/smind/workspace_permissions.go, docs/README.md, docs/modes.md, docs/permissions.md, docs/validation/1335-permission-onboarding.contract.md, internal/permpolicy/engine.go, internal/permpolicy/floor_autoaccept_test.go, internal/permpolicy/floor_list.go, internal/permpolicy/floor_smind.go, internal/permpolicy/humanonly.go, internal/store/schema.sql, internal/store/workspace_scopes.go, internal/wsapi/server.go, internal/wsapi/testdata/methods.golden, internal/wsapi/workspace_mode.go, internal/wsapi/workspace_mode_test.go, internal/wsmode/onboarding.go, internal/wsmode/scopes.go, internal/wsmode/scopes_test.go, web/packages/ui/permission-setup-frames.html, web/packages/ui/src/components/app-sidebar.tsx, web/packages/ui/src/components/settings/permission-setup-section.tsx, permission-setup-target.ts, permission-setup.test.tsx, permission-wizard.tsx, settings-screen.tsx, settings-screen.test.tsx, workspace-mode-section.tsx (one text-ui-sm token: the text-ui-scale guard failed on develop), web/packages/ui/src/lib/query-keys.ts, types.ts, web/packages/ui/src/test/permission-setup-frames.tsx.
