// pair-screen.tsx is the hosted web client's pairing gate: paste the link
// `smind relay offer --web` prints (or take it from a QR scan), see which
// relay it points at, name the device, and hand the link to the controller.
// The link carries the admission secret, so it lives only in the textarea's
// state -- the summary shows just the relay and fingerprint, never the
// payload, and nothing here logs the link.

import { useState, type FormEvent } from "react";

import { parsePairingURL, type PairingOffer } from "@smind/relay-client/src/pairing";
import { InvalidOfferError } from "@smind/relay-web";
import { BrowserQrScanner, hasNativeQrScanner, SCAN_UNAVAILABLE } from "./browser-qr-scanner";
import { Button } from "@/components/ui/button";
import { InlineSpinner } from "@/components/ui/inline-spinner";
import { Input } from "@/components/ui/input";

const INVALID_TEXT = "This is not a valid pairing link.";
const GENERIC_TEXT = "Could not pair. Check the link and try again.";

/** "AABBCCDDEEFF0011" -> "AABB CCDD EEFF 0011"; an empty fingerprint is "not pinned". */
function fingerprintText(fp: string): string {
  return fp === "" ? "not pinned" : (fp.match(/.{1,4}/g) ?? []).join(" ");
}

export function PairScreen({
  initialLink = "",
  supported,
  needsRepair = false,
  defaultLabel,
  buildId,
  host = "app.spacingmind.com",
  onPair,
}: {
  /** An offer link taken from the page address (fragment) before rendering. */
  initialLink?: string;
  /** False when the browser lacks the secure key storage pairing needs. */
  supported: boolean;
  /** The stored pairing exists but its key is gone: pair again. */
  needsRepair?: boolean;
  defaultLabel: string;
  buildId?: string;
  /** Where this page's code is served from (the disclosure names it): a self-hosted bundle names its own host. */
  host?: string;
  onPair: (link: string, label: string) => Promise<void>;
}) {
  const [link, setLink] = useState(initialLink);
  const [scanning, setScanning] = useState(false);
  const [scanMessage, setScanMessage] = useState<string | null>(null);
  const [label, setLabel] = useState(defaultLabel);
  const [pending, setPending] = useState(false);
  const [failure, setFailure] = useState<"invalid" | "generic" | null>(null);

  if (!supported) {
    return (
      <main
        data-testid="pair-screen"
        className="flex min-h-svh items-center justify-center bg-background p-6 text-foreground"
      >
        <div className="flex w-full max-w-sm flex-col gap-1">
          <h1 className="text-ui-lg font-medium">Pair this browser with your sMind</h1>
          <p data-testid="pair-unsupported" className="text-ui-base text-muted-foreground">
            This browser cannot pair: it lacks the secure key storage sMind needs. Use a current Chrome, Edge,
            Firefox or Safari.
          </p>
        </div>
      </main>
    );
  }

  const trimmed = link.trim();
  let offer: PairingOffer | null = null;
  if (trimmed !== "") {
    try {
      offer = parsePairingURL(trimmed);
    } catch {
      offer = null;
    }
  }
  const invalid = trimmed !== "" && offer === null;

  async function submit(e: FormEvent<HTMLFormElement>) {
    e.preventDefault();
    if (pending || trimmed === "" || invalid) return;
    setPending(true);
    setFailure(null);
    try {
      await onPair(trimmed, label.trim() || defaultLabel);
      setLink("");
    } catch (err) {
      setFailure(err instanceof InvalidOfferError ? "invalid" : "generic");
      setPending(false);
    }
  }

  function scan() {
    setScanMessage(null);
    if (!hasNativeQrScanner()) { setScanMessage(SCAN_UNAVAILABLE); return; }
    setScanning(true);
  }

  return (
    <main
      data-testid="pair-screen"
      className="flex min-h-svh items-center justify-center bg-background p-6 text-foreground"
    >
      <form onSubmit={submit} className="flex w-full max-w-sm flex-col gap-4" noValidate>
        <div className="flex flex-col gap-1">
          <h1 className="text-ui-lg font-medium">Pair this browser with your sMind</h1>
          <p className="text-ui-base text-muted-foreground">
            Run `smind relay offer --web` on your machine and paste the link it prints.
          </p>
          {needsRepair && (
            <p className="text-ui-base text-muted-foreground">
              This browser's pairing key is gone. Pair again to reconnect.
            </p>
          )}
        </div>
        <div className="flex flex-col gap-1.5">
          <label htmlFor="smind-pair-link" className="text-ui-base font-medium">
            Pairing link
          </label>
          <textarea
            id="smind-pair-link"
            value={link}
            onChange={(e) => setLink(e.target.value)}
            data-testid="pair-link"
            rows={3}
            spellCheck={false}
            autoComplete="off"
            autoCapitalize="off"
            aria-invalid={invalid}
            className="min-h-16 w-full resize-y rounded-lg border border-input-border bg-input px-2.5 py-1.5 text-ui-base outline-none transition-colors placeholder:text-foreground-subtlest hover:border-input-border-hover focus-visible:border-input-border-focused focus-visible:bg-input-focused disabled:pointer-events-none disabled:cursor-not-allowed disabled:opacity-50 aria-invalid:border-destructive"
          />
          {invalid || failure === "invalid" ? (
            <p role="alert" data-testid="pair-invalid" className="text-ui-sm text-destructive">
              {INVALID_TEXT}
            </p>
          ) : failure === "generic" ? (
            <p role="alert" data-testid="pair-error" className="text-ui-sm text-destructive">
              {GENERIC_TEXT}
            </p>
          ) : null}
        </div>
        {offer !== null && (
          <div data-testid="pair-summary" className="rounded-lg border border-input-border bg-muted/40 p-2.5">
            <dl className="flex flex-col gap-1 text-ui-sm">
              <div className="flex items-baseline justify-between gap-2">
                <dt className="text-muted-foreground">Relay</dt>
                <dd>{offer.relay}</dd>
              </div>
              <div className="flex items-baseline justify-between gap-2">
                <dt className="text-muted-foreground">Relay fingerprint</dt>
                <dd className="font-mono">{fingerprintText(offer.relayFingerprint)}</dd>
              </div>
            </dl>
          </div>
        )}
        {offer !== null && (
          <p data-testid="pair-fingerprint-note" className="text-ui-sm text-muted-foreground">
            Your browser cannot verify the relay fingerprint itself. Compare it with the one `smind relay offer` printed
            and pair only if you recognise the relay.
          </p>
        )}
        <div className="flex flex-col gap-1.5">
          <label htmlFor="smind-pair-label" className="text-ui-base font-medium">
            Device name
          </label>
          <Input
            id="smind-pair-label"
            value={label}
            onChange={(e) => setLabel(e.target.value)}
            data-testid="pair-label"
            autoComplete="off"
          />
        </div>
        <div className="flex items-center gap-2">
          <Button type="button" variant="outline" disabled={pending} onClick={scan} data-testid="pair-scan">
            Scan QR code
          </Button>
          <Button type="submit" disabled={pending || trimmed === "" || invalid} data-testid="pair-submit">
            {pending ? <InlineSpinner label="Pairing…" className="text-inherit" /> : "Pair"}
          </Button>
        </div>
        <p data-testid="pair-disclosure" className="text-ui-sm text-muted-foreground">
          You are using the hosted web client. Its code is served from {host}
          {buildId ? ` (build ${buildId})` : ""}; whoever controls that site could change it, so pair only if
          you trust it, or self-host the app.
        </p>
        {scanMessage && <p role="status" className="text-ui-sm text-muted-foreground">{scanMessage}</p>}
      </form>
      {scanning && <BrowserQrScanner
        onResult={(text) => { setLink(text); setScanning(false); }}
        onCancel={() => setScanning(false)}
        onError={(message) => { setScanMessage(message); setScanning(false); }}
      />}
    </main>
  );
}
