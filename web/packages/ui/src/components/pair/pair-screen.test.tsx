import { act } from "react";
import { fireEvent, render, screen } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";

import { base64UrlEncode } from "@smind/relay-client/src/base64";
import { InvalidOfferError } from "@smind/relay-web";
import {
  GETTING_STARTED_URL,
  HOME_URL,
  INSTALL_COMMAND,
  OFFER_COMMAND,
  PairScreen,
  RELAY_DOCS_URL,
} from "@/components/pair/pair-screen";

const SECRET = base64UrlEncode(new Uint8Array(16).fill(0x5a));

// A real pairing link, built the way `smind relay offer --web` builds one:
// base64url of the offer JSON in the #offer= fragment parameter (see
// decodeOfferPayload for the accepted shape: v=1, id/relay/pk required, pk
// 32 bytes, fp optional).
const LINK = `https://app.spacingmind.com/#offer=${base64UrlEncode(
  new TextEncoder().encode(
    JSON.stringify({
      v: 1,
      id: "d1",
      pk: base64UrlEncode(new Uint8Array(32)),
      relay: "relay.example:7400",
      fp: "AABBCCDDEEFF0011",
      sec: SECRET,
      ws: "w1",
    }),
  ),
)}`;

const LINK_NO_FP = `https://app.spacingmind.com/#offer=${base64UrlEncode(
  new TextEncoder().encode(
    JSON.stringify({
      v: 1,
      id: "d1",
      pk: base64UrlEncode(new Uint8Array(32)),
      relay: "relay.example:7400",
      sec: SECRET,
      ws: "w1",
    }),
  ),
)}`;

async function flush(): Promise<void> {
  await act(async () => {
    await Promise.resolve();
    await Promise.resolve();
  });
}

function paste(value: string): HTMLTextAreaElement {
  const link = screen.getByTestId("pair-link") as HTMLTextAreaElement;
  fireEvent.change(link, { target: { value } });
  return link;
}

afterEach(() => { vi.restoreAllMocks(); vi.unstubAllGlobals(); });

describe("PairScreen", () => {
  it("pair_screen_accepts_link_and_qr", async () => {
    let resolvePair!: () => void;
    const onPair = vi.fn(
      () => new Promise<void>((resolve) => (resolvePair = resolve)),
    );
    let nextFrame!: FrameRequestCallback;
    const stop = vi.fn();
    const detect = vi.fn().mockResolvedValue([{ rawValue: LINK }]);
    vi.stubGlobal("BarcodeDetector", class { detect = detect; });
    vi.stubGlobal("navigator", Object.assign(Object.create(navigator), { mediaDevices: {
      getUserMedia: vi.fn().mockResolvedValue({ getTracks: () => [{ stop }] }),
    } }));
    vi.stubGlobal("requestAnimationFrame", (callback: FrameRequestCallback) => { nextFrame = callback; return 1; });
    vi.stubGlobal("cancelAnimationFrame", vi.fn());
    vi.spyOn(HTMLMediaElement.prototype, "play").mockResolvedValue();
    vi.spyOn(HTMLMediaElement.prototype, "readyState", "get").mockReturnValue(2);
    render(<PairScreen supported defaultLabel="Laptop" onPair={onPair} />);
    fireEvent.click(screen.getByTestId("pair-scan"));
    await flush();
    await act(async () => { nextFrame(0); });
    expect(screen.getByTestId("pair-link")).toHaveValue(LINK);
    expect(stop).toHaveBeenCalledTimes(1);
    expect(onPair).not.toHaveBeenCalled();

    const link = paste(`  ${LINK}  `);
    fireEvent.submit(link.form!);
    await flush();

    expect(onPair).toHaveBeenCalledTimes(1);
    const button = screen.getByTestId("pair-submit");
    expect(button).toBeDisabled();
    expect(button).toHaveTextContent(/Pairing/);

    await act(async () => resolvePair());
    expect(onPair).toHaveBeenCalledExactlyOnceWith(LINK, "Laptop");
    expect((screen.getByTestId("pair-link") as HTMLTextAreaElement).value).toBe("");


  });

  it("pair_screen_shows_fingerprint_relay_and_disclosure", () => {
    const onPair = vi.fn().mockResolvedValue(undefined);
    const { container, rerender } = render(
      <PairScreen supported defaultLabel="Laptop" onPair={onPair} />,
    );

    paste(LINK);
    const summary = screen.getByTestId("pair-summary");
    expect(summary).toHaveTextContent("relay.example:7400");
    expect(summary).toHaveTextContent("AABB CCDD EEFF 0011");
    // The summary shows exactly the relay and the fingerprint: any other field (the secret in any encoding) would change this.
    expect(summary.textContent).toBe("Relayrelay.example:7400Relay fingerprintAABB CCDD EEFF 0011");

    const disclosure = screen.getByTestId("pair-disclosure");
    expect(disclosure).toHaveTextContent("app.spacingmind.com");
    expect(disclosure).not.toHaveTextContent("(build");

    rerender(<PairScreen supported defaultLabel="Laptop" onPair={onPair} buildId="b42" />);
    expect(screen.getByTestId("pair-disclosure")).toHaveTextContent("(build b42)");

    paste(LINK_NO_FP);
    expect(screen.getByTestId("pair-summary")).toHaveTextContent("not pinned");

    // Nothing outside the textarea ever echoes the link or its secret.
    (screen.getByTestId("pair-link") as HTMLTextAreaElement).remove();
    expect(container.textContent).not.toContain(LINK);
    expect(container.textContent).not.toContain(LINK_NO_FP);
    expect(container.textContent).not.toContain(SECRET);
    expect(container.innerHTML).not.toContain(SECRET);
  });

  it("pair_screen_rejects_bad_links_and_unsupported", async () => {
    const onPair = vi.fn().mockResolvedValue(undefined);
    const first = render(<PairScreen supported defaultLabel="Laptop" onPair={onPair} />);
    const link = paste("https://example.com/#nope");
    expect(screen.getByTestId("pair-invalid")).toHaveTextContent("This is not a valid pairing link.");
    expect(screen.getByRole("alert")).toHaveAttribute("data-testid", "pair-invalid");
    expect(screen.getByTestId("pair-submit")).toBeDisabled();
    fireEvent.submit(link.form!);
    expect(onPair).not.toHaveBeenCalled();
    first.unmount();

    const onPairInvalid = vi.fn().mockRejectedValue(new InvalidOfferError());
    const second = render(<PairScreen supported defaultLabel="Laptop" onPair={onPairInvalid} />);
    fireEvent.submit(paste(LINK).form!);
    await flush();
    expect(screen.getByTestId("pair-invalid")).toHaveTextContent("This is not a valid pairing link.");
    expect((screen.getByTestId("pair-link") as HTMLTextAreaElement).value).toBe(LINK);
    expect(onPairInvalid).toHaveBeenCalledTimes(1);
    second.unmount();

    const onPairFail = vi.fn().mockRejectedValue(new Error("relay unreachable"));
    const third = render(<PairScreen supported defaultLabel="Laptop" onPair={onPairFail} />);
    fireEvent.change(screen.getByTestId("pair-label"), { target: { value: "Kitchen iPad" } });
    fireEvent.submit(paste(LINK).form!);
    await flush();
    expect(screen.getByTestId("pair-error")).toHaveTextContent("Could not pair. Check the link and try again.");
    expect((screen.getByTestId("pair-link") as HTMLTextAreaElement).value).toBe(LINK);
    expect((screen.getByTestId("pair-label") as HTMLInputElement).value).toBe("Kitchen iPad");
    expect(screen.getByTestId("pair-submit")).toBeEnabled();
    third.unmount();

    const fourth = render(<PairScreen supported={false} defaultLabel="Laptop" onPair={vi.fn()} />);
    expect(screen.getByTestId("pair-unsupported")).toHaveTextContent(/cannot pair/i);
    expect(screen.queryByTestId("pair-link")).toBeNull();
    expect(screen.queryByTestId("pair-label")).toBeNull();
    expect(screen.queryByTestId("pair-submit")).toBeNull();
    fourth.unmount();

    render(<PairScreen supported needsRepair defaultLabel="Laptop" onPair={vi.fn()} />);
    expect(screen.getByText(/pairing key is gone/i)).toHaveTextContent(/Pair again to reconnect/);
    expect(screen.getByTestId("pair-link")).toBeInTheDocument();
  });
});

it("pair_screen_disclosure_names_the_host_it_is_served_from", () => {
  const { rerender } = render(<PairScreen supported defaultLabel="d" onPair={async () => {}} />);
  expect(screen.getByTestId("pair-disclosure")).toHaveTextContent("served from app.spacingmind.com");
  rerender(<PairScreen supported defaultLabel="d" host="pair.example.org" buildId="abc123" onPair={async () => {}} />);
  expect(screen.getByTestId("pair-disclosure")).toHaveTextContent("served from pair.example.org (build abc123)");
});

it("pair_screen_has_copy_button_for_command", async () => {
  const writeText = vi.fn().mockResolvedValue(undefined);
  vi.stubGlobal("navigator", Object.assign(Object.create(navigator), { clipboard: { writeText } }));
  const onPair = vi.fn().mockResolvedValue(undefined);
  render(<PairScreen supported defaultLabel="Laptop" onPair={onPair} />);

  const offerCopy = screen.getByTestId("pair-offer-copy");
  expect(offerCopy).toHaveTextContent("Copy");
  fireEvent.click(offerCopy);
  await flush();
  expect(writeText).toHaveBeenCalledWith(OFFER_COMMAND);
  expect(offerCopy).toHaveTextContent("Copied");
  expect(onPair).not.toHaveBeenCalled();

  const installCopy = screen.getByTestId("pair-install-copy");
  expect(installCopy).toHaveTextContent("Copy");
  fireEvent.click(installCopy);
  await flush();
  expect(writeText).toHaveBeenCalledWith(INSTALL_COMMAND);
  expect(installCopy).toHaveTextContent("Copied");
});

it("pair_screen_links_to_install_docs_home", () => {
  render(<PairScreen supported defaultLabel="Laptop" onPair={async () => {}} />);

  expect(screen.getByTestId("pair-install")).toHaveTextContent(INSTALL_COMMAND);

  const gettingStarted = screen.getByTestId("pair-link-getting-started");
  expect(gettingStarted).toHaveAttribute("href", GETTING_STARTED_URL);
  expect(gettingStarted).toHaveAttribute("target", "_blank");
  expect(gettingStarted).toHaveAttribute("rel", "noreferrer noopener");

  const relayDocs = screen.getByTestId("pair-link-relay-docs");
  expect(relayDocs).toHaveAttribute("href", RELAY_DOCS_URL);

  const home = screen.getByTestId("pair-link-home");
  expect(home).toHaveAttribute("href", HOME_URL);
});

it("pair_screen_explains_self_hosted_relay_requirement", () => {
  render(<PairScreen supported defaultLabel="Laptop" onPair={async () => {}} />);

  expect(screen.getByTestId("pair-intro")).toHaveTextContent(/remote for an sMind daemon you already run/i);

  const relayNote = screen.getByTestId("pair-relay-note");
  expect(relayNote).toHaveTextContent(/self-hosted relay/i);
  expect(relayNote).toHaveTextContent(/public relay refuses/i);
  expect(relayNote).toHaveTextContent(OFFER_COMMAND);

  expect(screen.getByTestId("pair-relay-docs-inline")).toHaveAttribute("href", RELAY_DOCS_URL);
});
