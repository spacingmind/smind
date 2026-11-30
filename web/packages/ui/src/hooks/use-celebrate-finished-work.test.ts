import { act, renderHook } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";

import { readCelebrateFinishedWork, useCelebrateFinishedWork } from "@/hooks/use-celebrate-finished-work";
import { reloadAllPreferenceStores } from "@/stores/create-preference-store";

const KEY = "smind:settings:celebrateFinishedWork";

afterEach(() => {
  vi.restoreAllMocks();
  window.localStorage.clear();
  reloadAllPreferenceStores();
});

describe("useCelebrateFinishedWork", () => {
  it("celebrate_defaults_off_and_persists", () => {
    window.localStorage.clear();
    reloadAllPreferenceStores();
    const first = renderHook(() => useCelebrateFinishedWork());
    expect(first.result.current.enabled).toBe(false);
    expect(readCelebrateFinishedWork()).toBe(false);

    act(() => first.result.current.setEnabled(true));
    expect(first.result.current.enabled).toBe(true);
    expect(window.localStorage.getItem(KEY)).toBe("true");
    first.unmount();

    // A fresh mount after the store's in-memory state is reset reads the persisted value.
    reloadAllPreferenceStores();
    const second = renderHook(() => useCelebrateFinishedWork());
    expect(second.result.current.enabled).toBe(true);
    second.unmount();

    // Corrupt storage falls back to off.
    window.localStorage.setItem(KEY, "{not json");
    reloadAllPreferenceStores();
    expect(readCelebrateFinishedWork()).toBe(false);

    // Throwing storage falls back to off and a write never throws.
    vi.spyOn(Storage.prototype, "getItem").mockImplementation(() => {
      throw new Error("denied");
    });
    vi.spyOn(Storage.prototype, "setItem").mockImplementation(() => {
      throw new Error("denied");
    });
    reloadAllPreferenceStores();
    expect(readCelebrateFinishedWork()).toBe(false);
    const third = renderHook(() => useCelebrateFinishedWork());
    expect(() => act(() => third.result.current.setEnabled(true))).not.toThrow();
  });
});
