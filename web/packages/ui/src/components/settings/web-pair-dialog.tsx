import { useEffect, useMemo, useRef, useState } from "react";
import qrcode from "qrcode-generator";

import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { FormError } from "@/components/ui/form-error";
import { Input } from "@/components/ui/input";
import { useDaemonConnection } from "@/lib/query/daemon-query-provider";

// The encoder defaults to Latin-1. Preserve any UTF-8 characters in self-hosted URLs.
qrcode.stringToBytes = (value) => Array.from(new TextEncoder().encode(value));

function OfferQr({ url, desktop = false }: { url: string; desktop?: boolean }) {
  const matrix = useMemo(() => {
    try {
      const qr = qrcode(0, "M");
      qr.addData(url, "Byte");
      qr.make();
      const size = qr.getModuleCount();
      const path: string[] = [];
      for (let row = 0; row < size; row++) {
        for (let col = 0; col < size; col++) {
          if (qr.isDark(row, col)) path.push(`M${col + 4},${row + 4}h1v1h-1z`);
        }
      }
      return { size: size + 8, path: path.join("") };
    } catch {
      return null;
    }
  }, [url]);
  if (!matrix) return <p role="status">Could not generate a QR code. Copy the pairing link instead.</p>;
  return (
    <svg role="img" aria-label={desktop ? "Desktop pairing QR code" : "Browser pairing QR code"} viewBox={`0 0 ${matrix.size} ${matrix.size}`} className="mx-auto h-auto w-full max-w-64" shapeRendering="crispEdges">
      <rect width={matrix.size} height={matrix.size} fill="var(--qr-paper)" />
      <path d={matrix.path} fill="var(--qr-ink)" />
    </svg>
  );
}

interface WebOffer {
  url: string;
  expires_at: string;
  remaining: number;
  warning: string;
}

/** Mounted only while open: admission credentials must never enter a query cache. */
export function WebPairDialog({ onClose, desktop = false }: { onClose: () => void; desktop?: boolean }) {
  const title = desktop ? "Pair a desktop app" : "Pair a web browser";
  const { client } = useDaemonConnection();
  const generation = useRef(0);
  const [webUrl, setWebUrl] = useState("");
  const [offer, setOffer] = useState<(WebOffer & { host: string }) | null>(null);
  const [pending, setPending] = useState(false);
  const [expired, setExpired] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [copied, setCopied] = useState(false);

  useEffect(() => () => { generation.current++; }, []);
  useEffect(() => {
    if (!offer) return;
    const timer = window.setTimeout(() => {
      generation.current++;
      setOffer(null);
      setCopied(false);
      setExpired(true);
    }, Math.max(0, Date.parse(offer.expires_at) - Date.now()));
    return () => window.clearTimeout(timer);
  }, [offer]);

  function close() {
    generation.current++;
    setOffer(null);
    onClose();
  }

  async function createOffer() {
    if (!client || pending) return;
    const request = ++generation.current;
    setPending(true);
    setError(null);
    setCopied(false);
    try {
      const result = await client.call<WebOffer>("relay.offer.create", desktop ? { desktop: true } : { web: true, ...(webUrl.trim() ? { webUrl: webUrl.trim() } : {}) });
      if (request !== generation.current) return;
      // Parse only to name the code's host. Never navigate to or log this URL.
      const host = new URL(result.url).host;
      if (!Number.isFinite(Date.parse(result.expires_at))) throw new Error();
      if (Date.parse(result.expires_at) <= Date.now()) {
        setExpired(true);
        return;
      }
      setExpired(false);
      setOffer({ ...result, host });
    } catch {
      if (request === generation.current) setError(desktop ? "Could not create a desktop pairing link. Use a direct connection on the daemon’s machine and check the native gRPC relay connection." : "Could not create a browser pairing link. Use a direct connection on the daemon’s machine and check the web address.");
    } finally {
      if (request === generation.current) setPending(false);
    }
  }

  async function copyLink() {
    if (!offer) return;
    const request = generation.current;
    try {
      await navigator.clipboard.writeText(offer.url);
      if (request === generation.current) setCopied(true);
    } catch {
      if (request === generation.current) setError("Could not copy the link. Select and copy it manually.");
    }
  }

  return (
    <Dialog open onOpenChange={(open) => { if (!open) close(); }}>
      <DialogContent aria-label={title} data-testid="web-pair-dialog" className="max-h-[calc(100dvh-2rem)] overflow-y-auto">
        <DialogHeader className="text-left">
          <DialogTitle>{title}</DialogTitle>
          <DialogDescription>Create a private link to connect {desktop ? "another desktop app" : "a browser"} to this daemon.</DialogDescription>
        </DialogHeader>
        {offer ? (
          <div className="grid min-w-0 gap-3 text-ui-base">
            <OfferQr url={offer.url} desktop={desktop} />
            <p className="whitespace-pre-wrap text-muted-foreground">{offer.warning}</p>
            {!desktop && <p className="break-words text-muted-foreground">This page’s code is served by {offer.host}; pair only if you trust it; you can host the same bundle yourself.</p>}
            <div className="grid min-w-0 gap-2">
              <label htmlFor="web-pair-link" className="font-medium">Pairing link</label>
              <textarea id="web-pair-link" aria-label="Pairing link" readOnly value={offer.url} rows={3} spellCheck={false} className="w-full min-w-0 resize-none rounded-lg border border-input-border bg-input p-2 font-mono text-ui-sm break-all" />
              <Button variant="outline" size="sm" onClick={() => void copyLink()}>{copied ? "Copied" : "Copy link"}</Button>
            </div>
            <p className="text-muted-foreground">Automatic approval is open until {new Date(offer.expires_at).toLocaleTimeString()}, for {offer.remaining} new device. It ends after ten minutes or one new device. The shared link still works afterward, but needs manual approval.</p>
          </div>
        ) : (
          <div className="grid gap-3 text-ui-base">
            {expired && <p role="status">Automatic approval has ended. The shared link still works with manual approval. Create a new offer to open another approval window.</p>}
            {desktop ? <p className="text-muted-foreground">On the other desktop, open Settings → Connections, add a relay pairing link, and review the relay address and daemon key before adding it.</p> : <>
            <label htmlFor="web-pair-base" className="font-medium">Self-hosted web address (optional)</label>
            <Input id="web-pair-base" aria-label="Self-hosted web address (optional)" value={webUrl} onChange={(event) => setWebUrl(event.target.value)} autoComplete="off" spellCheck={false} placeholder="https://app.spacingmind.com/" disabled={pending} />
            <p className="text-muted-foreground">Leave blank to use app.spacingmind.com. Use HTTPS, or HTTP on loopback, without a query or fragment.</p>
            </>}
          </div>
        )}
        <FormError message={error} />
        <DialogFooter>
          <Button variant="outline" size="sm" onClick={close}>Close</Button>
          {!offer && <Button size="sm" disabled={pending || !client} onClick={() => void createOffer()}>{pending ? "Creating…" : "Create pairing link"}</Button>}
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
