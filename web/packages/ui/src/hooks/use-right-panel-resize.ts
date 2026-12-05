import { useCallback, useEffect, useRef } from "react";
import type { KeyboardEvent, PointerEvent, RefObject } from "react";

import { clampRightPanelWidth, RIGHT_PANEL_MAX_WIDTH, RIGHT_PANEL_MIN_WIDTH } from "@/lib/right-panel";

/** Arrow-key step on the focused handle, in pixels. */
export const RIGHT_PANEL_KEYBOARD_STEP = 16;

/**
 * Drag-to-resize for the right panel, the mirror of useSidebarResize: the handle sits on the panel's left edge, so
 * dragging left grows it. During a drag nothing goes through React: the live width is written straight onto the panel
 * element's `--right-panel-width` (rAF-coalesced) and the panel carries `data-resizing`, which turns its width
 * transition off. State and storage are committed once on release, or per keypress.
 */
export function useRightPanelResize({ panelRef, width, onCommit }: { panelRef: RefObject<HTMLElement | null>; width: number; onCommit: (width: number) => void }) {
  const drag = useRef<{ startX: number; startWidth: number; raw: number } | null>(null);
  const frame = useRef<number | null>(null);
  const latest = useRef({ width, onCommit });
  latest.current = { width, onCommit };

  const region = useCallback(() => panelRef.current?.parentElement?.getBoundingClientRect().width ?? 0, [panelRef]);
  const clamp = useCallback((raw: number) => clampRightPanelWidth(raw, region()), [region]);
  const writeVar = useCallback((px: number) => panelRef.current?.style.setProperty("--right-panel-width", `${px}px`), [panelRef]);
  const cancelFrame = () => {
    if (frame.current !== null) {
      cancelAnimationFrame(frame.current);
      frame.current = null;
    }
  };
  const setDragging = useCallback(
    (active: boolean) => {
      const panel = panelRef.current;
      if (panel) {
        if (active) panel.dataset.resizing = "true";
        else delete panel.dataset.resizing;
      }
      for (const cls of ["cursor-col-resize", "select-none"]) document.body.classList.toggle(cls, active);
    },
    [panelRef],
  );

  const finish = useCallback(
    (commit: boolean, clientX?: number) => {
      const current = drag.current;
      if (!current) return;
      drag.current = null;
      cancelFrame();
      setDragging(false);
      if (clientX !== undefined) current.raw = current.startWidth - (clientX - current.startX);
      // A click without movement is not a resize: never re-clamp (and so move) the committed width.
      if (!commit || current.raw === current.startWidth) {
        writeVar(latest.current.width);
        return;
      }
      const next = clamp(current.raw);
      writeVar(next);
      latest.current.onCommit(next);
    },
    [clamp, setDragging, writeVar],
  );

  useEffect(
    () => () => {
      if (drag.current) {
        drag.current = null;
        writeVar(latest.current.width);
      }
      cancelFrame();
      setDragging(false);
    },
    [setDragging, writeVar],
  );

  const onPointerDown = useCallback(
    (event: PointerEvent<HTMLElement>) => {
      if (event.button !== 0) return;
      event.preventDefault();
      try {
        event.currentTarget.setPointerCapture?.(event.pointerId);
      } catch {
        // The pointer is already gone; the drag simply won't track.
      }
      drag.current = { startX: event.clientX, startWidth: latest.current.width, raw: latest.current.width };
      setDragging(true);
    },
    [setDragging],
  );

  const onPointerMove = useCallback(
    (event: PointerEvent<HTMLElement>) => {
      const current = drag.current;
      if (!current) return;
      current.raw = current.startWidth - (event.clientX - current.startX);
      if (frame.current !== null) return;
      frame.current = requestAnimationFrame(() => {
        frame.current = null;
        if (drag.current) writeVar(clamp(drag.current.raw));
      });
    },
    [clamp, writeVar],
  );

  const onPointerUp = useCallback(
    (event: PointerEvent<HTMLElement>) => {
      if (event.currentTarget.hasPointerCapture?.(event.pointerId)) event.currentTarget.releasePointerCapture?.(event.pointerId);
      finish(true, event.clientX);
    },
    [finish],
  );
  const onPointerCancel = useCallback(() => finish(false), [finish]);
  const onLostPointerCapture = useCallback(() => finish(false), [finish]);

  const onKeyDown = useCallback(
    (event: KeyboardEvent<HTMLElement>) => {
      const current = latest.current.width;
      let next: number;
      switch (event.key) {
        // The handle is on the panel's left edge: moving it left makes the panel wider.
        case "ArrowLeft":
          next = current + RIGHT_PANEL_KEYBOARD_STEP;
          break;
        case "ArrowRight":
          next = current - RIGHT_PANEL_KEYBOARD_STEP;
          break;
        case "Home":
          next = RIGHT_PANEL_MIN_WIDTH;
          break;
        case "End":
          next = region() > 0 ? clamp(RIGHT_PANEL_MAX_WIDTH) : RIGHT_PANEL_MAX_WIDTH;
          break;
        default:
          return;
      }
      event.preventDefault();
      latest.current.onCommit(clamp(next));
    },
    [clamp, region],
  );

  return { onPointerDown, onPointerMove, onPointerUp, onPointerCancel, onLostPointerCapture, onKeyDown };
}
