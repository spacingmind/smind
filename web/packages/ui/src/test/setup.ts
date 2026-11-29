// Vitest setup file for component tests.
//
// - @testing-library/jest-dom/vitest extends Vitest's `expect` with DOM
//   matchers (toBeInTheDocument, toHaveTextContent, etc.), registering
//   itself as a side effect of the import.
// - React 19's `act` requires `IS_REACT_ACT_ENVIRONMENT` to be explicitly
//   set in non-Jest test runners (Vitest doesn't set it itself), or every
//   state update triggers an "not configured to support act(...)" warning.
// - cleanup() unmounts anything rendered by a previous test. Vitest's own
//   globals (describe/it/expect/afterEach) aren't injected as ambient
//   globals in this project's config (see vitest.config.ts -- no
//   `globals: true`), so testing-library's usual auto-cleanup-via-ambient-
//   afterEach doesn't kick in on its own; wiring it explicitly here is the
//   standard fix.
import "@testing-library/jest-dom/vitest";
import { afterEach } from "vitest";
import { cleanup } from "@testing-library/react";
import { reloadAllPreferenceStores } from "@/stores/create-preference-store";

declare global {
  var IS_REACT_ACT_ENVIRONMENT: boolean;
}
globalThis.IS_REACT_ACT_ENVIRONMENT = true;
// ADR-0051: a plain global under vitest (vite `define` replaces it only in a real build); tests of the demo flip it per case.
(globalThis as { __SMIND_DEMO__?: boolean }).__SMIND_DEMO__ = false;
// ADR-0052: the same for the hosted web client build.
(globalThis as { __SMIND_HOSTED__?: boolean }).__SMIND_HOSTED__ = false;

// jsdom doesn't implement matchMedia; hooks/use-mobile.ts (used by the
// shadcn Sidebar primitives, so anything rendering AppSidebar/SidebarProvider
// hits it) calls it unconditionally. A minimal stub is enough -- no test
// here exercises actual media-query change behavior.
if (!window.matchMedia) {
  window.matchMedia = (query: string) =>
    ({
      matches: false,
      media: query,
      onchange: null,
      addListener: () => {},
      removeListener: () => {},
      addEventListener: () => {},
      removeEventListener: () => {},
      dispatchEvent: () => false,
    }) as MediaQueryList;
}

// jsdom doesn't implement ResizeObserver either; react-resizable-panels'
// <Group> (used by components/ui/resizable.tsx, which App.tsx renders
// unconditionally as its main layout) constructs one unconditionally on
// mount. TerminalPane's own ResizeObserver usage already guards against it
// being undefined (see that component's doc comment on what jsdom can't
// exercise), but this one isn't this project's code to guard -- a no-op
// stub is enough, since no test here exercises real panel-resize behavior.
if (!window.ResizeObserver) {
  window.ResizeObserver = class {
    observe(): void {}
    unobserve(): void {}
    disconnect(): void {}
  } as unknown as typeof ResizeObserver;
}

// jsdom doesn't implement Element.scrollIntoView; Radix's Select content
// (components/ui/select.tsx, used by accounts-dialog.tsx's manual-add
// provider picker) calls it on the matched item whenever the popup opens,
// unconditionally. A no-op stub is enough -- no test here exercises real
// scroll positioning.
if (!Element.prototype.scrollIntoView) {
  Element.prototype.scrollIntoView = () => {};
}

// jsdom doesn't implement Range's client-rect methods either; CodeMirror's
// measure pass (scheduled by focus/scrollIntoView -- the file editor's
// reveal-at-line effect does both) reaches Range.getClientRects through
// its clientRectsFor. An empty list is exactly what the library treats as
// "cannot measure" and falls back from, so no behavior is lost.
if (!Range.prototype.getClientRects) {
  Range.prototype.getClientRects = () => [] as unknown as DOMRectList;
}

afterEach(() => {
  cleanup();
  // Persisted UI state (sidebar expansion, pins, ...) must not leak from one
  // test into the next file-mate.
  window.localStorage.clear();
  // The zustand preference stores (src/stores) hold their value in memory: re-read the now-empty storage.
  reloadAllPreferenceStores();
});
