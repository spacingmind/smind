import { readFileSync } from "node:fs";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";

import { describe, expect, it } from "vitest";

import { PLUGIN_THEME_TOKENS, type PluginTheme } from "@/lib/plugin-contrib";
import {
  BUILT_IN_TERMINAL_THEMES,
  CODE_FONT_FAMILY,
  DEFAULT_TERMINAL_APPEARANCE,
  TERMINAL_APPEARANCE_STORAGE_KEY,
  TERMINAL_PALETTE_TOKENS,
  cleanFontFamily,
  effectiveTerminalFont,
  readStoredTerminalAppearance,
  terminalPalette,
  terminalThemeChoices,
  terminalThemeFromTheme,
  writeStoredTerminalAppearance,
} from "@/lib/terminal-appearance";

const INDEX_CSS = readFileSync(join(dirname(fileURLToPath(import.meta.url)), "..", "index.css"), "utf-8");

/** Every literal (non-`var()`) value index.css gives `token`, in file order: the stock light (`:root`) then dark (`.dark`). */
function stockValues(token: string): string[] {
  const re = new RegExp(`^\\s*${token}:\\s*([^;]+);`, "gm");
  return [...INDEX_CSS.matchAll(re)].map((m) => m[1]!.trim()).filter((v) => !v.startsWith("var("));
}

const fullSet = (value: string) => Object.fromEntries(PLUGIN_THEME_TOKENS.map((t) => [t, value]));

const imported: PluginTheme = {
  plugin: "imported",
  id: "dusk",
  qualified: "@imported:dusk",
  label: "Dusk",
  schemes: { dark: fullSet("#112233") },
};

describe("terminal appearance", () => {
  it("every terminal palette token is a theme token, so imported and plugin themes carry a terminal palette", () => {
    for (const token of TERMINAL_PALETTE_TOKENS) expect(PLUGIN_THEME_TOKENS).toContain(token);
    expect(TERMINAL_PALETTE_TOKENS).toHaveLength(22);
    for (const builtIn of BUILT_IN_TERMINAL_THEMES) {
      const set = builtIn.schemes.light ?? builtIn.schemes.dark!;
      expect(Object.keys(set).sort()).toEqual([...TERMINAL_PALETTE_TOKENS].sort());
    }
  });

  it("the built-in Light and Dark palettes match index.css's stock terminal colours", () => {
    const light = BUILT_IN_TERMINAL_THEMES.find((t) => t.id === "builtin:light")!.schemes.light!;
    const dark = BUILT_IN_TERMINAL_THEMES.find((t) => t.id === "builtin:dark")!.schemes.dark!;
    for (const token of TERMINAL_PALETTE_TOKENS) {
      const stock = stockValues(token);
      if (stock.length === 2) {
        expect(light[token], token).toBe(stock[0]);
        expect(dark[token], token).toBe(stock[1]);
      }
    }
    expect(stockValues("--terminal-red")).toHaveLength(2);
  });

  it("appearance_terminal_follows_code_font: following uses the code font and the Code size step", () => {
    expect(effectiveTerminalFont(DEFAULT_TERMINAL_APPEARANCE, "medium")).toEqual({ fontFamily: CODE_FONT_FAMILY, fontSize: 13 });
    expect(effectiveTerminalFont(DEFAULT_TERMINAL_APPEARANCE, "large").fontSize).toBe(15);
    expect(effectiveTerminalFont(DEFAULT_TERMINAL_APPEARANCE, "small").fontSize).toBe(12);
  });

  it("appearance_terminal_font_independent_of_code: its own family and size ignore the Code step", () => {
    const own = { ...DEFAULT_TERMINAL_APPEARANCE, followCodeFont: false, fontFamily: "Iosevka", fontSize: 17 };
    expect(effectiveTerminalFont(own, "small")).toEqual({ fontFamily: `Iosevka, ${CODE_FONT_FAMILY}`, fontSize: 17 });
    expect(effectiveTerminalFont(own, "large")).toEqual({ fontFamily: `Iosevka, ${CODE_FONT_FAMILY}`, fontSize: 17 });
    // An empty or unusable family falls back to the code font.
    expect(effectiveTerminalFont({ ...own, fontFamily: "" }, "medium").fontFamily).toBe(CODE_FONT_FAMILY);
    expect(effectiveTerminalFont({ ...own, fontFamily: "x; } body { color: red" }, "medium").fontFamily).toBe(CODE_FONT_FAMILY);
  });

  it("cleanFontFamily keeps a plain font list and refuses anything else", () => {
    expect(cleanFontFamily(' "Fira Code", monospace, ')).toBe('"Fira Code", monospace');
    expect(cleanFontFamily("url(x)")).toBe("");
    expect(cleanFontFamily("a".repeat(201))).toBe("");
  });

  it("an imported theme's --terminal-* tokens are its terminal palette; a one-scheme theme keeps it in both schemes", () => {
    const choice = terminalThemeFromTheme(imported)!;
    expect(choice.id).toBe("@imported:dusk");
    expect(Object.keys(choice.schemes.dark!)).toHaveLength(22);
    expect(terminalPalette(choice, "dark").background).toBe("#112233");
    expect(terminalPalette(choice, "light").red).toBe("#112233");
    expect(terminalPalette(null, "light").background).toBe("var(--color-panel)");
  });

  it("a theme whose terminal tokens are not colours offers no terminal palette", () => {
    const lengths: PluginTheme = { ...imported, qualified: "@imported:len", schemes: { dark: fullSet("4px") } };
    expect(terminalThemeFromTheme(lengths)).toBeNull();
  });

  it("the picker lists built-ins, app themes with a palette, and a stored choice whose source is gone", () => {
    const stored = { ...terminalThemeFromTheme(imported)!, id: "@imported:gone", label: "Gone" };
    const ids = terminalThemeChoices([imported], stored).map((c) => c.id);
    expect(ids).toEqual(["builtin:light", "builtin:dark", "@imported:dusk", "@imported:gone"]);
  });

  it("appearance_terminal_settings_persist: a written preference reads back; corrupt fields fall back one by one", () => {
    const theme = terminalThemeFromTheme(imported);
    writeStoredTerminalAppearance({ followCodeFont: false, fontFamily: "Iosevka", fontSize: 18, theme });
    expect(readStoredTerminalAppearance()).toEqual({ followCodeFont: false, fontFamily: "Iosevka", fontSize: 18, theme });

    window.localStorage.setItem(
      TERMINAL_APPEARANCE_STORAGE_KEY,
      JSON.stringify({ followCodeFont: "no", fontFamily: 3, fontSize: 400, theme: { id: "x", label: "X", schemes: { dark: { "--terminal-bg": "url(evil)" } } } }),
    );
    expect(readStoredTerminalAppearance()).toEqual({ ...DEFAULT_TERMINAL_APPEARANCE, fontSize: 32 });

    window.localStorage.setItem(TERMINAL_APPEARANCE_STORAGE_KEY, "{not json");
    expect(readStoredTerminalAppearance()).toEqual(DEFAULT_TERMINAL_APPEARANCE);
  });
});
