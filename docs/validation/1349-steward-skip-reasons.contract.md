---
v: 1
milestone: "steward-skip-reasons-1349"
base: "origin/develop"
planRef: "https://github.com/spacingmind/smind/issues/1349"
acs:
  - id: SKIP-ROWS
    text: "Every ask the Steward approver skips in Steward Mode writes exactly one steward_skip audit row naming the reason (scope, rule asked, cap, override); Supervised mode writes none; a Steward error keeps its single steward_error row and writes no skip row; a browser-gate or remote-run request never reaches the approver (unchanged) and so has no skip row."
    covers:
      tests: [TestStewardMode_ScopeRefusal_WritesSkipRowWithReason, TestStewardMode_CapReached_WritesSkipRow, TestStewardMode_RuleAsked_WritesSkipRow, TestSupervised_NoSkipRow, TestApprover_OverrideMakesTheSameRequestAskTheHuman]
      mutations: [M_RULE, M_CAP, M_SKIP_AUDIT, M_MODE]
  - id: SEGMENT
    text: "A StewardScope refusal names the offending segment: its index, its elided text (clipped, never a heredoc body) and the reason, e.g. 'segment 1 (curl https://example.com): curl is network, host or infra: the Human decides'."
    covers:
      tests: [TestStewardMode_ScopeRefusal_WritesSkipRowWithReason, TestStewardScope_PythonHeredocGoTestGitCommit_Classified]
      mutations: [M_SEGMENT, M_SCOPE_REF]
  - id: POLICY-TEST
    text: "smind policy test --task <id> \"<cmd>\" prints 'steward: would judge' or 'steward: would skip: <why>' for a Steward Mode workspace, and nothing outside Steward Mode; the reason mirrors the approver's order (a rule that asks, then the scope)."
    covers:
      tests: [TestPolicyTest_PrintsStewardLine, TestPolicyTest_StewardScopeView]
      mutations: [M_CLI, M_RPC]
  - id: INBOX-CLI
    text: "The skip reason is on the permission card: the Inbox item summary and smind task permissions (renderPermissionDetail) show it, and it is the same text as the audit row."
    covers:
      tests: [TestInbox_PermissionSummaryShowsStewardSkip, TestRenderPermissionRequest_StewardSkipReason, TestStewardMode_ScopeSkip_CardCarriesSkipReason]
      mutations: [M_CARD, M_INBOX]
  - id: LIVE-CASE
    text: "The #1349 live request (python3 heredoc editing two docs files, go test, git add, git commit, all in the worktree) is reproduced and classified: judged, or skipped with the exact reason; a heredoc terminator glued to the next command is refused with the exact segment-named reason."
    covers:
      tests: [TestStewardScope_PythonHeredocGoTestGitCommit_Classified]
      mutations: [M_SEGMENT]
  - id: DIFF-REVIEW
    text: "Whole-diff review against the merge base: every changed file is in the change set below and covered above; no floor or Human-only scope is widened; nothing lets an agent approve itself or switch its workspace mode; docs/modes.md and docs/permissions-and-safety.md describe the new rows and the policy-test line."
    covers:
      commands: [C1, C2, C3]
tests:
  - name: TestStewardMode_ScopeRefusal_WritesSkipRowWithReason
    run: "go test ./internal/wsmode -run '^TestStewardMode_ScopeRefusal_WritesSkipRowWithReason$' -count=1"
    timeoutSec: 300
  - name: TestStewardMode_CapReached_WritesSkipRow
    run: "go test ./internal/wsmode -run '^TestStewardMode_CapReached_WritesSkipRow$' -count=1"
    timeoutSec: 300
  - name: TestStewardMode_RuleAsked_WritesSkipRow
    run: "go test ./internal/wsmode -run '^TestStewardMode_RuleAsked_WritesSkipRow$' -count=1"
    timeoutSec: 300
  - name: TestSupervised_NoSkipRow
    run: "go test ./internal/wsmode -run '^TestSupervised_NoSkipRow$' -count=1"
    timeoutSec: 300
  - name: TestApprover_OverrideMakesTheSameRequestAskTheHuman
    run: "go test ./internal/wsmode -run '^TestApprover_OverrideMakesTheSameRequestAskTheHuman$' -count=1"
    timeoutSec: 300
  - name: TestPolicyTest_PrintsStewardLine
    run: "go test ./cmd/smind -run '^TestPolicyTest_PrintsStewardLine$' -count=1"
    timeoutSec: 600
  - name: TestRenderPermissionRequest_StewardSkipReason
    run: "go test ./cmd/smind -run '^TestRenderPermissionRequest_StewardSkipReason$' -count=1"
    timeoutSec: 600
  - name: TestStewardScope_PythonHeredocGoTestGitCommit_Classified
    run: "go test ./internal/permpolicy -run '^TestStewardScope_PythonHeredocGoTestGitCommit_Classified$' -count=1"
    timeoutSec: 300
  - name: TestPolicyTest_StewardScopeView
    run: "go test ./internal/wsapi -run '^TestPolicyTest_StewardScopeView$' -count=1"
    timeoutSec: 600
  - name: TestStewardMode_ScopeSkip_CardCarriesSkipReason
    run: "go test ./internal/runs -run '^TestStewardMode_ScopeSkip_CardCarriesSkipReason$' -count=1"
    timeoutSec: 600
  - name: TestInbox_PermissionSummaryShowsStewardSkip
    run: "go test ./internal/inbox -run '^TestInbox_PermissionSummaryShowsStewardSkip$' -count=1"
    timeoutSec: 300
mutations:
  - id: M_RULE
    file: internal/wsmode/approver.go
    find: "if askedByRule {"
    replace: "if false {"
    expectFail: [TestStewardMode_RuleAsked_WritesSkipRow]
  - id: M_CAP
    file: internal/wsmode/approver.go
    find: "if !a.admit(req.WorkspaceID) {"
    replace: "if false {"
    expectFail: [TestStewardMode_CapReached_WritesSkipRow]
  - id: M_SKIP_AUDIT
    file: internal/wsmode/approver.go
    find: "a.audit(req, DecisionSkip, target, why, 0)"
    replace: "_ = why"
    expectFail: [TestStewardMode_ScopeRefusal_WritesSkipRowWithReason]
  - id: M_MODE
    file: internal/wsmode/approver.go
    find: "if a.Mode(req.WorkspaceID) != Steward {"
    replace: "if false {"
    expectFail: [TestSupervised_NoSkipRow]
  - id: M_SEGMENT
    file: internal/permpolicy/steward_scope.go
    find: "return false, unparsedScopeWhy(p)"
    replace: "return false, \"the command cannot be fully parsed\""
    expectFail: [TestStewardScope_PythonHeredocGoTestGitCommit_Classified]
  - id: M_SCOPE_REF
    file: internal/permpolicy/steward_scope.go
    find: "return fmt.Sprintf(\"segment %d (%s)\", i, text)"
    replace: "return fmt.Sprintf(\"%s\", text)"
    expectFail: [TestStewardMode_ScopeRefusal_WritesSkipRowWithReason]
  - id: M_CARD
    file: internal/runs/steward_mode.go
    find: "if reason != \"\" {"
    replace: "if false {"
    expectFail: [TestStewardMode_ScopeSkip_CardCarriesSkipReason]
  - id: M_INBOX
    file: internal/inbox/inbox.go
    find: "s += \" (Steward skipped: \" + d.Policy.Why + \")\""
    replace: "_ = s"
    expectFail: [TestInbox_PermissionSummaryShowsStewardSkip]
  - id: M_CLI
    file: cmd/smind/policy.go
    find: "if res.Steward.Judge {"
    replace: "if false {"
    expectFail: [TestPolicyTest_PrintsStewardLine]
  - id: M_RPC
    file: internal/wsapi/policy.go
    find: "if m, err := db.GetWorkspaceMode(req.WorkspaceID); err == nil && m.Mode == store.ModeSteward {"
    replace: "if m, err := db.GetWorkspaceMode(req.WorkspaceID); err == nil && m.Mode == store.ModeSupervised {"
    expectFail: [TestPolicyTest_StewardScopeView]
commands:
  - id: C1
    run: "gofmt -l cmd/smind internal/permpolicy internal/wsmode internal/runs internal/inbox internal/wsapi internal/store"
    timeoutSec: 120
  - id: C2
    run: "git diff --name-only origin/develop...HEAD"
    timeoutSec: 60
  - id: C3
    run: "go vet ./internal/permpolicy ./internal/wsmode ./internal/runs ./internal/inbox ./internal/wsapi ./cmd/smind ./internal/store"
    timeoutSec: 600
changeSet:
  - internal/permpolicy/steward_scope.go
  - internal/permpolicy/steward_scope_test.go
  - internal/wsmode/approver.go
  - internal/wsmode/approver_test.go
  - internal/store/policyaudit.go
  - internal/wsapi/policy.go
  - internal/wsapi/policy_test.go
  - internal/runs/steward_mode.go
  - internal/runs/registry.go
  - internal/runs/steward_mode_test.go
  - internal/inbox/inbox.go
  - internal/inbox/inbox_test.go
  - cmd/smind/policy.go
  - cmd/smind/policy_test.go
  - cmd/smind/permission_detail.go
  - cmd/smind/permission_detail_test.go
  - docs/modes.md
  - docs/permissions-and-safety.md
  - docs/validation/1349-steward-skip-reasons.contract.md
writeScope:
  paths: []
limits: { budgetUsd: 2, maxMinutes: 60 }
---

Whole-diff validation contract for #1349 (Steward Mode records why an ask was not
handed to the Steward), part of #1225. No Human decisions: the issue fixes the
observable behaviour, and nothing here widens what the Steward may judge.

Notes for the validator:
- `steward_skip` is written by `wsmode.Approver.Approve` for the four pre-judge
  exits (rule asked, scope, override, cap) and only when the workspace mode is
  Steward. A Steward error keeps its `steward_error` row (asserted in
  TestApprover_HumanFirstCases); the mode check itself is the
  `Supervised_NoSkipRow` mutation.
- The live-case test reproduces the request shape from the issue; the exact
  command is not recoverable from the report, so the test pins both the judged
  clean compound and the exact reason for the glued-terminator variant.
- The skip reason reaches the card through `taskrunner.PermissionDetail.Policy`
  (`RuleID` `steward-skip`): the Inbox summary appends it and
  `renderPermissionDetail` prints it, so `smind task permissions` shows it.
