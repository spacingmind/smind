---
v: 1
milestone: "policy-push-resolve-1344"
base: "origin/develop"
planRef: "https://github.com/spacingmind/smind/issues/1344"
acs:
  - id: PUSH-ALLOWED
    text: "From a task worktree checked out on its task branch, `git push`, `git push origin HEAD` and `git push -u origin HEAD` are allowed by the lead-push-own-branch rule (the bare form only with upstream origin/<taskBranch>), and the audit target shows the resolved `git push origin <taskBranch>`."
    covers:
      tests: [TestPolicyPush_BarePush_TaskBranchUpstream_Allowed, TestPolicyPush_HeadRefspec_OnTaskBranch_Allowed]
      mutations: [M_BARE_SHORTHAND, M_HEAD_SHORTHAND, M_AUDIT_TARGET]
  - id: PUSH-ASKS
    text: "The same commands ask when the worktree is on another branch, the bare push's upstream points elsewhere or is missing, the cwd is outside the task worktree, or the repo's push configuration would send the bare push elsewhere or force it. Nothing is resolved from an untrusted cwd and an error is never an allow."
    covers:
      tests: [TestPolicyPush_HeadRefspec_OtherBranch_Asks, TestPolicyPush_BarePush_UpstreamElsewhere_Asks, TestPolicyPush_BarePush_NoUpstream_Asks, TestPolicyPush_CwdOutsideWorktree_Asks, TestPolicyPush_BarePush_ConfigRedirect_Asks]
      mutations: [M_UPSTREAM_IGNORED, M_BRANCH_FORGED, M_CWD_NOT_GUARDED, M_CONFIG_IGNORED]
  - id: FORCE-FLOOR
    text: "`--force`, `-f`, `--force-with-lease` and `+refspec` still hit the no-force-push floor; the floor is judged on the command as written, before any resolution."
    covers:
      tests: [TestPolicyPush_ForceVariants_HitFloor]
      mutations: [M_FLOOR_SKIPPED]
  - id: RESOLVE-ERROR
    text: "A worktree state that cannot be read (detached HEAD here, a timeout in production) resolves nothing and the request asks."
    covers:
      tests: [TestPolicyPush_ResolveError_Asks]
  - id: DOCS
    text: "docs/permissions-and-safety.md describes the resolution: the shorthand forms, the branch and upstream reads, the config guard, the worktree-only cwd, the short timeout, error-means-ask, the force floor first, and the audit target."
    covers:
      commands: [DIFF]
  - id: DIFF-REVIEW
    text: "Review every changed file: internal/permpolicy/push.go, internal/permpolicy/push_test.go, internal/permpolicy/decide.go, internal/runs/lead_push_policy_test.go, docs/permissions-and-safety.md, docs/validation/1344-policy-push-resolve.contract.md. No policy rule or floor widened; the existing lead-push-own-branch rule is unchanged; git stays read-only, hardened, and limited to the task worktree."
    covers:
      commands: [DIFF]
tests:
  - name: TestPolicyPush_BarePush_TaskBranchUpstream_Allowed
    run: "go test ./internal/permpolicy -run '^TestPolicyPush_BarePush_TaskBranchUpstream_Allowed$' -count=1"
    timeoutSec: 120
  - name: TestPolicyPush_HeadRefspec_OnTaskBranch_Allowed
    run: "go test ./internal/permpolicy -run '^TestPolicyPush_HeadRefspec_OnTaskBranch_Allowed$' -count=1"
    timeoutSec: 120
  - name: TestPolicyPush_HeadRefspec_OtherBranch_Asks
    run: "go test ./internal/permpolicy -run '^TestPolicyPush_HeadRefspec_OtherBranch_Asks$' -count=1"
    timeoutSec: 120
  - name: TestPolicyPush_BarePush_UpstreamElsewhere_Asks
    run: "go test ./internal/permpolicy -run '^TestPolicyPush_BarePush_UpstreamElsewhere_Asks$' -count=1"
    timeoutSec: 120
  - name: TestPolicyPush_BarePush_NoUpstream_Asks
    run: "go test ./internal/permpolicy -run '^TestPolicyPush_BarePush_NoUpstream_Asks$' -count=1"
    timeoutSec: 120
  - name: TestPolicyPush_ForceVariants_HitFloor
    run: "go test ./internal/permpolicy -run '^TestPolicyPush_ForceVariants_HitFloor$' -count=1"
    timeoutSec: 120
  - name: TestPolicyPush_ResolveError_Asks
    run: "go test ./internal/permpolicy -run '^TestPolicyPush_ResolveError_Asks$' -count=1"
    timeoutSec: 120
  - name: TestPolicyPush_CwdOutsideWorktree_Asks
    run: "go test ./internal/permpolicy -run '^TestPolicyPush_CwdOutsideWorktree_Asks$' -count=1"
    timeoutSec: 120
  - name: TestPolicyPush_BarePush_ConfigRedirect_Asks
    run: "go test ./internal/permpolicy -run '^TestPolicyPush_BarePush_ConfigRedirect_Asks$' -count=1"
    timeoutSec: 120
  - name: TestLeadSeat_GitPushOwnBranch_NoHuman
    run: "go test ./internal/runs -run '^TestLeadSeat_GitPushOwnBranch_NoHuman$' -count=1"
    timeoutSec: 300
mutations:
  - id: M_BARE_SHORTHAND
    file: internal/permpolicy/push.go
    find: "case len(rest) == 0:\n\t\treturn true, true"
    replace: "case len(rest) == 0:\n\t\treturn false, false"
    expectFail: [TestPolicyPush_BarePush_TaskBranchUpstream_Allowed]
  - id: M_HEAD_SHORTHAND
    file: internal/permpolicy/push.go
    find: "case len(rest) == 2 && rest[0] == \"origin\" && rest[1] == \"HEAD\":\n\t\treturn false, true"
    replace: "case len(rest) == 2 && rest[0] == \"origin\" && rest[1] == \"HEAD\":\n\t\treturn false, false"
    expectFail: [TestPolicyPush_HeadRefspec_OnTaskBranch_Allowed]
  - id: M_UPSTREAM_IGNORED
    file: internal/permpolicy/push.go
    find: "\t\tif err != nil || up != \"origin/\"+branch {"
    replace: "\t\tif err != nil || up == \"\" {"
    expectFail: [TestPolicyPush_BarePush_UpstreamElsewhere_Asks]
  - id: M_CONFIG_IGNORED
    file: internal/permpolicy/push.go
    find: "\t\tif err != nil || !barePushConfigSafe(cfg, branch) {"
    replace: "\t\tif err != nil || barePushConfigSafe(cfg, branch) && false {"
    expectFail: [TestPolicyPush_BarePush_ConfigRedirect_Asks]
  - id: M_AUDIT_TARGET
    file: internal/permpolicy/decide.go
    find: "\t\t\td.Normalized = resolvePushSegments(req, p.Segments, cwd, d.Normalized)"
    replace: "\t\t\t_ = resolvePushSegments(req, p.Segments, cwd, d.Normalized)"
    expectFail: [TestPolicyPush_BarePush_TaskBranchUpstream_Allowed, TestPolicyPush_HeadRefspec_OnTaskBranch_Allowed]
  - id: M_BRANCH_FORGED
    file: internal/permpolicy/push.go
    find: "\tseg.Argv = []string{\"git\", \"push\", \"origin\", branch}"
    replace: "\tseg.Argv = []string{\"git\", \"push\", \"origin\", req.TaskBranch}"
    expectFail: [TestPolicyPush_HeadRefspec_OtherBranch_Asks]
  - id: M_CWD_NOT_GUARDED
    file: internal/permpolicy/push.go
    find: "\tif err != nil || !withinScope([]string{\"{worktree}\"}, req, seg, nil, rc) {"
    replace: "\tif err != nil {"
    expectFail: [TestPolicyPush_CwdOutsideWorktree_Asks]
  - id: M_FLOOR_SKIPPED
    file: internal/permpolicy/decide.go
    find: "\t\tif h, ok := CheckFloor(req, p); ok {\n\t\t\treturn floorDecision(d, req, p, h)\n\t\t}"
    replace: "\t\tif h, ok := CheckFloor(req, p); ok && false {\n\t\t\treturn floorDecision(d, req, p, h)\n\t\t}"
    expectFail: [TestPolicyPush_ForceVariants_HitFloor]
commands:
  - id: DIFF
    run: "git diff --name-only origin/develop"
    timeoutSec: 60
  - id: VET
    run: "go vet ./internal/permpolicy ./internal/runs"
    timeoutSec: 240
  - id: FORMAT
    run: "gofmt -l internal/permpolicy/push.go internal/permpolicy/push_test.go internal/permpolicy/decide.go internal/runs/lead_push_policy_test.go"
    timeoutSec: 60
writeScope:
  paths: []
limits: { budgetUsd: 1.5, maxMinutes: 30 }
---

Size: M. Spec: #1344, Part of #1225 (the last Phase 1 item).

`git push`, `git push origin HEAD` and `git push -u origin HEAD` are resolved
from the task worktree before the rules match: the checked-out branch
(`git symbolic-ref --short HEAD`), and for a bare push its upstream
(`git rev-parse --abbrev-ref @{u}`, which must be `origin/<branch>`) plus a push
configuration that cannot redirect or force it. The segment is then matched as
`git push origin <branch>`, so the existing lead-push-own-branch rule decides,
and the audit target records the resolved form. Git runs read-only, hardened
(`gitsafe`), with a 2 s timeout, and only when the segment's cwd is inside the
task worktree; any error resolves nothing and the request asks. The no-force-push
floor still runs first on the command as written.

Decisions: the upstream check applies to the bare form only (a HEAD refspec
names origin and the branch itself), matching the issue's proposed solution and
named tests. Beyond the issue, a bare push is also asked when the repository's
push config would push elsewhere or force (`remote.origin.push`, mirror, tag
option, follow-tags, `matching` default, another push remote), because that
config is worktree-writable and a force refspec there would bypass the floor.
