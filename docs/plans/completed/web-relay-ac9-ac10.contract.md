---
{
  "v": 1,
  "milestone": "Hosted web relay AC9 camera scanner and AC10 deterministic reconnect cards",
  "base": "origin/develop",
  "planRef": "docs/plans/completed/web-relay-ac9-ac10.md",
  "acs": [
    {
      "id": "AC9",
      "text": "Native camera scanner through actual hosted PairScreen; permission only on action, no decoder dependency; camera lifecycle and fallback safe.",
      "covers": {
        "tests": [
          "pair_scan_requests_camera_only_after_action",
          "pair_scan_without_detector_offers_paste",
          "browser_qr_scanner_releases_camera_on_success_and_cancel",
          "browser_qr_scanner_releases_late_stream",
          "browser_qr_scanner_errors_offer_paste_fallback",
          "HW-10",
          "HW-11"
        ],
        "frames": []
      }
    },
    {
      "id": "AC10",
      "text": "Actual relay stop drops sockets; mandatory reconnect cards at four theme/width combinations, then recovery with same App instance. Native top-layer status covers existing portaled modals; focus/hit testing and keyboard events cannot reach the App, and the old dialog/input returns intact.",
      "covers": {
        "tests": [
          "hosted_app_keeps_app_and_shows_reconnect_card",
          "HW-06",
          "HW-12"
        ],
        "frames": [
          "RC-light-1280",
          "RC-light-390",
          "RC-dark-1280",
          "RC-dark-390"
        ]
      }
    },
    {
      "id": "AC11",
      "text": "Browser fake detector is window-level, drives real video path, with no camera request before scan action.",
      "covers": {
        "tests": [
          "HW-10",
          "HW-11",
          "pair_scan_requests_camera_only_after_action",
          "pair_scan_without_detector_offers_paste",
          "browser_qr_scanner_releases_camera_on_success_and_cancel",
          "browser_qr_scanner_releases_late_stream",
          "browser_qr_scanner_errors_offer_paste_fallback"
        ],
        "frames": []
      }
    },
    {
      "id": "AC12",
      "text": "Old web-relay-client plan and four contracts are archived with criterion evidence and limitations, in this PR.",
      "covers": {
        "tests": [
          "HW-10",
          "HW-11",
          "HW-06"
        ],
        "frames": []
      }
    }
  ],
  "tests": [
    {
      "name": "pair_scan_requests_camera_only_after_action",
      "run": "cd web/packages/ui && VITEST_MAX_WORKERS=2 NODE_OPTIONS=--no-experimental-webstorage bunx vitest run src/components/pair src/hosted -t pair_scan_requests_camera_only_after_action",
      "timeoutSec": 300
    },
    {
      "name": "pair_scan_without_detector_offers_paste",
      "run": "cd web/packages/ui && VITEST_MAX_WORKERS=2 NODE_OPTIONS=--no-experimental-webstorage bunx vitest run src/components/pair src/hosted -t pair_scan_without_detector_offers_paste",
      "timeoutSec": 300
    },
    {
      "name": "browser_qr_scanner_releases_camera_on_success_and_cancel",
      "run": "cd web/packages/ui && VITEST_MAX_WORKERS=2 NODE_OPTIONS=--no-experimental-webstorage bunx vitest run src/components/pair src/hosted -t browser_qr_scanner_releases_camera_on_success_and_cancel",
      "timeoutSec": 300
    },
    {
      "name": "browser_qr_scanner_releases_late_stream",
      "run": "cd web/packages/ui && VITEST_MAX_WORKERS=2 NODE_OPTIONS=--no-experimental-webstorage bunx vitest run src/components/pair src/hosted -t browser_qr_scanner_releases_late_stream",
      "timeoutSec": 300
    },
    {
      "name": "browser_qr_scanner_errors_offer_paste_fallback",
      "run": "cd web/packages/ui && VITEST_MAX_WORKERS=2 NODE_OPTIONS=--no-experimental-webstorage bunx vitest run src/components/pair src/hosted -t browser_qr_scanner_errors_offer_paste_fallback",
      "timeoutSec": 300
    },
    {
      "name": "hosted_app_keeps_app_and_shows_reconnect_card",
      "run": "cd web/packages/ui && VITEST_MAX_WORKERS=2 NODE_OPTIONS=--no-experimental-webstorage bunx vitest run src/components/pair src/hosted -t hosted_app_keeps_app_and_shows_reconnect_card",
      "timeoutSec": 300
    },
    {
      "name": "HW-10",
      "run": "mkdir -p \"$HOME/.smind/dogfood/web-relay-ac10/scratch\" && cd web/e2e && TMPDIR=\"$HOME/.smind/dogfood/web-relay-ac10/scratch\" HOSTED_FRAMES_DIR=\"$HOME/.smind/dogfood/web-relay-ac10\" E2E_FULL=1 PW_CHROMIUM_PATH=\"/Applications/Google Chrome.app/Contents/MacOS/Google Chrome\" GOMAXPROCS=2 GOFLAGS=-p=2 bunx playwright test -c playwright.hosted.config.ts --output \"$HOME/.smind/dogfood/web-relay-ac10/validator-artifacts\" -g HW-10",
      "timeoutSec": 1200
    },
    {
      "name": "HW-11",
      "run": "mkdir -p \"$HOME/.smind/dogfood/web-relay-ac10/scratch\" && cd web/e2e && TMPDIR=\"$HOME/.smind/dogfood/web-relay-ac10/scratch\" HOSTED_FRAMES_DIR=\"$HOME/.smind/dogfood/web-relay-ac10\" E2E_FULL=1 PW_CHROMIUM_PATH=\"/Applications/Google Chrome.app/Contents/MacOS/Google Chrome\" GOMAXPROCS=2 GOFLAGS=-p=2 bunx playwright test -c playwright.hosted.config.ts --output \"$HOME/.smind/dogfood/web-relay-ac10/validator-artifacts\" -g HW-11",
      "timeoutSec": 1200
    },
    {
      "name": "HW-06",
      "run": "mkdir -p \"$HOME/.smind/dogfood/web-relay-ac10/scratch\" && cd web/e2e && TMPDIR=\"$HOME/.smind/dogfood/web-relay-ac10/scratch\" HOSTED_FRAMES_DIR=\"$HOME/.smind/dogfood/web-relay-ac10\" E2E_FULL=1 PW_CHROMIUM_PATH=\"/Applications/Google Chrome.app/Contents/MacOS/Google Chrome\" GOMAXPROCS=2 GOFLAGS=-p=2 bunx playwright test -c playwright.hosted.config.ts --output \"$HOME/.smind/dogfood/web-relay-ac10/validator-artifacts\" -g HW-06",
      "timeoutSec": 1200
    },
    {
      "name": "HW-12",
      "run": "mkdir -p \"$HOME/.smind/dogfood/web-relay-ac10/scratch\" && cd web/e2e && TMPDIR=\"$HOME/.smind/dogfood/web-relay-ac10/scratch\" HOSTED_FRAMES_DIR=\"$HOME/.smind/dogfood/web-relay-ac10\" E2E_FULL=1 PW_CHROMIUM_PATH=\"/Applications/Google Chrome.app/Contents/MacOS/Google Chrome\" GOMAXPROCS=2 GOFLAGS=-p=2 bunx playwright test -c playwright.hosted.config.ts --output \"$HOME/.smind/dogfood/web-relay-ac10/validator-artifacts\" -g HW-12",
      "timeoutSec": 1200
    }
  ],
  "mutations": [
    {
      "id": "M1",
      "file": "web/packages/ui/src/components/pair/pair-screen.tsx",
      "change": "initialize scanning true so camera is requested before the explicit action",
      "expectFail": [
        "pair_scan_requests_camera_only_after_action"
      ]
    },
    {
      "id": "M2",
      "file": "web/packages/ui/src/components/pair/browser-qr-scanner.tsx",
      "change": "skip stopping camera stream tracks during cleanup",
      "expectFail": [
        "browser_qr_scanner_releases_camera_on_success_and_cancel",
        "browser_qr_scanner_releases_late_stream"
      ]
    },
    {
      "id": "M3",
      "file": "web/packages/ui/src/hosted/hosted-app.tsx",
      "change": "hide the reconnect status overlay after the App has connected",
      "expectFail": [
        "hosted_app_keeps_app_and_shows_reconnect_card",
        "HW-06"
      ]
    },
    {
      "id": "M4",
      "file": "internal/relay/bridge/devharness/main.go",
      "change": "relay-stop returns without stopping the relay sockets",
      "expectFail": [
        "HW-06"
      ]
    },
    {
      "id": "M5",
      "file": "web/packages/ui/src/hosted/hosted-app.tsx",
      "change": "replace native top-layer reconnect dialog with an ordinary div so an existing portaled modal remains interactive above it",
      "expectFail": [
        "HW-12"
      ]
    }
  ],
  "frames": [
    {
      "id": "RC-light-1280",
      "surface": "hosted relay client",
      "state": "mandatory reconnecting card after explicit relay socket drop",
      "viewport": [
        1280,
        800
      ],
      "theme": [
        "light"
      ],
      "harness": "HW-06; ~/.smind/dogfood/web-relay-ac10/light-1280-reconnecting.png"
    },
    {
      "id": "RC-light-390",
      "surface": "hosted relay client",
      "state": "mandatory reconnecting card after explicit relay socket drop",
      "viewport": [
        390,
        844
      ],
      "theme": [
        "light"
      ],
      "harness": "HW-06; ~/.smind/dogfood/web-relay-ac10/light-390-reconnecting.png"
    },
    {
      "id": "RC-dark-1280",
      "surface": "hosted relay client",
      "state": "mandatory reconnecting card after explicit relay socket drop",
      "viewport": [
        1280,
        800
      ],
      "theme": [
        "dark"
      ],
      "harness": "HW-06; ~/.smind/dogfood/web-relay-ac10/dark-1280-reconnecting.png"
    },
    {
      "id": "RC-dark-390",
      "surface": "hosted relay client",
      "state": "mandatory reconnecting card after explicit relay socket drop",
      "viewport": [
        390,
        844
      ],
      "theme": [
        "dark"
      ],
      "harness": "HW-06; ~/.smind/dogfood/web-relay-ac10/dark-390-reconnecting.png"
    }
  ],
  "commands": [
    {
      "id": "C1",
      "run": "TMPDIR=/private/tmp GOMAXPROCS=2 GOFLAGS=-p=2 VITEST_MAX_WORKERS=2 VERIFY_OUT_DIR=\"$HOME/.smind/dogfood/web-relay-ac10/verify-validator\" sh scripts/verify.sh",
      "timeoutSec": 3600
    },
    {
      "id": "C2",
      "run": "cd web/packages/ui && bun run build:hosted",
      "timeoutSec": 1200
    },
    {
      "id": "C3",
      "run": "mkdir -p \"$HOME/.smind/dogfood/web-relay-ac10/scratch\" && cd web/e2e && TMPDIR=\"$HOME/.smind/dogfood/web-relay-ac10/scratch\" HOSTED_FRAMES_DIR=\"$HOME/.smind/dogfood/web-relay-ac10\" E2E_FULL=1 PW_CHROMIUM_PATH=\"/Applications/Google Chrome.app/Contents/MacOS/Google Chrome\" GOMAXPROCS=2 GOFLAGS=-p=2 bunx playwright test -c playwright.hosted.config.ts --output \"$HOME/.smind/dogfood/web-relay-ac10/validator-artifacts\" -g \"HW-\"",
      "timeoutSec": 2400
    }
  ],
  "limits": {
    "budgetUsd": 5,
    "maxMinutes": 120
  }
}
---

# Validation contract

Camera simulation is browser-test-only. No real daemon config/DB, physical camera, new decoder dependency, or deployed relay. Inspect all four mandatory reconnect frames; retaining the App must not bypass revoke/re-pair gating.
