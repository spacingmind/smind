import { useLayoutEffect, useRef } from "react";

import { SettingsScreen } from "@/components/settings/settings-screen";
import { Dialog, DialogContent, DialogTitle } from "@/components/ui/dialog";
import { useWindowState } from "@/hooks/use-window-state";
import type { DaemonEvents } from "@/hooks/use-daemon-events";
import type { AppUpdateController } from "@/lib/app-update";
import { desktopOS, isDesktop } from "@/lib/platform";
import { cn } from "@/lib/utils";
import { hasTrafficLights } from "@/lib/window-chrome";
import type { WsClient } from "@/lib/ws-client";

/** Settings keeps its own frame and Escape navigation inside the shared native modal shell. */
export function SettingsDialog({
  open,
  onClose,
  client,
  events,
  initialSectionId,
  openNonce,
  appUpdate,
}: {
  open: boolean;
  onClose: () => void;
  client: WsClient | null;
  events?: DaemonEvents | null;
  initialSectionId?: string;
  /** Bumped by every open request: remounts the screen onto the requested section. */
  openNonce: number;
  appUpdate?: AppUpdateController;
}) {
  const contentRef = useRef<HTMLDivElement | null>(null);
  const openerRef = useRef<HTMLElement | null>(null);
  const { fullscreen } = useWindowState();
  // macOS traffic lights float over the window's top-left; in sheet mode the
  // sheet starts below that native title-bar band so it never covers them
  // (D2). Windows/Linux draw their caption buttons inside the content, and a
  // browser has no title bar, so only the lights need clearing.
  const lights = isDesktop && hasTrafficLights(desktopOS, fullscreen);

  // The element to restore focus to on close (D4): whatever was focused when
  // the dialog opened -- the opener for a click, the previously focused
  // element for a keyboard trigger. Layout phase, before the content's own
  // auto-focus effect moves focus into the dialog.
  useLayoutEffect(() => {
    if (open) openerRef.current = document.activeElement instanceof HTMLElement ? document.activeElement : null;
  }, [open]);

  return (
    <Dialog open={open} onOpenChange={(o) => { if (!o) onClose(); }}>
      <DialogContent unstyled showCloseButton={false}
          ref={contentRef}
          tabIndex={-1}
          data-testid="settings-dialog"
          data-lights={lights}
          aria-describedby={undefined}
          className={cn(
            "fixed outline-none focus:outline-none focus-visible:outline-none left-1/2 top-1/2 z-50 -translate-x-1/2 -translate-y-1/2 flex h-[min(680px,90vh)] w-[min(960px,90vw)] flex-col overflow-hidden rounded-2xl border bg-background shadow-lg duration-(--duration-menu) data-[state=open]:animate-in data-[state=closed]:animate-out data-[state=closed]:fade-out-0 data-[state=open]:fade-in-0 data-[state=closed]:zoom-out-95 data-[state=open]:zoom-in-95",
            // D2: at the minimum window (anything at or below 860px wide or
            // 560px tall) the dialog drops its centring, size and radius and
            // becomes a full-bleed sheet.
            "max-[860px]:inset-0 max-[860px]:left-0 max-[860px]:h-auto max-[860px]:w-auto max-[860px]:max-w-none max-[860px]:translate-x-0 max-[860px]:translate-y-0 max-[860px]:rounded-none max-[860px]:border-0",
            "[@media(max-height:560px)]:inset-0 [@media(max-height:560px)]:left-0 [@media(max-height:560px)]:h-auto [@media(max-height:560px)]:w-auto [@media(max-height:560px)]:max-w-none [@media(max-height:560px)]:translate-x-0 [@media(max-height:560px)]:translate-y-0 [@media(max-height:560px)]:rounded-none [@media(max-height:560px)]:border-0",
            // Full-bleed from the window top; the macOS traffic lights are
            // cleared by padding INSIDE the sheet (a solid title band).
            "max-[860px]:top-0 [@media(max-height:560px)]:top-0",
            lights && "max-[860px]:pt-[38px] [@media(max-height:560px)]:pt-[38px]",
          )}
          onOpenAutoFocus={(e) => {
            e.preventDefault();
            // Focus the container, not a nav item: a programmatic focus on a
            // button counts as keyboard modality and draws a focus ring. The
            // requested section is shown by the nav item's aria-current style;
            // the first Tab moves into the nav with the normal ring.
            contentRef.current?.focus();
          }}
          onEscapeKeyDown={(e) => e.preventDefault()}
          onCloseAutoFocus={(e) => {
            e.preventDefault();
            openerRef.current?.focus();
          }}
        >
          {lights && (
            <div
              aria-hidden
              data-testid="settings-dialog-drag"
              data-tauri-drag-region="deep"
              className="absolute inset-x-0 top-0 hidden h-[38px] max-[860px]:block [@media(max-height:560px)]:block"
            />
          )}
          <DialogTitle className="sr-only">Settings</DialogTitle>
          <SettingsScreen
            key={openNonce}
            variant="modal"
            client={client}
            events={events}
            onNavigateBack={onClose}
            initialSectionId={initialSectionId}
            appUpdate={appUpdate}
          />
      </DialogContent>
    </Dialog>
  );
}
