import { act, renderHook } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";

import { useActiveInterval, usePageActive } from "@/hooks/use-page-active";
import { activeTickerCount, useTicker } from "@/hooks/use-ticker";

afterEach(() => vi.restoreAllMocks());

describe("usePageActive (#1376)", () => {
  it("turns the poll interval off while the window is unfocused and back on at focus", () => {
    const { result } = renderHook(() => useActiveInterval(3000));
    expect(result.current).toBe(3000);
    act(() => void window.dispatchEvent(new Event("blur")));
    expect(result.current).toBe(false);
    act(() => void window.dispatchEvent(new Event("focus")));
    expect(result.current).toBe(3000);
  });

  it("reports inactive for a hidden document", () => {
    const { result } = renderHook(() => usePageActive());
    expect(result.current).toBe(true);
    vi.spyOn(document, "hidden", "get").mockReturnValue(true);
    act(() => void document.dispatchEvent(new Event("visibilitychange")));
    expect(result.current).toBe(false);
  });
});

describe("useTicker shared clock (#1376)", () => {
  it("keeps one timer per interval for many components and none once they unmount", () => {
    const hooks = [1, 2, 3].map(() => renderHook(() => useTicker(1000)));
    expect(activeTickerCount()).toBe(1);
    hooks.forEach((h) => h.unmount());
    expect(activeTickerCount()).toBe(0);
  });

  it("holds no timer while the window is inactive", () => {
    const h = renderHook(() => useTicker(1000));
    expect(activeTickerCount()).toBe(1);
    act(() => void window.dispatchEvent(new Event("blur")));
    expect(activeTickerCount()).toBe(0);
    act(() => void window.dispatchEvent(new Event("focus")));
    expect(activeTickerCount()).toBe(1);
    h.unmount();
  });
});
