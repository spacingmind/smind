---
v: 1
milestone: "ACP permission extraction: ask when rawInput carries conflicting command keys (#1313)"
base: origin/develop
planRef: "#1313"
acs:
  - id: AC1
    text: "When rawInput carries more than one command key and the values differ, extraction fails closed with PolicyDoubt so the request asks; PolicyCommand is not trusted."
    covers: { tests: [TestACP_ConflictingCommandKeys_Asks] }
  - id: AC2
    text: "One command key set behaves as today; two identical command keys behave as today (no ask from this path)."
    covers: { tests: [TestACP_ConflictingCommandKeys_Asks] }
  - id: AC3
    text: "Existing ACP permission extraction tests remain green."
    covers: { tests: [TestACP_OpenCode_LongCommand_FullTextReachesPolicy, TestACP_Antigravity_PermissionRequest_ExtractsCommand, TestACP_OpenCode_PermissionRequest_ExtractsCommand, TestACP_ExecuteWithoutCommand_RecordsDoubt] }
  - id: AC4
    text: "Diff review: only the permission detail extraction and its ACP extraction test change; no unrelated files."
    covers: { commands: [diff] }
tests:
  - { name: TestACP_ConflictingCommandKeys_Asks, run: "go test ./internal/taskrunner -run TestACP_ConflictingCommandKeys_Asks -count=1", timeoutSec: 300 }
  - { name: TestACP_OpenCode_LongCommand_FullTextReachesPolicy, run: "go test ./internal/taskrunner -run TestACP_OpenCode_LongCommand_FullTextReachesPolicy -count=1", timeoutSec: 300 }
  - { name: TestACP_Antigravity_PermissionRequest_ExtractsCommand, run: "go test ./internal/taskrunner -run TestACP_Antigravity_PermissionRequest_ExtractsCommand -count=1", timeoutSec: 300 }
  - { name: TestACP_OpenCode_PermissionRequest_ExtractsCommand, run: "go test ./internal/taskrunner -run TestACP_OpenCode_PermissionRequest_ExtractsCommand -count=1", timeoutSec: 300 }
  - { name: TestACP_ExecuteWithoutCommand_RecordsDoubt, run: "go test ./internal/taskrunner -run TestACP_ExecuteWithoutCommand_RecordsDoubt -count=1", timeoutSec: 300 }
commands:
  - id: diff
    run: git diff origin/develop -- internal/taskrunner/permission_detail.go internal/taskrunner/permission_acp_extract_test.go docs/plans/active/1313-conflicting-command-keys.contract.md
mutations:
  - id: M1
    file: internal/taskrunner/permission_detail.go
    find: "return \"conflicting command keys in rawInput (\" + strings.Join(setKeys, \", \") + \")\""
    replace: "return \"\""
    expectFail: [TestACP_ConflictingCommandKeys_Asks]
writeScope:
  paths:
    - internal/taskrunner/permission_detail.go
    - internal/taskrunner/permission_acp_extract_test.go
    - docs/plans/active/1313-conflicting-command-keys.contract.md
---
