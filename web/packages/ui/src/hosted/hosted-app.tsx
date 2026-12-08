import { useEffect, useLayoutEffect, useRef, useState, type ReactNode } from "react";
import { createPortal } from "react-dom";
import { consumeOfferFromLocation, type ControllerState, type RelayController } from "@smind/relay-web";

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
  // Layout effect, not a passive one: a state emitted between commit and a passive effect would reach no listener and
  // leave the old app mounted behind the reconnect dialog. The current state is applied on registration for the same reason.
  useLayoutEffect(() => {
    if (!controller) return;
    const track = (s: ControllerState) => {
      if (s.kind === "connected") everConnected.current = true;
      else if (s.kind === "unpaired" || s.kind === "needs-repair" || s.kind === "revoked") everConnected.current = false;
    };
    track(controller.state);
    return controller.onState(track);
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
    // Any non-connected state after a first connection (reconnecting, or connecting while a password
    // rate limit or a retry runs) keeps the same modal status: the app is never clickable while the link is down.
    const down = state.kind !== "connected";
    return <>
      <div inert={down}><App connect={connectHosted} /></div>
      {down && <ReconnectStatusDialog>
        <RelayStatusCard state={state}
          onSubmitPassword={(password) => controller.submitPassword(password)}
          onUnpair={() => { void controller.unpair(); }}
          onRepair={() => { void controller.unpair(); }}
          onRetry={() => { void controller.resume().catch(() => {}); }}
          compact />
      </ReconnectStatusDialog>}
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

/**
 * The reconnect status must cover a modal dialog that is already open (Add
 * project, Settings): those live in the browser top layer, which no z-index
 * crosses, so this is itself a native <dialog> shown with showModal(),
 * portaled to <body> like the shared Dialog (a node inside the app root
 * would also sit under the aria-hidden such a dialog puts on that root).
 * Stacked after them it sits above them and, being modal, makes everything
 * below -- the App and those dialogs -- inert, so focus, hit testing and
 * keys stay with the status until the relay state clears it. Keys are stopped
 * at the dialog so the App's document-level listeners (the Astryx layer
 * stack's Escape routing, settings screens) cannot act on them, and `cancel`
 * is prevented because the status is not dismissible; closing restores
 * focus to the element that had it. data-slot "dialog-content" joins the
 * shared Dialog's top-most Escape routing, so an open app dialog leaves
 * Escape to the browser instead of closing itself.
 */
function ReconnectStatusDialog({ children }: { children: ReactNode }) {
  const ref = useRef<HTMLDialogElement>(null);
  // `inert` lands in the same commit that mounts this dialog, so the browser has already dropped focus
  // by the time the layout effect runs: remember the last focused element outside the status as it moves.
  const lastFocus = useRef<Element | null>(null);
  useEffect(() => {
    const onFocusIn = (event: FocusEvent) => {
      if (!ref.current?.contains(event.target as Node)) lastFocus.current = event.target as Element;
    };
    document.addEventListener("focusin", onFocusIn);
    return () => document.removeEventListener("focusin", onFocusIn);
  }, []);
  // Layout effect: the dialog enters the top layer in the same paint as the
  // reconnecting render, with no frame where the App looks interactive.
  useLayoutEffect(() => {
    const el = ref.current;
    if (!el) return;
    // jsdom has no top layer or close(): component tests assert the card, not the modality.
    if (typeof el.showModal === "function") el.showModal();
    const onCancel = (event: Event) => event.preventDefault();
    const onKeyDown = (event: KeyboardEvent) => { event.stopPropagation(); if (event.key === "Escape") event.preventDefault(); };
    // Chrome lets only the first Escape be cancelled without fresh user activation, so a repeated Escape
    // closes the dialog natively: show it again while the status is still mounted.
    const onClose = () => { if (el.isConnected && !el.open && typeof el.showModal === "function") el.showModal(); };
    el.addEventListener("cancel", onCancel);
    el.addEventListener("close", onClose);
    el.addEventListener("keydown", onKeyDown);
    return () => {
      el.removeEventListener("cancel", onCancel);
      el.removeEventListener("close", onClose);
      el.removeEventListener("keydown", onKeyDown);
      if (typeof el.close === "function") el.close();
      // Back to the element that had focus (the app is no longer inert once this effect has run its cleanup).
      const back = lastFocus.current;
      if (back instanceof HTMLElement) queueMicrotask(() => back.focus());
    };
  }, []);
  return createPortal(
    <>
      <style>{".rcb::backdrop{background:var(--color-overlay)}"}</style>
      <dialog ref={ref} data-testid="relay-reconnect-overlay" data-slot="dialog-content"
        className="pointer-events-auto inset-0 m-0 h-full w-full max-h-none max-w-none overflow-y-auto bg-transparent p-0 flex items-center justify-center rcb">
        {children}
      </dialog>
    </>,
    document.body,
  );
}
