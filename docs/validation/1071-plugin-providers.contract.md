---
{
  "v": 1,
  "milestone": "Finish plugin provider run gates, UI/CLI/MCP and docs (#1071)",
  "base": "24627f38e6541908763b47856dba77a9ea92bbb5",
  "planRef": "#1071",
  "acs": [
    {
      "id": "AD13-20",
      "text": "Typed hard gates, no spawning unavailable providers, disable/remove kill and update preserves old child, failover boundaries and secret cleanup; provider.test never launches a model/ACP session; only a declared versionArg uses the already-shipped PD2a scrubbed version probe; slash ids safe and plugin-labelled.",
      "covers": {
        "tests": [
          "run-state-gates",
          "CLI-MCP"
        ]
      }
    },
    {
      "id": "AD21",
      "text": "Web/mobile/CLI/MCP expose plugin ownership, slots, inactive states and action. Mobile never calls provider.setSecret and points secret entry to web/CLI.",
      "covers": {
        "tests": [
          "web-plugin-providers",
          "mobile-plugin-providers",
          "CLI-MCP"
        ],
        "frames": [
          "detail-active",
          "detail-unset",
          "detail-disabled",
          "detail-global_off",
          "list-active",
          "list-unset",
          "list-disabled",
          "list-global_off",
          "picker-active",
          "picker-unset",
          "picker-disabled",
          "picker-global_off",
          "picker-removed"
        ]
      }
    },
    {
      "id": "AD22-24",
      "text": "Namespaced id breaking release note, current authoring keys, and hello-provider example that answers through real ACP.",
      "covers": {
        "tests": [
          "docs-drift",
          "hello-provider"
        ]
      }
    }
  ],
  "tests": [
    {
      "name": "run-state-gates",
      "run": "export TMPDIR=/Volumes/SN7100/Coding/.local/tmp; sh /Users/lounguyen/.smind/dogfood/1071-finish/prepare-validation.sh \"$PWD\"; go test -p 2 ./internal/gate ./internal/runs ./internal/wsapi ./internal/taskrunner ./internal/plugins -run 'Test(Gate_Plugin|Send_Plugin|PluginProvider_|Failover_Plugin|Profile_Plugin|PluginRemove_|ProviderTest_Plugin|History_UsageRows)' -count=1",
      "timeoutSec": 600
    },
    {
      "name": "CLI-MCP",
      "run": "export TMPDIR=/Volumes/SN7100/Coding/.local/tmp; sh /Users/lounguyen/.smind/dogfood/1071-finish/prepare-validation.sh \"$PWD\"; go test ./cmd/smind -run 'Test(ProviderList_ShowsPluginColumn|ProviderSetSecret_ReadsStdinNeverArgv|MCPProviderList_(CarriesPluginAndGate|IncludeInactive))' -count=1",
      "timeoutSec": 600
    },
    {
      "name": "web-plugin-providers",
      "run": "export TMPDIR=/Volumes/SN7100/Coding/.local/tmp; sh /Users/lounguyen/.smind/dogfood/1071-finish/prepare-validation.sh \"$PWD\"; bun run --cwd web/packages/ui test src/components/providers/plugin-providers.test.tsx src/components/pickers/picker-plugin-gates.test.tsx src/components/client-state-catalog.test.tsx --maxWorkers=2",
      "timeoutSec": 600
    },
    {
      "name": "mobile-plugin-providers",
      "run": "export TMPDIR=/Volumes/SN7100/Coding/.local/tmp; sh /Users/lounguyen/.smind/dogfood/1071-finish/prepare-validation.sh \"$PWD\"; cd mobile && npm test -- --maxWorkers=2 src/__tests__/pluginProviders.test.ts src/__tests__/providerCatalog.test.ts src/__tests__/providerGate.test.ts",
      "timeoutSec": 600
    },
    {
      "name": "docs-drift",
      "run": "export TMPDIR=/Volumes/SN7100/Coding/.local/tmp; sh /Users/lounguyen/.smind/dogfood/1071-finish/prepare-validation.sh \"$PWD\"; go test ./cmd/smind -run 'TestDocs_(ReleaseNotes_MentionPluginProviderIDs|ProviderManifestKeys_MatchCode)' -count=1",
      "timeoutSec": 600
    },
    {
      "name": "hello-provider",
      "run": "export TMPDIR=/Volumes/SN7100/Coding/.local/tmp; sh /Users/lounguyen/.smind/dogfood/1071-finish/prepare-validation.sh \"$PWD\"; go test ./internal/wsapi -run '^TestExamples_HelloProvider_ManifestValid_AndAgentAnswers$' -count=1 -v",
      "timeoutSec": 600
    },
    {
      "name": "hygiene",
      "run": "export TMPDIR=/Volumes/SN7100/Coding/.local/tmp; sh /Users/lounguyen/.smind/dogfood/1071-finish/prepare-validation.sh \"$PWD\"; go test ./internal/hygiene ./internal/skills",
      "timeoutSec": 300
    }
  ],
  "mutations": [
    {
      "id": "M4",
      "file": "web/packages/ui/src/lib/provider-list-model.ts",
      "change": "Remove the pluginSecretMissing early return from providerSummary so a successful executable probe wins",
      "expectFail": [
        "web-plugin-providers"
      ]
    },
    {
      "id": "M1",
      "file": "mobile/src/providerCatalog.ts",
      "change": "Remove plugin ownership from providerLabel",
      "expectFail": [
        "mobile-plugin-providers"
      ]
    },
    {
      "id": "M2",
      "file": "public-docs/plugins-authoring.md",
      "change": "Delete the secretEnv key row from PROVIDER MANIFEST KEYS table",
      "expectFail": [
        "docs-drift"
      ]
    },
    {
      "id": "M3",
      "file": "plugin-examples/hello-provider/agent.py",
      "change": "Replace Hello, world! chunks with unrelated text",
      "expectFail": [
        "hello-provider"
      ]
    }
  ],
  "frames": [
    {
      "id": "detail-active",
      "surface": "Web plugin provider detail",
      "state": "active",
      "viewport": [
        1280,
        390
      ],
      "theme": [
        "light",
        "dark"
      ],
      "harness": "Run the fixture harness ONCE for all 13 frame items. FIXTURE HARNESS, do not run qaframes and do not install packages or browsers. export TMPDIR=/Volumes/SN7100/Coding/.local/tmp; sh /Users/lounguyen/.smind/dogfood/1071-finish/prepare-validation.sh \"$PWD\"; PLUGIN_FRAMES_OUT=/Users/lounguyen/.smind/dogfood/1071-finish/validator-frames PW_CHROMIUM_PATH=/Users/lounguyen/Library/Caches/ms-playwright/chromium_headless_shell-1148/chrome-mac/headless_shell node web/e2e/plugin-provider-frames.mjs . Open and compare every light/dark pair at 1280 and 390. Real production components/styles, in-memory daemon only; no prompts, no credentials or daemon WebSocket. Lead captures in /Users/lounguyen/.smind/dogfood/1071-finish/frames. REQUIRED: independently open all FOUR detail-active-{1280,390}-{light,dark}.png images and compare BOTH light/dark pairs. Capture alone does not pass. Evidence must cover this item at both widths. Optional contact sheet helper: FRAMES_ROOT=/Users/lounguyen/.smind/dogfood/1071-finish/validator-frames node /Users/lounguyen/.smind/dogfood/1071-finish/contact-sheets.mjs ; open the sheet(s) for this item (active/unset share a sheet; disabled/global_off share a sheet). These are a convenience only; all 52 source images must be inspected directly or through the sheets."
    },
    {
      "id": "detail-unset",
      "surface": "Web plugin provider detail",
      "state": "unset",
      "viewport": [
        1280,
        390
      ],
      "theme": [
        "light",
        "dark"
      ],
      "harness": "Reuse the single fixture capture from detail-active; do NOT rerun it per item. REQUIRED: independently open all FOUR detail-unset-{1280,390}-{light,dark}.png images and compare BOTH light/dark pairs. Capture alone does not pass. Evidence must cover this item at both widths. Optional contact sheet helper: FRAMES_ROOT=/Users/lounguyen/.smind/dogfood/1071-finish/validator-frames node /Users/lounguyen/.smind/dogfood/1071-finish/contact-sheets.mjs ; open the sheet(s) for this item (active/unset share a sheet; disabled/global_off share a sheet). These are a convenience only; all 52 source images must be inspected directly or through the sheets."
    },
    {
      "id": "detail-disabled",
      "surface": "Web plugin provider detail",
      "state": "disabled",
      "viewport": [
        1280,
        390
      ],
      "theme": [
        "light",
        "dark"
      ],
      "harness": "Reuse the single fixture capture from detail-active; do NOT rerun it per item. REQUIRED: independently open all FOUR detail-disabled-{1280,390}-{light,dark}.png images and compare BOTH light/dark pairs. Capture alone does not pass. Evidence must cover this item at both widths. Optional contact sheet helper: FRAMES_ROOT=/Users/lounguyen/.smind/dogfood/1071-finish/validator-frames node /Users/lounguyen/.smind/dogfood/1071-finish/contact-sheets.mjs ; open the sheet(s) for this item (active/unset share a sheet; disabled/global_off share a sheet). These are a convenience only; all 52 source images must be inspected directly or through the sheets."
    },
    {
      "id": "detail-global_off",
      "surface": "Web plugin provider detail",
      "state": "global_off",
      "viewport": [
        1280,
        390
      ],
      "theme": [
        "light",
        "dark"
      ],
      "harness": "Reuse the single fixture capture from detail-active; do NOT rerun it per item. REQUIRED: independently open all FOUR detail-global_off-{1280,390}-{light,dark}.png images and compare BOTH light/dark pairs. Capture alone does not pass. Evidence must cover this item at both widths. Optional contact sheet helper: FRAMES_ROOT=/Users/lounguyen/.smind/dogfood/1071-finish/validator-frames node /Users/lounguyen/.smind/dogfood/1071-finish/contact-sheets.mjs ; open the sheet(s) for this item (active/unset share a sheet; disabled/global_off share a sheet). These are a convenience only; all 52 source images must be inspected directly or through the sheets."
    },
    {
      "id": "list-active",
      "surface": "Web plugin provider list",
      "state": "active",
      "viewport": [
        1280,
        390
      ],
      "theme": [
        "light",
        "dark"
      ],
      "harness": "Reuse the single fixture capture from detail-active; do NOT rerun it per item. REQUIRED: independently open all FOUR list-active-{1280,390}-{light,dark}.png images and compare BOTH light/dark pairs. Capture alone does not pass. Evidence must cover this item at both widths. Optional contact sheet helper: FRAMES_ROOT=/Users/lounguyen/.smind/dogfood/1071-finish/validator-frames node /Users/lounguyen/.smind/dogfood/1071-finish/contact-sheets.mjs ; open the sheet(s) for this item (active/unset share a sheet; disabled/global_off share a sheet). These are a convenience only; all 52 source images must be inspected directly or through the sheets."
    },
    {
      "id": "list-unset",
      "surface": "Web plugin provider list",
      "state": "unset",
      "viewport": [
        1280,
        390
      ],
      "theme": [
        "light",
        "dark"
      ],
      "harness": "Reuse the single fixture capture from detail-active; do NOT rerun it per item. REQUIRED: independently open all FOUR list-unset-{1280,390}-{light,dark}.png images and compare BOTH light/dark pairs. Capture alone does not pass. Evidence must cover this item at both widths. Optional contact sheet helper: FRAMES_ROOT=/Users/lounguyen/.smind/dogfood/1071-finish/validator-frames node /Users/lounguyen/.smind/dogfood/1071-finish/contact-sheets.mjs ; open the sheet(s) for this item (active/unset share a sheet; disabled/global_off share a sheet). These are a convenience only; all 52 source images must be inspected directly or through the sheets."
    },
    {
      "id": "list-disabled",
      "surface": "Web plugin provider list",
      "state": "disabled",
      "viewport": [
        1280,
        390
      ],
      "theme": [
        "light",
        "dark"
      ],
      "harness": "Reuse the single fixture capture from detail-active; do NOT rerun it per item. REQUIRED: independently open all FOUR list-disabled-{1280,390}-{light,dark}.png images and compare BOTH light/dark pairs. Capture alone does not pass. Evidence must cover this item at both widths. Optional contact sheet helper: FRAMES_ROOT=/Users/lounguyen/.smind/dogfood/1071-finish/validator-frames node /Users/lounguyen/.smind/dogfood/1071-finish/contact-sheets.mjs ; open the sheet(s) for this item (active/unset share a sheet; disabled/global_off share a sheet). These are a convenience only; all 52 source images must be inspected directly or through the sheets."
    },
    {
      "id": "list-global_off",
      "surface": "Web plugin provider list",
      "state": "global_off",
      "viewport": [
        1280,
        390
      ],
      "theme": [
        "light",
        "dark"
      ],
      "harness": "Reuse the single fixture capture from detail-active; do NOT rerun it per item. REQUIRED: independently open all FOUR list-global_off-{1280,390}-{light,dark}.png images and compare BOTH light/dark pairs. Capture alone does not pass. Evidence must cover this item at both widths. Optional contact sheet helper: FRAMES_ROOT=/Users/lounguyen/.smind/dogfood/1071-finish/validator-frames node /Users/lounguyen/.smind/dogfood/1071-finish/contact-sheets.mjs ; open the sheet(s) for this item (active/unset share a sheet; disabled/global_off share a sheet). These are a convenience only; all 52 source images must be inspected directly or through the sheets."
    },
    {
      "id": "picker-active",
      "surface": "Web plugin provider picker",
      "state": "active",
      "viewport": [
        1280,
        390
      ],
      "theme": [
        "light",
        "dark"
      ],
      "harness": "Reuse the single fixture capture from detail-active; do NOT rerun it per item. REQUIRED: independently open all FOUR picker-active-{1280,390}-{light,dark}.png images and compare BOTH light/dark pairs. Capture alone does not pass. Evidence must cover this item at both widths. Optional contact sheet helper: FRAMES_ROOT=/Users/lounguyen/.smind/dogfood/1071-finish/validator-frames node /Users/lounguyen/.smind/dogfood/1071-finish/contact-sheets.mjs ; open the sheet(s) for this item (active/unset share a sheet; disabled/global_off share a sheet). These are a convenience only; all 52 source images must be inspected directly or through the sheets."
    },
    {
      "id": "picker-unset",
      "surface": "Web plugin provider picker",
      "state": "unset",
      "viewport": [
        1280,
        390
      ],
      "theme": [
        "light",
        "dark"
      ],
      "harness": "Reuse the single fixture capture from detail-active; do NOT rerun it per item. REQUIRED: independently open all FOUR picker-unset-{1280,390}-{light,dark}.png images and compare BOTH light/dark pairs. Capture alone does not pass. Evidence must cover this item at both widths. Optional contact sheet helper: FRAMES_ROOT=/Users/lounguyen/.smind/dogfood/1071-finish/validator-frames node /Users/lounguyen/.smind/dogfood/1071-finish/contact-sheets.mjs ; open the sheet(s) for this item (active/unset share a sheet; disabled/global_off share a sheet). These are a convenience only; all 52 source images must be inspected directly or through the sheets."
    },
    {
      "id": "picker-disabled",
      "surface": "Web plugin provider picker",
      "state": "disabled",
      "viewport": [
        1280,
        390
      ],
      "theme": [
        "light",
        "dark"
      ],
      "harness": "Reuse the single fixture capture from detail-active; do NOT rerun it per item. REQUIRED: independently open all FOUR picker-disabled-{1280,390}-{light,dark}.png images and compare BOTH light/dark pairs. Capture alone does not pass. Evidence must cover this item at both widths. Optional contact sheet helper: FRAMES_ROOT=/Users/lounguyen/.smind/dogfood/1071-finish/validator-frames node /Users/lounguyen/.smind/dogfood/1071-finish/contact-sheets.mjs ; open the sheet(s) for this item (active/unset share a sheet; disabled/global_off share a sheet). These are a convenience only; all 52 source images must be inspected directly or through the sheets."
    },
    {
      "id": "picker-global_off",
      "surface": "Web plugin provider picker",
      "state": "global_off",
      "viewport": [
        1280,
        390
      ],
      "theme": [
        "light",
        "dark"
      ],
      "harness": "Reuse the single fixture capture from detail-active; do NOT rerun it per item. REQUIRED: independently open all FOUR picker-global_off-{1280,390}-{light,dark}.png images and compare BOTH light/dark pairs. Capture alone does not pass. Evidence must cover this item at both widths. Optional contact sheet helper: FRAMES_ROOT=/Users/lounguyen/.smind/dogfood/1071-finish/validator-frames node /Users/lounguyen/.smind/dogfood/1071-finish/contact-sheets.mjs ; open the sheet(s) for this item (active/unset share a sheet; disabled/global_off share a sheet). These are a convenience only; all 52 source images must be inspected directly or through the sheets."
    },
    {
      "id": "picker-removed",
      "surface": "Web plugin provider picker",
      "state": "removed",
      "viewport": [
        1280,
        390
      ],
      "theme": [
        "light",
        "dark"
      ],
      "harness": "Reuse the single fixture capture from detail-active; do NOT rerun it per item. REQUIRED: independently open all FOUR picker-removed-{1280,390}-{light,dark}.png images and compare BOTH light/dark pairs. Capture alone does not pass. Evidence must cover this item at both widths. Optional contact sheet helper: FRAMES_ROOT=/Users/lounguyen/.smind/dogfood/1071-finish/validator-frames node /Users/lounguyen/.smind/dogfood/1071-finish/contact-sheets.mjs ; open the sheet(s) for this item (active/unset share a sheet; disabled/global_off share a sheet). These are a convenience only; all 52 source images must be inspected directly or through the sheets."
    }
  ],
  "commands": [
    {
      "id": "build",
      "run": "TMPDIR=/Volumes/SN7100/Coding/.local/tmp go build ./... && TMPDIR=/Volumes/SN7100/Coding/.local/tmp GOOS=windows go build ./...",
      "timeoutSec": 600
    },
    {
      "id": "vet",
      "run": "TMPDIR=/Volumes/SN7100/Coding/.local/tmp go vet ./...",
      "timeoutSec": 600
    },
    {
      "id": "typechecks",
      "run": "export TMPDIR=/Volumes/SN7100/Coding/.local/tmp; sh /Users/lounguyen/.smind/dogfood/1071-finish/prepare-validation.sh \"$PWD\"; bun run --cwd web/packages/ui typecheck && cd mobile && npm run typecheck",
      "timeoutSec": 300
    }
  ],
  "writeScope": {
    "paths": []
  },
  "evidenceDir": "auto",
  "limits": {
    "budgetUsd": 5,
    "maxMinutes": 60
  }
}
---

Spec: https://github.com/spacingmind/smind/issues/1071. Size L (7): scope 2, PRs 1, risk 2, decisions 1, verification 1.

Accepted existing PD2a decision: provider.test may execute only the declared
version flag through the scrubbed probe; it never launches an ACP/model session.
This predates #1071 (see archived plugins-wave-d.md PD2a). No architecture change.

Integrated PD4 candidate eef0f16f1 after reviewing all nine files and running the
drift and real ACP example test. Corrected public docs to describe disable/remove
terminating the child and update preserving the old child. Accepted Codex mobile
candidate bdca39b78 after diff review, 52 named tests and typecheck; expanded run
caught and corrected the existing API expectation. Mobile suite: 985 passed.
Prior web Codex candidate 5d0818613 reviewed through regression tests and frames.
Frame review caught missing optional label and a false Ready state for missing
required secrets; both corrected with regression tests. A catalog fetch-count
assertion now distinguishes active and includeInactive variants.

Mutations: removing mobile ownership fails pluginProviders; deleting secretEnv
row fails docs drift; changing scripted chunks fails the ACP example. Each was
restored and passing tests rerun. Logs and frames are local evidence under
~/.smind/dogfood/1071-finish; screenshot scratch is not committed.

Prior validations 148,149,151,152 remain historical evidence for #1056/#1072/#1051.
Native #1051 device verification remains a Human item. Never merge this batch.

Validation #154 passed functional/mutation/build checks but inspected only 8/52 frames. This contract version enumerates every required visual state explicitly so the follow-up must independently compare all pairs; implementation is unchanged.
