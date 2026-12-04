---
v: 1
milestone: child events survive provider handover
base: origin/develop
planRef: https://github.com/spacingmind/smind/issues/1182
acs:
  - id: LIVE-CHAT
    text: Child completion wakes the newest runnable chat on the parent task with that chat's provider, model and profile.
    covers:
      tests: [TestParentNotify_HandoverWakesNewestLiveChat, TestParentNotify_HandoverDuringDebounce, TestParentNotify_ArchivedReplyChatFollowsHandover]
      mutations: [old-reply-chat]
  - id: DURABLE-WAKE
    text: A wake that fails before doing work remains pending and can be delivered after handover without duplicating a successful delivery.
    covers:
      tests: [TestParentNotify_FailedWakeDoesNotConsumeEvent, TestParentNotify_StartFailureLeavesEventQueued, TestParentNotify_NoLiveChatStaysPendingUntilHandover, TestFailover_ParentHearsSuccessorOnce]
tests:
  - name: TestParentNotify_HandoverWakesNewestLiveChat
    run: >-
      cd "$(git rev-parse --show-toplevel)" && task_test_home="$(mktemp -d)" && env HOME="$task_test_home" SMIND_HOME="$task_test_home/.smind" GOCACHE="$(go env GOCACHE)" GOPATH="$(go env GOPATH)" go test ./internal/runs -run '^TestParentNotify_HandoverWakesNewestLiveChat$' -count=1
    timeoutSec: 120
  - name: TestParentNotify_FailedWakeDoesNotConsumeEvent
    run: >-
      cd "$(git rev-parse --show-toplevel)" && task_test_home="$(mktemp -d)" && env HOME="$task_test_home" SMIND_HOME="$task_test_home/.smind" GOCACHE="$(go env GOCACHE)" GOPATH="$(go env GOPATH)" go test ./internal/runs -run '^TestParentNotify_FailedWakeDoesNotConsumeEvent$' -count=1
    timeoutSec: 120
  - name: TestParentNotify_HandoverDuringDebounce
    run: >-
      cd "$(git rev-parse --show-toplevel)" && task_test_home="$(mktemp -d)" && env HOME="$task_test_home" SMIND_HOME="$task_test_home/.smind" GOCACHE="$(go env GOCACHE)" GOPATH="$(go env GOPATH)" go test ./internal/runs -run '^TestParentNotify_HandoverDuringDebounce$' -count=1
    timeoutSec: 120
  - name: TestParentNotify_StartFailureLeavesEventQueued
    run: >-
      cd "$(git rev-parse --show-toplevel)" && task_test_home="$(mktemp -d)" && env HOME="$task_test_home" SMIND_HOME="$task_test_home/.smind" GOCACHE="$(go env GOCACHE)" GOPATH="$(go env GOPATH)" go test ./internal/runs -run '^TestParentNotify_StartFailureLeavesEventQueued$' -count=1
    timeoutSec: 120
  - name: TestParentNotify_NoLiveChatStaysPendingUntilHandover
    run: >-
      cd "$(git rev-parse --show-toplevel)" && task_test_home="$(mktemp -d)" && env HOME="$task_test_home" SMIND_HOME="$task_test_home/.smind" GOCACHE="$(go env GOCACHE)" GOPATH="$(go env GOPATH)" go test ./internal/runs -run '^TestParentNotify_NoLiveChatStaysPendingUntilHandover$' -count=1
    timeoutSec: 120
  - name: TestParentNotify_ArchivedReplyChatFollowsHandover
    run: >-
      cd "$(git rev-parse --show-toplevel)" && task_test_home="$(mktemp -d)" && env HOME="$task_test_home" SMIND_HOME="$task_test_home/.smind" GOCACHE="$(go env GOCACHE)" GOPATH="$(go env GOPATH)" go test ./internal/runs -run '^TestParentNotify_ArchivedReplyChatFollowsHandover$' -count=1
    timeoutSec: 120
  - name: TestFailover_ParentHearsSuccessorOnce
    run: >-
      cd "$(git rev-parse --show-toplevel)" && task_test_home="$(mktemp -d)" && env HOME="$task_test_home" SMIND_HOME="$task_test_home/.smind" GOCACHE="$(go env GOCACHE)" GOPATH="$(go env GOPATH)" go test ./internal/runs -run '^TestFailover_ParentHearsSuccessorOnce$' -count=1
    timeoutSec: 120
mutations:
  - id: old-reply-chat
    file: internal/runs/parentnotify.go
    change: In liveParentChat, restrict candidate chats to the original replyChatID, restoring the old reply-chat wake instead of selecting the newest runnable chat.
    expectFail: [TestParentNotify_HandoverWakesNewestLiveChat]
frames: []
commands: []
writeScope:
  paths: [internal/runs/parentnotify.go]
limits:
  budgetUsd: 1.5
  maxMinutes: 30
---
Size: M (3): scope 1, PRs 1, risk 1, decisions 0, verification 0.
Spec: issue #1182. No UI changes or frames. No retries of historical tasks.
Keep the durable queue item on an unsuccessful wake; select a runnable chat at enqueue and delivery boundaries. No schema or public API changes.
