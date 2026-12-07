---
v: 1
milestone: "Scope web event refetches to the shown task/tree (#1370)"
base: origin/develop
planRef: "#1370"
acs:
  - id: AC1
    text: "Events for tasks outside the shown tree cause zero task.tree/run.list refetches; events for the shown tree cause exactly one debounced refetch, and two mounted hooks (rail + Agents tab) still cost one."
    covers: { tests: [monitoring_ignores_other_tasks_and_dedupes_double_mount], mutations: [M4] }
  - id: AC2
    text: "task.tree is called with an abort signal."
    covers: { tests: [monitoring_task_tree_call_carries_an_abort_signal], mutations: [] }
  - id: AC3
    text: "task.get relations refetch only for the shown task's task.git/run.status/validation.updated events (other tasks: zero calls; shown task: one debounced)."
    covers: { tests: [relations_refetch_only_for_the_shown_task], mutations: [M5] }
  - id: AC4
    text: "run.list is filtered: the monitoring view calls run.list {taskIds} with exactly the shown tree's ids (never param-less, and not before the tree is known), refetched once per burst of in-tree events and not for other tasks' events. The daemon filter returns only those tasks' runs, rejects taskIds combined with taskId/chatId and more than 500 ids."
    covers: { tests: [run_list_is_filtered_to_the_shown_tree_and_refetched_once_per_burst, TestRunList_TaskIDsFiltersToThoseTasks], mutations: [M1, M3] }
  - id: AC5
    text: "The Agents tab no longer polls tree.overview every 5 s: it refreshes with the shared debounced burst (one extra call for two events), with a 60 s fallback because tree posts emit no client event."
    covers: { tests: [agents_tab_overview_follows_the_event_burst_not_a_5s_poll], mutations: [M2] }
  - id: AC6
    text: "Diff review: read every file in git diff --stat origin/develop...HEAD (wsapi admission/handlers/test, web hooks/lib/components and tests, docs/orchestration.md) plus this contract; no unrelated change."
    covers: { commands: [C1] }
  - id: AC7
    text: "The budget chip shares the shown task's relations task.get entry (header + relations hook = one call; other tasks' events cause none); the failover hook refetches only for its own task's run.status, aborts a superseded run.list and ignores its late answer."
    covers: { tests: [budget_control_shares_the_relations_query_with_no_per_event_refetch, failover_hook_scoping_and_stale_answer], mutations: [M6, M7, M8] }
tests:
  - { name: monitoring_ignores_other_tasks_and_dedupes_double_mount, run: "bun --cwd web/packages/ui run test src/hooks/event-scoping.test.tsx -t monitoring_ignores_other_tasks_and_dedupes_double_mount", timeoutSec: 300 }
  - { name: monitoring_task_tree_call_carries_an_abort_signal, run: "bun --cwd web/packages/ui run test src/hooks/event-scoping.test.tsx -t monitoring_task_tree_call_carries_an_abort_signal", timeoutSec: 300 }
  - { name: relations_refetch_only_for_the_shown_task, run: "bun --cwd web/packages/ui run test src/hooks/event-scoping.test.tsx -t relations_refetch_only_for_the_shown_task", timeoutSec: 300 }
  - { name: run_list_is_filtered_to_the_shown_tree_and_refetched_once_per_burst, run: "bun --cwd web/packages/ui run test src/hooks/event-scoping.test.tsx -t run_list_is_filtered_to_the_shown_tree_and_refetched_once_per_burst", timeoutSec: 300 }
  - { name: agents_tab_overview_follows_the_event_burst_not_a_5s_poll, run: "bun --cwd web/packages/ui run test src/components/agents/agents-panel.test.tsx -t agents_tab_overview_follows_the_event_burst_not_a_5s_poll", timeoutSec: 300 }
  - { name: TestRunList_TaskIDsFiltersToThoseTasks, run: "go test ./internal/wsapi -run '^TestRunList_TaskIDsFiltersToThoseTasks$' -count=1", timeoutSec: 600 }
  - { name: budget_control_shares_the_relations_query_with_no_per_event_refetch, run: "bun --cwd web/packages/ui run test src/hooks/event-scoping.test.tsx -t budget_control_shares_the_relations_query_with_no_per_event_refetch", timeoutSec: 300 }
  - { name: failover_hook_scoping_and_stale_answer, run: "bun --cwd web/packages/ui run test src/hooks/use-run-failover-index.test.tsx", timeoutSec: 300 }
mutations:
  - { id: M1, file: web/packages/ui/src/hooks/use-agent-monitoring.ts, change: "Ask run.list with no filter.", find: "{ taskIds: treeTaskIds }, { signal }", replace: "undefined, { signal }", expectFail: [run_list_is_filtered_to_the_shown_tree_and_refetched_once_per_burst, agents_tab_overview_follows_the_event_burst_not_a_5s_poll] }
  - { id: M2, file: web/packages/ui/src/hooks/use-agent-monitoring.ts, change: "Drop the overview refresh from the debounced burst.", find: "      void queryClient.invalidateQueries({ queryKey: queryKeys.treeOverview(taskId) });\n", replace: "", expectFail: [agents_tab_overview_follows_the_event_burst_not_a_5s_poll] }
  - { id: M3, file: internal/wsapi/handlers.go, change: "taskIds returns every registry run instead of those tasks' runs.", find: "out = append(out, reg.ListFiltered(id, 0, runs.Status(p.Status))...)", replace: "out = append(out, reg.List(0)...)", expectFail: [TestRunList_TaskIDsFiltersToThoseTasks] }
  - { id: M4, file: web/packages/ui/src/hooks/use-agent-monitoring.ts, change: "Remove the shown-tree scope guard.", find: "      if (id !== null && id !== taskId && !treeIds.current.has(id)) return;\n", replace: "", expectFail: [monitoring_ignores_other_tasks_and_dedupes_double_mount] }
  - { id: M5, file: web/packages/ui/src/hooks/use-task-relations.ts, change: "Remove the shown-task scope guard.", find: "if (id !== null && id !== taskId) return;", replace: "", expectFail: [relations_refetch_only_for_the_shown_task] }
  - { id: M6, file: web/packages/ui/src/lib/query-keys.ts, change: "Budget chip back on its own task.budget key.", find: "taskBudget: (taskId: number) => [\"task.get\", { id: taskId, relations: true }] as const,", replace: "taskBudget: (taskId: number) => [\"task.budget\", { taskId }] as const,", expectFail: [budget_control_shares_the_relations_query_with_no_per_event_refetch] }
  - { id: M7, file: web/packages/ui/src/hooks/use-run-failover-index.ts, change: "Refetch on any task's run.status.", find: "if (p?.taskId === taskId) load();", replace: "load();", expectFail: [failover_hook_scoping_and_stale_answer] }
  - { id: M8, file: web/packages/ui/src/hooks/use-run-failover-index.ts, change: "Accept a superseded answer.", find: "if (!cancelled && mine === seq)", replace: "if (!cancelled)", expectFail: [failover_hook_scoping_and_stale_answer] }
commands:
  - { id: C1, run: "git diff --stat origin/develop...HEAD", timeoutSec: 60 }
writeScope:
  paths:
    - internal/wsapi
    - web/packages/ui/src
    - docs
limits:
  budgetUsd: 1.5
  maxMinutes: 45
---

#1370 web part plus the run.list filter. Decisions: `run.list` gains an additive
`taskIds` filter (registry runs of those tasks, cap 500, read-only like the
existing filters); the monitoring view waits for the tree and keys its run query
by the sorted id list (prefix-matched by `runList()` invalidations); tree posts
emit no client event so the overview keeps a 60 s fallback poll. Broad suites
are covered by CI.
