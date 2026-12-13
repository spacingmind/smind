import { readFileSync } from "node:fs";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";

import { act } from "react";
import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";

import type { AppUpdateCheck } from "@/lib/platform";

// #1054: the web half of the manual "real window" update checks, run through
// the real `@/lib/platform` desktop bridge and `@tauri-apps/api`, with only the
// shell's IPC globals faked. The invoke log holds the Rust command names the
// window would send; events arrive by the names Rust emits. The Rust side (one GET /latest.json per
// check, nothing downloaded before install, dead endpoint errors, tampered or
// other-key artifacts refused) is desktop/src-tauri/tests/updater_e2e.rs.

const HERE = dirname(fileURLToPath(import.meta.url));
const TAURI_SRC = join(HERE, "../../../../../desktop/src-tauri/src");
const rust = (file: string) => readFileSync(join(TAURI_SRC, file), "utf-8");

const AVAILABLE: AppUpdateCheck = {
  kind: "available",
  version: "0.11.0",
  currentVersion: "0.10.0",
  notes: "- Fixed a bug",
  date: "2026-10-01T00:00:00Z",
};
const UP_TO_DATE: AppUpdateCheck = { kind: "upToDate", currentVersion: "0.10.0" };
// Tauri rejects an invoke with the bare string the Rust command returned as its Err.
const ENDPOINT_DOWN = "error sending request for url (https://127.0.0.1:9/latest.json)";

interface Bridge {
  /** Every IPC command the webview sent, in order. */
  calls: string[];
  /** Fires a Rust-side event (as `app.emit`/`emit_to` would) to every listener of that name. */
  emit: (event: string, payload?: unknown) => void;
}

/**
 * Installs a stand-in for the IPC globals the Tauri shell injects, so the real
 * `@tauri-apps/api` modules run unchanged: `invoke` is answered here, and
 * `listen` registers its callback here (`plugin:event|listen`).
 */
function mockTauri(opts: { check: () => Promise<AppUpdateCheck>; install?: () => Promise<void> }): Bridge {
  vi.stubEnv("VITE_SMIND_DESKTOP", "1");
  const calls: string[] = [];
  const callbacks = new Map<number, (e: unknown) => void>();
  const listeners = new Map<string, number[]>();
  let nextId = 1;
  const w = window as unknown as Record<string, unknown>;
  w.__TAURI_INTERNALS__ = {
    metadata: { currentWindow: { label: "main" }, currentWebview: { windowLabel: "main", label: "main" } },
    transformCallback: (cb: (e: unknown) => void) => {
      const id = nextId++;
      callbacks.set(id, cb);
      return id;
    },
    invoke: (cmd: string, args: { event?: string; handler?: number } = {}) => {
      if (cmd === "plugin:event|listen") {
        listeners.set(args.event!, [...(listeners.get(args.event!) ?? []), args.handler!]);
        return Promise.resolve(args.handler);
      }
      if (cmd === "plugin:event|unlisten") return Promise.resolve(null);
      calls.push(cmd);
      if (cmd === "app_update_check") return opts.check();
      if (cmd === "app_update_install") return (opts.install ?? (() => new Promise<void>(() => {})))();
      return Promise.reject(`unexpected invoke ${cmd}`);
    },
  };
  w.__TAURI_EVENT_PLUGIN_INTERNALS__ = {
    unregisterListener: (event: string, id: number) =>
      listeners.set(event, (listeners.get(event) ?? []).filter((h) => h !== id)),
  };
  return {
    calls,
    emit: (event, payload = null) =>
      act(() => (listeners.get(event) ?? []).forEach((id) => callbacks.get(id)?.({ event, id, payload }))),
  };
}

async function flush(): Promise<void> {
  await act(async () => {
    for (let i = 0; i < 8; i++) await Promise.resolve();
  });
}

/** Mounts the dialog and the toaster as the app shell does, then waits for the launch check to reach the bridge and settle. */
async function launch(bridge: Bridge): Promise<void> {
  const { DesktopUpdateDialog } = await import("@/components/desktop-update-dialog");
  const { Toaster } = await import("@/components/ui/toast");
  render(
    <>
      <Toaster />
      <DesktopUpdateDialog />
    </>,
  );
  // `@tauri-apps/api/core` loads lazily, so the launch check can land a few ticks after mount.
  await waitFor(() => expect(bridge.calls).toContain("app_update_check"));
  await flush();
}

const dialog = () => screen.queryByTestId("desktop-update-dialog");

afterEach(async () => {
  const { clearToasts } = await import("@/components/ui/toast");
  clearToasts();
  cleanup();
  vi.unstubAllEnvs();
  vi.resetModules();
  vi.restoreAllMocks();
  const w = window as unknown as Record<string, unknown>;
  delete w.__TAURI_INTERNALS__;
  delete w.__TAURI_EVENT_PLUGIN_INTERNALS__;
});

describe("the Rust side speaks the names this bridge uses", () => {
  it("menu, updater and command registration match the webview's names", () => {
    // Check for Updates… (app menu on macOS, Help menu / header menu on Windows) emits this to main.
    expect(rust("menu.rs")).toContain('emit_to(MAIN_WINDOW, "app-update-check-requested", ())');
    expect(rust("updater.rs")).toContain('app.emit("app-update-progress", payload)');
    const lib = rust("lib.rs");
    expect(lib).toContain("updater::app_update_check,");
    expect(lib).toContain("updater::app_update_install,");
  });
});

describe("desktop update through the Tauri bridge (#1054)", () => {
  it("local-update-end-to-end: the launch prompt sends only the check until Update, then installs once", async () => {
    const bridge = mockTauri({ check: () => Promise.resolve(AVAILABLE) });
    await launch(bridge);

    expect(dialog()).toBeInTheDocument();
    expect(screen.getByText(/sMind v0\.11\.0 is available \(you have v0\.10\.0\)/)).toBeInTheDocument();
    expect(bridge.calls).toEqual(["app_update_check"]);

    fireEvent.click(screen.getByTestId("desktop-update-dialog-confirm"));
    await waitFor(() => expect(bridge.calls).toEqual(["app_update_check", "app_update_install"]));

    bridge.emit("app-update-progress", { stage: "downloading", downloaded: 512, total: 1024 });
    await flush();
    expect(screen.getByTestId("desktop-update-dialog-percent")).toHaveTextContent("50%");
    bridge.emit("app-update-progress", { stage: "installing" });
    await flush();
    expect(screen.getByText("Installing…")).toBeInTheDocument();
    expect(bridge.calls.filter((c) => c === "app_update_install")).toHaveLength(1);
  });

  it("local-later-dismiss: Later and Esc close the prompt and never ask Rust to install", async () => {
    const bridge = mockTauri({ check: () => Promise.resolve(AVAILABLE) });
    await launch(bridge);

    fireEvent.click(screen.getByTestId("desktop-update-dialog-later"));
    await flush();
    expect(dialog()).not.toBeInTheDocument();

    // The menu check always prompts again; Esc closes that one.
    bridge.emit("app-update-check-requested");
    await flush();
    expect(dialog()).toBeInTheDocument();
    fireEvent.keyDown(screen.getByTestId("desktop-update-dialog"), { key: "Escape" });
    await flush();
    expect(dialog()).not.toBeInTheDocument();

    expect(bridge.calls).toEqual(["app_update_check", "app_update_check"]);
  });

  it("local-menu-check: Check for Updates… with the same version shows the up-to-date toast", async () => {
    const bridge = mockTauri({ check: () => Promise.resolve(UP_TO_DATE) });
    await launch(bridge);
    // The launch check with nothing newer is silent.
    expect(dialog()).not.toBeInTheDocument();
    expect(screen.queryByTestId("toast-host")).not.toBeInTheDocument();

    bridge.emit("app-update-check-requested");
    await flush();
    expect(await screen.findByText("sMind is up to date (v0.10.0)")).toBeInTheDocument();
    expect(dialog()).not.toBeInTheDocument();
    expect(bridge.calls).toEqual(["app_update_check", "app_update_check"]);
  });

  it("local-endpoint-down-launch-silent: no dialog or toast at launch; the menu check reports the error", async () => {
    const bridge = mockTauri({ check: () => Promise.reject(ENDPOINT_DOWN) });
    await launch(bridge);
    expect(bridge.calls).toEqual(["app_update_check"]);
    expect(dialog()).not.toBeInTheDocument();
    expect(screen.queryByTestId("toast-host")).not.toBeInTheDocument();

    bridge.emit("app-update-check-requested");
    await flush();
    expect(await screen.findByText("Update check failed")).toBeInTheDocument();
    expect(screen.getByText(ENDPOINT_DOWN)).toBeInTheDocument();
    expect(dialog()).not.toBeInTheDocument();
    expect(bridge.calls).toEqual(["app_update_check", "app_update_check"]);
  });

  it("local-bad-signature-rejected: a refused install shows an error toast and keeps Update retryable", async () => {
    // updater_e2e.rs's tampered/other-key cases reject with the verifier's message and leave the bundle in place.
    const bridge = mockTauri({
      check: () => Promise.resolve(AVAILABLE),
      install: () => Promise.reject("signature verification failed"),
    });
    await launch(bridge);
    fireEvent.click(screen.getByTestId("desktop-update-dialog-confirm"));
    await flush();

    expect(await screen.findByText("Update failed")).toBeInTheDocument();
    expect(screen.getByTestId("desktop-update-dialog-error")).toHaveTextContent("signature verification failed");
    expect(screen.getByTestId("desktop-update-dialog-confirm")).not.toBeDisabled();
    expect(bridge.calls).toEqual(["app_update_check", "app_update_install"]);
  });
});
