import { useEffect, useRef } from "react";

import { appMenuSendDecision, appMenuState } from "@/lib/app-menu-state";
import { desktop, isDesktop } from "@/lib/platform";
import type { TaskLayout } from "@/lib/split-tree";

/**
 * Keeps the native app menu's New Tab / Close Tab / Find items in step with
 * this window's layout (issue 1059). A no-op in the browser build. Sends only when
 * the snapshot changes, and again when this window gains focus so a task
 * window can replace what the previous window reported. The shell ignores a
 * call from a window that is not focused.
 */
export function useAppMenuState(layout: TaskLayout | null | undefined): void {
  const layoutRef = useRef(layout);
  layoutRef.current = layout;
  const lastSent = useRef<string | null>(null);

  useEffect(() => {
    if (!isDesktop) return;
    publish(lastSent, layout, false);
  }, [layout]);

  useEffect(() => {
    if (!isDesktop) return;
    const onFocus = (): void => publish(lastSent, layoutRef.current, true);
    window.addEventListener("focus", onFocus);
    return () => window.removeEventListener("focus", onFocus);
  }, []);
}

function publish(
  lastSent: { current: string | null },
  layout: TaskLayout | null | undefined,
  force: boolean,
): void {
  const snapshot = appMenuState(layout);
  const decision = appMenuSendDecision(lastSent.current, snapshot, {
    focused: force || (typeof document !== "undefined" && document.hasFocus()),
    force,
  });
  lastSent.current = decision.key;
  if (!decision.send) return;
  desktop.appMenuSetState(snapshot).catch(() => {});
}
