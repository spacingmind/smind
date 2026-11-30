---
{
  "v": 1,
  "milestone": "C3: Clone from Git by URL (HIGH-RISK)",
  "base": "origin/develop",
  "planRef": "docs/plans/active/create-project-c3.md",
  "acs": [
    {
      "id": "AC1",
      "text": "Clone/cancel are human-only, refuse runs/plugins/fleet; async id/events/cancel.",
      "covers": {
        "tests": [
          "TestWorkspaceClone_AuthScope",
          "TestWorkspaceClone_EventsAndCancel"
        ],
        "frames": []
      }
    },
    {
      "id": "AC2",
      "text": "Allow only HTTPS/SSH/scp/shorthand; reject credential-bearing URLs and unsafe transport/option forms.",
      "covers": {
        "tests": [
          "TestClone_URLAllowlist",
          "TestClone_URLRefusals"
        ],
        "frames": []
      }
    },
    {
      "id": "AC3",
      "text": "Validate name/parent, hidden staging, refuse existing targets up front and atomically at publication.",
      "covers": {
        "tests": [
          "TestClone_DestinationValidation",
          "TestClone_ExistingTargetAtPublish"
        ],
        "frames": []
      }
    },
    {
      "id": "AC4",
      "text": "Failure/cancel/timeout/registration rollback removes only staging, no workspace or unrelated deletion, symlink safe.",
      "covers": {
        "tests": [
          "TestClone_Cleanup",
          "TestClone_SymlinkSafety"
        ],
        "frames": []
      }
    },
    {
      "id": "AC5",
      "text": "Stripped git plus protocol allowlist, no submodules/templates/hooks/prompts; ten minute bound, bounded progress, process-group cancellation.",
      "covers": {
        "tests": [
          "TestClone_Hardening",
          "TestClone_ProgressCap",
          "TestClone_CancelTimeout"
        ],
        "frames": []
      }
    },
    {
      "id": "AC6",
      "text": "Successful clone registers vcs=git and detected default branch; failure registers nothing.",
      "covers": {
        "tests": [
          "TestClone_RegistersGitAndDefaultBranch"
        ],
        "frames": []
      }
    },
    {
      "id": "AC7",
      "text": "Live current-connection clone flow, asked destination, prefilled editable name, picker, progress/cancel/error/done, host auth guidance and reset.",
      "covers": {
        "tests": [
          "add_project_clone_form_and_defaults",
          "add_project_clone_submit_progress_done",
          "add_project_clone_cancel_and_error",
          "add_project_clone_parent_picker",
          "add_project_clone_resets_destination"
        ],
        "frames": []
      }
    }
  ],
  "tests": [
    {
      "name": "TestWorkspaceClone_AuthScope",
      "run": "go test ./internal/wsapi -run '^TestWorkspaceClone_AuthScope$' -count=1",
      "timeoutSec": 600
    },
    {
      "name": "TestWorkspaceClone_EventsAndCancel",
      "run": "go test ./internal/wsapi -run '^TestWorkspaceClone_EventsAndCancel$' -count=1",
      "timeoutSec": 600
    },
    {
      "name": "TestClone_URLAllowlist",
      "run": "go test ./internal/workspace -run '^TestClone_URLAllowlist$' -count=1",
      "timeoutSec": 600
    },
    {
      "name": "TestClone_URLRefusals",
      "run": "go test ./internal/workspace -run '^TestClone_URLRefusals$' -count=1",
      "timeoutSec": 600
    },
    {
      "name": "TestClone_DestinationValidation",
      "run": "go test ./internal/workspace -run '^TestClone_DestinationValidation$' -count=1",
      "timeoutSec": 600
    },
    {
      "name": "TestClone_ExistingTargetAtPublish",
      "run": "go test ./internal/workspace -run '^TestClone_ExistingTargetAtPublish$' -count=1",
      "timeoutSec": 600
    },
    {
      "name": "TestClone_Cleanup",
      "run": "go test ./internal/workspace -run '^TestClone_Cleanup$' -count=1",
      "timeoutSec": 600
    },
    {
      "name": "TestClone_SymlinkSafety",
      "run": "go test ./internal/workspace -run '^TestClone_SymlinkSafety$' -count=1",
      "timeoutSec": 600
    },
    {
      "name": "TestClone_Hardening",
      "run": "go test ./internal/workspace -run '^TestClone_Hardening$' -count=1",
      "timeoutSec": 600
    },
    {
      "name": "TestClone_ProgressCap",
      "run": "go test ./internal/workspace -run '^TestClone_ProgressCap$' -count=1",
      "timeoutSec": 600
    },
    {
      "name": "TestClone_CancelTimeout",
      "run": "go test ./internal/workspace -run '^TestClone_CancelTimeout$' -count=1",
      "timeoutSec": 600
    },
    {
      "name": "TestClone_RegistersGitAndDefaultBranch",
      "run": "go test ./internal/workspace -run '^TestClone_RegistersGitAndDefaultBranch$' -count=1",
      "timeoutSec": 600
    },
    {
      "name": "add_project_clone_form_and_defaults",
      "run": "cd web/packages/ui && bunx vitest run src/components/add-project/add-project-dialog.test.tsx -t add_project_clone_form_and_defaults",
      "timeoutSec": 600
    },
    {
      "name": "add_project_clone_submit_progress_done",
      "run": "cd web/packages/ui && bunx vitest run src/components/add-project/add-project-dialog.test.tsx -t add_project_clone_submit_progress_done",
      "timeoutSec": 600
    },
    {
      "name": "add_project_clone_cancel_and_error",
      "run": "cd web/packages/ui && bunx vitest run src/components/add-project/add-project-dialog.test.tsx -t add_project_clone_cancel_and_error",
      "timeoutSec": 600
    },
    {
      "name": "add_project_clone_parent_picker",
      "run": "cd web/packages/ui && bunx vitest run src/components/add-project/add-project-dialog.test.tsx -t add_project_clone_parent_picker",
      "timeoutSec": 600
    },
    {
      "name": "add_project_clone_resets_destination",
      "run": "cd web/packages/ui && bunx vitest run src/components/add-project/add-project-dialog.test.tsx -t add_project_clone_resets_destination",
      "timeoutSec": 600
    }
  ],
  "mutations": [
    {
      "id": "M1",
      "file": "internal/workspace/clone.go",
      "change": "remove URL scheme/transport refusal",
      "expectFail": [
        "TestClone_URLRefusals"
      ]
    },
    {
      "id": "M2",
      "file": "internal/workspace/clone.go",
      "change": "skip staging cleanup on failure",
      "expectFail": [
        "TestClone_Cleanup"
      ]
    },
    {
      "id": "M3",
      "file": "internal/workspace/clone_publish_darwin.go",
      "change": "remove publication no-replace protection (drop RENAME_EXCL flag)",
      "expectFail": [
        "TestClone_ExistingTargetAtPublish"
      ]
    },
    {
      "id": "M4",
      "file": "internal/workspace/clone.go",
      "change": "enable submodule recursion",
      "expectFail": [
        "TestClone_Hardening"
      ]
    },
    {
      "id": "M5",
      "file": "internal/permpolicy/humanonly.go",
      "change": "remove clone/cancel from HumanOnlyRPCs",
      "expectFail": [
        "TestWorkspaceClone_AuthScope"
      ]
    },
    {
      "id": "M6",
      "file": "web/packages/ui/src/components/add-project/add-project-dialog.tsx",
      "change": "ignore done event",
      "expectFail": [
        "add_project_clone_submit_progress_done"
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

# C3 validation contract

High-risk clone: spec contains wire protocol, hardening choices and ownership. UI settled frames retained under ~/.smind/dogfood/create-project-c3/. Network integration opt-in only. Two fresh reviews and Lead mutations required before shipment.
