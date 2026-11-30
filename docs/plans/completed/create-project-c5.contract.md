---
{
  "v": 1,
  "milestone": "C5: Add project — From a past session",
  "base": "origin/develop",
  "planRef": "docs/plans/active/create-project-c5.md",
  "acs": [
    {
      "id": "AC1",
      "text": "session.projects is human-only, not run-scoped, refused for agent runs, plugins (unit + subprocess) and fleet, and pinned in methods.golden.",
      "covers": {
        "tests": [
          "TestSessionProjects_AuthScope",
          "TestSessionProjects_PluginSubprocessRefused"
        ],
        "frames": []
      }
    },
    {
      "id": "AC2",
      "text": "Reuses internal/history/native readers on the daemon host only; read-only, bounded (file cap + timeout), briefly cached, and never leaks session content.",
      "covers": {
        "tests": [
          "TestDiscoverProjects_NoContentLeak",
          "TestDiscoverProjects_BoundsAndCache"
        ],
        "frames": []
      }
    },
    {
      "id": "AC3",
      "text": "Paths are normalized via realpath when existing, deduplicated across providers and symlinks, missing folders marked exists=false, registered folders marked alreadyWorkspace=true.",
      "covers": {
        "tests": [
          "TestDiscoverProjects_NormalizeDedupAndMissing",
          "TestSessionProjects_AlreadyWorkspace"
        ],
        "frames": []
      }
    },
    {
      "id": "AC4",
      "text": "Folders are ranked by recency and frequency (existing before missing, deterministic tie-breakers) with single-select flow.",
      "covers": {
        "tests": [
          "TestDiscoverProjects_Ranking"
        ],
        "frames": []
      }
    },
    {
      "id": "AC5",
      "text": "Web From a past session card is live with searchable, keyboard-navigable list, provider icons, empty/loading/error/missing states, one-click Add and Open.",
      "covers": {
        "tests": [
          "add_project_session_list_and_search",
          "add_project_session_add_and_open",
          "add_project_session_missing_and_states",
          "add_project_session_keyboard_nav"
        ],
        "frames": []
      }
    }
  ],
  "tests": [
    {
      "name": "TestSessionProjects_AuthScope",
      "run": "go test ./internal/wsapi -run '^TestSessionProjects_AuthScope$' -count=1",
      "timeoutSec": 600
    },
    {
      "name": "TestSessionProjects_PluginSubprocessRefused",
      "run": "go test ./internal/wsapi -run '^TestSessionProjects_PluginSubprocessRefused$' -count=1",
      "timeoutSec": 600
    },
    {
      "name": "TestSessionProjects_AlreadyWorkspace",
      "run": "go test ./internal/wsapi -run '^TestSessionProjects_AlreadyWorkspace$' -count=1",
      "timeoutSec": 600
    },
    {
      "name": "TestDiscoverProjects_NoContentLeak",
      "run": "go test ./internal/history/native -run '^TestDiscoverProjects_NoContentLeak$' -count=1",
      "timeoutSec": 600
    },
    {
      "name": "TestDiscoverProjects_BoundsAndCache",
      "run": "go test ./internal/wsapi -run '^TestDiscoverProjects_BoundsAndCache$' -count=1",
      "timeoutSec": 600
    },
    {
      "name": "TestDiscoverProjects_NormalizeDedupAndMissing",
      "run": "go test ./internal/history/native -run '^TestDiscoverProjects_NormalizeDedupAndMissing$' -count=1",
      "timeoutSec": 600
    },
    {
      "name": "TestDiscoverProjects_Ranking",
      "run": "go test ./internal/history/native -run '^TestDiscoverProjects_Ranking$' -count=1",
      "timeoutSec": 600
    },
    {
      "name": "add_project_session_list_and_search",
      "run": "cd web/packages/ui && bunx vitest run src/components/add-project/add-project-dialog.test.tsx -t add_project_session_list_and_search",
      "timeoutSec": 600
    },
    {
      "name": "add_project_session_add_and_open",
      "run": "cd web/packages/ui && bunx vitest run src/components/add-project/add-project-dialog.test.tsx -t add_project_session_add_and_open",
      "timeoutSec": 600
    },
    {
      "name": "add_project_session_missing_and_states",
      "run": "cd web/packages/ui && bunx vitest run src/components/add-project/add-project-dialog.test.tsx -t add_project_session_missing_and_states",
      "timeoutSec": 600
    },
    {
      "name": "add_project_session_keyboard_nav",
      "run": "cd web/packages/ui && bunx vitest run src/components/add-project/add-project-dialog.test.tsx -t add_project_session_keyboard_nav",
      "timeoutSec": 600
    }
  ],
  "mutations": [
    {
      "id": "M1",
      "file": "internal/permpolicy/humanonly.go",
      "change": "remove session.projects from HumanOnlyRPCs",
      "expectFail": [
        "TestSessionProjects_AuthScope"
      ]
    },
    {
      "id": "M2",
      "file": "internal/history/native/projects.go",
      "change": "leak session prompt or content text into returned project path or provider",
      "expectFail": [
        "TestDiscoverProjects_NoContentLeak"
      ]
    },
    {
      "id": "M3",
      "file": "internal/history/native/projects.go",
      "change": "skip realpath normalization and deduplication",
      "expectFail": [
        "TestDiscoverProjects_NormalizeDedupAndMissing"
      ]
    }
  ],
  "frames": [],
  "commands": [
    {
      "id": "verify",
      "run": "sh scripts/verify.sh",
      "timeoutSec": 1800
    }
  ],
  "limits": {
    "budgetUsd": 5,
    "maxMinutes": 60
  }
}
---

# C5 validation contract

Create-project C5 ("From a past session"): human-only `session.projects` RPC backed by `internal/history/native` read-only discovery + Add project dialog UI. Settled light+dark 1280/390 frames retained under `~/.smind/dogfood/create-project-c5/`.
