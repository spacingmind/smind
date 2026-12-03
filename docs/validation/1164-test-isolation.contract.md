---
{
  "v": 1,
  "milestone": "Isolate all Go task/workspace tests (#1164)",
  "base": "81e71f4b92edc2774566d20de3740b2472ff6ad0",
  "planRef": "#1164",
  "acs": [
    {
      "id": "AC1",
      "text": "Task/workspace fixtures resolve homes and roots inside temporary directories, including callers outside workspace/runs/wsapi.",
      "covers": {
        "tests": [
          "isolation"
        ]
      }
    },
    {
      "id": "AC2",
      "text": "Suite guard isolates SMIND_HOME and HOME and fails on writes under original home or configured root.",
      "covers": {
        "tests": [
          "guard"
        ],
        "mutations": [
          "M1"
        ]
      }
    },
    {
      "id": "AC3",
      "text": "Full Go suite leaves original default and configured worktree roots unchanged.",
      "covers": {
        "commands": [
          "full"
        ]
      }
    }
  ],
  "tests": [
    {
      "name": "isolation",
      "run": "go test -timeout 600s -p 2 ./internal/workspace ./internal/runs ./internal/wsapi",
      "timeoutSec": 900
    },
    {
      "name": "guard",
      "run": "go test -timeout 120s -p 2 ./internal/testutil/...",
      "timeoutSec": 180
    }
  ],
  "mutations": [
    {
      "id": "M1",
      "file": "internal/testutil/home.go",
      "change": "Disable detection of additions under the protected original root; the synthetic guard regression must fail.",
      "expectFail": [
        "guard"
      ]
    }
  ],
  "commands": [
    {
      "id": "full",
      "run": "export TMPDIR=/Volumes/SN7100/Coding/.local/tmp GOMAXPROCS=4; python3 scripts/test-isolation-proof.py --timeout-seconds 1200",
      "timeoutSec": 1300
    }
  ],
  "writeScope": {
    "paths": [
      "internal/",
      "cmd/smind/",
      "scripts/",
      ".github/",
      "docs/",
      "Taskfile.yml"
    ]
  },
  "limits": {
    "budgetUsd": 1.5,
    "maxMinutes": 30
  }
}
---
Size: L (6): scope 2, PRs 1, risk 2, decisions 0, verification 1.

Spec: #1164. Acceptance and named tests above precede implementation.
Production path resolution remains unchanged. No cleanup of existing leaked user folders.
Validator must cd into its own absolute scratch worktree before running any command.

Before every command, explicitly cd to the absolute scratch worktree path provided by your validator task. Never run checks from the daemon or Lead cwd. Preserve Go caches. Keep one heavy command at a time and use -p 2. Synthetic guard tests may use temporary HOME/SMIND_HOME; the full proof MUST discover the actual default and configured roots before isolating test processes. Concurrent sibling edits are a blocked isolation proof, never a pass; do not suppress or exclude them. Evidence compares metadata, not content hashes, and detects persistent additions/deletions/modifications at the comparison boundary.
