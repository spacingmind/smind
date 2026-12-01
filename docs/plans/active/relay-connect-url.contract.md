---
v: 1
milestone: "Connect the daemon with one relay:// URL (#1093)"
base: origin/develop
planRef: "https://github.com/spacingmind/smind/issues/1093"
acs:
  - id: AC1
    text: "An official relay:// URL with no port dials relay.spacingmind.com:443 and keeps the host id and secret."
    covers: { tests: [TestRelayConnectURLOfficialHostWithoutPort] }
  - id: AC2
    text: "An explicit port in the URL is unchanged, including 127.0.0.1:7400."
    covers: { tests: [TestRelayConnectURLExplicitPortUnchanged] }
  - id: AC3
    text: "A URL with no secret is rejected and nothing is saved."
    covers: { tests: [TestRelayConnectURLMissingSecretRejected] }
  - id: AC4
    text: "A fingerprint in the URL is pinned. No fingerprint uses CA verification. A failed CA check does not pin."
    covers: { tests: [TestRelayConnectURLFingerprintIsPinned, TestRelayConnectURLWithoutFingerprintUsesCA, TestRelayConnectURLDoesNotPinSilently] }
  - id: AC5
    text: "Offer on the official host and on any other port 443 does not emit :444. Homelab 7400 still becomes 7401."
    covers: { tests: [TestRelayOfferOfficialHostDoesNotEmit444, TestRelayOfferPort443DoesNotEmit444, TestRelayOfferURLOnlyOnStdout] }
  - id: AC6
    text: "The desktop paste preview shows address, host id, and fingerprint, and does not render the secret. Existing offer-link paste still works."
    covers: { tests: [relay_connect_preview_does_not_render_the_secret, previews_a_pasted_relay_link] }
  - id: AC7
    text: "Help and public-docs say the public host is desktop-only and mobile is not supported on it."
    covers: { tests: [TestRelayConnectHelpSaysDesktopOnly], commands: [C3] }
tests:
  - { name: TestRelayConnectURLOfficialHostWithoutPort, run: "TMPDIR=/tmp/c5-tmp go test ./cmd/smind/ -run '^TestRelayConnectURLOfficialHostWithoutPort$' -timeout 180s -count=1", timeoutSec: 300 }
  - { name: TestRelayConnectURLExplicitPortUnchanged, run: "TMPDIR=/tmp/c5-tmp go test ./cmd/smind/ -run '^TestRelayConnectURLExplicitPortUnchanged$' -timeout 180s -count=1", timeoutSec: 300 }
  - { name: TestRelayConnectURLMissingSecretRejected, run: "TMPDIR=/tmp/c5-tmp go test ./cmd/smind/ -run '^TestRelayConnectURLMissingSecretRejected$' -timeout 180s -count=1", timeoutSec: 300 }
  - { name: TestRelayConnectURLFingerprintIsPinned, run: "TMPDIR=/tmp/c5-tmp go test ./cmd/smind/ -run '^TestRelayConnectURLFingerprintIsPinned$' -timeout 180s -count=1", timeoutSec: 300 }
  - { name: TestRelayConnectURLWithoutFingerprintUsesCA, run: "TMPDIR=/tmp/c5-tmp go test ./cmd/smind/ -run '^TestRelayConnectURLWithoutFingerprintUsesCA$' -timeout 180s -count=1", timeoutSec: 300 }
  - { name: TestRelayConnectURLDoesNotPinSilently, run: "TMPDIR=/tmp/c5-tmp go test ./cmd/smind/ -run '^TestRelayConnectURLDoesNotPinSilently$' -timeout 180s -count=1", timeoutSec: 300 }
  - { name: TestRelayOfferOfficialHostDoesNotEmit444, run: "TMPDIR=/tmp/c5-tmp go test ./cmd/smind/ -run '^TestRelayOfferOfficialHostDoesNotEmit444$' -timeout 180s -count=1", timeoutSec: 300 }
  - { name: TestRelayOfferPort443DoesNotEmit444, run: "TMPDIR=/tmp/c5-tmp go test ./cmd/smind/ -run '^TestRelayOfferPort443DoesNotEmit444$' -timeout 180s -count=1", timeoutSec: 300 }
  - { name: TestRelayOfferURLOnlyOnStdout, run: "TMPDIR=/tmp/c5-tmp go test ./cmd/smind/ -run '^TestRelayOfferURLOnlyOnStdout$' -timeout 180s -count=1", timeoutSec: 300 }
  - { name: TestRelayConnectHelpSaysDesktopOnly, run: "TMPDIR=/tmp/c5-tmp go test ./cmd/smind/ -run '^TestRelayConnectHelpSaysDesktopOnly$' -timeout 180s -count=1", timeoutSec: 300 }
  - { name: relay_connect_preview_does_not_render_the_secret, run: "cd web/packages/ui && NODE_OPTIONS=--no-experimental-webstorage bunx vitest run -t relay_connect_preview_does_not_render_the_secret src/components/settings/relay-connect-field.test.tsx", timeoutSec: 300 }
  - { name: previews_a_pasted_relay_link, run: "cd web/packages/ui && NODE_OPTIONS=--no-experimental-webstorage bunx vitest run -t \"previews a pasted relay link\" src/components/settings/connections-section.test.tsx", timeoutSec: 300 }
mutations:
  - { id: M1, file: internal/relay/connecturi/uri.go, change: "When the URL has no port, do not use port 443 (leave the port empty or use 80).", expectFail: [TestRelayConnectURLOfficialHostWithoutPort] }
  - { id: M2, file: internal/relay/connecturi/uri.go, change: "Accept a relay URL that has no secret query parameter.", expectFail: [TestRelayConnectURLMissingSecretRejected] }
  - { id: M3, file: internal/relay/connecturi/uri.go, change: "Ignore a fingerprint query parameter and always take the CA path (store an empty fingerprint).", expectFail: [TestRelayConnectURLFingerprintIsPinned] }
  - { id: M4, file: internal/relay/connecturi/uri.go, change: "When Verify fails, call Fingerprint and store that value instead of returning ErrUntrusted.", expectFail: [TestRelayConnectURLDoesNotPinSilently] }
  - { id: M5, file: internal/relay/pairing/create.go, change: "Remove the port 443 refusal so GRPCWebAddress adds 1, turning 443 into 444.", expectFail: [TestRelayOfferOfficialHostDoesNotEmit444, TestRelayOfferPort443DoesNotEmit444] }
  - { id: M6, file: web/packages/ui/src/components/settings/relay-connect-field.tsx, change: "In the preview, render the secret as a visible text node.", expectFail: [relay_connect_preview_does_not_render_the_secret] }
frames: []
commands:
  - { id: C1, run: "go test ./internal/relay/connecturi/ ./internal/relay/pairing/ -count=1 -timeout 180s", timeoutSec: 300 }
  - { id: C2, run: "TMPDIR=/tmp/c5-tmp go test ./cmd/smind/ -run 'TestRelayConnect|TestRelayOffer|TestRelayTLSCert|TestRelayHelp' -count=1 -timeout 300s", timeoutSec: 400 }
  - { id: C3, run: "grep -F 'desktop-only' public-docs/cli-reference.md | grep -q . && grep -F 'Mobile is not supported' public-docs/cli-reference.md | grep -q .", timeoutSec: 60 }
writeScope:
  paths:
    - internal/relay/connecturi/uri.go
    - internal/relay/pairing/create.go
    - web/packages/ui/src/components/settings/relay-connect-field.tsx
limits: { budgetUsd: 3, maxMinutes: 60 }
---

# Relay connect URL

One `relay://` URL connects this daemon to a relay. Parsed locally, never fetched. No port means 443. The public host is desktop-only. Device offer links stay as they are.
