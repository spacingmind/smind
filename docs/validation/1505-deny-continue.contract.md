---
v: 1
milestone: "policy-deny-1505"
base: "origin/develop"
planRef: "https://github.com/spacingmind/smind/issues/1505"
acs:
  - id: AC1
    text: "One policy deny keeps the run going with its original goal, latest user message and policy warning, including absent or failed session resume."
    covers:
      tests: [TestPolicyDeny_SingleDenyContinuesRun, TestDenyContinue_PromptRetainsLatestUserMessage]
      mutations: [DROP_CONTEXT]
  - id: AC2
    text: "Once any rule reaches three denials, a later denial of another rule cannot bypass the cap."
    covers:
      tests: [TestDenyContinue_CapReachedThenOtherRuleDeny_StillEndsRun, TestPolicyDeny_RepeatedSameRuleCancelsRun]
      mutations: [DROP_STICKY_CAP]
tests:
  - name: TestPolicyDeny_SingleDenyContinuesRun
    run: 'cd "$(git rev-parse --show-toplevel)" && mkdir -p tmp/scratch && TMPDIR="$PWD/tmp/scratch" go test ./internal/runs -run "^TestPolicyDeny_SingleDenyContinuesRun$" -count=1'
    timeoutSec: 120
  - name: TestDenyContinue_PromptRetainsLatestUserMessage
    run: 'cd "$(git rev-parse --show-toplevel)" && mkdir -p tmp/scratch && TMPDIR="$PWD/tmp/scratch" go test ./internal/runs -run "^TestDenyContinue_PromptRetainsLatestUserMessage$" -count=1'
    timeoutSec: 120
  - name: TestDenyContinue_CapReachedThenOtherRuleDeny_StillEndsRun
    run: 'cd "$(git rev-parse --show-toplevel)" && mkdir -p tmp/scratch && TMPDIR="$PWD/tmp/scratch" go test ./internal/runs -run "^TestDenyContinue_CapReachedThenOtherRuleDeny_StillEndsRun$" -count=1'
    timeoutSec: 120
  - name: TestPolicyDeny_RepeatedSameRuleCancelsRun
    run: 'cd "$(git rev-parse --show-toplevel)" && mkdir -p tmp/scratch && TMPDIR="$PWD/tmp/scratch" go test ./internal/runs -run "^TestPolicyDeny_RepeatedSameRuleCancelsRun$" -count=1'
    timeoutSec: 120
mutations:
  - id: DROP_CONTEXT
    file: internal/runs/registry.go
    find: "prompt, resumeMsg = r.denyContinuePrompt(originalPrompt, resumeMsg), \"\""
    replace: "prompt, resumeMsg = resumeMsg, \"\""
    expectFail: [TestPolicyDeny_SingleDenyContinuesRun]
  - id: DROP_STICKY_CAP
    file: internal/runs/deny_continue.go
    find: "if s.capped != nil {"
    replace: "if false {"
    expectFail: [TestDenyContinue_CapReachedThenOtherRuleDeny_StillEndsRun]
writeScope:
  paths: []
limits: { budgetUsd: 1.5, maxMinutes: 20 }
---

Size M. Follow-up to validation 461 on PR #1508. The single-deny test checks
the prompt on the wire for session/load, session/resume, unsupported resume
and failed session/load. Real provider behavior remains unverified.
