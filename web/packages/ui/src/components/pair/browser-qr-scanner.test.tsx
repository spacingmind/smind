import { act, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { BrowserQrScanner } from "./browser-qr-scanner";
import { PairScreen } from "./pair-screen";

let frames: FrameRequestCallback[];
let stop: ReturnType<typeof vi.fn>;
let stream: MediaStream;
let getUserMedia: ReturnType<typeof vi.fn>;
let detect: ReturnType<typeof vi.fn>;

beforeEach(() => {
  frames = [];
  stop = vi.fn();
  stream = { getTracks: () => [{ stop }] } as unknown as MediaStream;
  getUserMedia = vi.fn().mockResolvedValue(stream);
  detect = vi.fn().mockResolvedValue([]);
  vi.stubGlobal("navigator", Object.assign(Object.create(navigator), { mediaDevices: { getUserMedia } }));
  vi.stubGlobal("BarcodeDetector", class { detect = detect; });
  vi.stubGlobal("requestAnimationFrame", (callback: FrameRequestCallback) => { frames.push(callback); return frames.length; });
  vi.stubGlobal("cancelAnimationFrame", vi.fn());
  vi.spyOn(HTMLMediaElement.prototype, "play").mockResolvedValue();
  vi.spyOn(HTMLMediaElement.prototype, "readyState", "get").mockReturnValue(2);
});
afterEach(() => { vi.restoreAllMocks(); vi.unstubAllGlobals(); });
async function flush() { await act(async () => { await Promise.resolve(); }); }

it("pair_scan_requests_camera_only_after_action", async () => {
  render(<PairScreen supported defaultLabel="Browser" onPair={vi.fn()} />);
  await flush();
  expect(getUserMedia).not.toHaveBeenCalled();
  fireEvent.click(screen.getByRole("button", { name: "Scan QR code" }));
  await flush();
  expect(getUserMedia).toHaveBeenCalledExactlyOnceWith({ video: { facingMode: "environment" }, audio: false });
  expect(screen.getByLabelText("Camera preview")).toBeInTheDocument();
});

it("pair_scan_without_detector_offers_paste", async () => {
  vi.stubGlobal("BarcodeDetector", undefined);
  render(<PairScreen supported defaultLabel="Browser" onPair={vi.fn()} />);
  fireEvent.click(screen.getByRole("button", { name: "Scan QR code" }));
  await flush();
  expect(screen.getByText(/Paste the link instead/)).toBeInTheDocument();
  expect(getUserMedia).not.toHaveBeenCalled();
});

async function tick() {
  const callback = frames.shift();
  expect(callback).toBeDefined();
  await act(async () => { callback!(0); await Promise.resolve(); });
}

it("browser_qr_scanner_releases_camera_on_success_and_cancel", async () => {
  const onResult = vi.fn();
  const onCancel = vi.fn();
  detect.mockResolvedValue([{ rawValue: "PRIVATE-OFFER" }]);
  const view = render(<BrowserQrScanner onResult={onResult} onCancel={onCancel} onError={vi.fn()} />);
  await flush();
  const video = screen.getByLabelText("Camera preview");
  await tick();
  expect(detect).toHaveBeenCalledExactlyOnceWith(video);
  expect(onResult).toHaveBeenCalledExactlyOnceWith("PRIVATE-OFFER");
  expect(stop).toHaveBeenCalledTimes(1);
  expect((video as HTMLVideoElement).srcObject).toBeNull();
  view.unmount();
  expect(stop).toHaveBeenCalledTimes(1);

  stop.mockClear();
  render(<BrowserQrScanner onResult={onResult} onCancel={onCancel} onError={vi.fn()} />);
  await flush();
  fireEvent.click(screen.getByRole("button", { name: "Cancel scanning" }));
  expect(stop).toHaveBeenCalledTimes(1);
  expect(onCancel).toHaveBeenCalledTimes(1);
});

it("browser_qr_scanner_releases_late_stream", async () => {
  let resolve!: (stream: MediaStream) => void;
  getUserMedia.mockReturnValue(new Promise<MediaStream>((done) => { resolve = done; }));
  const result = vi.fn();
  const view = render(<BrowserQrScanner onResult={result} onCancel={vi.fn()} onError={vi.fn()} />);
  await flush();
  view.unmount();
  await act(async () => { resolve(stream); });
  expect(stop).toHaveBeenCalledTimes(1);
  expect(HTMLMediaElement.prototype.play).not.toHaveBeenCalled();
  expect(result).not.toHaveBeenCalled();
});

it("browser_qr_scanner_errors_offer_paste_fallback", async () => {
  getUserMedia.mockRejectedValueOnce(new Error("PRIVATE-OFFER"));
  const view = render(<PairScreen supported defaultLabel="Browser" onPair={vi.fn()} />);
  fireEvent.click(screen.getByRole("button", { name: "Scan QR code" }));
  await flush();
  expect(screen.getByText(/Paste the link instead/)).toBeInTheDocument();
  expect(document.body.textContent).not.toContain("PRIVATE-OFFER");
  view.unmount();

  detect.mockRejectedValueOnce(new Error("PRIVATE-OFFER"));
  render(<PairScreen supported defaultLabel="Browser" onPair={vi.fn()} />);
  fireEvent.click(screen.getByRole("button", { name: "Scan QR code" }));
  await flush();
  await tick();
  expect(stop).toHaveBeenCalledTimes(1);
  expect(screen.getByText(/Paste the link instead/)).toBeInTheDocument();
  expect(document.body.textContent).not.toContain("PRIVATE-OFFER");
});
