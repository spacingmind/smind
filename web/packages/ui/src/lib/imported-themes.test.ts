import { afterEach, describe, expect, it } from "vitest";

import {
  IMPORTED_THEMES_STORAGE_KEY,
  IMPORTED_THEME_PREFIX,
  exportThemeFile,
  exportThemeFileName,
  isImportedThemeId,
  mergeImportedThemes,
  parseThemeFile,
  readImportedThemes,
  slugifyThemeId,
  writeImportedThemes,
} from "@/lib/imported-themes";
import { PLUGIN_THEME_TOKENS, type PluginTheme } from "@/lib/plugin-contrib";

const set = (value: string) => Object.fromEntries(PLUGIN_THEME_TOKENS.map((t) => [t, value]));

afterEach(() => {
  window.localStorage.clear();
});

describe("parseThemeFile", () => {
  it("appearance_theme_import_valid_file: accepts a complete smind theme file with both schemes", () => {
    const text = JSON.stringify({ smindTheme: 1, id: "dusk", label: "Dusk", light: set("#aabbcc"), dark: set("rgb(1 2 3)") });
    const result = parseThemeFile("themes/dusk.json", text);
    expect(result.ok).toBe(true);
    if (!result.ok) return;
    expect(result.fileName).toBe("dusk.json");
    expect(result.theme).toMatchObject({ plugin: "imported", id: "dusk", qualified: `${IMPORTED_THEME_PREFIX}dusk`, label: "Dusk" });
    expect(result.theme.schemes.light!["--background"]).toBe("#aabbcc");
    expect(result.theme.schemes.dark!["--background"]).toBe("rgb(1 2 3)");
    expect(result.missingSchemes).toEqual([]);
  });

  it("accepts a plugin theme file as is and derives the id and label from the file name", () => {
    const result = parseThemeFile("Slate Sand.json", JSON.stringify({ light: set("#ffffff") }));
    expect(result.ok).toBe(true);
    if (!result.ok) return;
    expect(result.theme.id).toBe("slate-sand");
    expect(result.theme.label).toBe("slate-sand");
  });

  it("appearance_theme_import_invalid_rejected: refuses non-JSON, unknown tokens, unsafe values and incomplete sets", () => {
    const cases: [string, string, RegExp][] = [
      ["not json", "{ light: ", /not valid JSON/],
      ["array", "[]", /not a JSON object/],
      ["no schemes", JSON.stringify({ label: "x" }), /neither a "light" nor a "dark"/],
      ["vscode", JSON.stringify({ colors: {}, tokenColors: [] }), /another format/],
      ["newer format", JSON.stringify({ smindTheme: 2, light: set("#fff") }), /version 2 is not supported/],
      ["unknown token", JSON.stringify({ light: { ...set("#fff"), "--evil": "#000" } }), /unknown token --evil/],
      ["unsafe value", JSON.stringify({ dark: { ...set("#fff"), "--background": "url(https://evil.example/x)" } }), /unsupported value for --background/],
      ["incomplete", JSON.stringify({ light: Object.fromEntries(PLUGIN_THEME_TOKENS.slice(1).map((t) => [t, "#fff"])) }), /missing 1 of/],
      ["scheme not object", JSON.stringify({ light: "#fff" }), /not an object/],
      ["bad id", JSON.stringify({ id: "Bad Id!", light: set("#fff") }), /"id" must be/],
      ["bad label", JSON.stringify({ label: 42, light: set("#fff") }), /"label" must be/],
    ];
    for (const [name, text, message] of cases) {
      const result = parseThemeFile(`${name}.json`, text);
      expect(result.ok, name).toBe(false);
      if (result.ok) continue;
      expect(result.errors.join(" "), name).toMatch(message);
    }
  });

  it("refuses a file over the size limit before parsing it", () => {
    const result = parseThemeFile("big.json", " ".repeat(300 * 1024));
    expect(result.ok).toBe(false);
  });

  it("one bad scheme makes the whole file unsupported, even when the other is complete", () => {
    const result = parseThemeFile("x.json", JSON.stringify({ light: set("#fff"), dark: { "--background": "#000" } }));
    expect(result.ok).toBe(false);
  });

  it("never keeps anything but the canonical tokens (no prototype keys)", () => {
    const text = `{"light": ${JSON.stringify(set("#fff")).replace(/}$/, ',"__proto__":{"polluted":"yes"}}')}}`;
    const result = parseThemeFile("proto.json", text);
    expect(result.ok).toBe(false);
    expect(({} as Record<string, unknown>).polluted).toBeUndefined();
  });

  it("appearance_theme_import_missing_scheme_fallback: a single-scheme theme is supported and reports the missing scheme", () => {
    const result = parseThemeFile("night.json", JSON.stringify({ label: "Night", dark: set("#010203") }));
    expect(result.ok).toBe(true);
    if (!result.ok) return;
    expect(result.missingSchemes).toEqual(["light"]);
    expect(result.theme.schemes.light).toBeUndefined();
  });
});

describe("exportThemeFile", () => {
  it("appearance_theme_export_roundtrip: an exported theme parses back to the same id, label and token sets", () => {
    const parsed = parseThemeFile("dusk.json", JSON.stringify({ id: "dusk", label: "Dusk", light: set("#aabbcc"), dark: set("#112233") }));
    if (!parsed.ok) throw new Error("fixture should parse");
    const again = parseThemeFile("dusk.smind-theme.json", exportThemeFile(parsed.theme));
    expect(again.ok).toBe(true);
    if (!again.ok) return;
    expect(again.theme).toEqual(parsed.theme);
    expect(JSON.parse(exportThemeFile(parsed.theme)).smindTheme).toBe(1);
  });

  it("exports a plugin theme in the same format, keeping only the schemes it declares", () => {
    const plugin: PluginTheme = { plugin: "acme", id: "night", qualified: "acme:night", label: "Night", schemes: { dark: set("#010203") } };
    const file = JSON.parse(exportThemeFile(plugin));
    expect(file).toMatchObject({ smindTheme: 1, id: "night", label: "Night" });
    expect(file.light).toBeUndefined();
    expect(Object.keys(file.dark)).toEqual([...PLUGIN_THEME_TOKENS]);
    expect(exportThemeFileName(plugin)).toBe("night.smind-theme.json");
  });
});

describe("imported theme storage", () => {
  const theme = (id: string): PluginTheme => ({
    plugin: "imported",
    id,
    qualified: `${IMPORTED_THEME_PREFIX}${id}`,
    label: id,
    schemes: { light: set("#fff") },
  });

  it("round-trips through localStorage and drops corrupt entries", () => {
    writeImportedThemes([{ theme: theme("a"), enabled: true }, { theme: theme("b"), enabled: false }]);
    expect(readImportedThemes().map((e) => [e.theme.id, e.enabled])).toEqual([
      ["a", true],
      ["b", false],
    ]);
    window.localStorage.setItem(IMPORTED_THEMES_STORAGE_KEY, JSON.stringify([{ theme: { ...theme("c"), qualified: "acme:c" }, enabled: true }, "junk"]));
    expect(readImportedThemes()).toEqual([]);
    window.localStorage.setItem(IMPORTED_THEMES_STORAGE_KEY, "{");
    expect(readImportedThemes()).toEqual([]);
  });

  it("re-importing a theme replaces it in place and keeps its enabled flag", () => {
    const merged = mergeImportedThemes([{ theme: theme("a"), enabled: false }], [{ ...theme("a"), label: "New" }, theme("b")]);
    expect(merged.map((e) => [e.theme.label, e.enabled])).toEqual([
      ["New", false],
      ["b", true],
    ]);
  });

  it("imported ids never look like a plugin's", () => {
    expect(isImportedThemeId(`${IMPORTED_THEME_PREFIX}x`)).toBe(true);
    expect(isImportedThemeId("acme:x")).toBe(false);
    expect(isImportedThemeId(undefined)).toBe(false);
    expect(slugifyThemeId("My Theme.smind-theme.json")).toBe("my-theme");
  });
});
