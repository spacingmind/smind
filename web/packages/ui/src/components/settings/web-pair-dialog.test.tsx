import { act, useState } from "react";
import { fireEvent, render, screen } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";

import { WebPairDialog } from "./web-pair-dialog";
import { DaemonQueryProvider } from "@/lib/query/daemon-query-provider";
import { createQueryClient } from "@/lib/query/query-client";
import type { WsClient } from "@/lib/ws-client";

const SECRET = "UNIQUE-ADMISSION-SECRET-DO-NOT-PERSIST";
const URL = `https://app.spacingmind.com/#offer=${SECRET}`;
const WARNING = "Treat this link like a password. Rotate the host secret to revoke it. Traffic is E2EE.";

function offer(url = URL, expiresAt = new Date(Date.now() + 600_000).toISOString()) {
  return { url, expires_at: expiresAt, remaining: 1, warning: WARNING };
}

function setup(call = vi.fn().mockResolvedValue(offer()), desktop = false) {
  const queryClient = createQueryClient();
  function Harness() {
    const [open, setOpen] = useState(true);
    return <>
      <button onClick={() => setOpen(true)}>Reopen pairing</button>
      {open && <WebPairDialog desktop={desktop} onClose={() => setOpen(false)} />}
    </>;
  }
  const view = render(
    <DaemonQueryProvider client={{ call } as unknown as WsClient} events={null} queryClient={queryClient}>
      <Harness />
    </DaemonQueryProvider>,
  );
  return { ...view, call, queryClient };
}

async function click(name: string) {
  await act(async () => {
    // The standard dialog includes both a footer Close and an icon Close.
    const button = name === "Close" ? screen.getAllByRole("button", { name })[0]! : screen.getByRole("button", { name });
    fireEvent.click(button);
  });
}

afterEach(() => {
  vi.useRealTimers();
  vi.restoreAllMocks();
  vi.unstubAllGlobals();
});

describe("Settings browser pairing", () => {
  it("pair_web_shows_link_qr_trust_and_expiry", async () => {
    const writeText = vi.fn().mockResolvedValue(undefined);
    vi.stubGlobal("navigator", Object.assign(Object.create(navigator), { clipboard: { writeText } }));
    const { call, queryClient } = setup();
    expect(call).not.toHaveBeenCalled();
    expect(screen.getByLabelText("Self-hosted web address (optional)")).toHaveValue("");
    await click("Create pairing link");
    expect(call).toHaveBeenCalledExactlyOnceWith("relay.offer.create", { web: true });
    expect(screen.getByLabelText("Pairing link")).toHaveValue(URL);
    expect(screen.getByLabelText("Pairing link")).toHaveAttribute("readonly");
    const qr = screen.getByRole("img", { name: "Browser pairing QR code" });
    expect(qr.tagName.toLowerCase()).toBe("svg");
    expect(qr.querySelector("rect")).toHaveAttribute("fill", "var(--qr-paper)");
    expect(qr.querySelector("path")).toHaveAttribute("fill", "var(--qr-ink)");
    expect(qr.querySelector("path")!.getAttribute("d")!.length).toBeGreaterThan(100);
    expect(screen.getByText(WARNING)).toBeInTheDocument();
    expect(screen.getByText("This page’s code is served by app.spacingmind.com; pair only if you trust it; you can host the same bundle yourself.")).toBeInTheDocument();
    expect(screen.getByText(/Automatic approval is open until/)).toHaveTextContent("ten minutes or one new device");
    expect(screen.getByText(/Automatic approval is open until/)).toHaveTextContent("The shared link still works afterward, but needs manual approval.");
    expect(writeText).not.toHaveBeenCalled();
    await click("Copy link");
    expect(writeText).toHaveBeenCalledExactlyOnceWith(URL);
    expect(screen.getByRole("button", { name: "Copied" })).toBeInTheDocument();
    expect(queryClient.getQueryCache().getAll()).toHaveLength(0);
    expect(queryClient.getMutationCache().getAll()).toHaveLength(0);
  });

  it("pair_web_uses_configured_origin", async () => {
    const url = `https://trusted.example/browser/#offer=${SECRET}`;
    const { call } = setup(vi.fn().mockResolvedValue(offer(url)));
    fireEvent.change(screen.getByLabelText("Self-hosted web address (optional)"), { target: { value: "  https://trusted.example/browser/  " } });
    await click("Create pairing link");
    expect(call).toHaveBeenCalledExactlyOnceWith("relay.offer.create", { web: true, webUrl: "https://trusted.example/browser/" });
    expect(screen.getByLabelText("Pairing link")).toHaveValue(url);
    expect(screen.getByText(/This page’s code is served by trusted.example;/)).toBeInTheDocument();
  });

  it("pair_web_discards_offer_on_close_and_late_response", async () => {
    let resolveLate!: (value: ReturnType<typeof offer>) => void;
    const late = new Promise<ReturnType<typeof offer>>((resolve) => { resolveLate = resolve; });
    const call = vi.fn().mockResolvedValueOnce(offer()).mockReturnValueOnce(late).mockResolvedValueOnce(offer("https://trusted.example/#offer=NEW-SECRET"));
    setup(call);
    await click("Create pairing link");
    await click("Close");
    expect(document.body.textContent).not.toContain(SECRET);
    expect(screen.queryByLabelText("Pairing link")).toBeNull();
    await click("Reopen pairing");
    expect(screen.queryByLabelText("Pairing link")).toBeNull();
    await click("Create pairing link");
    await click("Close");
    await click("Reopen pairing");
    await click("Create pairing link");
    await act(async () => { resolveLate(offer()); });
    expect(screen.getByLabelText("Pairing link")).toHaveValue("https://trusted.example/#offer=NEW-SECRET");
    expect(document.body.textContent).not.toContain(SECRET);
  });

  it("pair_web_hides_expired_offer", async () => {
    vi.useFakeTimers();
    vi.setSystemTime(new Date("2026-11-30T10:00:00Z"));
    const { call } = setup();
    await click("Create pairing link");
    expect(screen.getByLabelText("Pairing link")).toHaveValue(URL);
    expect(screen.getByRole("img", { name: "Browser pairing QR code" })).toBeInTheDocument();
    await act(async () => { vi.advanceTimersByTime(600_000); });
    expect(screen.queryByLabelText("Pairing link")).toBeNull();
    expect(screen.queryByRole("img", { name: "Browser pairing QR code" })).toBeNull();
    expect(document.body.textContent).not.toContain(SECRET);
    expect(screen.getByText(/Automatic approval has ended/)).toHaveTextContent("The shared link still works with manual approval.");
    expect(call).toHaveBeenCalledTimes(1);
    expect(screen.getByRole("button", { name: "Create pairing link" })).toBeEnabled();
    call.mockResolvedValueOnce(offer());
    await click("Create pairing link");
    expect(screen.getByLabelText("Pairing link")).toHaveValue(URL);
    expect(call).toHaveBeenCalledTimes(2);
  });

  it("pair_web_refusal_has_no_secret", async () => {
    setup(vi.fn().mockRejectedValue(new Error(`RPC payload ${URL}`)));
    await click("Create pairing link");
    expect(screen.getByRole("alert")).toHaveTextContent("Could not create a browser pairing link. Use a direct connection on the daemon’s machine and check the web address.");
    expect(document.body.innerHTML).not.toContain(SECRET);
    expect(screen.queryByLabelText("Pairing link")).toBeNull();
    expect(screen.queryByRole("img")).toBeNull();
  });

  it("pair_web_discards_response_that_expired_in_flight", async () => {
    vi.useFakeTimers();
    vi.setSystemTime(new Date("2026-11-30T10:00:00Z"));
    const result = offer();
    let resolve!: (value: ReturnType<typeof offer>) => void;
    const call = vi.fn().mockReturnValue(new Promise<ReturnType<typeof offer>>((done) => { resolve = done; }));
    setup(call);
    await click("Create pairing link");
    await act(async () => { vi.advanceTimersByTime(600_001); });
    await act(async () => { resolve(result); });
    expect(screen.queryByLabelText("Pairing link")).toBeNull();
    expect(screen.queryByRole("img", { name: "Browser pairing QR code" })).toBeNull();
    expect(document.body.innerHTML).not.toContain(SECRET);
    expect(screen.getByText(/Automatic approval has ended/)).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Create pairing link" })).toBeEnabled();
    expect(call).toHaveBeenCalledTimes(1);
  });

  it("pair_web_never_logs_or_persists_offer", async () => {
    const logs = ["log", "info", "warn", "error", "debug", "trace", "dir", "table"] as const;
    const consoleSpies = logs.map((method) => vi.spyOn(console, method).mockImplementation(() => {}));
    const storageSpies = ["setItem", "getItem", "removeItem", "clear", "key"].map((method) => vi.spyOn(Storage.prototype, method as "setItem"));
    const historySpies = [vi.spyOn(history, "pushState"), vi.spyOn(history, "replaceState")];
    const writeText = vi.fn();
    vi.stubGlobal("navigator", Object.assign(Object.create(navigator), { clipboard: { writeText } }));
    const fetchSpy = vi.fn();
    vi.stubGlobal("fetch", fetchSpy);
    const initialLocation = window.location.href;
    const { queryClient, unmount } = setup();
    await click("Create pairing link");
    expect(screen.getByLabelText("Pairing link")).toHaveValue(URL);
    await click("Close");
    await click("Reopen pairing");
    expect(document.body.innerHTML).not.toContain(SECRET);
    await click("Create pairing link");
    await click("Close");
    unmount();
    for (const spy of [...consoleSpies, ...storageSpies, ...historySpies]) expect(spy).not.toHaveBeenCalled();
    expect(fetchSpy).not.toHaveBeenCalled();
    expect(writeText).not.toHaveBeenCalled();
    expect(window.location.href).toBe(initialLocation);
    expect(queryClient.getQueryCache().getAll()).toHaveLength(0);
    expect(queryClient.getMutationCache().getAll()).toHaveLength(0);
  });

  it("pair_web_qr_failure_keeps_copyable_link", async () => {
    const url = `https://trusted.example/#offer=${"x".repeat(4000)}`;
    const writeText = vi.fn().mockResolvedValue(undefined);
    vi.stubGlobal("navigator", Object.assign(Object.create(navigator), { clipboard: { writeText } }));
    setup(vi.fn().mockResolvedValue(offer(url)));
    await click("Create pairing link");
    expect(screen.getByText("Could not generate a QR code. Copy the pairing link instead.")).toBeInTheDocument();
    expect(screen.getByLabelText("Pairing link")).toHaveValue(url);
    await click("Copy link");
    expect(writeText).toHaveBeenCalledExactlyOnceWith(url);
  });
});

it("pair_desktop_requests_native_offer_without_web_address", async () => {
 const { call } = setup(vi.fn().mockResolvedValue(offer("https://spacingmind.sh/pair#offer=desktop")), true);
 expect(screen.getByRole("dialog", {name:"Pair a desktop app"})).toBeInTheDocument();
 expect(screen.queryByLabelText("Self-hosted web address (optional)")).not.toBeInTheDocument();
 await click("Create pairing link");
 expect(call).toHaveBeenCalledExactlyOnceWith("relay.offer.create", {desktop:true});
 expect(screen.getByLabelText("Pairing link")).toHaveValue("https://spacingmind.sh/pair#offer=desktop");
 expect(screen.queryByText(/This page’s code is served/)).not.toBeInTheDocument();
});
