import { useRef, useState } from "react";

import { SettingsGroup } from "@/components/settings/settings-layout";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { useDaemonConnection } from "@/lib/query/daemon-query-provider";
import { parseRelayConnectUri, type RelayConnectPreview } from "@/lib/relay-connect-uri";

/**
 * Settings → Daemon: paste one relay:// URL to connect this daemon.
 * The preview shows the address, host id, method, and fingerprint. The secret
 * stays in a ref and is cleared after confirm. Nothing is fetched.
 */
export function RelayConnectField() {
  const { client } = useDaemonConnection();
  const [link, setLink] = useState("");
  const [preview, setPreview] = useState<RelayConnectPreview | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const [saved, setSaved] = useState<string | null>(null);
  const rawRef = useRef("");

  function review() {
    setError(null);
    setSaved(null);
    let parsed: RelayConnectPreview;
    try {
      parsed = parseRelayConnectUri(link);
    } catch (err) {
      rawRef.current = "";
      setPreview(null);
      setLink("");
      setError(err instanceof Error ? err.message : "That is not a relay link.");
      return;
    }
    rawRef.current = link.trim();
    setPreview(parsed);
    setLink("");
  }

  async function confirm() {
    const raw = rawRef.current;
    if (!raw || !preview) return;
    if (!client) {
      setError("The daemon is not connected.");
      return;
    }
    setBusy(true);
    setError(null);
    try {
      await client.call("relay.client.connect", { url: raw });
      rawRef.current = "";
      setSaved("Saved. Restart the daemon so it dials this relay.");
    } catch {
      rawRef.current = "";
      setPreview(null);
      setError("That relay link could not be used. Nothing was saved.");
    } finally {
      setBusy(false);
    }
  }

  return (
    <SettingsGroup
      testId="relay-connect"
      title="Connect this daemon"
      description="The public host is desktop-only for now. Mobile is not supported on it."
    >
      <div className="flex flex-col gap-3 px-4 py-3">
        <Input
          type="password"
          aria-label="Relay link"
          data-testid="relay-connect-link"
          value={link}
          autoComplete="off"
          onChange={(e) => setLink(e.target.value)}
        />
        <div className="flex gap-2">
          <Button type="button" size="sm" variant="outline" data-testid="relay-connect-review" onClick={review}>
            Review
          </Button>
          <Button type="button" size="sm" data-testid="relay-connect-confirm" disabled={!preview || busy} onClick={() => void confirm()}>
            Connect
          </Button>
        </div>
        {preview && (
          <div data-testid="relay-connect-preview" className="flex flex-col gap-1 text-ui-sm">
            <span>Address {preview.address}</span>
            <span>Host {preview.hostId}</span>
            <span data-testid="relay-connect-method">{preview.method === "socket" ? "WebSocket" : "native gRPC"}</span>
            <span>
              {preview.fingerprint
                ? `Fingerprint ${preview.fingerprint}`
                : "Not in the link. The public certificate will be checked."}
            </span>
          </div>
        )}
        {error && (
          <p data-testid="relay-connect-error" className="text-ui-sm text-destructive">
            {error}
          </p>
        )}
        {saved && <p className="text-ui-sm text-muted-foreground">{saved}</p>}
      </div>
    </SettingsGroup>
  );
}
