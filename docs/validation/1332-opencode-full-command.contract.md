---
v: 1
milestone: "opencode-full-command-1332"
base: "origin/develop"
planRef: "https://github.com/spacingmind/smind/issues/1332"
acs:
  - id: FULL-COMMAND
    text: "Match partial ACP permission requests by session and toolCallId; recover omitted rawInput/kind from that call only. Complete raw commands reach policy independently of the 2048-byte display cap."
    covers:
      tests: [TestACP_OpenCode_LongCommand_FullTextReachesPolicy, TestACP_PermissionToolCallCorrelation]
      mutations: [M_POLICY_CAP, M_CORRELATION]
  - id: EQUIVALENCE
    text: "OpenCode and claude-native lead seats receive the same rule allow for long commands; a forbidden suffix after byte 2048 still denies."
    covers:
      tests: [TestPolicy_OpenCodeSeat_EquivalentToClaudeSeat]
      mutations: [M_POLICY_CAP]
  - id: TRUNCATED-AUDIT
    text: "If only a visibly truncated title exists, ask with audit reason command truncated by provider; the recorded permission event retains the visible command."
    covers:
      tests: [TestPolicyAudit_TruncatedCommand_ReasonKept]
      mutations: [M_TRUNCATED_REASON, M_VISIBLE_TEXT]
  - id: DIFF-REVIEW
    text: "Review every changed file: internal/acp/client.go, internal/acp/permission.go, internal/acp/permission_test.go, internal/taskrunner/permission_detail.go, internal/taskrunner/permission_elide.go, internal/taskrunner/permission_elide_test.go, internal/taskrunner/permission_acp_extract_test.go, internal/runs/acp_extract_policy_test.go, docs/permissions-and-safety.md, docs/validation/1332-opencode-full-command.contract.md. No policy rules or floors widened; request input stays authoritative, cache is session/turn scoped, policy input stays out of JSON."
    covers:
      commands: [DIFF]
tests:
  - name: TestACP_OpenCode_LongCommand_FullTextReachesPolicy
    run: "go test ./internal/taskrunner -run '^TestACP_OpenCode_LongCommand_FullTextReachesPolicy$' -count=1"
    timeoutSec: 120
  - name: TestACP_PermissionToolCallCorrelation
    run: "go test ./internal/acp -run '^TestACP_PermissionToolCallCorrelation$' -count=1"
    timeoutSec: 120
  - name: TestPolicy_OpenCodeSeat_EquivalentToClaudeSeat
    run: "go test ./internal/runs -run '^TestPolicy_OpenCodeSeat_EquivalentToClaudeSeat$' -count=1"
    timeoutSec: 120
  - name: TestPolicyAudit_TruncatedCommand_ReasonKept
    run: "go test ./internal/runs -run '^TestPolicyAudit_TruncatedCommand_ReasonKept$' -count=1"
    timeoutSec: 120
mutations:
  - id: M_POLICY_CAP
    file: internal/taskrunner/permission_elide.go
    find: 'd.PolicyCommand = cmd'
    replace: 'd.PolicyCommand, d.PolicyTruncated = capBytes(cmd, detailCommandMaxBytes)'
    expectFail: [TestACP_OpenCode_LongCommand_FullTextReachesPolicy, TestPolicy_OpenCodeSeat_EquivalentToClaudeSeat]
  - id: M_CORRELATION
    file: internal/acp/permission.go
    find: 'req.ToolCall = c.permissionToolCall(req.SessionID, req.ToolCall)'
    replace: '// mutation: omit correlation'
    expectFail: [TestACP_PermissionToolCallCorrelation]
  - id: M_TRUNCATED_REASON
    file: internal/permpolicy/decide.go
    find: 'd.Reasons = []string{"command truncated by provider"}'
    replace: 'd.Reasons = []string{"unknown command"}'
    expectFail: [TestPolicyAudit_TruncatedCommand_ReasonKept]
  - id: M_VISIBLE_TEXT
    file: internal/taskrunner/permission_detail.go
    find: 'd.Command, _ = capBytes(tc.Title, detailCommandMaxBytes)'
    replace: 'd.Command = ""'
    expectFail: [TestPolicyAudit_TruncatedCommand_ReasonKept]
commands:
  - id: DIFF
    run: "git diff --name-only origin/develop"
    timeoutSec: 60
  - id: VET
    run: "go vet ./internal/acp ./internal/taskrunner ./internal/runs ./internal/permpolicy"
    timeoutSec: 120
  - id: FORMAT
    run: "gofmt -l internal/acp/client.go internal/acp/permission.go internal/acp/permission_test.go internal/taskrunner/permission_detail.go internal/taskrunner/permission_elide.go internal/taskrunner/permission_elide_test.go internal/taskrunner/permission_acp_extract_test.go internal/runs/acp_extract_policy_test.go"
    timeoutSec: 60
writeScope:
  paths: []
limits: { budgetUsd: 2, maxMinutes: 45 }
---

Size: M. Spec: #1332, Part of #1225, follow-up to #1310/#1312.
No validation request, per Human brief. Contract is local proof only.
