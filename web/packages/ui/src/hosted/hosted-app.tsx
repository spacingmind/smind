import { useEffect, useRef, useState } from "react";
import { consumeOfferFromLocation, type RelayController } from "@smind/relay-web";

import { App } from "@/App";
import { PairScreen } from "@/components/pair/pair-screen";
import { RelayStatusCard } from "@/components/pair/relay-status-card";
import { useRelayState } from "@/components/pair/use-relay-state";
import { defaultDeviceLabel, getRelayController, isRelaySupported, relayCapable } from "@/lib/relay-web/controller";
import { connectHosted } from "./connect";

// Scrubbing the address is destructive: preserve the result across StrictMode
// initializers and gate remounts for the rest of this page load.
let pageOffer: string | null | undefined;
function consumePageOffer(): string | null {
  if (pageOffer === undefined) pageOffer = consumeOfferFromLocation(window);
  return pageOffer;
}

export function HostedApp() {
  const [offer] = useState(consumePageOffer);
  const [supported, setSupported] = useState(isRelaySupported);
  const [controller, setController] = useState<RelayController | null>(null);
  const state = useRelayState(controller);
  const everConnected = useRef(false);
  if (state.kind === "connected") everConnected.current = true;

  // The Ed25519 probe: a browser with IndexedDB and subtle crypto may still lack Ed25519 (Chrome before 137).
  useEffect(() => {
    let active = true;
    void relayCapable().then((ok) => {
      if (active && !ok) setSupported(false);
    });
    return () => { active = false; };
  }, []);

  useEffect(() => {
    if (!supported) return;
    let active = true;
    void getRelayController().then((c) => {
      if (!active) return;
      setController(c);
      void c.resume().catch(() => {});
    });
    return () => { active = false; };
  }, [supported]);

  if (!supported) {
    return <PairScreen supported={false} defaultLabel={defaultDeviceLabel()} onPair={async () => {}} />;
  }
  if (!controller) return null;

  switch (state.kind) {
    case "unpaired":
    case "needs-repair":
      return <PairScreen supported defaultLabel={defaultDeviceLabel()}
        initialLink={offer ?? undefined} needsRepair={state.kind === "needs-repair"}
        onPair={(link, label) => controller.pair(link, label)} />;
    case "connected":
      return <App connect={connectHosted} />;
    case "connecting":
    case "reconnecting":
      if (everConnected.current) return <App connect={connectHosted} />;
      break;
  }

  return <RelayStatusCard state={state}
    onSubmitPassword={(password) => controller.submitPassword(password)}
    onUnpair={() => { void controller.unpair(); }}
    onRepair={() => { void controller.unpair(); }}
    onRetry={() => { void controller.resume().catch(() => {}); }} />;
}
