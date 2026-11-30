import { useEffect, useRef, useState } from "react";
import { consumeOfferFromLocation, type RelayController } from "@smind/relay-web";

import { App } from "@/App";
import { PairScreen } from "@/components/pair/pair-screen";
import { RelayStatusCard } from "@/components/pair/relay-status-card";
import { useRelayState } from "@/components/pair/use-relay-state";
import { defaultDeviceLabel, getRelayController, isRelaySupported, relayCapable } from "@/lib/relay-web/controller";
import { connectHosted } from "./connect";
import { fetchBuildId } from "./build-id";

// Scrubbing the address is destructive: preserve the result across StrictMode
// initializers and gate remounts for the rest of this page load.
let pageOffer: string | null | undefined;
function consumePageOffer(): string | null {
  if (pageOffer === undefined) pageOffer = consumeOfferFromLocation(window);
  return pageOffer;
}

export function HostedApp() {
  const [offer, setOffer] = useState(consumePageOffer);
  const [supported, setSupported] = useState(isRelaySupported);
  const [controller, setController] = useState<RelayController | null>(null);
  const state = useRelayState(controller);
  const [buildId, setBuildId] = useState<string | null>(null);
  const everConnected = useRef(false);
  if (state.kind === "connected") everConnected.current = true;

  // A new pairing starts from scratch: the app of the previous pairing must not mount while the next one connects.
  // Tracked on every emitted state, not on render: React may batch revoked -> unpaired -> connecting into one render and
  // never see the state that should reset the flag.
  useEffect(() => {
    if (!controller) return;
    return controller.onState((s) => {
      if (s.kind === "connected") everConnected.current = true;
      else if (s.kind === "unpaired" || s.kind === "needs-repair" || s.kind === "revoked") everConnected.current = false;
    });
  }, [controller]);

  // A pairing link pasted into the address of an open tab changes only the fragment (no reload): scrub it and offer it.
  useEffect(() => {
    const onHash = () => {
      const next = consumeOfferFromLocation(window);
      if (next) {
        pageOffer = next;
        setOffer(next);
      }
    };
    window.addEventListener("hashchange", onHash);
    return () => window.removeEventListener("hashchange", onHash);
  }, []);

  // The disclosure names the exact deployed bytes: the build id is the hash the deploy publishes next to the bundle.
  useEffect(() => {
    let active = true;
    void fetchBuildId().then((id) => {
      if (active && id !== null) setBuildId(id);
    });
    return () => { active = false; };
  }, []);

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
    getRelayController().then(
      (c) => {
        if (!active) return;
        setController(c);
        void c.resume().catch(() => {});
      },
      // storage blocked or no CSPRNG: fail closed with the unsupported notice instead of a blank page
      () => {
        if (active) setSupported(false);
      },
    );
    return () => { active = false; };
  }, [supported]);

  if (!supported) {
    return <PairScreen supported={false} defaultLabel={defaultDeviceLabel()} buildId={buildId ?? undefined} onPair={async () => {}} />;
  }
  if (!controller) return null;

  const status = <RelayStatusCard state={state}
    onSubmitPassword={(password) => controller.submitPassword(password)}
    onUnpair={() => { void controller.unpair(); }}
    onRepair={() => { void controller.unpair(); }}
    onRetry={() => { void controller.resume().catch(() => {}); }} />;

  // Retain the exact App instance while making connection loss visible. The
  // disconnected shell is inert beneath the status card, including for keyboard users.
  if (state.kind === "connected" || (everConnected.current && (state.kind === "connecting" || state.kind === "reconnecting"))) {
    const reconnecting = state.kind === "reconnecting";
    return <>
      <div inert={reconnecting} aria-hidden={reconnecting}><App connect={connectHosted} /></div>
      {reconnecting && <div data-testid="relay-reconnect-overlay" className="fixed inset-0 z-50">{status}</div>}
    </>;
  }

  switch (state.kind) {
    case "unpaired":
    case "needs-repair":
      return <PairScreen key={offer ?? ""} supported host={window.location.host} defaultLabel={defaultDeviceLabel()}
        buildId={buildId ?? undefined} initialLink={offer ?? undefined} needsRepair={state.kind === "needs-repair"}
        onPair={async (link, label) => {
          await controller.pair(link, label);
          // the spent offer (it carries the admission secret) must not refill the form later
          pageOffer = null;
          setOffer(null);
        }} />;
  }

  return status;
}
