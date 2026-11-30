---
v: 1
milestone: "Web relay client PR 4: remove the demo, immutable hash-published deploys, size gate on the app bundle"
base: origin/develop
planRef: docs/plans/completed/web-relay-client.md
acs:
  - id: AC12
    text: "No demo code, build mode, script, workflow, wrangler config or e2e remains; a source guard keeps it gone."
    covers: { tests: [no_demo_code_remains], frames: [] }
  - id: AC13
    text: "The hosted build passes its CSP, forbidden-string and size gates (the demo's size gate moved to the app bundle, gzip initial JS/CSS against BUDGET with FINAL_BUDGET kept); the embedded UI contains no hosted code (the required ci step)."
    covers: { tests: [hosted_build_passes_its_gate, check_hosted_build_flags_an_oversize_initial_bundle, check_hosted_build_production_mode_flags_hosted_code, embedded_build_has_no_hosted_code], frames: [] }
  - id: AC14
    text: "Deploys are immutable and hash-published (H4): tag-only, a published build is never overwritten with different bytes, the bundle hash is a release asset and a release-notes line, the deploy job runs only after publish, secrets only in the deploy job."
    covers: { tests: [app_deploy_never_overwrites_a_published_build, app_deploy_publishes_the_bundle_hash_in_the_release, app_deploy_hardening, release_please_deploys_the_app_from_the_new_tag], frames: [] }
  - id: AC15
    text: "The pair screen shows the page's build id taken from bundle-sha256.txt, in unit tests and in a real browser."
    covers: { tests: [build_id_comes_from_the_published_bundle_hash, hosted_app_passes_the_build_id_to_the_pair_screen, HW-01, HW-05], frames: [] }
tests:
  - { name: build_id_comes_from_the_published_bundle_hash, run: "cd web/packages/ui && NODE_OPTIONS=--no-experimental-webstorage bunx vitest run src/hosted/build-id.test.ts -t \"build_id_comes_from_the_published_bundle_hash\"", timeoutSec: 900 }
  - { name: hosted_app_passes_the_build_id_to_the_pair_screen, run: "cd web/packages/ui && NODE_OPTIONS=--no-experimental-webstorage bunx vitest run src/hosted/hosted-app.test.tsx -t \"hosted_app_passes_the_build_id_to_the_pair_screen\"", timeoutSec: 900 }
  - { name: check_hosted_build_flags_an_oversize_initial_bundle, run: "cd web/packages/ui && node --test scripts/check-hosted-build.test.mjs", timeoutSec: 600 }
  - { name: check_hosted_build_production_mode_flags_hosted_code, run: "cd web/packages/ui && node --test scripts/check-hosted-build.test.mjs", timeoutSec: 600 }
  - { name: app_deploy_never_overwrites_a_published_build, run: "cd web/packages/ui && node --test scripts/deploy-workflows.test.mjs", timeoutSec: 600 }
  - { name: app_deploy_publishes_the_bundle_hash_in_the_release, run: "cd web/packages/ui && node --test scripts/deploy-workflows.test.mjs", timeoutSec: 600 }
  - { name: app_deploy_hardening, run: "cd web/packages/ui && node --test scripts/deploy-workflows.test.mjs", timeoutSec: 600 }
  - { name: release_please_deploys_the_app_from_the_new_tag, run: "cd web/packages/ui && node --test scripts/deploy-workflows.test.mjs", timeoutSec: 600 }
  - { name: no_demo_code_remains, run: "cd web/packages/ui && node --test scripts/no-demo.test.mjs", timeoutSec: 600 }
  - { name: embedded_build_has_no_hosted_code, run: "cd web/packages/ui && D=$(mktemp -d) && bunx vite build --outDir \"$D\" --emptyOutDir > /dev/null 2>&1 && node scripts/check-hosted-build.mjs --production \"$D\"", timeoutSec: 1200 }
  - { name: hosted_build_passes_its_gate, run: "cd web/packages/ui && bun run build:hosted", timeoutSec: 1200 }
  - { name: HW-01, run: "cd web/e2e && PW_CHROMIUM_PATH=\"${PW_CHROMIUM_PATH:-/Applications/Google Chrome.app/Contents/MacOS/Google Chrome}\" bunx playwright test -c playwright.hosted.config.ts -g \"HW-01\"", timeoutSec: 1800 }
  - { name: HW-05, run: "cd web/e2e && PW_CHROMIUM_PATH=\"${PW_CHROMIUM_PATH:-/Applications/Google Chrome.app/Contents/MacOS/Google Chrome}\" bunx playwright test -c playwright.hosted.config.ts -g \"HW-05\"", timeoutSec: 1800 }
mutations:
  - { id: M1, file: .github/workflows/app-deploy.yml, change: "add --clobber to the release asset upload", expectFail: [app_deploy_never_overwrites_a_published_build] }
  - { id: M2, file: .github/workflows/app-deploy.yml, change: "the deploy job no longer needs the publish job", expectFail: [app_deploy_hardening] }
  - { id: M3, file: web/packages/ui/scripts/check-hosted-build.mjs, change: "raise BUDGET.initialJsGzip by 100000", expectFail: [check_hosted_build_flags_an_oversize_initial_bundle] }
  - { id: M4, file: web/packages/ui/scripts/check-hosted-build.mjs, change: "drop the pair-screen marker from the production check's hosted markers", expectFail: [check_hosted_build_production_mode_flags_hosted_code] }
  - { id: M5, file: web/packages/ui/src/main.tsx, change: "re-add an IS_DEMO import", expectFail: [no_demo_code_remains] }
frames: []
commands:
  - { id: C1, run: "cd web/packages/ui && bunx tsc -b", timeoutSec: 1200 }
  - { id: C2, run: "cd web/packages/ui && NODE_OPTIONS=--no-experimental-webstorage bunx vitest run src/hosted src/components/pair src/lib", timeoutSec: 1800 }
  - { id: C3, run: "cd web/packages/ui && node --test scripts/*.test.mjs", timeoutSec: 900 }
  - { id: C4, run: "go test ./internal/hygiene/ -count=1", timeoutSec: 900 }
limits: { budgetUsd: 5, maxMinutes: 120 }
---

# PR 4 validation contract

Spec: `docs/plans/completed/web-relay-client.md` (PR 4 design). The workflows are YAML files tested as text (the existing `deploy-workflows.test.mjs` pattern); nothing is deployed and no Cloudflare or GitHub token is used. The validator runs on a head that already contains Lane B's commit for `vite.config.ts`, the ui `package.json` and the deletion of `check-demo-build.mjs`; the e2e needs Google Chrome 137 or newer (WebCrypto Ed25519). The workflow's release-asset and Cloudflare steps themselves are NOT executed (stated in the PR body).
