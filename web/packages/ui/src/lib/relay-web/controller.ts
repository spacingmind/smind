import { openRelayStore, RelayController } from "@smind/relay-web";

let controller: Promise<RelayController> | null = null;

export function getRelayController(): Promise<RelayController> {
  controller ??= (async () => new RelayController({
    store: await openRelayStore(),
    label: defaultDeviceLabel(),
  }))();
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
