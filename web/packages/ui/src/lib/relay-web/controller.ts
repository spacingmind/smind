import { installWebRandomSource, openRelayStore, RelayController, webCryptoSupportsEd25519 } from "@smind/relay-web";

let controller: Promise<RelayController> | null = null;

export function getRelayController(): Promise<RelayController> {
  controller ??= (async () => {
    // The shared relay client has no default CSPRNG (fail-closed); the browser entry installs crypto.getRandomValues once.
    installWebRandomSource();
    // no `label` option: the name typed on the pair screen is the one sent (the default only pre-fills that field)
    return new RelayController({ store: await openRelayStore() });
  })();
  controller.catch(() => {
    controller = null; // a failed creation may be retried
  });
  return controller;
}

export function setRelayControllerForTests(c: RelayController | null): void {
  controller = c === null ? null : Promise.resolve(c);
}

export function defaultDeviceLabel(nav: { userAgent: string } = navigator): string {
  const ua = nav.userAgent;
  const browser = /Edg(?:e|A|iOS)?\//.test(ua) ? "Edge"
    : /(?:Firefox|FxiOS)\//.test(ua) ? "Firefox"
    : /(?:Chrome|CriOS)\//.test(ua) ? "Chrome"
    : /Safari\//.test(ua) ? "Safari" : "Browser";
  const os = /iPhone|iPad|iPod/.test(ua) ? "iOS"
    : /Android/.test(ua) ? "Android"
    : /Macintosh|Mac OS X/.test(ua) ? "macOS"
    : /Windows/.test(ua) ? "Windows"
    : /Linux/.test(ua) ? "Linux" : null;
  return `Web · ${browser}${os ? ` on ${os}` : ""}`;
}

export function isRelaySupported(): boolean {
  return typeof indexedDB !== "undefined" && typeof crypto !== "undefined" && !!crypto.subtle;
}

/** isRelaySupported plus the async probe for WebCrypto Ed25519 (Chrome 137+, Firefox 129+, Safari 17+): no weaker fallback exists. */
export async function relayCapable(): Promise<boolean> {
  return isRelaySupported() && (await webCryptoSupportsEd25519());
}
