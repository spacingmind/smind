---
v: 1
milestone: "E9 tree channel for a task tree (#1278)"
base: origin/develop
planRef: docs/orchestration.md
acs:
  - id: AC1
    text: "One journal topic per root task: tree.post and tree.mention kinds are journaled (scoped to root task id). Posts reach members as digest; mentions wake only the target."
    covers: { tests: [TreeChannel_MentionWakesOnlyTarget], mutations: [M3] }
  - id: AC2
    text: "MCP tools tree_post and tree_read exist; tree_read returns a resumable cursor in pages of at most 10 KB. A mention of a task outside the tree is rejected."
    covers: { tests: [TreeChannel_DeadMentionRejected, TreeChannel_ReadCursorNeverSkipsTrimmed], mutations: [M1, M2] }
  - id: AC3
    text: "The read cursor never skips trimmed posts: below the retention floor it returns an explicit resync with nextCursor at the floor."
    covers: { tests: [TreeChannel_ReadCursorNeverSkipsTrimmed], mutations: [M2] }
  - id: AC4
    text: "A narrator consumer keeps an overview per root (N of M done, blocked/failed/running counts, workstreams) shown in the web Agents tab as a board view."
    covers: { tests: [TreeChannel_NarratorOverviewMatchesTree], mutations: [M4] }
  - id: AC5
    text: "Rate cap per tree per minute is enforced on tree_post."
    covers: { tests: [TreeChannel_RateCapPerTree] }
  - id: AC6
    text: "Living docs: docs/orchestration.md documents the tree channel."
    covers: { commands: [C1] }
  - id: AC7
    text: "Diff review covers EVERY changed file (read each line by line, one-line finding per file). The full list is in the body section 'Diff review files'."
    covers: { commands: [C2] }
tests:
  - { name: TreeChannel_DeadMentionRejected, run: "go test ./internal/treechannel -run '^TestTreeChannel_DeadMentionRejected$' -count=1", timeoutSec: 600 }
  - { name: TreeChannel_ReadCursorNeverSkipsTrimmed, run: "go test ./internal/treechannel -run '^TestTreeChannel_ReadCursorNeverSkipsTrimmed$' -count=1", timeoutSec: 600 }
  - { name: TreeChannel_MentionWakesOnlyTarget, run: "go test ./internal/runs -run '^TestTreeChannel_MentionWakesOnlyTarget$' -count=1", timeoutSec: 600 }
  - { name: TreeChannel_RateCapPerTree, run: "go test ./internal/treechannel -run '^TestTreeChannel_RateCapPerTree$' -count=1", timeoutSec: 600 }
  - { name: TreeChannel_NarratorOverviewMatchesTree, run: "go test ./internal/treechannel -run '^TestTreeChannel_NarratorOverviewMatchesTree$' -count=1", timeoutSec: 600 }
mutations:
  - id: M1
    file: internal/treechannel/treechannel.go
    change: "a mention outside the tree is accepted"
    find: "		if !mok {"
    replace: "		if false && !mok {"
    expectFail: [TreeChannel_DeadMentionRejected]
  - id: M2
    file: internal/treechannel/treechannel.go
    change: "a cursor below the retention floor is not resynced (posts can be skipped)"
    find: "	if cursor < floor {"
    replace: "	if false && cursor < floor {"
    expectFail: [TreeChannel_ReadCursorNeverSkipsTrimmed]
  - id: M3
    file: internal/runs/follow.go
    change: "a mention wakes the author instead of the mentioned target"
    find: "	chats, err := reg.st.ListChatsByTask(p.Mention, false)"
    replace: "	chats, err := reg.st.ListChatsByTask(p.Author, false)"
    expectFail: [TreeChannel_MentionWakesOnlyTarget]
  - id: M4
    file: internal/treechannel/narrator.go
    change: "blocked tasks are never counted in the overview"
    find: '		case "blocked":'
    replace: '		case "blocked-x":'
    expectFail: [TreeChannel_NarratorOverviewMatchesTree]
commands:
  - { id: C1, run: "grep -q 'Tree channel' docs/orchestration.md && grep -q 'tree_post' docs/orchestration.md && grep -q 'tree_read' docs/orchestration.md", timeoutSec: 30 }
  - { id: C2, run: "git diff --name-only origin/develop...HEAD", timeoutSec: 30 }
writeScope:
  paths:
    - cmd/smind
    - internal/events
    - internal/runs
    - internal/store
    - internal/treechannel
    - internal/wsapi
    - web/packages/ui/src
    - docs
limits: { budgetUsd: 5, maxMinutes: 120 }
---

# #1278 (E9 of Discussion #1229, Part of #1225)

Tree channel for a task tree. No validation requested by this agent (scheduled by Human/Lead per brief).

Validator instructions (required):
- Run ONLY the named tests above (never whole packages, never `go test ./...`, never `task test`). Use the exact run commands as written.
- For AC7 diff review, read EVERY file in the list below line by line (not just `git diff --stat`) and give a one-line finding per file.
- Mutations are literal find/replace on the head commit, each `find` occurring exactly once. Apply one at a time, run only its `expectFail` test(s), confirm the named test fails, then revert before the next.

## Diff review files

Filled at the head commit by `git diff --name-only origin/develop...HEAD`; the command C2 is the source of truth.
