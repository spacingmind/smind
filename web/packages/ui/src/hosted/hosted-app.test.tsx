import { readFileSync } from "node:fs";
import { StrictMode } from "react";
import { act, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { base64UrlEncode } from "@smind/relay-client/src/base64";
import type { ControllerState, RelayController } from "@smind/relay-web";
import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { parseThemeMaps, tokenContrast } from "@/lib/contrast";

import { FakeSocket } from "@/test/fake-socket";

// Runs in the stub's passive effect: a child's passive effects run before its parent's, so this fires in the window
// between commit and HostedApp's passive subscriptions (the window the layout-effect registration must cover).
let onAppMounted: (() => void) | null = null;
vi.mock("@/App", async () => {
  const { useEffect } = await import("react");
  return {
    App: ({ connect }: { connect: unknown }) => {
      useEffect(() => { onAppMounted?.(); }, []);
      return <div data-testid="app-stub" data-connect={typeof connect} />;
    },
  };
});

class FakeController {
  state: ControllerState = { kind: "unpaired" };
  listeners = new Set<(state: ControllerState) => void>();
  resume = vi.fn(async () => {});
  pair = vi.fn(async (_link: string, _label: string) => {});
  unpair = vi.fn(async () => { this.emit({ kind: "unpaired" }); });
  submitPassword = vi.fn((_password: string) => {});
  socket = vi.fn(async () => new FakeSocket());

  onState(callback: (state: ControllerState) => void) {
    this.listeners.add(callback);
    return () => this.listeners.delete(callback);
  }

  emit(state: ControllerState) {
    this.state = state;
    for (const listener of this.listeners) listener(state);
  }
}

const LINK = `http://localhost:3000/#offer=${base64UrlEncode(new TextEncoder().encode(JSON.stringify({
  v: 1, id: "daemon-1", pk: base64UrlEncode(new Uint8Array(32)), relay: "relay.example:7400",
  sec: base64UrlEncode(new Uint8Array(16).fill(0x5a)), ws: "workspace-1",
})))}`;

let controller: FakeController;
let relay: typeof import("@/lib/relay-web/controller");
let HostedApp: typeof import("./hosted-app").HostedApp;

beforeEach(async () => {
  vi.resetModules();
  window.history.replaceState(null, "", "/");
  controller = new FakeController();
  relay = await import("@/lib/relay-web/controller");
  relay.setRelayControllerForTests(controller as unknown as RelayController);
  vi.spyOn(relay, "isRelaySupported").mockReturnValue(true);
  vi.spyOn(relay, "relayCapable").mockResolvedValue(true);
  ({ HostedApp } = await import("./hosted-app"));
});

afterEach(() => {
  onAppMounted = null;
  relay.setRelayControllerForTests(null);
  vi.restoreAllMocks();
  vi.unstubAllGlobals();
  window.history.replaceState(null, "", "/");
});

it("hosted_app_passes_the_build_id_to_the_pair_screen", async () => {
  const hash = "0123456789abcdef".repeat(4);
  // bundle-sha256.txt is what the hosted deploy publishes: its first 12 hex characters become the build id
  vi.stubGlobal("fetch", vi.fn(async () => new Response(`${hash}\n`)));
  const first = render(<HostedApp />);
  await waitFor(() => expect(screen.getByTestId("pair-disclosure")).toHaveTextContent(`(build ${hash.slice(0, 12)})`));
  first.unmount();
  // a fetch that fails means no build id: the disclosure just leaves the parenthetical out
  vi.stubGlobal("fetch", vi.fn(async () => { throw new TypeError("network"); }));
  render(<HostedApp />);
  await screen.findByTestId("pair-disclosure");
  await act(async () => {});
  expect(screen.getByTestId("pair-disclosure")).not.toHaveTextContent("(build");
});

it("hosted_app_shows_pair_screen_when_unpaired", async () => {
  controller.resume.mockRejectedValueOnce(new Error("not paired"));
  render(<HostedApp />);
  expect(await screen.findByTestId("pair-screen")).toBeInTheDocument();
  expect(screen.getByTestId("pair-label")).toHaveValue(relay.defaultDeviceLabel());
  expect(controller.resume).toHaveBeenCalledOnce();
  expect(screen.queryByTestId("app-stub")).not.toBeInTheDocument();
  fireEvent.change(screen.getByTestId("pair-link"), { target: { value: LINK } });
  fireEvent.change(screen.getByTestId("pair-label"), { target: { value: "My browser" } });
  await act(async () => { fireEvent.click(screen.getByRole("button", { name: "Pair" })); });
  expect(controller.pair).toHaveBeenCalledExactlyOnceWith(LINK, "My browser");
});

it("hosted_app_prefills_the_offer_from_the_address", async () => {
  window.history.replaceState(null, "", LINK);
  const replace = vi.spyOn(window.history, "replaceState");
  const first = render(<StrictMode><HostedApp /></StrictMode>);
  expect(await screen.findByTestId("pair-link")).toHaveValue(LINK);
  expect(window.location.hash).toBe("");
  expect(replace).toHaveBeenCalledOnce();
  first.unmount();
  render(<HostedApp />);
  expect(await screen.findByTestId("pair-link")).toHaveValue(LINK);
  expect(replace).toHaveBeenCalledOnce();
});

it.each<[ControllerState, string]>([
  [{ kind: "revoked" }, "This browser was removed"],
  [{ kind: "failed", message: "Relay unavailable" }, "Can't connect"],
  [{ kind: "pending", deviceId: "browser-1", label: "My browser" }, "Waiting for approval"],
  [{ kind: "password", reason: "required" }, "Sign in to sMind"],
])("hosted_app_shows_status_card_for_blocked_states: $kind", async (state, text) => {
  controller.state = state;
  render(<HostedApp />);
  expect(await screen.findByTestId("relay-status")).toHaveTextContent(text);
  expect(screen.queryByTestId("app-stub")).not.toBeInTheDocument();
  if (state.kind === "revoked") {
    await act(async () => { fireEvent.click(screen.getByText("Pair again")); });
    expect(controller.unpair).toHaveBeenCalledOnce();
    expect(screen.getByTestId("pair-screen")).toBeInTheDocument();
  } else if (state.kind === "failed") {
    controller.resume.mockRejectedValueOnce(new Error("still unavailable"));
    await act(async () => { fireEvent.click(screen.getByText("Try again")); });
    expect(controller.resume).toHaveBeenCalledTimes(2);
    await act(async () => { fireEvent.click(screen.getByText("Remove pairing")); });
    expect(controller.unpair).toHaveBeenCalledOnce();
  } else if (state.kind === "password") {
    const input = screen.getByLabelText("Password");
    fireEvent.change(input, { target: { value: "secret" } });
    fireEvent.click(screen.getByText("Sign in"));
    expect(controller.submitPassword).toHaveBeenCalledExactlyOnceWith("secret");
  }
});

it("hosted_app_keeps_app_and_shows_reconnect_card", async () => {
  controller.state = { kind: "connecting" };
  const view = render(<HostedApp />);
  expect(await screen.findByTestId("relay-status")).toHaveTextContent("Connecting to your sMind");
  await waitFor(() => expect(controller.listeners.size).toBeGreaterThanOrEqual(2));
  act(() => controller.emit({ kind: "reconnecting", attempt: 1 }));
  expect(screen.getByTestId("relay-status")).toHaveTextContent("Reconnecting");
  act(() => controller.emit({ kind: "connected" }));
  const app = screen.getByTestId("app-stub");
  expect(app).toHaveAttribute("data-connect", "function");
  for (const state of [{ kind: "reconnecting", attempt: 2 }, { kind: "connecting" }, { kind: "connected" }] as const) {
    act(() => controller.emit(state));
    expect(screen.getByTestId("app-stub")).toBe(app);
    // Any state after a first connection but "connected" keeps the modal status (the app is never clickable while down).
    if (state.kind !== "connected") {
      expect(screen.getByTestId("relay-reconnect-overlay").tagName).toBe("DIALOG");
      if (state.kind === "reconnecting") expect(screen.getByTestId("relay-status")).toHaveTextContent("Reconnecting");
    } else expect(screen.queryByTestId("relay-reconnect-overlay")).not.toBeInTheDocument();
  }
  act(() => controller.emit({ kind: "revoked" }));
  expect(screen.getByTestId("relay-status")).toHaveTextContent("This browser was removed");
  expect(app).not.toBeInTheDocument();
  view.unmount();
  expect(controller.listeners.size).toBe(0);
});

it("reconnect_status_contrast", async () => {
  const { light, dark } = parseThemeMaps(readFileSync("src/index.css", "utf8"));
  controller.state = { kind: "connecting" };
  render(<HostedApp />);
  await screen.findByTestId("relay-status");
  act(() => controller.emit({ kind: "connected" }));
  await screen.findByTestId("app-stub");
  act(() => controller.emit({ kind: "reconnecting", attempt: 1 }));

  const card = screen.getByTestId("relay-status");
  const textEl = screen.getByRole("status");
  const surfaceUtil = card.className.match(/(?:^|\s)bg-([^\s]+)/)?.[1];
  expect(surfaceUtil).toBeTruthy();
  const surfaceToken = `--${surfaceUtil}`;
  const textCandidates = textEl.className
    .split(/\s+/)
    .map((c) => c.match(/^text-(.+)$/)?.[1])
    .filter((t): t is string => Boolean(t));
  const textUtil = textCandidates.find((t) => light.has(`--${t}`) || dark.has(`--${t}`));
  expect(textUtil).toBeTruthy();
  const textToken = `--${textUtil}`;

  for (const [themeName, vars] of [["light", light], ["dark", dark]] as const) {
    const ratio = tokenContrast(vars, textToken, surfaceToken);
    // eslint-disable-next-line no-console
    console.log("reconnect_status_contrast", themeName, textToken, "on", surfaceToken, "=", ratio);
    expect(ratio, `${themeName}: ${textToken} on ${surfaceToken}`).toBeGreaterThanOrEqual(4.5);
  }
});

it("hosted_app_shows_pair_screen_when_the_key_needs_repair", async () => {
  controller.state = { kind: "needs-repair" };
  render(<HostedApp />);
  expect(await screen.findByTestId("pair-screen")).toHaveTextContent("pairing key is gone");
});

it("hosted_app_unsupported_browser_shows_the_unsupported_notice", () => {
  vi.mocked(relay.isRelaySupported).mockReturnValue(false);
  render(<HostedApp />);
  expect(screen.getByTestId("pair-unsupported")).toBeInTheDocument();
  expect(controller.resume).not.toHaveBeenCalled();
  expect(screen.queryByTestId("app-stub")).not.toBeInTheDocument();
});

it("hosted_app_a_browser_without_ed25519_shows_the_unsupported_notice", async () => {
  vi.mocked(relay.relayCapable).mockResolvedValue(false);
  render(<HostedApp />);
  expect(await screen.findByTestId("pair-unsupported")).toBeInTheDocument();
  expect(screen.queryByTestId("app-stub")).not.toBeInTheDocument();
});

it("hosted_app_scrubs_an_offer_pasted_into_an_open_tab_and_forgets_it_after_pairing", async () => {
  controller.resume.mockRejectedValueOnce(new Error("not paired"));
  render(<HostedApp />);
  expect(await screen.findByTestId("pair-link")).toHaveValue("");
  // the fragment changes in the open tab (no reload)
  window.history.replaceState(null, "", LINK);
  await act(async () => { window.dispatchEvent(new HashChangeEvent("hashchange")); });
  expect(window.location.hash).toBe("");
  expect(screen.getByTestId("pair-link")).toHaveValue(LINK);
  // after a successful pair the spent offer is dropped: the next pair screen starts empty
  await act(async () => { fireEvent.click(screen.getByRole("button", { name: "Pair" })); });
  expect(controller.pair).toHaveBeenCalledOnce();
  act(() => controller.emit({ kind: "revoked" }));
  await act(async () => { fireEvent.click(screen.getByText("Pair again")); });
  expect(await screen.findByTestId("pair-link")).toHaveValue("");
});

it("hosted_app_does_not_mount_the_app_for_a_new_pairing_after_a_revoked_one", async () => {
  controller.state = { kind: "connected" };
  render(<HostedApp />);
  expect(await screen.findByTestId("app-stub")).toBeInTheDocument();
  await waitFor(() => expect(controller.listeners.size).toBeGreaterThanOrEqual(2));
  act(() => controller.emit({ kind: "revoked" }));
  act(() => controller.emit({ kind: "unpaired" }));
  act(() => controller.emit({ kind: "connecting" }));
  // The three emissions land in separate acts, so the unmount is state-driven,
  // not synchronous: wait for it (CI under load rendered the stub a beat longer
  // and the instant query saw it still mounted). Never a sleep - waitFor.
  await waitFor(() => expect(screen.queryByTestId("app-stub")).not.toBeInTheDocument());
  await waitFor(() => expect(screen.getByTestId("relay-status")).toHaveTextContent("Connecting to your sMind"));
});

it("hosted_app_a_failed_controller_creation_shows_the_unsupported_notice", async () => {
  relay.setRelayControllerForTests(null);
  vi.spyOn(relay, "getRelayController").mockRejectedValue(new Error("storage blocked"));
  render(<HostedApp />);
  expect(await screen.findByTestId("pair-unsupported")).toBeInTheDocument();
});

it("hosted_app_a_batched_revoke_then_repair_never_mounts_the_old_app", async () => {
  controller.state = { kind: "connected" };
  render(<HostedApp />);
  expect(await screen.findByTestId("app-stub")).toBeInTheDocument();
  await waitFor(() => expect(controller.listeners.size).toBeGreaterThanOrEqual(2));
  // all three emissions inside one act: React renders once, with the final state only
  act(() => {
    controller.emit({ kind: "revoked" });
    controller.emit({ kind: "unpaired" });
    controller.emit({ kind: "connecting" });
  });
  expect(screen.queryByTestId("app-stub")).not.toBeInTheDocument();
  expect(screen.getByTestId("relay-status")).toHaveTextContent("Connecting to your sMind");
});

it("hosted_app_a_revoke_emitted_right_after_mount_never_keeps_the_old_app", async () => {
  controller.state = { kind: "connected" };
  // emitted in the commit-to-passive-effects window: only a listener registered in a layout effect sees it
  onAppMounted = () => {
    onAppMounted = null;
    controller.emit({ kind: "revoked" });
    controller.emit({ kind: "unpaired" });
    controller.emit({ kind: "connecting" });
  };
  render(<HostedApp />);
  expect(await screen.findByTestId("relay-status")).toHaveTextContent("Connecting to your sMind");
  expect(screen.queryByTestId("app-stub")).not.toBeInTheDocument();
});
