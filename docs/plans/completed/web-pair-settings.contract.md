---
{
  "v": 1,
  "milestone": "Daemon Settings web browser pairing",
  "base": "origin/develop",
  "planRef": "docs/plans/completed/web-pair-settings.md",
  "acs": [
    {
      "id": "AC1",
      "text": "Local Settings creates a web offer, QR and custom web origin.",
      "covers": {
        "tests": [
          "pair_web_shows_link_qr_trust_and_expiry",
          "pair_web_uses_configured_origin",
          "pair_web_daemon_section_registered_in_browser"
        ],
        "frames": [
          "WP-light-1280",
          "WP-dark-1280",
          "WP-light-390",
          "WP-dark-390"
        ]
      }
    },
    {
      "id": "AC2",
      "text": "Refuse agents/MCP, relay, fleet, plugin, non-loopback and forwarded callers before reading secrets.",
      "covers": {
        "tests": [
          "Test_relay_offer_create_direct_loopback",
          "Test_relay_offer_create_refuses_origins",
          "Test_relay_offer_create_closed_surfaces"
        ],
        "frames": []
      }
    },
    {
      "id": "AC3",
      "text": "RPC and CLI share construction in pairing; existing mobile/web CLI behavior and approval window remain compatible.",
      "covers": {
        "tests": [
          "Test_relay_offer_create_shares_cli_pairing",
          "Test_relay_offer_create_direct_loopback"
        ],
        "frames": []
      }
    },
    {
      "id": "AC4",
      "text": "Display shared CLI warning, trust disclosure and honest approval-window expiry.",
      "covers": {
        "tests": [
          "pair_web_shows_link_qr_trust_and_expiry",
          "pair_web_hides_expired_offer"
        ],
        "frames": []
      }
    },
    {
      "id": "AC5",
      "text": "No offer logging/persistence; close and late responses discard it; expiry hides it; fixed refusal.",
      "covers": {
        "tests": [
          "Test_relay_offer_create_does_not_log_offer",
          "pair_web_discards_offer_on_close_and_late_response",
          "pair_web_hides_expired_offer",
          "pair_web_refusal_has_no_secret",
          "pair_web_never_logs_or_persists_offer"
        ],
        "frames": []
      }
    },
    {
      "id": "AC6",
      "text": "QR encoder is small MIT/BSD, lazy loaded and absent from initial imports; measured size recorded.",
      "covers": {
        "tests": [
          "pair_web_shows_link_qr_trust_and_expiry"
        ],
        "frames": []
      }
    },
    {
      "id": "AC7",
      "text": "Four inspected Settings frames; full verification; mutations; fresh review.",
      "covers": {
        "tests": [
          "pair_web_shows_link_qr_trust_and_expiry",
          "WP-01"
        ],
        "frames": [
          "WP-light-1280",
          "WP-dark-1280",
          "WP-light-390",
          "WP-dark-390"
        ]
      }
    }
  ],
  "tests": [
    {
      "name": "Test_relay_offer_create_direct_loopback",
      "run": "go test ./internal/wsapi ./cmd/smind ./internal/relay/pairing -run Test_relay_offer_create_direct_loopback -count=1",
      "timeoutSec": 600
    },
    {
      "name": "Test_relay_offer_create_refuses_origins",
      "run": "go test ./internal/wsapi ./cmd/smind ./internal/relay/pairing -run Test_relay_offer_create_refuses_origins -count=1",
      "timeoutSec": 600
    },
    {
      "name": "Test_relay_offer_create_closed_surfaces",
      "run": "go test ./internal/wsapi ./cmd/smind ./internal/relay/pairing -run Test_relay_offer_create_closed_surfaces -count=1",
      "timeoutSec": 600
    },
    {
      "name": "Test_relay_offer_create_shares_cli_pairing",
      "run": "go test ./internal/wsapi ./cmd/smind ./internal/relay/pairing -run Test_relay_offer_create_shares_cli_pairing -count=1",
      "timeoutSec": 600
    },
    {
      "name": "Test_relay_offer_create_does_not_log_offer",
      "run": "go test ./internal/wsapi ./cmd/smind ./internal/relay/pairing -run Test_relay_offer_create_does_not_log_offer -count=1",
      "timeoutSec": 600
    },
    {
      "name": "pair_web_shows_link_qr_trust_and_expiry",
      "run": "cd web/packages/ui && NODE_OPTIONS=--no-experimental-webstorage bunx vitest run src/components/settings/web-pair-dialog.test.tsx -t pair_web_shows_link_qr_trust_and_expiry",
      "timeoutSec": 300
    },
    {
      "name": "pair_web_uses_configured_origin",
      "run": "cd web/packages/ui && NODE_OPTIONS=--no-experimental-webstorage bunx vitest run src/components/settings/web-pair-dialog.test.tsx -t pair_web_uses_configured_origin",
      "timeoutSec": 300
    },
    {
      "name": "pair_web_discards_offer_on_close_and_late_response",
      "run": "cd web/packages/ui && NODE_OPTIONS=--no-experimental-webstorage bunx vitest run src/components/settings/web-pair-dialog.test.tsx -t pair_web_discards_offer_on_close_and_late_response",
      "timeoutSec": 300
    },
    {
      "name": "pair_web_hides_expired_offer",
      "run": "cd web/packages/ui && NODE_OPTIONS=--no-experimental-webstorage bunx vitest run src/components/settings/web-pair-dialog.test.tsx -t pair_web_hides_expired_offer",
      "timeoutSec": 300
    },
    {
      "name": "pair_web_refusal_has_no_secret",
      "run": "cd web/packages/ui && NODE_OPTIONS=--no-experimental-webstorage bunx vitest run src/components/settings/web-pair-dialog.test.tsx -t pair_web_refusal_has_no_secret",
      "timeoutSec": 300
    },
    {
      "name": "pair_web_never_logs_or_persists_offer",
      "run": "cd web/packages/ui && NODE_OPTIONS=--no-experimental-webstorage bunx vitest run src/components/settings/web-pair-dialog.test.tsx -t pair_web_never_logs_or_persists_offer",
      "timeoutSec": 300
    },
    {
      "name": "WP-01",
      "run": "task build && mkdir -p \"$HOME/.smind/dogfood/web-pair-settings/scratch\" && cd web/e2e && TMPDIR=\"$HOME/.smind/dogfood/web-pair-settings/scratch\" WEB_PAIR_FRAMES_DIR=\"$HOME/.smind/dogfood/web-pair-settings\" E2E_FULL=1 PW_CHROMIUM_PATH=\"/Applications/Google Chrome.app/Contents/MacOS/Google Chrome\" bunx playwright test specs/web-pair-settings.spec.ts --workers=1",
      "timeoutSec": 900
    },
    {
      "name": "pair_web_daemon_section_registered_in_browser",
      "run": "cd web/packages/ui && VITEST_MAX_WORKERS=2 NODE_OPTIONS=--no-experimental-webstorage bunx vitest run src/components/settings/daemon-section.test.tsx -t pair_web_daemon_section_registered_in_browser",
      "timeoutSec": 300
    }
  ],
  "mutations": [
    {
      "id": "M1",
      "file": "internal/wsapi/relay_offer.go",
      "change": "remove the direct-loopback guard so a non-loopback caller reaches offer creation",
      "expectFail": [
        "Test_relay_offer_create_refuses_origins"
      ]
    },
    {
      "id": "M2",
      "file": "internal/wsapi/relay_offer.go",
      "change": "log the full generated offer URL before returning it",
      "expectFail": [
        "Test_relay_offer_create_does_not_log_offer"
      ]
    },
    {
      "id": "M3",
      "file": "web/packages/ui/src/components/settings/web-pair-dialog.tsx",
      "change": "skip expiry hiding of the link and QR",
      "expectFail": [
        "pair_web_hides_expired_offer"
      ]
    }
  ],
  "frames": [
    {
      "id": "WP-light-1280",
      "surface": "daemon Settings \u2192 Paired devices \u2192 Pair a web browser",
      "state": "offer QR, link, trust warning and approval expiry",
      "viewport": [
        1280,
        800
      ],
      "theme": [
        "light"
      ],
      "harness": "WP-01: web/e2e/specs/web-pair-settings.spec.ts; output ~/.smind/dogfood/web-pair-settings/"
    },
    {
      "id": "WP-light-390",
      "surface": "daemon Settings \u2192 Paired devices \u2192 Pair a web browser",
      "state": "offer QR, link, trust warning and approval expiry",
      "viewport": [
        390,
        844
      ],
      "theme": [
        "light"
      ],
      "harness": "WP-01: web/e2e/specs/web-pair-settings.spec.ts; output ~/.smind/dogfood/web-pair-settings/"
    },
    {
      "id": "WP-dark-1280",
      "surface": "daemon Settings \u2192 Paired devices \u2192 Pair a web browser",
      "state": "offer QR, link, trust warning and approval expiry",
      "viewport": [
        1280,
        800
      ],
      "theme": [
        "dark"
      ],
      "harness": "WP-01: web/e2e/specs/web-pair-settings.spec.ts; output ~/.smind/dogfood/web-pair-settings/"
    },
    {
      "id": "WP-dark-390",
      "surface": "daemon Settings \u2192 Paired devices \u2192 Pair a web browser",
      "state": "offer QR, link, trust warning and approval expiry",
      "viewport": [
        390,
        844
      ],
      "theme": [
        "dark"
      ],
      "harness": "WP-01: web/e2e/specs/web-pair-settings.spec.ts; output ~/.smind/dogfood/web-pair-settings/"
    }
  ],
  "commands": [
    {
      "id": "C1",
      "run": "TMPDIR=/private/tmp GOMAXPROCS=2 GOFLAGS=-p=2 VITEST_MAX_WORKERS=2 VERIFY_OUT_DIR=\"$HOME/.smind/dogfood/web-pair-settings/verify-validator\" sh scripts/verify.sh",
      "timeoutSec": 3600
    },
    {
      "id": "C2",
      "run": "cd web/packages/ui && bun run build:hosted",
      "timeoutSec": 1200
    }
  ],
  "limits": {
    "budgetUsd": 5,
    "maxMinutes": 120
  }
}
---

# Validation contract

Do not touch the real daemon DB/config. Check approval-window expiry without claiming the credential expires. Run in a fresh worktree. Encoder bundle and frame evidence will be under the dogfood directory; no release/deploy work is in scope.

Production code passed validation 118 on 63e738559. This revision archives the completed plan and makes WP-01 build its scratch daemon binary before browser execution; no production change.
