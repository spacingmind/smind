---
v: 1
milestone: "Web relay client PR 3: pairing and connection UI, hosted build gates, browser frames"
base: origin/develop
planRef: docs/plans/completed/web-relay-client.md
acs:
  - id: AC9
    text: "Pair screen: pasted link or QR, fingerprint, relay host and the trust disclosure before connecting; the fragment leaves the address. QR means the phone camera opens the web link: an in-browser scanner is not part of PR 3."
    covers: { tests: [pair_screen_accepts_link_and_qr, pair_screen_shows_fingerprint_relay_and_disclosure, pair_screen_rejects_bad_links_and_unsupported, HW-01, HW-02, HW-03, HW-04], frames: [] }
  - id: AC10
    text: "Pairing, pending, connected, relay restart (in-place recovery), revoked and re-pair after eviction work in a real browser against the real relay (frames light and dark at 1280 and 390 are the Lead's); the reconnecting card is unit-level (a frame of it is taken when catchable)."
    covers: { tests: [HW-05, HW-06, HW-07, HW-08, status_card_renders_every_state, hosted_app_shows_status_card_for_blocked_states, hosted_app_keeps_app_and_shows_reconnect_card], frames: [] }
  - id: AC11
    text: "smind relay offer prints the web link and leaves the deep link unchanged; the devices list shows the Web chip."
    covers: { tests: [relay_offer_prints_the_web_link, relay_offer_web_url_flag_sets_the_origin_and_implies_web, relay_offer_web_url_is_validated, relay_offer_default_output_is_unchanged, web_chip_for_web_labels, relay_devices_list_shows_the_web_chip_for_web_labels], frames: [] }
  - id: AC12
    text: "The hosted build is gated: CSP allows only https/wss connections, no analytics, a published bundle hash that matches, no same-origin token code."
    covers: { tests: [hosted_csp_allows_only_https_and_wss_connections, hosted_csp_has_no_unsafe_eval_and_no_analytics_hosts, bundle_hash_is_stable_and_order_independent, check_hosted_build_flags_a_forbidden_string_and_a_stale_hash, hosted_build_passes_its_gate, HW-09], frames: [] }
  - id: AC13
    text: "The connect path and state gate behave: connectHosted wraps the controller socket and surfaces a needed person; the controller holder is a singleton."
    covers: { tests: [connect_hosted_returns_a_wsclient_over_the_controller_socket, connect_hosted_rejects_with_the_state_when_a_person_is_needed, get_relay_controller_is_a_singleton, default_device_label_names_browser_and_os, use_relay_state_follows_the_controller, hosted_app_shows_pair_screen_when_unpaired, hosted_app_prefills_the_offer_from_the_address, hosted_app_unsupported_browser_shows_the_unsupported_notice], frames: [] }
tests:
  - { name: pair_screen_accepts_link_and_qr, run: "cd web/packages/ui && NODE_OPTIONS=--no-experimental-webstorage bunx vitest run src/components/pair/pair-screen.test.tsx -t \"pair_screen_accepts_link_and_qr\"", timeoutSec: 900 }
  - { name: pair_screen_shows_fingerprint_relay_and_disclosure, run: "cd web/packages/ui && NODE_OPTIONS=--no-experimental-webstorage bunx vitest run src/components/pair/pair-screen.test.tsx -t \"pair_screen_shows_fingerprint_relay_and_disclosure\"", timeoutSec: 900 }
  - { name: pair_screen_rejects_bad_links_and_unsupported, run: "cd web/packages/ui && NODE_OPTIONS=--no-experimental-webstorage bunx vitest run src/components/pair/pair-screen.test.tsx -t \"pair_screen_rejects_bad_links_and_unsupported\"", timeoutSec: 900 }
  - { name: status_card_renders_every_state, run: "cd web/packages/ui && NODE_OPTIONS=--no-experimental-webstorage bunx vitest run src/components/pair/relay-status-card.test.tsx -t \"status_card_renders_every_state\"", timeoutSec: 900 }
  - { name: status_card_pending_shows_the_approve_command, run: "cd web/packages/ui && NODE_OPTIONS=--no-experimental-webstorage bunx vitest run src/components/pair/relay-status-card.test.tsx -t \"status_card_pending_shows_the_approve_command\"", timeoutSec: 900 }
  - { name: status_card_password_submits_and_clears_the_field, run: "cd web/packages/ui && NODE_OPTIONS=--no-experimental-webstorage bunx vitest run src/components/pair/relay-status-card.test.tsx -t \"status_card_password_submits_and_clears_the_field\"", timeoutSec: 900 }
  - { name: status_card_revoked_and_needs_repair_offer_repair, run: "cd web/packages/ui && NODE_OPTIONS=--no-experimental-webstorage bunx vitest run src/components/pair/relay-status-card.test.tsx -t \"status_card_revoked_and_needs_repair_offer_repair\"", timeoutSec: 900 }
  - { name: status_card_failed_offers_retry_and_unpair, run: "cd web/packages/ui && NODE_OPTIONS=--no-experimental-webstorage bunx vitest run src/components/pair/relay-status-card.test.tsx -t \"status_card_failed_offers_retry_and_unpair\"", timeoutSec: 900 }
  - { name: use_relay_state_follows_the_controller, run: "cd web/packages/ui && NODE_OPTIONS=--no-experimental-webstorage bunx vitest run src/components/pair/use-relay-state.test.ts -t \"use_relay_state_follows_the_controller\"", timeoutSec: 900 }
  - { name: default_device_label_names_browser_and_os, run: "cd web/packages/ui && NODE_OPTIONS=--no-experimental-webstorage bunx vitest run src/lib/relay-web/controller.test.ts -t \"default_device_label_names_browser_and_os\"", timeoutSec: 900 }
  - { name: get_relay_controller_is_a_singleton, run: "cd web/packages/ui && NODE_OPTIONS=--no-experimental-webstorage bunx vitest run src/lib/relay-web/controller.test.ts -t \"get_relay_controller_is_a_singleton\"", timeoutSec: 900 }
  - { name: connect_hosted_returns_a_wsclient_over_the_controller_socket, run: "cd web/packages/ui && NODE_OPTIONS=--no-experimental-webstorage bunx vitest run src/hosted/connect.test.ts -t \"connect_hosted_returns_a_wsclient_over_the_controller_socket\"", timeoutSec: 900 }
  - { name: connect_hosted_rejects_with_the_state_when_a_person_is_needed, run: "cd web/packages/ui && NODE_OPTIONS=--no-experimental-webstorage bunx vitest run src/hosted/connect.test.ts -t \"connect_hosted_rejects_with_the_state_when_a_person_is_needed\"", timeoutSec: 900 }
  - { name: hosted_app_shows_pair_screen_when_unpaired, run: "cd web/packages/ui && NODE_OPTIONS=--no-experimental-webstorage bunx vitest run src/hosted/hosted-app.test.tsx -t \"hosted_app_shows_pair_screen_when_unpaired\"", timeoutSec: 900 }
  - { name: hosted_app_prefills_the_offer_from_the_address, run: "cd web/packages/ui && NODE_OPTIONS=--no-experimental-webstorage bunx vitest run src/hosted/hosted-app.test.tsx -t \"hosted_app_prefills_the_offer_from_the_address\"", timeoutSec: 900 }
  - { name: hosted_app_shows_status_card_for_blocked_states, run: "cd web/packages/ui && NODE_OPTIONS=--no-experimental-webstorage bunx vitest run src/hosted/hosted-app.test.tsx -t \"hosted_app_shows_status_card_for_blocked_states\"", timeoutSec: 900 }
  - { name: hosted_app_keeps_app_and_shows_reconnect_card, run: "cd web/packages/ui && NODE_OPTIONS=--no-experimental-webstorage bunx vitest run src/hosted/hosted-app.test.tsx -t \"hosted_app_keeps_app_and_shows_reconnect_card\"", timeoutSec: 900 }
  - { name: hosted_app_unsupported_browser_shows_the_unsupported_notice, run: "cd web/packages/ui && NODE_OPTIONS=--no-experimental-webstorage bunx vitest run src/hosted/hosted-app.test.tsx -t \"hosted_app_unsupported_browser_shows_the_unsupported_notice\"", timeoutSec: 900 }
  - { name: web_chip_for_web_labels, run: "cd web/packages/ui && NODE_OPTIONS=--no-experimental-webstorage bunx vitest run src/lib/relay-devices.test.ts -t \"web_chip_for_web_labels\"", timeoutSec: 900 }
  - { name: relay_devices_list_shows_the_web_chip_for_web_labels, run: "cd web/packages/ui && NODE_OPTIONS=--no-experimental-webstorage bunx vitest run src/components/settings/relay-devices-group.test.tsx -t \"relay_devices_list_shows_the_web_chip_for_web_labels\"", timeoutSec: 900 }
  - { name: hosted_csp_allows_only_https_and_wss_connections, run: "cd web/packages/ui && node --test scripts/hosted-csp.test.mjs", timeoutSec: 600 }
  - { name: hosted_csp_has_no_unsafe_eval_and_no_analytics_hosts, run: "cd web/packages/ui && node --test scripts/hosted-csp.test.mjs", timeoutSec: 600 }
  - { name: bundle_hash_is_stable_and_order_independent, run: "cd web/packages/ui && node --test scripts/hosted-bundle-hash.test.mjs", timeoutSec: 600 }
  - { name: check_hosted_build_flags_a_forbidden_string_and_a_stale_hash, run: "cd web/packages/ui && node --test scripts/check-hosted-build.test.mjs", timeoutSec: 600 }
  - { name: relay_offer_prints_the_web_link, run: "TMPDIR=/tmp/c5-tmp go test ./cmd/smind/ -run \"^Test_relay_offer_prints_the_web_link$\" -timeout 300s -count=1 -v | grep -E \"^--- PASS\" | grep -q PASS", timeoutSec: 900 }
  - { name: relay_offer_web_url_flag_sets_the_origin_and_implies_web, run: "TMPDIR=/tmp/c5-tmp go test ./cmd/smind/ -run \"^Test_relay_offer_web_url_flag_sets_the_origin_and_implies_web$\" -timeout 300s -count=1 -v | grep -E \"^--- PASS\" | grep -q PASS", timeoutSec: 900 }
  - { name: relay_offer_web_url_is_validated, run: "TMPDIR=/tmp/c5-tmp go test ./cmd/smind/ -run \"^Test_relay_offer_web_url_is_validated$\" -timeout 300s -count=1 -v | grep -E \"^--- PASS\" | grep -q PASS", timeoutSec: 900 }
  - { name: relay_offer_default_output_is_unchanged, run: "TMPDIR=/tmp/c5-tmp go test ./cmd/smind/ -run \"^Test_relay_offer_default_output_is_unchanged$\" -timeout 300s -count=1 -v | grep -E \"^--- PASS\" | grep -q PASS", timeoutSec: 900 }
  - { name: hosted_build_passes_its_gate, run: "cd web/packages/ui && bun run build:hosted", timeoutSec: 1200 }
  - { name: HW-01, run: "cd web/e2e && PW_CHROMIUM_PATH=\"${PW_CHROMIUM_PATH:-/Applications/Google Chrome.app/Contents/MacOS/Google Chrome}\" bunx playwright test -c playwright.hosted.config.ts -g \"HW-01\"", timeoutSec: 1800 }
  - { name: HW-02, run: "cd web/e2e && PW_CHROMIUM_PATH=\"${PW_CHROMIUM_PATH:-/Applications/Google Chrome.app/Contents/MacOS/Google Chrome}\" bunx playwright test -c playwright.hosted.config.ts -g \"HW-02\"", timeoutSec: 1800 }
  - { name: HW-03, run: "cd web/e2e && PW_CHROMIUM_PATH=\"${PW_CHROMIUM_PATH:-/Applications/Google Chrome.app/Contents/MacOS/Google Chrome}\" bunx playwright test -c playwright.hosted.config.ts -g \"HW-03\"", timeoutSec: 1800 }
  - { name: HW-04, run: "cd web/e2e && PW_CHROMIUM_PATH=\"${PW_CHROMIUM_PATH:-/Applications/Google Chrome.app/Contents/MacOS/Google Chrome}\" bunx playwright test -c playwright.hosted.config.ts -g \"HW-04\"", timeoutSec: 1800 }
  - { name: HW-05, run: "cd web/e2e && PW_CHROMIUM_PATH=\"${PW_CHROMIUM_PATH:-/Applications/Google Chrome.app/Contents/MacOS/Google Chrome}\" bunx playwright test -c playwright.hosted.config.ts -g \"HW-05\"", timeoutSec: 1800 }
  - { name: HW-06, run: "cd web/e2e && PW_CHROMIUM_PATH=\"${PW_CHROMIUM_PATH:-/Applications/Google Chrome.app/Contents/MacOS/Google Chrome}\" bunx playwright test -c playwright.hosted.config.ts -g \"HW-06\"", timeoutSec: 1800 }
  - { name: HW-07, run: "cd web/e2e && PW_CHROMIUM_PATH=\"${PW_CHROMIUM_PATH:-/Applications/Google Chrome.app/Contents/MacOS/Google Chrome}\" bunx playwright test -c playwright.hosted.config.ts -g \"HW-07\"", timeoutSec: 1800 }
  - { name: HW-08, run: "cd web/e2e && PW_CHROMIUM_PATH=\"${PW_CHROMIUM_PATH:-/Applications/Google Chrome.app/Contents/MacOS/Google Chrome}\" bunx playwright test -c playwright.hosted.config.ts -g \"HW-08\"", timeoutSec: 1800 }
  - { name: HW-09, run: "cd web/e2e && PW_CHROMIUM_PATH=\"${PW_CHROMIUM_PATH:-/Applications/Google Chrome.app/Contents/MacOS/Google Chrome}\" bunx playwright test -c playwright.hosted.config.ts -g \"HW-09\"", timeoutSec: 1800 }
mutations:
  - { id: M1, file: web/packages/ui/src/lib/relay-devices.ts, change: "isWebDevice always returns false", expectFail: [web_chip_for_web_labels, relay_devices_list_shows_the_web_chip_for_web_labels] }
  - { id: M2, file: web/packages/ui/scripts/hosted-csp.mjs, change: "connect-src also lists http:", expectFail: [hosted_csp_allows_only_https_and_wss_connections] }
  - { id: M3, file: web/packages/ui/src/lib/daemon.ts, change: "remove __SMIND_HOSTED__ from both lib/daemon.ts guards so /api/token stays in the hosted bundle", expectFail: [hosted_build_passes_its_gate] }
  - { id: M4, file: web/packages/ui/src/hosted/hosted-app.tsx, change: "render the App for the revoked state", expectFail: [hosted_app_shows_status_card_for_blocked_states, HW-07] }
  - { id: M5, file: web/packages/ui/src/components/pair/pair-screen.tsx, change: "show the offer secret in the summary", expectFail: [pair_screen_shows_fingerprint_relay_and_disclosure] }
  - { id: M6, file: web/packages/ui/scripts/vite-plugin-hosted-security.ts, change: "write the hash with writeBundle again (before public files are copied)", expectFail: [hosted_build_passes_its_gate] }
frames: []
commands:
  - { id: C1, run: "cd web/packages/ui && bunx tsc -b && cd ../relay-client && bunx tsc --noEmit && cd ../relay-web && bunx tsc --noEmit", timeoutSec: 1200 }
  - { id: C2, run: "cd web/packages/ui && NODE_OPTIONS=--no-experimental-webstorage bunx vitest run src/hosted src/components/pair src/lib/relay-web src/lib/relay-devices.test.ts src/components/settings", timeoutSec: 1800 }
  - { id: C3, run: "cd web/packages/ui && node --test scripts/*.test.mjs", timeoutSec: 900 }
  - { id: C4, run: "cd mobile && bunx tsc --noEmit && bunx vitest run --exclude \"**/*.node.test.ts\"", timeoutSec: 1800 }
limits: { budgetUsd: 5, maxMinutes: 120 }
---

# PR 3 validation contract

Spec: `docs/plans/completed/web-relay-client.md` (PR 3). Real browser (Google Chrome 137 or newer: WebCrypto Ed25519 is required, Playwright's bundled Chromium 131 lacks it) against the real Go relay devharness for HW-*; the screen may be locked, so frames are WEB-HARNESS (headless), never REAL-WINDOW. Known unrelated failure: `astryx-wave0-scope` (a Lane B guard that rejects any ui change); it is not part of this contract.

2026-12-01 archival maintenance: the App-retention selector follows its strengthened reconnect-card test. Historical verdicts remain bound to their original commits; this does not edit or waive them.
