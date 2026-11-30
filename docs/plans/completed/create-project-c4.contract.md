---
{
  "v": 1,
  "milestone": "C4: Clone from your GitHub account",
  "base": "origin/develop",
  "planRef": "docs/plans/completed/create-project-c4.md",
  "acs": [
    {
      "id": "AC1",
      "text": "forge.repos is human-only, not run-scoped, refused for agent runs, plugins and fleet; strict params; token never reaches client.",
      "covers": {
        "tests": [
          "TestForgeRepos_AuthScope",
          "TestForgeRepos_NoTokenLeak"
        ],
        "frames": []
      }
    },
    {
      "id": "AC2",
      "text": "forge.repos returns bounded pages of owned/org/collaborator repos with fullName, description, private, defaultBranch, cloneUrl, sshUrl, updatedAt; supports query and cursor.",
      "covers": {
        "tests": [
          "TestListRepos_PagingAndQuery"
        ],
        "frames": []
      }
    },
    {
      "id": "AC3",
      "text": "Rate-limit discipline: single-flight per query, 60s cache invalidated on auth change, 403/429 mapped cleanly with no retry storm.",
      "covers": {
        "tests": [
          "TestListRepos_SingleFlightAndCache",
          "TestListRepos_RateLimitAndForbidden",
          "TestForgeRepos_CacheInvalidatedOnAuthChange"
        ],
        "frames": []
      }
    },
    {
      "id": "AC4",
      "text": "Web picker: N renders make 1 API call; debounced search; list with name/visibility/description/updated; keyboard navigation; loading/empty/rate-limit states.",
      "covers": {
        "tests": [
          "github_repo_picker_single_fetch_on_rerenders",
          "github_repo_picker_search_keyboard_and_states",
          "github_repo_picker_rate_limit_no_retry"
        ],
        "frames": [
          "picker-list",
          "picker-search",
          "picker-loading",
          "picker-empty",
          "picker-forbidden",
          "picker-ratelimit"
        ]
      }
    },
    {
      "id": "AC5",
      "text": "Not signed in on host: picker explains and links to Settings > GitHub on that host; URL input keeps working.",
      "covers": {
        "tests": [
          "github_repo_picker_unauthenticated_links_settings"
        ],
        "frames": [
          "picker-unauth"
        ]
      }
    },
    {
      "id": "AC6",
      "text": "Picking a repo fills URL (https default, ssh option) and folder name; C3 clone path runs unchanged.",
      "covers": {
        "tests": [
          "add_project_clone_pick_github_repo_and_clone"
        ],
        "frames": [
          "picker-picked"
        ]
      }
    }
  ],
  "tests": [
    {
      "name": "TestForgeRepos_AuthScope",
      "run": "go test ./internal/wsapi -run '^TestForgeRepos_AuthScope$' -count=1",
      "timeoutSec": 600
    },
    {
      "name": "TestForgeRepos_NoTokenLeak",
      "run": "go test ./internal/wsapi -run '^TestForgeRepos_NoTokenLeak$' -count=1",
      "timeoutSec": 600
    },
    {
      "name": "TestForgeRepos_CacheInvalidatedOnAuthChange",
      "run": "go test ./internal/wsapi -run '^TestForgeRepos_CacheInvalidatedOnAuthChange$' -count=1",
      "timeoutSec": 600
    },
    {
      "name": "TestListRepos_PagingAndQuery",
      "run": "go test ./internal/ghctx -run '^TestListRepos_PagingAndQuery$' -count=1",
      "timeoutSec": 600
    },
    {
      "name": "TestListRepos_SingleFlightAndCache",
      "run": "go test ./internal/ghctx -run '^TestListRepos_SingleFlightAndCache$' -count=1",
      "timeoutSec": 600
    },
    {
      "name": "TestListRepos_RateLimitAndForbidden",
      "run": "go test ./internal/ghctx -run '^TestListRepos_RateLimitAndForbidden$' -count=1",
      "timeoutSec": 600
    },
    {
      "name": "github_repo_picker_single_fetch_on_rerenders",
      "run": "cd web/packages/ui && bun run test -- src/components/add-project/github-repo-picker.test.tsx -t github_repo_picker_single_fetch_on_rerenders",
      "timeoutSec": 600
    },
    {
      "name": "github_repo_picker_search_keyboard_and_states",
      "run": "cd web/packages/ui && bun run test -- src/components/add-project/github-repo-picker.test.tsx -t github_repo_picker_search_keyboard_and_states",
      "timeoutSec": 600
    },
    {
      "name": "github_repo_picker_rate_limit_no_retry",
      "run": "cd web/packages/ui && bun run test -- src/components/add-project/github-repo-picker.test.tsx -t github_repo_picker_rate_limit_no_retry",
      "timeoutSec": 600
    },
    {
      "name": "github_repo_picker_unauthenticated_links_settings",
      "run": "cd web/packages/ui && bun run test -- src/components/add-project/github-repo-picker.test.tsx -t github_repo_picker_unauthenticated_links_settings",
      "timeoutSec": 600
    },
    {
      "name": "add_project_clone_pick_github_repo_and_clone",
      "run": "cd web/packages/ui && bun run test -- src/components/add-project/add-project-dialog.test.tsx -t add_project_clone_pick_github_repo_and_clone",
      "timeoutSec": 600
    }
  ],
  "mutations": [
    {
      "id": "M1",
      "file": "internal/permpolicy/humanonly.go",
      "change": "remove forge.repos from HumanOnlyRPCs",
      "expectFail": [
        "TestForgeRepos_AuthScope"
      ]
    },
    {
      "id": "M2",
      "file": "internal/ghctx/repos.go",
      "change": "drop single-flight deduplication in ListRepos",
      "expectFail": [
        "TestListRepos_SingleFlightAndCache"
      ]
    },
    {
      "id": "M3",
      "file": "internal/ghctx/repos.go",
      "change": "leak a token string into RepoItem response fields without scrubbing",
      "expectFail": [
        "TestForgeRepos_NoTokenLeak"
      ]
    }
  ],
  "frames": [
    {
      "id": "picker-list",
      "surface": "Add project > Clone from Git > GitHub repository picker",
      "state": "list",
      "viewport": [
        1280,
        390
      ],
      "theme": [
        "light",
        "dark"
      ],
      "harness": "web/e2e/specs/create-project-c4.spec.ts; ~/.smind/dogfood/create-project-c4/UC-C4-01-picker-list-{light,dark}-{1280,390}.png"
    },
    {
      "id": "picker-search",
      "surface": "Add project > Clone from Git > GitHub repository picker",
      "state": "search",
      "viewport": [
        1280,
        390
      ],
      "theme": [
        "light",
        "dark"
      ],
      "harness": "web/e2e/specs/create-project-c4.spec.ts; ~/.smind/dogfood/create-project-c4/UC-C4-01-picker-search-{light,dark}-{1280,390}.png"
    },
    {
      "id": "picker-loading",
      "surface": "Add project > Clone from Git > GitHub repository picker",
      "state": "loading",
      "viewport": [
        1280,
        390
      ],
      "theme": [
        "light",
        "dark"
      ],
      "harness": "web/e2e/specs/create-project-c4.spec.ts; ~/.smind/dogfood/create-project-c4/UC-C4-01-picker-loading-{light,dark}-{1280,390}.png"
    },
    {
      "id": "picker-empty",
      "surface": "Add project > Clone from Git > GitHub repository picker",
      "state": "empty",
      "viewport": [
        1280,
        390
      ],
      "theme": [
        "light",
        "dark"
      ],
      "harness": "web/e2e/specs/create-project-c4.spec.ts; ~/.smind/dogfood/create-project-c4/UC-C4-01-picker-empty-{light,dark}-{1280,390}.png"
    },
    {
      "id": "picker-picked",
      "surface": "Add project > Clone from Git > GitHub repository picker",
      "state": "picked",
      "viewport": [
        1280,
        390
      ],
      "theme": [
        "light",
        "dark"
      ],
      "harness": "web/e2e/specs/create-project-c4.spec.ts; ~/.smind/dogfood/create-project-c4/UC-C4-01-picker-picked-{light,dark}-{1280,390}.png"
    },
    {
      "id": "picker-unauth",
      "surface": "Add project > Clone from Git > GitHub repository picker",
      "state": "unauth",
      "viewport": [
        1280,
        390
      ],
      "theme": [
        "light",
        "dark"
      ],
      "harness": "web/e2e/specs/create-project-c4.spec.ts; ~/.smind/dogfood/create-project-c4/UC-C4-01-picker-unauth-{light,dark}-{1280,390}.png"
    },
    {
      "id": "picker-forbidden",
      "surface": "Add project > Clone from Git > GitHub repository picker",
      "state": "forbidden",
      "viewport": [
        1280,
        390
      ],
      "theme": [
        "light",
        "dark"
      ],
      "harness": "web/e2e/specs/create-project-c4.spec.ts; ~/.smind/dogfood/create-project-c4/UC-C4-01-picker-forbidden-{light,dark}-{1280,390}.png"
    },
    {
      "id": "picker-ratelimit",
      "surface": "Add project > Clone from Git > GitHub repository picker",
      "state": "ratelimit",
      "viewport": [
        1280,
        390
      ],
      "theme": [
        "light",
        "dark"
      ],
      "harness": "web/e2e/specs/create-project-c4.spec.ts; ~/.smind/dogfood/create-project-c4/UC-C4-01-picker-ratelimit-{light,dark}-{1280,390}.png"
    }
  ],
  "commands": [
    {
      "id": "verify",
      "run": "GOMAXPROCS=4 GOFLAGS=-p=2 TMPDIR=/tmp sh scripts/verify.sh",
      "timeoutSec": 1800
    }
  ],
  "limits": {
    "budgetUsd": 5,
    "maxMinutes": 60
  }
}
---

# C4 validation contract

Medium-risk feature: `forge.repos` RPC (human-only, rate-limited, single-flight, 60s cache, no token leak) + inline GitHub repo picker in Add Project -> Clone from Git. UI settled light+dark frames (1280 + 390) stored under `~/.smind/dogfood/create-project-c4/`. No live GitHub calls in unit tests; one opt-in skipped live test (`SMIND_LIVE_GITHUB_TEST=1`).

Verification bounds Go concurrency to reduce host contention without skipping tests. The initial unrestricted run hit the unrelated archive-preview real-time 5s cache-floor flake; three isolated reruns and the full bounded-concurrency run passed.
