---
v: 1
milestone: "mutation runner: declared tests only, stored contract, no dirty-file loss (#1254)"
base: origin/develop
planRef: https://github.com/spacingmind/smind/issues/1254
acs:
  - id: AC1-STORE
    text: "Mutations and test commands come from the task's stored validation contract (read through the daemon by task id); --contract must resolve inside the worktree, has no auto-discovery, and the lv-mutate rule denies --contract and --workdir."
    covers:
      tests: [TestMutate_ContractFromTaskStore, TestPolicy_LvMutate_AllowsRunnerOnly_NotPerlSed, TestTemplate_ExamplesAreValidWhenUncommented, TestValidatorPrompt_ContainsOnlyStructuredFields]
      mutations: [contract-from-free-file, policy-allows-contract-flag]
  - id: AC2-NO-SHELL
    text: "Test commands are split into argv with no shell; only go test and the repo vitest entry run; any other argv0, shell metacharacter or code-running flag gives rejected before anything is touched."
    covers:
      tests: [TestMutate_RejectsShellCommand]
      mutations: [no-metachar-rejection, no-argv0-allowlist]
  - id: AC3-DIRTY
    text: "A dirty or untracked target is rejected with nothing touched; the uncommitted edit stays byte-identical; the runner restores original bytes itself and never runs git checkout -- . or git clean (ensureClean and the Oops comment are gone)."
    covers:
      tests: [TestMutate_RejectsDirtyTarget_KeepsEdits, TestMutate_AlwaysReverts_OnTimeoutAndPanic, TestMutate_LiteralFindReplace_KilledWhenTestFails]
      mutations: [no-dirty-check, no-restore, timeout-counts-as-kill]
  - id: AC4-CACHES
    text: "GOCACHE and GOMODCACHE are passed from go env; HOME and SMIND_HOME are isolated and the scratch dir is deleted after each mutation."
    covers:
      tests: [TestMutate_IsolatedHome_SharedGoCache]
      mutations: [shared-home]
  - id: AC5-SCENARIOS
    text: "The #1248 scenarios hold: literal find/replace is killed when the test fails, a surviving mutation reports fail, a path outside the worktree and a multi-file change are rejected."
    covers:
      tests: [TestMutate_LiteralFindReplace_KilledWhenTestFails, TestMutate_SurvivingMutation_ReportedFail, TestMutate_RejectsPathOutsideWorktree, TestMutate_RejectsMultiFileChange]
      mutations: [kill-inverted, multi-file-diff-allowed]
  - id: AC6-DOCS
    text: "docs/orchestration.md documents the runner and the lv-mutate rule text; no policy file is written (the template stays commented)."
    covers:
      commands: [DOCS]
tests:
  - name: TestMutate_LiteralFindReplace_KilledWhenTestFails
    run: "export GOCACHE=$(go env GOCACHE) GOMODCACHE=$(go env GOMODCACHE) HOME=$(mktemp -d) SMIND_HOME=$(mktemp -d) && go test ./internal/validation -run '^TestMutate_LiteralFindReplace_KilledWhenTestFails$' -count=1"
    timeoutSec: 240
  - name: TestMutate_SurvivingMutation_ReportedFail
    run: "export GOCACHE=$(go env GOCACHE) GOMODCACHE=$(go env GOMODCACHE) HOME=$(mktemp -d) SMIND_HOME=$(mktemp -d) && go test ./internal/validation -run '^TestMutate_SurvivingMutation_ReportedFail$' -count=1"
    timeoutSec: 240
  - name: TestMutate_AlwaysReverts_OnTimeoutAndPanic
    run: "export GOCACHE=$(go env GOCACHE) GOMODCACHE=$(go env GOMODCACHE) HOME=$(mktemp -d) SMIND_HOME=$(mktemp -d) && go test ./internal/validation -run '^TestMutate_AlwaysReverts_OnTimeoutAndPanic$' -count=1"
    timeoutSec: 240
  - name: TestMutate_RejectsPathOutsideWorktree
    run: "export GOCACHE=$(go env GOCACHE) GOMODCACHE=$(go env GOMODCACHE) HOME=$(mktemp -d) SMIND_HOME=$(mktemp -d) && go test ./internal/validation -run '^TestMutate_RejectsPathOutsideWorktree$' -count=1"
    timeoutSec: 240
  - name: TestMutate_RejectsMultiFileChange
    run: "export GOCACHE=$(go env GOCACHE) GOMODCACHE=$(go env GOMODCACHE) HOME=$(mktemp -d) SMIND_HOME=$(mktemp -d) && go test ./internal/validation -run '^TestMutate_RejectsMultiFileChange$' -count=1"
    timeoutSec: 240
  - name: TestMutate_IsolatedHome_SharedGoCache
    run: "export GOCACHE=$(go env GOCACHE) GOMODCACHE=$(go env GOMODCACHE) HOME=$(mktemp -d) SMIND_HOME=$(mktemp -d) && go test ./internal/validation -run '^TestMutate_IsolatedHome_SharedGoCache$' -count=1"
    timeoutSec: 240
  - name: TestMutate_RejectsShellCommand
    run: "export GOCACHE=$(go env GOCACHE) GOMODCACHE=$(go env GOMODCACHE) HOME=$(mktemp -d) SMIND_HOME=$(mktemp -d) && go test ./internal/validation -run '^TestMutate_RejectsShellCommand$' -count=1"
    timeoutSec: 240
  - name: TestMutate_RejectsDirtyTarget_KeepsEdits
    run: "export GOCACHE=$(go env GOCACHE) GOMODCACHE=$(go env GOMODCACHE) HOME=$(mktemp -d) SMIND_HOME=$(mktemp -d) && go test ./internal/validation -run '^TestMutate_RejectsDirtyTarget_KeepsEdits$' -count=1"
    timeoutSec: 240
  - name: TestMutate_ContractFromTaskStore
    run: "export GOCACHE=$(go env GOCACHE) GOMODCACHE=$(go env GOMODCACHE) HOME=$(mktemp -d) SMIND_HOME=$(mktemp -d) && go test ./cmd/smind -run '^TestMutate_ContractFromTaskStore$' -count=1"
    timeoutSec: 240
  - name: TestPolicy_LvMutate_AllowsRunnerOnly_NotPerlSed
    run: "export GOCACHE=$(go env GOCACHE) GOMODCACHE=$(go env GOMODCACHE) HOME=$(mktemp -d) SMIND_HOME=$(mktemp -d) && go test ./cmd/smind -run '^TestPolicy_LvMutate_AllowsRunnerOnly_NotPerlSed$' -count=1"
    timeoutSec: 240
  - name: TestValidatorPrompt_ContainsOnlyStructuredFields
    run: "export GOCACHE=$(go env GOCACHE) GOMODCACHE=$(go env GOMODCACHE) HOME=$(mktemp -d) SMIND_HOME=$(mktemp -d) && go test ./internal/validation -run '^TestValidatorPrompt_ContainsOnlyStructuredFields$' -count=1"
    timeoutSec: 240
  - name: TestTemplate_ExamplesAreValidWhenUncommented
    run: "export GOCACHE=$(go env GOCACHE) GOMODCACHE=$(go env GOMODCACHE) HOME=$(mktemp -d) SMIND_HOME=$(mktemp -d) && go test ./internal/permpolicy -run '^TestTemplate_ExamplesAreValidWhenUncommented$' -count=1"
    timeoutSec: 240
mutations:
  - id: no-metachar-rejection
    file: internal/validation/mutate.go
    change: "perl -0pi -e 's/strings\\.ContainsRune\\(\";\\|/false \\&\\& strings.ContainsRune(\";|/' internal/validation/mutate.go && go test ./internal/validation -run '^TestMutate_RejectsShellCommand$' -count=1; git checkout -- internal/validation/mutate.go"
    expectFail: [TestMutate_RejectsShellCommand]
  - id: no-argv0-allowlist
    file: internal/validation/mutate.go
    change: "perl -0pi -e 's/argv\\[0\\] == \"go\" && len\\(argv\\) >= 2 && argv\\[1\\] == \"test\"/true/' internal/validation/mutate.go && go test ./internal/validation -run '^TestMutate_RejectsShellCommand$' -count=1; git checkout -- internal/validation/mutate.go"
    expectFail: [TestMutate_RejectsShellCommand]
  - id: no-dirty-check
    file: internal/validation/mutate.go
    change: "perl -0pi -e 's/string\\(out\\)\\) != \"\"/string(out)) == \"x\"/' internal/validation/mutate.go && go test ./internal/validation -run '^TestMutate_RejectsDirtyTarget_KeepsEdits$' -count=1; git checkout -- internal/validation/mutate.go"
    expectFail: [TestMutate_RejectsDirtyTarget_KeepsEdits]
  - id: contract-from-free-file
    file: cmd/smind/mutate_cli.go
    change: "perl -0pi -e 's/if task > 0 \\{/if false {/' cmd/smind/mutate_cli.go && go test ./cmd/smind -run '^TestMutate_ContractFromTaskStore$' -count=1; git checkout -- cmd/smind/mutate_cli.go"
    expectFail: [TestMutate_ContractFromTaskStore]
  - id: no-restore
    file: internal/validation/mutate.go
    change: "perl -0pi -e 's/writeBack\\(full, /writeBack(os.DevNull, /' internal/validation/mutate.go && go test ./internal/validation -run '^TestMutate_LiteralFindReplace_KilledWhenTestFails$' -count=1; git checkout -- internal/validation/mutate.go"
    expectFail: [TestMutate_LiteralFindReplace_KilledWhenTestFails]
  - id: multi-file-diff-allowed
    file: internal/validation/mutate.go
    change: "perl -0pi -e 's/(patchTouchesOnly\\(patch, file string\\) error \\{)/$1 return nil;/' internal/validation/mutate.go && go test ./internal/validation -run '^TestMutate_RejectsMultiFileChange$' -count=1; git checkout -- internal/validation/mutate.go"
    expectFail: [TestMutate_RejectsMultiFileChange]
  - id: shared-home
    file: internal/validation/mutate.go
    change: "perl -0pi -e 's/, \"SMIND_HOME=\"\\+scratch//' internal/validation/mutate.go && go test ./internal/validation -run '^TestMutate_IsolatedHome_SharedGoCache$' -count=1; git checkout -- internal/validation/mutate.go"
    expectFail: [TestMutate_IsolatedHome_SharedGoCache]
  - id: timeout-counts-as-kill
    file: internal/validation/mutate.go
    change: "perl -0pi -e 's/if rerr != nil \\{/if false {/' internal/validation/mutate.go && go test ./internal/validation -run '^TestMutate_AlwaysReverts_OnTimeoutAndPanic$' -count=1; git checkout -- internal/validation/mutate.go"
    expectFail: [TestMutate_AlwaysReverts_OnTimeoutAndPanic]
  - id: kill-inverted
    file: internal/validation/mutate.go
    change: "perl -0pi -e 's/if code == 0 \\{/if code != 0 {/' internal/validation/mutate.go && go test ./internal/validation -run '^TestMutate_SurvivingMutation_ReportedFail$' -count=1; git checkout -- internal/validation/mutate.go"
    expectFail: [TestMutate_SurvivingMutation_ReportedFail]
  - id: policy-allows-contract-flag
    file: internal/permpolicy/template.go
    change: "perl -0pi -e 's/\"--contract\", //' internal/permpolicy/template.go && go test ./cmd/smind -run '^TestPolicy_LvMutate_AllowsRunnerOnly_NotPerlSed$' -count=1; git checkout -- internal/permpolicy/template.go"
    expectFail: [TestPolicy_LvMutate_AllowsRunnerOnly_NotPerlSed]
frames: []
commands:
  - id: DOCS
    run: "grep -n \"lv-mutate\" docs/orchestration.md internal/permpolicy/template.go && ! grep -n \"ensureClean\\|Oops\" internal/validation/mutate.go"
writeScope:
  paths: []
limits:
  budgetUsd: 1.5
  maxMinutes: 45
---
Size: M, security work. Spec: issue #1254 and docs/plans/active/1254-mutation-runner.md. No UI, no frames.

Diff scope (the whole PR): internal/validation/mutate.go (+ mutate_test.go, prompt.go, seat_test.go), cmd/smind/mutate_cli.go (+ mutate_cli_test.go), internal/permpolicy/template.go (documented lv-mutate rule, still commented), docs/orchestration.md, docs/plans/active/1254-mutation-runner.md (+ this contract). Every changed file is covered by an AC above: mutate.go by AC2/AC3/AC4/AC5, mutate_cli.go and template.go and prompt.go by AC1, docs by AC6.

Run every command in the foreground; never end your turn on a background job. Each mutation `change` is one shell command: it applies the perl edit, runs the named test (which must then FAIL) and reverts with git checkout -- <file>. No mutation covers the path-outside-worktree check on its own: it is enforced twice (SafeRelPath and resolveInsideMutate), so the test is traced to AC5 by running it.
CI is the evidence for go vet, gofmt and the full suites; do not run them.
