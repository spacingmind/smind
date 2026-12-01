import { useEffect, useRef } from "react";
import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle } from "@/components/ui/dialog";

type Detector = { detect(video: HTMLVideoElement): Promise<Array<{ rawValue?: string }>> };
type DetectorWindow = Window & { BarcodeDetector?: new (options: { formats: string[] }) => Detector };
export const SCAN_UNAVAILABLE = "QR scanning is not available in this browser. Paste the link instead.";
const CAMERA_ERROR = "Could not read the camera. Paste the link instead.";

export function hasNativeQrScanner(): boolean {
  return typeof (window as DetectorWindow).BarcodeDetector === "function" && typeof navigator.mediaDevices?.getUserMedia === "function";
}
function stopStream(stream: MediaStream) {
  for (const track of stream.getTracks()) track.stop();
}

/** Mount only on the scan action. Neither frames nor decoded text leave this device. */
export function BrowserQrScanner({ onResult, onCancel, onError }: {
  onResult: (text: string) => void;
  onCancel: () => void;
  onError: (message: string) => void;
}) {
  const video = useRef<HTMLVideoElement>(null);
  const teardown = useRef(() => {});
  const callbacks = useRef({ onResult, onError });
  callbacks.current = { onResult, onError };

  useEffect(() => {
    let active = true;
    let stream: MediaStream | undefined;
    let frame: number | undefined;
    const preview = video.current!;
    function cleanup() {
      active = false;
      if (frame !== undefined) cancelAnimationFrame(frame);
      frame = undefined;
      if (stream) { stopStream(stream); stream = undefined; }
      preview.srcObject = null;
    }
    teardown.current = cleanup;
    function fail() {
      if (!active) return;
      cleanup();
      callbacks.current.onError(CAMERA_ERROR);
    }
    async function start() {
      try {
        const Constructor = (window as DetectorWindow).BarcodeDetector;
        if (!Constructor || !navigator.mediaDevices?.getUserMedia) {
          cleanup();
          callbacks.current.onError(SCAN_UNAVAILABLE);
          return;
        }
        const detector = new Constructor({ formats: ["qr_code"] });
        const acquired = await navigator.mediaDevices.getUserMedia({ video: { facingMode: "environment" }, audio: false });
        if (!active) { stopStream(acquired); return; }
        stream = acquired;
        preview.srcObject = stream;
        await preview.play();
        async function scanFrame() {
          frame = undefined;
          if (!active) return;
          try {
            if (preview.readyState >= 2) {
              const results = await detector.detect(preview);
              if (!active) return;
              const text = results.find((result) => typeof result.rawValue === "string" && result.rawValue !== "")?.rawValue;
              if (text) {
                cleanup();
                callbacks.current.onResult(text);
                return;
              }
            }
            if (active) frame = requestAnimationFrame(scanFrame);
          } catch { fail(); }
        }
        if (active) frame = requestAnimationFrame(scanFrame);
      } catch { fail(); }
    }
    void start();
    return cleanup;
  }, []);

  function cancel() { teardown.current(); onCancel(); }
  return <Dialog open onOpenChange={(open) => { if (!open) cancel(); }}>
    <DialogContent data-testid="pair-camera-dialog">
      <DialogHeader>
        <DialogTitle>Scan a pairing QR code</DialogTitle>
        <DialogDescription>The link will be shown before you connect.</DialogDescription>
      </DialogHeader>
      <video ref={video} aria-label="Camera preview" autoPlay playsInline muted className="w-full rounded-lg bg-muted" />
      <p role="status" className="text-ui-base text-muted-foreground">Point your camera at the pairing QR code.</p>
      <Button type="button" variant="outline" onClick={cancel}>Cancel scanning</Button>
    </DialogContent>
  </Dialog>;
}
