---
v: 1
milestone: "inbox-derive-cache-1375"
base: "origin/develop"
planRef: "https://github.com/spacingmind/smind/issues/1375"
acs:
  - id: ONE-DERIVE
    text: "Count + List + Fingerprint after one poke run derive once; a later Invalidate (poke) derives again."
    covers:
      tests: [TestInbox_CountListFingerprint_OneDerivePerPoke]
      mutations: [M_CACHE]
  - id: HEAD-ONCE
    text: "steward List computes Head once per task per call."
    covers:
      tests: [TestList_HeadOncePerTaskPerCall]
      mutations: [M_HEAD]
  - id: DEDUPE
    text: "ListCurrent dedupes rows per task before view(), so Head runs once for five rows of one task."
    covers:
      tests: [TestListCurrent_DedupesBeforeView]
      mutations: [M_HEAD]
  - id: NO-SUBSCRIBERS
    text: "A poke with no subscribers runs no derive."
    covers:
      tests: [TestInbox_PokeWithNoSubscribers_NoDerive]
tests:
  - name: TestInbox_CountListFingerprint_OneDerivePerPoke
    run: "cd /Volumes/SN7100/Coding/.local/worktrees/smind/4/lead-1375-stability-audit-dneln7rbk72w && go test ./internal/inbox -run '^TestInbox_CountListFingerprint_OneDerivePerPoke$' -count=1"
    timeoutSec: 120
  - name: TestList_HeadOncePerTaskPerCall
    run: "cd /Volumes/SN7100/Coding/.local/worktrees/smind/4/lead-1375-stability-audit-dneln7rbk72w && go test ./internal/steward -run '^TestList_HeadOncePerTaskPerCall$' -count=1"
    timeoutSec: 300
  - name: TestListCurrent_DedupesBeforeView
    run: "cd /Volumes/SN7100/Coding/.local/worktrees/smind/4/lead-1375-stability-audit-dneln7rbk72w && go test ./internal/steward -run '^TestListCurrent_DedupesBeforeView$' -count=1"
    timeoutSec: 300
  - name: TestInbox_PokeWithNoSubscribers_NoDerive
    run: "cd /Volumes/SN7100/Coding/.local/worktrees/smind/4/lead-1375-stability-audit-dneln7rbk72w && go test ./internal/wsapi -run '^TestInbox_PokeWithNoSubscribers_NoDerive$' -count=1"
    timeoutSec: 300
mutations:
  - id: M_CACHE
    file: internal/inbox/inbox.go
    find: "if s.cache != nil && !s.noCache {"
    replace: "if false && s.cache != nil && !s.noCache {"
    expectFail: [TestInbox_CountListFingerprint_OneDerivePerPoke]
  - id: M_HEAD
    file: internal/steward/service.go
    find: "if h, ok := heads[row.TaskID]; ok {"
    replace: "if h, ok := heads[-row.TaskID]; ok {"
    expectFail: [TestList_HeadOncePerTaskPerCall, TestListCurrent_DedupesBeforeView]
---

# Inbox derive cache (#1375)

Spec is the issue.
