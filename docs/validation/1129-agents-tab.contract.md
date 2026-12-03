---
{
  "v": 1,
  "milestone": "agents-tab-1129",
  "base": "origin/develop",
  "planRef": "https://github.com/spacingmind/smind/issues/1129",
  "acs": [
    {
      "id": "FACTS",
      "text": "Actual parent links, actual launch profile labels, current run identity, model, state, pending permissions/questions, last reported context, nullable own and subtree usage without double counting. Failed children remain visible.",
      "covers": {
        "tests": [
          "agents_tab_actual_parent_links_and_role_profiles",
          "agents_tab_row_state_usage_context_and_approvals",
          "agents_tab_own_vs_subtree_usage_no_double_count",
          "agents_tab_failed_child_retained_and_archive_guarded"
        ]
      },
      "visual": false
    },
    {
      "id": "CLAIMS",
      "text": "Progress and background-work extension types exist but have no live producer. No fabricated phase, accepted/planned, step progress or watched jobs. Context is grey and labelled context, never completion.",
      "covers": {
        "tests": [
          "agents_tab_reported_steps_vs_grey_context_fallback",
          "agents_tab_owner_phase_and_reported_accepted_planned",
          "agents_tab_watched_job_separate_from_passive_monitor"
        ]
      },
      "visual": false
    },
    {
      "id": "NATIVE",
      "text": "Provider subagent rows are scoped by owning run and parent tool-use id. Terminal parent-tool facts cannot regress on late replay. No duplicated child prose in the main timeline.",
      "covers": {
        "tests": [
          "agents_tab_native_subagent_run_link_and_replay"
        ]
      },
      "visual": false
    },
    {
      "id": "ACTIONS",
      "text": "Open chat and supported Stop use existing controls. Remote rows are read only. Archive finished reuses server dry-run, confirmation and partial failure UI.",
      "covers": {
        "tests": [
          "agents_tab_open_chat_stop_and_human_approval_routing"
        ]
      },
      "visual": false
    },
    {
      "id": "LIVE",
      "text": "TanStack Query keys and event bridge share a scoped data projection; stale/disconnected state is explicit and old replies cannot leak across trees.",
      "covers": {
        "tests": [
          "agents_tab_reconnect_stale_and_cross_tree_isolation"
        ]
      },
      "visual": false
    },
    {
      "id": "VISUAL",
      "text": "Agents tab is accessible in web/desktop, keyboard navigable, compact at 390, tokens and icons follow smind design rules and reduced motion is respected.",
      "covers": {
        "tests": [
          "agents_tab_keyboard_reduced_motion_1280_and_390"
        ],
        "frames": [
          "mixed-tree-1280",
          "mixed-tree-390",
          "unknown-context-1280",
          "unknown-context-390",
          "pending-approval-question-1280",
          "pending-approval-question-390",
          "failed-child-1280",
          "failed-child-390",
          "native-subagent-1280",
          "native-subagent-390",
          "archive-partial-failure-1280",
          "archive-partial-failure-390",
          "stale-1280",
          "stale-390",
          "reduced-motion-1280",
          "reduced-motion-390"
        ]
      },
      "visual": true,
      "visualReason": "New task tree tab, responsive row layout, state indicators and focus behavior require visual inspection in both themes."
    }
  ],
  "tests": [
    {
      "name": "agents_tab_actual_parent_links_and_role_profiles",
      "run": "cd web/packages/ui && bun run test src/lib/agent-monitoring.test.ts src/components/agents/agents-panel.test.tsx -t agents_tab_actual_parent_links_and_role_profiles",
      "timeoutSec": 120
    },
    {
      "name": "agents_tab_row_state_usage_context_and_approvals",
      "run": "cd web/packages/ui && bun run test src/lib/agent-monitoring.test.ts src/components/agents/agents-panel.test.tsx -t agents_tab_row_state_usage_context_and_approvals",
      "timeoutSec": 120
    },
    {
      "name": "agents_tab_reported_steps_vs_grey_context_fallback",
      "run": "cd web/packages/ui && bun run test src/lib/agent-monitoring.test.ts src/components/agents/agents-panel.test.tsx -t agents_tab_reported_steps_vs_grey_context_fallback",
      "timeoutSec": 120
    },
    {
      "name": "agents_tab_owner_phase_and_reported_accepted_planned",
      "run": "cd web/packages/ui && bun run test src/lib/agent-monitoring.test.ts src/components/agents/agents-panel.test.tsx -t agents_tab_owner_phase_and_reported_accepted_planned",
      "timeoutSec": 120
    },
    {
      "name": "agents_tab_own_vs_subtree_usage_no_double_count",
      "run": "cd web/packages/ui && bun run test src/lib/agent-monitoring.test.ts src/components/agents/agents-panel.test.tsx -t agents_tab_own_vs_subtree_usage_no_double_count",
      "timeoutSec": 120
    },
    {
      "name": "agents_tab_native_subagent_run_link_and_replay",
      "run": "cd web/packages/ui && bun run test src/lib/agent-monitoring.test.ts src/components/agents/agents-panel.test.tsx -t agents_tab_native_subagent_run_link_and_replay",
      "timeoutSec": 120
    },
    {
      "name": "agents_tab_watched_job_separate_from_passive_monitor",
      "run": "cd web/packages/ui && bun run test src/lib/agent-monitoring.test.ts src/components/agents/agents-panel.test.tsx -t agents_tab_watched_job_separate_from_passive_monitor",
      "timeoutSec": 120
    },
    {
      "name": "agents_tab_failed_child_retained_and_archive_guarded",
      "run": "cd web/packages/ui && bun run test src/lib/agent-monitoring.test.ts src/components/agents/agents-panel.test.tsx -t agents_tab_failed_child_retained_and_archive_guarded",
      "timeoutSec": 120
    },
    {
      "name": "agents_tab_open_chat_stop_and_human_approval_routing",
      "run": "cd web/packages/ui && bun run test src/lib/agent-monitoring.test.ts src/components/agents/agents-panel.test.tsx -t agents_tab_open_chat_stop_and_human_approval_routing",
      "timeoutSec": 120
    },
    {
      "name": "agents_tab_reconnect_stale_and_cross_tree_isolation",
      "run": "cd web/packages/ui && bun run test src/lib/agent-monitoring.test.ts src/components/agents/agents-panel.test.tsx -t agents_tab_reconnect_stale_and_cross_tree_isolation",
      "timeoutSec": 120
    },
    {
      "name": "agents_tab_keyboard_reduced_motion_1280_and_390",
      "run": "cd web/packages/ui && bun run test src/lib/agent-monitoring.test.ts src/components/agents/agents-panel.test.tsx -t agents_tab_keyboard_reduced_motion_1280_and_390",
      "timeoutSec": 120
    }
  ],
  "mutations": [
    {
      "id": "scope",
      "file": "web/packages/ui/src/lib/agent-monitoring.ts",
      "change": "Remove filtering of runs by task ID so a foreign task run is selected.",
      "expectFail": [
        "agents_tab_actual_parent_links_and_role_profiles"
      ]
    },
    {
      "id": "unknown",
      "file": "web/packages/ui/src/lib/agent-monitoring.ts",
      "change": "Replace absent context with 0/100 instead of null.",
      "expectFail": [
        "agents_tab_reported_steps_vs_grey_context_fallback"
      ]
    },
    {
      "id": "usage",
      "file": "web/packages/ui/src/lib/agent-monitoring.ts",
      "change": "Use subtree totals as own task usage.",
      "expectFail": [
        "agents_tab_own_vs_subtree_usage_no_double_count"
      ]
    }
  ],
  "frames": [
    {
      "id": "mixed-tree-1280",
      "surface": "web #/workspace/1/task/1/agents",
      "state": "mixed-tree",
      "viewport": [
        1280,
        900
      ],
      "theme": [
        "light",
        "dark"
      ],
      "harness": "repo qaframes harness; scenarios docs/validation/1129-agents-tab.scenarios.json; seed docs/validation/1129-agents-tab.seed.json"
    },
    {
      "id": "mixed-tree-390",
      "surface": "web #/workspace/1/task/1/agents",
      "state": "mixed-tree",
      "viewport": [
        390,
        900
      ],
      "theme": [
        "light",
        "dark"
      ],
      "harness": "repo qaframes harness; scenarios docs/validation/1129-agents-tab.scenarios.json; seed docs/validation/1129-agents-tab.seed.json"
    },
    {
      "id": "unknown-context-1280",
      "surface": "web #/workspace/1/task/1/agents",
      "state": "unknown-context",
      "viewport": [
        1280,
        900
      ],
      "theme": [
        "light",
        "dark"
      ],
      "harness": "repo qaframes harness; scenarios docs/validation/1129-agents-tab.scenarios.json; seed docs/validation/1129-agents-tab.seed.json"
    },
    {
      "id": "unknown-context-390",
      "surface": "web #/workspace/1/task/1/agents",
      "state": "unknown-context",
      "viewport": [
        390,
        900
      ],
      "theme": [
        "light",
        "dark"
      ],
      "harness": "repo qaframes harness; scenarios docs/validation/1129-agents-tab.scenarios.json; seed docs/validation/1129-agents-tab.seed.json"
    },
    {
      "id": "pending-approval-question-1280",
      "surface": "web #/workspace/1/task/1/agents",
      "state": "pending-approval-question",
      "viewport": [
        1280,
        900
      ],
      "theme": [
        "light",
        "dark"
      ],
      "harness": "repo qaframes harness; scenarios docs/validation/1129-agents-tab.scenarios.json; seed docs/validation/1129-agents-tab.seed.json"
    },
    {
      "id": "pending-approval-question-390",
      "surface": "web #/workspace/1/task/1/agents",
      "state": "pending-approval-question",
      "viewport": [
        390,
        900
      ],
      "theme": [
        "light",
        "dark"
      ],
      "harness": "repo qaframes harness; scenarios docs/validation/1129-agents-tab.scenarios.json; seed docs/validation/1129-agents-tab.seed.json"
    },
    {
      "id": "failed-child-1280",
      "surface": "web #/workspace/1/task/1/agents",
      "state": "failed-child",
      "viewport": [
        1280,
        900
      ],
      "theme": [
        "light",
        "dark"
      ],
      "harness": "repo qaframes harness; scenarios docs/validation/1129-agents-tab.scenarios.json; seed docs/validation/1129-agents-tab.seed.json"
    },
    {
      "id": "failed-child-390",
      "surface": "web #/workspace/1/task/1/agents",
      "state": "failed-child",
      "viewport": [
        390,
        900
      ],
      "theme": [
        "light",
        "dark"
      ],
      "harness": "repo qaframes harness; scenarios docs/validation/1129-agents-tab.scenarios.json; seed docs/validation/1129-agents-tab.seed.json"
    },
    {
      "id": "native-subagent-1280",
      "surface": "web #/workspace/1/task/1/agents",
      "state": "native-subagent",
      "viewport": [
        1280,
        900
      ],
      "theme": [
        "light",
        "dark"
      ],
      "harness": "repo qaframes harness; scenarios docs/validation/1129-agents-tab.scenarios.json; seed docs/validation/1129-agents-tab.seed.json"
    },
    {
      "id": "native-subagent-390",
      "surface": "web #/workspace/1/task/1/agents",
      "state": "native-subagent",
      "viewport": [
        390,
        900
      ],
      "theme": [
        "light",
        "dark"
      ],
      "harness": "repo qaframes harness; scenarios docs/validation/1129-agents-tab.scenarios.json; seed docs/validation/1129-agents-tab.seed.json"
    },
    {
      "id": "archive-partial-failure-1280",
      "surface": "web #/workspace/1/task/1/agents",
      "state": "archive-partial-failure",
      "viewport": [
        1280,
        900
      ],
      "theme": [
        "light",
        "dark"
      ],
      "harness": "repo qaframes harness; scenarios docs/validation/1129-agents-tab.scenarios.json; seed docs/validation/1129-agents-tab.seed.json"
    },
    {
      "id": "archive-partial-failure-390",
      "surface": "web #/workspace/1/task/1/agents",
      "state": "archive-partial-failure",
      "viewport": [
        390,
        900
      ],
      "theme": [
        "light",
        "dark"
      ],
      "harness": "repo qaframes harness; scenarios docs/validation/1129-agents-tab.scenarios.json; seed docs/validation/1129-agents-tab.seed.json"
    },
    {
      "id": "stale-1280",
      "surface": "web #/workspace/1/task/1/agents",
      "state": "stale",
      "viewport": [
        1280,
        900
      ],
      "theme": [
        "light",
        "dark"
      ],
      "harness": "repo qaframes harness; scenarios docs/validation/1129-agents-tab.scenarios.json; seed docs/validation/1129-agents-tab.seed.json"
    },
    {
      "id": "stale-390",
      "surface": "web #/workspace/1/task/1/agents",
      "state": "stale",
      "viewport": [
        390,
        900
      ],
      "theme": [
        "light",
        "dark"
      ],
      "harness": "repo qaframes harness; scenarios docs/validation/1129-agents-tab.scenarios.json; seed docs/validation/1129-agents-tab.seed.json"
    },
    {
      "id": "reduced-motion-1280",
      "surface": "web #/workspace/1/task/1/agents",
      "state": "reduced-motion",
      "viewport": [
        1280,
        900
      ],
      "theme": [
        "light",
        "dark"
      ],
      "harness": "repo qaframes harness; scenarios docs/validation/1129-agents-tab.scenarios.json; seed docs/validation/1129-agents-tab.seed.json"
    },
    {
      "id": "reduced-motion-390",
      "surface": "web #/workspace/1/task/1/agents",
      "state": "reduced-motion",
      "viewport": [
        390,
        900
      ],
      "theme": [
        "light",
        "dark"
      ],
      "harness": "repo qaframes harness; scenarios docs/validation/1129-agents-tab.scenarios.json; seed docs/validation/1129-agents-tab.seed.json"
    }
  ],
  "commands": [
    {
      "id": "web-typecheck",
      "run": "cd web/packages/ui && bun run typecheck",
      "timeoutSec": 300
    },
    {
      "id": "task-test",
      "run": "task test",
      "timeoutSec": 1800
    },
    {
      "id": "task-lint",
      "run": "task lint",
      "timeoutSec": 900
    },
    {
      "id": "go-build-vet",
      "run": "go build -p 2 ./cmd/smind && go vet -p 2 ./internal/tasktree ./internal/taskrunner ./internal/wsapi",
      "timeoutSec": 900
    }
  ],
  "writeScope": {
    "paths": [
      "web/packages/ui/src/lib/agent-monitoring.ts"
    ]
  },
  "evidenceDir": "auto",
  "limits": {
    "budgetUsd": 1.5,
    "maxMinutes": 120
  }
}
---

# Agents tab — #1129

Size: L (6) — scope 2, PRs 1, risk 1, decisions 1, verify 1.

Spec source: https://github.com/spacingmind/smind/issues/1129 and Human batch brief.
This contract records the first authorized increment before code. Progress stays in issue comments.

## Decisions and scope

Use actual `task.tree` links; never infer a role from depth. Combine existing run summaries and profile names in a shared pure projection consumed by TanStack Query. Existing task/run ids scope all navigation and stop actions. No cost is synthesized: reported subscription-provider cost is labelled approximate API price using the Usage screen rules. Unknown/partial data stays explicit.

Native subagents use the owning run and Claude parent tool-use linkage; do not expose nested prose as parent prose or introduce new permission authority. Preserve completion during replay. An unavailable provider feed says unavailable.

The Human explicitly deferred #1121, #1126 and #1128: background-work and reported-progress slots stay empty in live data. Fixture examples may show future row kinds but must be labelled fixtures. No scheduling, wakeup semantics, progress RPC, migrations, or automatic approval/archive. #1127 compact rail is a later separate PR; its shared projection is prepared here.

## Delivery and validation

One PR into develop, never merge. Free coding peers one at a time, named tests before implementation, one commit per step. Lead reviews diffs, reruns checks, mutation-checks meaningful tests, compares every light/dark pair at both widths and requests validator at exact PR head in its own scratch worktree. Long commands run foreground with timeout. Set TMPDIR=/Volumes/SN7100/Coding/.local/tmp GOMAXPROCS=4 and isolated SMIND_HOME for Go checks. Logs and frames under ~/.smind/dogfood/agent-monitoring/.
