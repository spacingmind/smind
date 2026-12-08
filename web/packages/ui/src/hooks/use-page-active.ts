import { useSyncExternalStore } from "react";

// Focus is tracked from blur/focus events rather than document.hasFocus(): a window that never received
// either event counts as focused, which is also what a fresh page and jsdom report.
let blurred = false;

function subscribe(onChange: () => void): () => void {
  const onBlur = () => {
    blurred = true;
    onChange();
  };
  const onFocus = () => {
    blurred = false;
    onChange();
  };
  document.addEventListener("visibilitychange", onChange);
  window.addEventListener("focus", onFocus);
  window.addEventListener("blur", onBlur);
  return () => {
    document.removeEventListener("visibilitychange", onChange);
    window.removeEventListener("focus", onFocus);
    window.removeEventListener("blur", onBlur);
  };
}

/** Visible and focused: a minimised or backgrounded desktop webview is not `document.hidden`, but nobody is looking at it. */
function snapshot(): boolean {
  if (typeof document === "undefined") return true;
  return !document.hidden && !blurred;
}

/** Whether the user can currently see this window; polling and tickers stop while it is false (#1376). */
export function usePageActive(): boolean {
  return useSyncExternalStore(subscribe, snapshot, () => true);
}

/** `ms` while the window is active, `false` (TanStack's "no polling") otherwise. */
export function useActiveInterval(ms: number): number | false {
  return usePageActive() ? ms : false;
}
