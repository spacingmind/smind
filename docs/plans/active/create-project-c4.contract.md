---
{
  "v": 1,
  "milestone": "C4: Clone from your GitHub account",
  "base": "origin/develop",
  "planRef": "docs/plans/active/create-project-c4.md",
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
        "frames": []
      }
    },
    {
      "id": "AC5",
      "text": "Not signed in on host: picker explains and links to Settings > GitHub on that host; URL input keeps working.",
      "covers": {
        "tests": [
          "github_repo_picker_unauthenticated_links_settings"
        ],
        "frames": []
      }
    },
    {
      "id": "AC6",
      "text": "Picking a repo fills URL (https default, ssh option) and folder name; C3 clone path runs unchanged.",
      "covers": {
        "tests": [
          "add_project_clone_pick_github_repo_and_clone"
        ],
        "frames": []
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
  "frames": [],
  "commands": [
    {
      "id": "verify",
      "run": "TMPDIR=/tmp sh scripts/verify.sh",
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
