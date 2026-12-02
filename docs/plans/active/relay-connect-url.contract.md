---
v: 1
milestone: "Connect the daemon with one relay:// URL (#1093)"
base: origin/develop
planRef: "https://github.com/spacingmind/smind/issues/1093"
acs:
  - id: AC1
    text: "An official relay:// URL with no port and no method dials native gRPC at relay.spacingmind.com:443 and keeps the host id and secret."
    covers: { tests: [TestRelayConnectURLOfficialHostWithoutPort] }
  - id: AC2
    text: "method=grpc on an explicit port is stored unchanged, including 127.0.0.1:7400, and dials native gRPC there."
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
    text: "The desktop paste preview shows address, host id, method, and fingerprint, and does not render the secret. Existing offer-link paste still works."
    covers: { tests: [relay_connect_preview_does_not_render_the_secret, previews_a_pasted_relay_link] }
  - id: AC7
    text: "Help and public-docs say the public host is desktop-only and mobile is not supported on it."
    covers: { tests: [TestRelayConnectHelpSaysDesktopOnly], commands: [C3] }
  - id: AC8
    text: "method=socket dials the WebSocket on the URL port and does not add 1. Any other method value, including empty method=, is rejected. Two positional connect args are rejected."
    covers: { tests: [TestRelayConnectURLSocketDoesNotDerivePort, TestRelayConnectURLUnknownMethodRejected, TestRelayConnectTwoArgsAreRejected] }
  - id: AC9
    text: "A host URL defaults to method=grpc. --method socket writes method=socket. An unknown method is rejected before enroll. The desktop host screen shows the two exact sentences, then the URL to copy. Choosing WebSocket does not build a mobile app."
    covers: { tests: [TestRelayHostURLDefaultIsGRPC, TestRelayHostURLMethodSocket, TestRelayHostURLRejectsUnknownMethod, relay_host_choice_uses_the_sentences, TestSentencesAreExact] }
  - id: AC10
    text: "On the production listener layout a grpc host URL uses relay.spacingmind.com and omits port 443. A socket host URL stays on the WebSocket listener. A stored certificate fingerprint is included."
    covers: { tests: [TestRelayHostURLPublicLayoutOmitsPort, TestRelayHostURLPinsStoredFingerprint] }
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
  - { name: TestRelayConnectURLSocketDoesNotDerivePort, run: "TMPDIR=/tmp/c5-tmp go test ./cmd/smind/ -run '^TestRelayConnectURLSocketDoesNotDerivePort$' -timeout 180s -count=1", timeoutSec: 300 }
  - { name: TestRelayConnectURLUnknownMethodRejected, run: "TMPDIR=/tmp/c5-tmp go test ./cmd/smind/ -run '^TestRelayConnectURLUnknownMethodRejected$' -timeout 180s -count=1", timeoutSec: 300 }
  - { name: TestRelayConnectTwoArgsAreRejected, run: "TMPDIR=/tmp/c5-tmp go test ./cmd/smind/ -run '^TestRelayConnectTwoArgsAreRejected$' -timeout 180s -count=1", timeoutSec: 300 }
  - { name: TestRelayHostURLDefaultIsGRPC, run: "TMPDIR=/tmp/c5-tmp go test ./cmd/smind/ -run '^TestRelayHostURLDefaultIsGRPC$' -timeout 180s -count=1", timeoutSec: 300 }
  - { name: TestRelayHostURLMethodSocket, run: "TMPDIR=/tmp/c5-tmp go test ./cmd/smind/ -run '^TestRelayHostURLMethodSocket$' -timeout 180s -count=1", timeoutSec: 300 }
  - { name: TestRelayHostURLRejectsUnknownMethod, run: "TMPDIR=/tmp/c5-tmp go test ./cmd/smind/ -run '^TestRelayHostURLRejectsUnknownMethod$' -timeout 180s -count=1", timeoutSec: 300 }
  - { name: TestRelayHostURLPublicLayoutOmitsPort, run: "TMPDIR=/tmp/c5-tmp go test ./cmd/smind/ -run '^TestRelayHostURLPublicLayoutOmitsPort$' -timeout 180s -count=1", timeoutSec: 300 }
  - { name: TestRelayHostURLPinsStoredFingerprint, run: "TMPDIR=/tmp/c5-tmp go test ./cmd/smind/ -run '^TestRelayHostURLPinsStoredFingerprint$' -timeout 180s -count=1", timeoutSec: 300 }
  - { name: TestSentencesAreExact, run: "go test ./internal/relay/connecturi/ -run '^TestSentencesAreExact$' -timeout 120s -count=1", timeoutSec: 180 }
  - { name: relay_connect_preview_does_not_render_the_secret, run: "cd web/packages/ui && NODE_OPTIONS=--no-experimental-webstorage bunx vitest run --maxWorkers=2 -t relay_connect_preview_does_not_render_the_secret src/components/settings/relay-connect-field.test.tsx", timeoutSec: 300 }
  - { name: previews_a_pasted_relay_link, run: "cd web/packages/ui && NODE_OPTIONS=--no-experimental-webstorage bunx vitest run --maxWorkers=2 -t \"previews a pasted relay link\" src/components/settings/connections-section.test.tsx", timeoutSec: 300 }
  - { name: relay_host_choice_uses_the_sentences, run: "cd web/packages/ui && NODE_OPTIONS=--no-experimental-webstorage bunx vitest run --maxWorkers=2 -t relay_host_choice_uses_the_sentences src/components/settings/relay-host-url.test.tsx", timeoutSec: 300 }
mutations:
  - { id: M1, file: internal/relay/connecturi/uri.go, change: "When the URL has no port, do not use port 443 (leave the port empty or use 80).", expectFail: [TestRelayConnectURLOfficialHostWithoutPort] }
  - { id: M2, file: internal/relay/connecturi/uri.go, change: "Accept a relay URL that has no secret query parameter.", expectFail: [TestRelayConnectURLMissingSecretRejected] }
  - { id: M3, file: internal/relay/connecturi/uri.go, change: "Ignore a fingerprint query parameter and always take the CA path (store an empty fingerprint).", expectFail: [TestRelayConnectURLFingerprintIsPinned] }
  - { id: M4, file: internal/relay/connecturi/uri.go, change: "When Verify fails, call Fingerprint and store that value instead of returning ErrUntrusted.", expectFail: [TestRelayConnectURLDoesNotPinSilently] }
  - { id: M5, file: internal/relay/pairing/create.go, change: "Remove the port 443 refusal so GRPCWebAddress adds 1, turning 443 into 444.", expectFail: [TestRelayOfferOfficialHostDoesNotEmit444, TestRelayOfferPort443DoesNotEmit444] }
  - { id: M6, file: web/packages/ui/src/components/settings/relay-connect-field.tsx, change: "In the preview, render the secret as a visible text node.", expectFail: [relay_connect_preview_does_not_render_the_secret] }
  - { id: M7, file: internal/relay/connecturi/uri.go, change: "When method is socket, add 1 to the URL port before saving the dial address.", expectFail: [TestRelayConnectURLSocketDoesNotDerivePort] }
  - { id: M8, file: internal/relay/connecturi/uri.go, change: "Treat an unknown or empty method value as grpc instead of rejecting it.", expectFail: [TestRelayConnectURLUnknownMethodRejected] }
  - { id: M9, file: cmd/smind/relay.go, change: "Ignore --method and always write the shown host URL with method=grpc.", expectFail: [TestRelayHostURLMethodSocket] }
  - { id: M10, file: web/packages/ui/src/components/settings/relay-host-url.tsx, change: "Replace the gRPC sentence with different wording.", expectFail: [relay_host_choice_uses_the_sentences] }
  - { id: M11, file: internal/relay/connecturi/uri.go, change: "Change SentenceGRPC to any other sentence.", expectFail: [TestSentencesAreExact] }
  - { id: M12, file: cmd/smind/relay.go, change: "Omit the fingerprint query from host URLs even when a stored certificate fingerprint exists.", expectFail: [TestRelayHostURLPinsStoredFingerprint] }
frames: []
commands:
  - { id: C1, run: "go test ./internal/relay/connecturi/ ./internal/relay/pairing/ -count=1 -timeout 180s", timeoutSec: 300 }
  - { id: C2, run: "TMPDIR=/tmp/c5-tmp go test ./cmd/smind/ -run 'TestRelayConnect|TestRelayOffer|TestRelayTLSCert|TestRelayHelp|TestRelayHost' -count=1 -timeout 300s", timeoutSec: 400 }
  - { id: C3, run: "grep -F 'desktop-only' public-docs/cli-reference.md | grep -q . && grep -F 'Mobile is not supported' public-docs/cli-reference.md | grep -q .", timeoutSec: 60 }
writeScope:
  paths:
    - internal/relay/connecturi/uri.go
    - internal/relay/pairing/create.go
    - cmd/smind/relay.go
    - web/packages/ui/src/components/settings/relay-connect-field.tsx
    - web/packages/ui/src/components/settings/relay-host-url.tsx
limits: { budgetUsd: 4, maxMinutes: 90 }
---

# Relay connect URL

One `relay://` URL connects this daemon to a relay. The host chooses the transport first. The default is gRPC. The program writes `method=grpc` or `method=socket`. The host does not type the address, the port, or the query param.

gRPC: "Desktop. Speaks native gRPC directly to the relay. Less overhead, so it is the faster choice for the desktop app."

WebSocket: "Mobile and web. Uses a WebSocket so browsers and phones can connect, including through a proxy."

The URL is parsed locally and never fetched. No port means 443. `method=socket` dials the existing WebSocket on that same port. Choosing WebSocket does not build a mobile app. The public host is desktop-only. Device offer links stay as they are, and a relay on port 443 does not invent port 444.
