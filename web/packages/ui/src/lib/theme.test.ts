import { afterEach, describe, expect, it } from "vitest";

import {
  applyResolvedTheme,
  computeBootstrapIsDark,
  readStoredThemePreference,
  resolveTheme,
  THEME_STORAGE_KEY,
  writeStoredThemePreference,
} from "@/lib/theme";

afterEach(() => {
  window.localStorage.clear();
  document.documentElement.classList.remove("dark");
  document.documentElement.removeAttribute("data-theme");
  document.documentElement.removeAttribute("data-astryx-theme");
});

describe("resolveTheme", () => {
  it("light/dark pass through regardless of the OS preference", () => {
    expect(resolveTheme("light", true)).toBe("light");
    expect(resolveTheme("dark", false)).toBe("dark");
  });
});

describe("readStoredThemePreference", () => {
  it("round-trips a written preference", () => {
    writeStoredThemePreference("dark");
    expect(readStoredThemePreference()).toBe("dark");
  });

  it("falls back to system for a corrupt/unrecognized stored value", () => {
    window.localStorage.setItem(THEME_STORAGE_KEY, "sepia");
    expect(readStoredThemePreference()).toBe("system");
  });
});

describe("applyResolvedTheme", () => {
  it("apply_resolved_theme_sets_the_astryx_attributes", () => {
    applyResolvedTheme("dark");
    expect(document.documentElement.classList.contains("dark")).toBe(true);
    expect(document.documentElement.getAttribute("data-theme")).toBe("dark");
    expect(document.documentElement.getAttribute("data-astryx-theme")).toBe("smind");

    applyResolvedTheme("light");
    expect(document.documentElement.classList.contains("dark")).toBe(false);
    expect(document.documentElement.getAttribute("data-theme")).toBe("light");
    expect(document.documentElement.getAttribute("data-astryx-theme")).toBe("smind");
  });
});

describe("computeBootstrapIsDark", () => {
  it("no stored preference (or 'system') falls through to the OS query", () => {
    expect(computeBootstrapIsDark(null, true)).toBe(true);
    expect(computeBootstrapIsDark(null, false)).toBe(false);
    expect(computeBootstrapIsDark("system", true)).toBe(true);
  });
});
