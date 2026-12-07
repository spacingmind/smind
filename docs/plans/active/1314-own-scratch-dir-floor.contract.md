---
v: 1
milestone: "Exempt the run's own scratch dir from the no-install-state floor (#1314)"
base: origin/develop
planRef: "#1314"
acs:
  - id: AC1
    text: "The run's own scratch dir (<smind home>/scratch/<task id>) is exempt from the no-install-state floor for reads and writes. The exemption matches only the canonical decimal task-id dir (no prefix tricks) and only when the path resolves inside that dir (no ../ or symlink escape; a symlinked scratch/task component is not exempt)."
    covers:
      tests: [TestFloor_OwnScratchDir_Allowed, TestFloor_OtherTaskScratchDir_Denied, TestFloor_ScratchSymlinkEscape_Denied]
      mutations: [M1, M3]
  - id: AC2
    text: "Another task's scratch dir and the scratch root remain denied by the no-install-state floor."
    covers:
      tests: [TestFloor_OtherTaskScratchDir_Denied]
      mutations: [M2]
  - id: AC3
    text: "config.yaml, smind.db, keys/tokens and binaries under the smind home remain denied; the audit reason names the own-scratch exemption and names a real install-state deny."
    covers:
      tests: [TestFloor_ConfigAndDB_StillDenied, TestDecide_OwnScratchAuditReason]
      mutations: [M2, M4]
tests:
  - { name: TestFloor_OwnScratchDir_Allowed, run: "go test ./internal/permpolicy/ -run TestFloor_OwnScratchDir_Allowed -count=1", timeoutSec: 300 }
  - { name: TestFloor_OtherTaskScratchDir_Denied, run: "go test ./internal/permpolicy/ -run TestFloor_OtherTaskScratchDir_Denied -count=1", timeoutSec: 300 }
  - { name: TestFloor_ConfigAndDB_StillDenied, run: "go test ./internal/permpolicy/ -run TestFloor_ConfigAndDB_StillDenied -count=1", timeoutSec: 300 }
  - { name: TestFloor_ScratchSymlinkEscape_Denied, run: "go test ./internal/permpolicy/ -run TestFloor_ScratchSymlinkEscape_Denied -count=1", timeoutSec: 300 }
  - { name: TestDecide_OwnScratchAuditReason, run: "go test ./internal/permpolicy/ -run TestDecide_OwnScratchAuditReason -count=1", timeoutSec: 300 }
mutations:
  - id: M1
    file: internal/permpolicy/floor_scratch.go
    find: "return root != \"\" && req.pl().under(resolved, root)"
    replace: "return root != \"\" && req.pl().under(resolved, req.pl().join(req.SmindHome, \"scratch\"))"
    expectFail: [TestFloor_OtherTaskScratchDir_Denied]
  - id: M2
    file: internal/permpolicy/floor_paths.go
    find: "	// The run's own scratch dir is the one part of the install state it may\n\t// read and write; every other task's dir is not exempt (floor_scratch.go).\n\tif inOwnScratch(req, resolved) {\n\t\treturn false\n\t}"
    replace: ""
    expectFail: [TestFloor_OwnScratchDir_Allowed, TestDecide_OwnScratchAuditReason]
  - id: M3
    file: internal/permpolicy/floor_scratch.go
    find: "	if err != nil || !pl.eq(got, want) {\n\t\treturn \"\"\n\t}"
    replace: "	if err != nil {\n\t\treturn \"\"\n\t}"
    expectFail: [TestFloor_ScratchSymlinkEscape_Denied]
  - id: M4
    file: internal/permpolicy/floor_scratch.go
    find: "func withOwnScratchReason(req Request, d Decision) Decision {\n\tif note := ownScratchReason(req, d.Paths); note != \"\" {\n\t\td.Reasons = append(d.Reasons, note)\n\t}\n\treturn d\n}"
    replace: "func withOwnScratchReason(req Request, d Decision) Decision {\n\treturn d\n}"
    expectFail: [TestDecide_OwnScratchAuditReason]
writeScope:
  paths:
    - internal/permpolicy/decide.go
    - internal/permpolicy/floor_paths.go
    - internal/permpolicy/floor_scratch.go
    - internal/permpolicy/floor_scratch_test.go
    - docs/permissions-and-safety.md
    - docs/workspaces.md
limits:
  budgetUsd: 1
  maxMinutes: 60
---

#1314. No frames: no UI changes. Broad suites are covered by CI.
