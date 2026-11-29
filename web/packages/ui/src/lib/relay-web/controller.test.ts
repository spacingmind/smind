import { IDBFactory } from "fake-indexeddb";
import { RelayController } from "@smind/relay-web";
import { afterEach, expect, it, vi } from "vitest";

import { defaultDeviceLabel, getRelayController, isRelaySupported, setRelayControllerForTests } from "./controller";

afterEach(() => {
  setRelayControllerForTests(null);
  vi.unstubAllGlobals();
});

it.each([
  ["Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 Chrome/130.0.0.0 Safari/537.36", "Web · Chrome on macOS"],
  ["Mozilla/5.0 (Windows NT 10.0; Win64; x64) Chrome/130.0.0.0 Safari/537.36 Edg/130.0.0.0", "Web · Edge on Windows"],
  ["Mozilla/5.0 (X11; Linux x86_64; rv:130.0) Gecko/20100101 Firefox/130.0", "Web · Firefox on Linux"],
  ["Mozilla/5.0 (iPhone; CPU iPhone OS 18_0 like Mac OS X) AppleWebKit/605.1.15 Version/18.0 Mobile/15E148 Safari/604.1", "Web · Safari on iOS"],
  ["unknown", "Web · Browser"],
  ["Mozilla/5.0 (Linux; Android 15) Chrome/130.0.0.0 Safari/537.36", "Web · Chrome on Android"],
])("default_device_label_names_browser_and_os (%s)", (userAgent, expected) => {
  expect(defaultDeviceLabel({ userAgent })).toBe(expected);
});

it("get_relay_controller_is_a_singleton", async () => {
  const fake = { state: { kind: "unpaired" } } as RelayController;
  setRelayControllerForTests(fake);
  expect(await getRelayController()).toBe(fake);
  expect(await getRelayController()).toBe(fake);

  setRelayControllerForTests(null);
  vi.stubGlobal("indexedDB", new IDBFactory());
  const first = getRelayController();
  const second = getRelayController();
  expect(second).toBe(first);
  const real = await first;
  expect(real).toBeInstanceOf(RelayController);
  expect(await second).toBe(real);
  expect(real.state).toEqual({ kind: "unpaired" });
  await real.close();
});

it("is_relay_supported_requires_indexeddb_and_subtle_crypto", () => {
  vi.stubGlobal("indexedDB", new IDBFactory());
  vi.stubGlobal("crypto", { subtle: {} });
  expect(isRelaySupported()).toBe(true);
  vi.stubGlobal("indexedDB", undefined);
  expect(isRelaySupported()).toBe(false);
  vi.stubGlobal("indexedDB", new IDBFactory());
  vi.stubGlobal("crypto", undefined);
  expect(isRelaySupported()).toBe(false);
  vi.stubGlobal("crypto", {});
  expect(isRelaySupported()).toBe(false);
});

it("get_relay_controller_installs_the_browser_random_source", async () => {
  const { installRandomSource, randomBytes } = await import("@smind/relay-client/src/random");
  installRandomSource(null);
  setRelayControllerForTests(null);
  vi.stubGlobal("indexedDB", new IDBFactory());
  const real = await getRelayController();
  expect(randomBytes(32)).toHaveLength(32);
  await real.close();
});
