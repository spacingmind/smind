import { useState } from "react";

import { SettingsGroup } from "@/components/settings/settings-layout";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { useDaemonConnection } from "@/lib/query/daemon-query-provider";

const GRPC_SENTENCE =
  "Desktop. Speaks native gRPC directly to the relay. Less overhead, so it is the faster choice for the desktop app.";
const SOCKET_SENTENCE =
  "Mobile and web. Uses a WebSocket so browsers and phones can connect, including through a proxy.";

type HostURLs = { grpc: string; socket: string };

/**
 * The desktop host screen. The operator picks the transport first. Default is
 * gRPC. The program writes method= into the relay:// URL. The operator does
 * not type the address, the port, or the query. Choosing WebSocket does not
 * build a mobile app.
 */
export function RelayHostURL() {
  const { client } = useDaemonConnection();
  const [method, setMethod] = useState<"grpc" | "socket">("grpc");
  const [hostId, setHostId] = useState("");
  const [urls, setUrls] = useState<HostURLs | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);

  async function create() {
    setError(null);
    if (!hostId.trim()) {
      setError("A host id is required.");
      return;
    }
    if (!client) {
      setError("The daemon is not connected.");
      return;
    }
    setBusy(true);
    try {
      const view = (await client.call("relay.host.url", { id: hostId.trim(), method })) as {
        grpcUrl?: string;
        socketUrl?: string;
      };
      if (!view?.grpcUrl || !view.socketUrl) {
        setError("Could not write the relay link.");
        return;
      }
      setUrls({ grpc: view.grpcUrl, socket: view.socketUrl });
      setHostId("");
    } catch {
      setError("Could not write the relay link.");
    } finally {
      setBusy(false);
    }
  }

  const shown = urls ? urls[method] : "";

  return (
    <SettingsGroup
      testId="relay-host-url-group"
      title="Relay link"
      description="Choose the transport first. The link is written for you."
    >
      <fieldset className="flex flex-col gap-3 px-4 py-3">
        <legend className="sr-only">Transport</legend>
        <label className="flex flex-col gap-1">
          <span className="flex items-center gap-2 text-ui-base">
            <input
              type="radio"
              name="relay-host-method"
              value="grpc"
              data-testid="relay-host-method-grpc"
              checked={method === "grpc"}
              onChange={() => setMethod("grpc")}
            />
            gRPC
          </span>
          <span data-testid="relay-host-sentence-grpc" className="pl-6 text-ui-sm text-muted-foreground">
            {GRPC_SENTENCE}
          </span>
        </label>
        <label className="flex flex-col gap-1">
          <span className="flex items-center gap-2 text-ui-base">
            <input
              type="radio"
              name="relay-host-method"
              value="socket"
              data-testid="relay-host-method-socket"
              checked={method === "socket"}
              onChange={() => setMethod("socket")}
            />
            WebSocket
          </span>
          <span data-testid="relay-host-sentence-socket" className="pl-6 text-ui-sm text-muted-foreground">
            {SOCKET_SENTENCE}
          </span>
        </label>
        <Input aria-label="Host id" data-testid="relay-host-id" value={hostId} onChange={(e) => setHostId(e.target.value)} />
        <Button type="button" size="sm" data-testid="relay-host-create" disabled={busy} onClick={() => void create()}>
          Create link
        </Button>
        {shown && (
          <Input aria-label="Relay URL" data-testid="relay-host-url" readOnly value={shown} />
        )}
        {error && (
          <p data-testid="relay-host-error" className="text-ui-sm text-destructive">
            {error}
          </p>
        )}
      </fieldset>
    </SettingsGroup>
  );
}
