import { afterEach, describe, expect, it } from "vitest";

import {
  ACCENT_STORAGE_KEY,
  ACCENT_SWATCHES,
  ACCENT_TOKEN_NAMES,
  DEFAULT_ACCENT_ID,
  accentSwatch,
  applyAccent,
  clearAccentTokens,
  isAccentId,
  readStoredAccent,
  writeStoredAccent,
} from "@/lib/accent";
import { contrastRatio, parseColor } from "@/lib/contrast";
import { parseThemeMaps } from "@/lib/contrast";
import { readFileSync } from "node:fs";

afterEach(() => {
  window.localStorage.clear();
  clearAccentTokens();
});

describe("accent preference", () => {
  it("defaults to neutral with nothing persisted", () => {
    expect(readStoredAccent()).toBe(DEFAULT_ACCENT_ID);
    expect(DEFAULT_ACCENT_ID).toBe("neutral");
  });

  it("round-trips a chosen accent", () => {
    writeStoredAccent("blue");
    expect(readStoredAccent()).toBe("blue");
    expect(window.localStorage.getItem(ACCENT_STORAGE_KEY)).toBe("blue");
  });

  it("falls back to neutral for an unknown stored value", () => {
    window.localStorage.setItem(ACCENT_STORAGE_KEY, "magenta");
    expect(readStoredAccent()).toBe("neutral");
  });

  it("recognises every shipped swatch", () => {
    for (const swatch of ACCENT_SWATCHES) expect(isAccentId(swatch.id)).toBe(true);
    expect(isAccentId("nope")).toBe(false);
  });
});

describe("applyAccent", () => {
  it("sets the accent tokens on the root for the resolved scheme", () => {
    applyAccent("light", "blue");
    expect(document.documentElement.style.getPropertyValue("--primary")).toBe("#2563eb");
    expect(document.documentElement.style.getPropertyValue("--primary-foreground")).toBe("#ffffff");
    expect(document.documentElement.style.getPropertyValue("--ring")).toBe("#2563eb");
  });

  it("switches token values when the scheme changes", () => {
    applyAccent("light", "blue");
    expect(document.documentElement.style.getPropertyValue("--primary")).toBe("#2563eb");
    applyAccent("dark", "blue");
    expect(document.documentElement.style.getPropertyValue("--primary")).toBe("#60a5fa");
  });

  it("clearAccentTokens removes every accent token", () => {
    applyAccent("dark", "violet");
    clearAccentTokens();
    for (const token of ACCENT_TOKEN_NAMES) {
      expect(document.documentElement.style.getPropertyValue(token)).toBe("");
    }
  });
});

describe("accent contrast", () => {
  const { light, dark } = parseThemeMaps(readFileSync("src/index.css", "utf8"));
  const themes = [
    ["light", light],
    ["dark", dark],
  ] as const;

  for (const [name, vars] of themes) {
    it.each(ACCENT_SWATCHES.map((s) => [s.id, s] as const))(
      `%s primary/primary-foreground has AA contrast in ${name}`,
      (_id, swatch) => {
        const tokens = swatch.tokens[name as "light" | "dark"];
        const primary = parseColor(tokens["--primary"], vars);
        const onPrimary = parseColor(tokens["--primary-foreground"], vars);
        expect(contrastRatio(onPrimary, primary)).toBeGreaterThanOrEqual(4.5);
      },
    );

    it.each(ACCENT_SWATCHES.filter((s) => s.id !== "neutral").map((s) => [s.id, s] as const))(
      `%s primary text has AA contrast on ${name} background`,
      (_id, swatch) => {
        const tokens = swatch.tokens[name as "light" | "dark"];
        const primary = parseColor(tokens["--primary"], vars);
        const bg = parseColor(vars.get("--background")!, vars);
        expect(contrastRatio(primary, bg)).toBeGreaterThanOrEqual(4.5);
      },
    );

    it.each(ACCENT_SWATCHES.filter((s) => s.id !== "neutral").map((s) => [s.id, s] as const))(
      `%s ring is visible on ${name} background`,
      (_id, swatch) => {
        const tokens = swatch.tokens[name as "light" | "dark"];
        const ring = parseColor(tokens["--ring"], vars);
        const bg = parseColor(vars.get("--background")!, vars);
        expect(contrastRatio(ring, bg)).toBeGreaterThanOrEqual(3);
      },
    );
  }

  it("ships exactly six swatches including neutral default", () => {
    expect(ACCENT_SWATCHES).toHaveLength(6);
    expect(accentSwatch(DEFAULT_ACCENT_ID).id).toBe("neutral");
  });
});

describe("index.html pre-paint accent map stays in sync", () => {
  it("matches ACCENT_SWATCHES token values", () => {
    const html = readFileSync("index.html", "utf8");
    const m = html.match(/var ACCENTS = (\{.*?\});\n\s*var accentId = "neutral";/s);
    expect(m, "ACCENTS map in index.html").not.toBeNull();
    const map = JSON.parse(m![1]) as Record<string, { light: Record<string, string>; dark: Record<string, string> }>;
    for (const swatch of ACCENT_SWATCHES) {
      expect(map[swatch.id], swatch.id).toEqual({ light: swatch.tokens.light, dark: swatch.tokens.dark });
    }
    expect(Object.keys(map).sort()).toEqual(ACCENT_SWATCHES.map((s) => s.id).sort());
  });

  it("uses the same storage key as the app", () => {
    const html = readFileSync("index.html", "utf8");
    expect(html).toContain(`var ACCENT_KEY = "${ACCENT_STORAGE_KEY}";`);
  });
});
