---
{
  "v": 1,
  "milestone": "Choose validator profile per validation (#1134)",
  "base": "9881cd311f0fb4705193738ffca9d34536788d15",
  "planRef": "#1134",
  "acs": [
    {
      "id": "AC1",
      "text": "Explicit validator seats only, cross-family defaults, skip cooldowns, free workspace allowlist",
      "covers": {
        "tests": [
          "selection"
        ],
        "mutations": [
          "M1"
        ]
      }
    },
    {
      "id": "AC2",
      "text": "Persist selected name and show in CLI and inbox",
      "covers": {
        "tests": [
          "record",
          "web"
        ]
      }
    },
    {
      "id": "AC3",
      "text": "Own worktree, one-time token and MCP verdict environment unchanged across runners",
      "covers": {
        "tests": [
          "isolation"
        ]
      }
    }
  ],
  "tests": [
    {
      "name": "selection",
      "run": "export TMPDIR=/Volumes/SN7100/Coding/.local/tmp GOMAXPROCS=4; go test -timeout 180s -p 2 ./internal/wsapi -run 'Test(ValidationRequest_|ValidatorPick_)' -count=1",
      "timeoutSec": 240
    },
    {
      "name": "record",
      "run": "export TMPDIR=/Volumes/SN7100/Coding/.local/tmp GOMAXPROCS=4; go test -timeout 180s -p 2 ./internal/wsapi ./internal/validation ./internal/config ./internal/store ./cmd/smind -run 'Test(ValidationRecord_|ValidationShow_|ValidationConfig|MCPValidationRequest)' -count=1",
      "timeoutSec": 240
    },
    {
      "name": "isolation",
      "run": "export TMPDIR=/Volumes/SN7100/Coding/.local/tmp GOMAXPROCS=4; go test -timeout 180s -p 2 ./internal/wsapi ./internal/taskrunner -run 'Test(ValidatorSeat_|ValidatorEnv_|ValidatorPrompt_|PostCheck_|Request_)' -count=1",
      "timeoutSec": 240
    },
    {
      "name": "web",
      "run": "bun run --cwd web/packages/ui test src/components/inbox/inbox-screen.test.tsx --maxWorkers=2",
      "timeoutSec": 120
    }
  ],
  "mutations": [
    {
      "id": "M1",
      "file": "internal/wsapi/validation_profiles.go",
      "change": "Disable the free-validator workspace eligibility check in validatorProfile",
      "expectFail": [
        "selection"
      ]
    }
  ],
  "writeScope": {
    "paths": [
      "internal/",
      "cmd/smind/",
      "web/packages/ui/src/",
      "docs/",
      "public-docs/configuration.md"
    ]
  },
  "limits": {
    "budgetUsd": 1.5,
    "maxMinutes": 30
  }
}
---
Size: L (6): scope 2, PRs 1, risk 1, decisions 0, verification 2. Spec: #1134; Human accepted recommendations 2026-12-03.
