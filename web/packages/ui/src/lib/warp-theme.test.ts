import { describe, expect, it } from "vitest";

import { PLUGIN_THEME_TOKENS, isSafeThemeValue } from "@/lib/plugin-contrib";
import { parseThemeFile } from "@/lib/imported-themes";
import { mixHex, parseWarpYaml, warpPalette, warpTokens } from "@/lib/warp-theme";

const WARP_DARK = `# A Warp theme
name: Night Owl
accent: '#7fdbca'
background: '#011627'
foreground: '#d6deeb'
details: darker
terminal_colors:
  normal:
    black: '#011627'
    red: '#ef5350'
    green: '#22da6e'
    yellow: '#addb67'
    blue: '#82aaff'
    magenta: '#c792ea'
    cyan: '#21c7a8'
    white: '#ffffff'
  bright:
    black: '#575656'
    red: '#ef5350'
    green: '#22da6e'
    yellow: '#ffeb95'
    blue: '#82aaff'
    magenta: '#c792ea'
    cyan: '#7fdbca'
    white: '#ffffff'
`;

describe("parseWarpYaml", () => {
  it("reads nested key: value maps, quoted or bare, with comments", () => {
    const r = parseWarpYaml("a: '#fff' # c\nb: bare\nc:\n  d: \"x\"\n  e:\n    f: '#000'\n");
    expect(r).toEqual({ data: { a: "#fff", b: "bare", c: { d: "x", e: { f: "#000" } } } });
  });

  it("refuses YAML it does not need: lists, anchors, flow maps, tabs, two documents, duplicate keys", () => {
    for (const [name, text] of [
      ["list", "a:\n  - x\n"],
      ["anchor", "a: &x '#fff'\n"],
      ["alias", "a: *x\n"],
      ["flow", "a: {b: c}\n"],
      ["tab", "a:\n\tb: c\n"],
      ["two docs", "a: b\n---\nc: d\n"],
      ["dup", "a: b\na: c\n"],
      ["no colon", "just text\n"],
    ] as const) {
      expect("error" in parseWarpYaml(text), name).toBe(true);
    }
  });
});

describe("warpTokens", () => {
  it("warp_theme_import_valid: a dark Warp theme becomes a full, safe dark token set", () => {
    const parsed = parseWarpYaml(WARP_DARK);
    if ("error" in parsed) throw new Error(parsed.error);
    const read = warpPalette(parsed.data);
    if ("errors" in read) throw new Error(read.errors.join(" "));
    expect(read.palette.scheme).toBe("dark");
    const tokens = warpTokens(read.palette);
    expect(Object.keys(tokens).sort()).toEqual([...PLUGIN_THEME_TOKENS].sort());
    for (const t of PLUGIN_THEME_TOKENS) expect(isSafeThemeValue(tokens[t]), t).toBe(true);
    expect(tokens["--background"]).toBe("#011627");
    expect(tokens["--foreground"]).toBe("#d6deeb");
    expect(tokens["--terminal-red"]).toBe("#ef5350");
    expect(tokens["--terminal-bright-yellow"]).toBe("#ffeb95");
    expect(tokens["--destructive"]).toBe("#ef5350");
    expect(tokens["--ring"]).toBe("#7fdbca");
  });

  it("mixHex blends two colours", () => {
    expect(mixHex("#000000", "#ffffff", 0.5)).toBe("#808080");
    expect(mixHex("#fff", "#000", 0)).toBe("#ffffff");
  });
});

describe("parseThemeFile with a Warp theme", () => {
  it("imports a .yaml Warp theme as the scheme its details name, named from the file's name field", () => {
    const result = parseThemeFile("night_owl.yaml", WARP_DARK);
    expect(result.ok).toBe(true);
    if (!result.ok) return;
    expect(result.theme.id).toBe("night-owl");
    expect(result.theme.label).toBe("Night Owl");
    expect(result.theme.schemes.dark?.["--background"]).toBe("#011627");
    expect(result.missingSchemes).toEqual(["light"]);
  });

  it("details: lighter makes a light theme; a gradient accent uses its first side", () => {
    const text = WARP_DARK.replace("details: darker", "details: lighter").replace("accent: '#7fdbca'", "accent:\n  left: '#123456'\n  right: '#654321'").replace("name: Night Owl\n", "");
    const result = parseThemeFile("Day.yml", text);
    expect(result.ok).toBe(true);
    if (!result.ok) return;
    expect(result.theme.id).toBe("day");
    expect(Object.keys(result.theme.schemes)).toEqual(["light"]);
    expect(result.theme.schemes.light?.["--ring"]).toBe("#123456");
  });

  it("warp_theme_import_invalid_rejected: a missing colour, a non-hex value or bad YAML refuses the file", () => {
    const cases: [string, string, RegExp][] = [
      ["missing", WARP_DARK.replace("    red: '#ef5350'\n", ""), /terminal_colors\.normal\.red is missing/],
      ["not hex", WARP_DARK.replace("background: '#011627'", "background: 'url(x)'"), /background must be a hex colour/],
      ["details", WARP_DARK.replace("details: darker", "details: sideways"), /details must be/],
      ["yaml", "background: [1, 2]\n", /not a Warp theme file/],
    ];
    for (const [name, text, message] of cases) {
      const result = parseThemeFile(`${name}.yaml`, text);
      expect(result.ok, name).toBe(false);
      if (result.ok) continue;
      expect(result.errors.join(" "), name).toMatch(message);
    }
  });
});
